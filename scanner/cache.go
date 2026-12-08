package scanner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	brain "github.com/jyoungblood/laravel-brain-go"
)

type cachedSyntax struct {
	hash [32]byte
	tree *ast.File
	file *token.File
}
type parseCache struct {
	files          map[string]cachedSyntax
	used           map[string]bool
	parsed, reused int
	fset           *token.FileSet
}

func (c *parseCache) parse(name string, raw []byte) (*ast.File, error) {
	hash := sha256.Sum256(raw)
	if entry, ok := c.files[name]; ok && entry.hash == hash {
		c.used[name] = true
		c.reused++
		return entry.tree, nil
	}
	tree, err := parser.ParseFile(c.fset, name, raw, parser.ParseComments|parser.AllErrors)
	if err != nil {
		return nil, err
	}
	c.parsed++
	c.used[name] = true
	c.files[name] = cachedSyntax{hash: hash, tree: tree, file: c.fset.File(tree.Pos())}
	return tree, nil
}

// Cache reuses immutable parsed syntax by content hash across scans. Every changed
// scan resolves symbols and reconstructs the semantic graph from all selected files:
// a change in one package can alter a call in another without changing its source.
// A Cache is safe for concurrent callers. Failed scans never replace its baseline.
type Cache struct {
	mu            sync.Mutex
	syntax        map[string]cachedSyntax
	previous      *brain.Scan
	root, options string
}

func NewCache() *Cache { return &Cache{syntax: map[string]cachedSyntax{}} }
func copyScan(scan *brain.Scan) (*brain.Scan, error) {
	b, err := json.Marshal(scan)
	if err != nil {
		return nil, err
	}
	var result brain.Scan
	err = json.Unmarshal(b, &result)
	return &result, err
}
func edgeSignature(graph brain.Graph) string { b, _ := json.Marshal(graph.Edges); return string(b) }
func canonicalRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
func (c *Cache) scanLocked(ctx context.Context, root string, opts Options) (*brain.Scan, error) {
	root, err := canonicalRoot(root)
	if err != nil {
		return nil, err
	}
	options, _ := json.Marshal(opts)
	key := string(options)
	work := &parseCache{files: map[string]cachedSyntax{}, used: map[string]bool{}, fset: token.NewFileSet()}
	if c.root == root {
		for name, entry := range c.syntax {
			work.files[name] = entry
			work.fset.AddExistingFiles(entry.file)
		}
	}
	opts.cache = work
	scan, err := Scan(ctx, root, opts)
	if err != nil {
		return nil, err
	}
	mode := "full"
	reason := "initial scan or configuration change"
	if c.previous != nil && c.root == root && c.options == key {
		a, _ := json.Marshal(c.previous.Sources)
		b, _ := json.Marshal(scan.Sources)
		oldGraph, _ := json.Marshal(struct {
			Nodes []brain.Node
			Edges []brain.Edge
		}{c.previous.Graph.Nodes, c.previous.Graph.Edges})
		newGraph, _ := json.Marshal(struct {
			Nodes []brain.Node
			Edges []brain.Edge
		}{scan.Graph.Nodes, scan.Graph.Edges})
		if string(a) == string(b) && string(oldGraph) == string(newGraph) {
			mode = "unchanged"
			reason = "selected source content unchanged"
		} else if !controlChanged(c.previous.Sources, scan.Sources) && edgeSignature(c.previous.Graph) == edgeSignature(scan.Graph) && work.reused > 0 {
			mode = "incremental"
			reason = "unchanged syntax reused; global symbol resolution and graph recomputed"
		} else {
			reason = "call graph or source universe changed; global graph rebuilt"
		}
	}
	scan.Manifest["analysis"] = map[string]any{"mode": mode, "reason": reason, "parsedFiles": work.parsed, "reusedFiles": work.reused, "graphRecomputed": true}
	if c.previous != nil && c.root == root {
		scan.Graph = MergeVerified(c.previous.Graph, scan.Graph)
	}
	frozen, err := copyScan(scan)
	if err != nil {
		return nil, err
	}
	files := map[string]cachedSyntax{}
	for name, entry := range work.files {
		if work.used[name] {
			files[name] = entry
		}
	}
	c.syntax = files
	c.previous = frozen
	c.root = root
	c.options = key
	return scan, nil
}
func (c *Cache) Scan(ctx context.Context, root string, opts Options) (*brain.Scan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scanLocked(ctx, root, opts)
}

func controlInput(file string) bool {
	return file == "go.mod" || file == "go.sum" || strings.HasPrefix(file, "bootstrap/") || strings.HasPrefix(file, "config/") || strings.HasPrefix(file, "routes/")
}
func controlChanged(old, fresh map[string]string) bool {
	for file, value := range old {
		if controlInput(file) && fresh[file] != value {
			return true
		}
	}
	for file, value := range fresh {
		if controlInput(file) && old[file] != value {
			return true
		}
	}
	return false
}

// Reset drops cached syntax. The next scan is a cold build.
func (c *Cache) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.syntax = map[string]cachedSyntax{}
	c.previous = nil
	c.root = ""
	c.options = ""
}

// ErrScopedNotApplicable means a selected edit cannot safely preserve the old
// call graph. A caller should perform a full scan rather than publish stale edges.
var ErrScopedNotApplicable = errors.New("scoped rebuild not applicable")

func scopePaths(root string, files []string) (map[string]bool, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: empty scope", ErrScopedNotApplicable)
	}
	result := map[string]bool{}
	for _, name := range files {
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, fmt.Errorf("%w: scope file missing", ErrScopedNotApplicable)
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("%w: scope file outside project", ErrScopedNotApplicable)
		}
		st, err := os.Stat(real)
		if err != nil || !st.Mode().IsRegular() || filepath.Ext(real) != ".go" {
			return nil, fmt.Errorf("%w: scope must name Go source files", ErrScopedNotApplicable)
		}
		result[filepath.ToSlash(rel)] = true
	}
	return result, nil
}
func ownedEdges(graph brain.Graph, files map[string]bool) []string {
	owned := map[string]bool{}
	for _, node := range graph.Nodes {
		file, _ := node.Data["file"].(string)
		if files[file] {
			owned[node.ID] = true
		}
	}
	edges := []string{}
	for _, edge := range graph.Edges {
		if owned[edge.Source] {
			edges = append(edges, edge.Source+"\x00"+edge.Target+"\x00"+edge.Type+"\x00"+edge.Label)
		}
	}
	sort.Strings(edges)
	return edges
}

// Scoped verifies that selected edits preserve their outgoing call relationships.
// Both path spellings and symlinked project roots resolve to one identity. Global
// symbol resolution is deliberately rerun; only immutable syntax is reused.
func (c *Cache) Scoped(ctx context.Context, root string, opts Options, files []string, previous *brain.Scan) (*brain.Scan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	real, err := canonicalRoot(root)
	if err != nil {
		return nil, err
	}
	scope, err := scopePaths(real, files)
	if err != nil {
		return nil, err
	}
	for file := range scope {
		if controlInput(file) {
			return nil, fmt.Errorf("%w: registration/configuration inputs require full rebuild", ErrScopedNotApplicable)
		}
	}
	if previous == nil {
		return nil, fmt.Errorf("%w: missing previous scan", ErrScopedNotApplicable)
	}
	oldPrevious, oldRoot, oldOptions := c.previous, c.root, c.options
	oldSyntax := c.syntax
	fresh, err := c.scanLocked(ctx, root, opts)
	if err != nil {
		return nil, err
	}
	reject := func(reason string) (*brain.Scan, error) {
		c.previous, c.root, c.options, c.syntax = oldPrevious, oldRoot, oldOptions, oldSyntax
		return nil, fmt.Errorf("%w: %s", ErrScopedNotApplicable, reason)
	}
	for file := range scope {
		if _, ok := fresh.Sources[file]; !ok {
			return reject("scope file excluded from selected source universe")
		}
	}
	if strings.Join(ownedEdges(previous.Graph, scope), "\n") != strings.Join(ownedEdges(fresh.Graph, scope), "\n") {
		return reject("owned call relationships changed")
	}
	return fresh, nil
}

// MergeVerified returns the fresh ordering and reuses equal immutable graph
// values from a previous scan. Changed elements and escaping cross-file targets
// always come from the fresh complete graph; IDs alone never establish equality.
func MergeVerified(previous, fresh brain.Graph) brain.Graph {
	oldNodes := map[string]brain.Node{}
	oldEdges := map[string]brain.Edge{}
	for _, n := range previous.Nodes {
		oldNodes[n.ID] = n
	}
	for _, e := range previous.Edges {
		oldEdges[e.ID] = e
	}
	result := brain.Graph{Meta: fresh.Meta, Nodes: make([]brain.Node, 0, len(fresh.Nodes)), Edges: make([]brain.Edge, 0, len(fresh.Edges))}
	for _, n := range fresh.Nodes {
		if prior, ok := oldNodes[n.ID]; ok {
			a, _ := json.Marshal(prior)
			b, _ := json.Marshal(n)
			if string(a) == string(b) {
				n = prior
			}
		}
		result.Nodes = append(result.Nodes, n)
	}
	for _, e := range fresh.Edges {
		if prior, ok := oldEdges[e.ID]; ok && prior == e {
			e = prior
		}
		result.Edges = append(result.Edges, e)
	}
	return result
}
