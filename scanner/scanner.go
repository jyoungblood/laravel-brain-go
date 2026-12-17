// Package scanner reads Go source without compiling or running the target application.
// Framework adapters describe source evidence, not runtime reachability guarantees.
package scanner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	brain "github.com/jyoungblood/laravel-brain-go"
)

// Options selects the same platform/build-tag source universe as a Go build.
// Test files, generated dependency directories, and nested modules are excluded.
type Options struct {
	DisableTransactions bool
	SourceDirectories   []string
	// ViewDirectories selects template roots (project-relative glob patterns). Nil uses resources/views.
	ViewDirectories []string
	// ActionDirectories defaults to conventional actions directories; an empty non-nil list disables classification.
	ActionDirectories       []string
	DisableActions          bool
	DisableServiceProviders bool
	DisableCacheOperations  bool
	DisableHTTPCalls        bool
	ExtraAuthMiddleware     []string
	TrustedRouteNames       []string
	TrustedRouteURIs        []string
	// DisableJobGroups suppresses chain/batch regions while retaining dispatch uncertainty.
	DisableJobGroups bool
	// ChannelRegistrars names application methods/functions with (name, callback) arguments.
	ChannelRegistrars []string
	// DispatchHelpers names application methods/functions with (context, job) arguments.
	DispatchHelpers []string
	cache           *parseCache
	BuildTags       []string
	Exclude         []string
	SecurityReports []string
	GOOS            string
	GOARCH          string
	// MaxFileBytes bounds source-file memory usage; zero uses 8 MiB.
	MaxFileBytes int64
}

type sourceFile struct {
	rel, pkg string
	tree     *ast.File
	text     string
	imports  map[string]string
}
type symbol struct {
	name, id, kind string
	file           *sourceFile
	decl           ast.Node
	fn             *ast.FuncDecl
	typ            *ast.TypeSpec
	owner          string
	fields         map[string]string
	results        []string
}
type analyzer struct {
	fs             *os.Root
	localModules   map[string]string
	ctx            context.Context
	root, module   string
	laravelVersion string
	opts           Options
	fset           *token.FileSet
	files          []*sourceFile
	sources        map[string]string
	symbols        map[string]*symbol
	nodes          map[string]*brain.Node
	edges          map[string]brain.Edge
	// Physical callsites preserve repeated executable edges. Structural edges
	// and re-analysis of the same callsite remain idempotent.
	edgeOwner        string
	edgeCall         *ast.CallExpr
	edgeSites        map[string]map[*ast.CallExpr]string
	diagnostics      []map[string]any
	constants        map[string]string
	globals          map[string]binding
	apiPrefix        string
	routeRoots       map[string]routeContext
	routeHelpers     map[string]bool
	captureWrites    map[*ast.Object][]captureWrite
	typeDeclarations map[*ast.TypeSpec]string
}

// Scan returns a deterministic graph of the selected application's source.
// Invalid syntax and unreadable files fail the scan, allowing callers to retain
// their last good snapshot. Missing external dependencies are never downloaded.
func Scan(ctx context.Context, root string, opts Options) (*brain.Scan, error) {
	a, err := openAnalyzer(ctx, root, opts)
	if err != nil {
		return nil, err
	}
	defer a.fs.Close()
	if err := a.read(); err != nil {
		return nil, err
	}
	a.normalizeImports()
	if err := a.readEmbeddedViewSources(); err != nil {
		return nil, err
	}
	a.inventory()
	a.identifyModels()
	a.decorateTypes()
	a.decorateEmbeddedModels()
	a.decorateTypeMetadata()
	a.decorateMorphs()
	a.findRegistrations()
	a.analyzeFunctions()
	a.decorateLifecycle()
	a.decorateNativeMetadata()
	a.decorateEffectMetadata()
	a.decorateRouteSecurity()
	a.decorateMembers()
	a.decorateMethodTargets()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g := brain.Graph{Meta: map[string]any{"project": filepath.Base(a.root), "sourceLanguage": "go", "module": a.module, "root": a.root, "packages": a.projectDependencies()}, Nodes: []brain.Node{}, Edges: []brain.Edge{}}
	for _, n := range a.nodes {
		g.Nodes = append(g.Nodes, *n)
	}
	for _, e := range a.edges {
		if a.nodes[e.Source] != nil && a.nodes[e.Target] != nil {
			g.Edges = append(g.Edges, e)
		}
	}
	sort.Slice(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	sort.Slice(g.Edges, func(i, j int) bool { return g.Edges[i].ID < g.Edges[j].ID })
	sort.Slice(a.diagnostics, func(i, j int) bool { return fmt.Sprint(a.diagnostics[i]) < fmt.Sprint(a.diagnostics[j]) })
	for _, report := range opts.SecurityReports {
		data, label, err := a.readReport(report)
		if err != nil {
			return nil, err
		}
		count, err := brain.ApplySecurityReport(&g, data, label)
		if err != nil {
			return nil, fmt.Errorf("security report %s: %w", label, err)
		}
		a.diag("security-report", label, 0, fmt.Sprintf("Imported %d external findings", count))
	}
	a.diag("source_analysis_scope", "", 0, "Source-only analysis cannot determine arbitrary runtime registrations, reflection, or external implementations")
	scan := brain.BuildScan(g, a.sources, a.diagnostics)
	scan.Capabilities["scanner"] = "go/ast source analysis"
	scan.Capabilities["executesApplication"] = false
	scan.Capabilities["framework"] = "go.laravel.com v0.2.0"
	scan.Capabilities["buildTags"] = opts.BuildTags
	scan.Capabilities["runtimeResolution"] = "unknown dynamic calls are reported; source edges do not prove runtime execution"
	return scan, nil
}

func moduleName(text string) string {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], "\"")
		}
	}
	return ""
}
func (a *analyzer) read() error {
	bc := build.Default
	bc.OpenFile = func(name string) (io.ReadCloser, error) {
		rel, err := filepath.Rel(a.root, name)
		if err != nil {
			return nil, err
		}
		return a.fs.Open(rel)
	}
	bc.BuildTags = a.opts.BuildTags
	if a.opts.GOOS != "" {
		bc.GOOS = a.opts.GOOS
	}
	if a.opts.GOARCH != "" {
		bc.GOARCH = a.opts.GOARCH
	}
	return filepath.WalkDir(a.root, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := a.ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(a.root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if (strings.HasPrefix(d.Name(), ".") && !a.selectedViewDirectory(rel)) || (d.Name() == "vendor" && !a.viewVendorDirectory(rel)) || d.Name() == "node_modules" || d.Name() == "testdata" || d.Name() == "dist" || d.Name() == "build" || a.excluded(rel) {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(full, "go.mod")); err == nil && a.localModules[rel] == "" {
				a.diag("nested-module", rel, 0, "Nested modules are separate scan targets")
				return filepath.SkipDir
			}
			return nil
		}
		if a.excluded(rel) {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			a.diag("symlink-skipped", rel, 0, "Source symlinks are not followed")
			return nil
		}
		if !d.Type().IsRegular() {
			a.diag("non-regular-source-skipped", rel, 0, "Only regular source files are read")
			return nil
		}
		isGo := strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains("/"+rel, "/vendor/") && !hiddenSourceDirectory(rel)
		isView := (strings.HasSuffix(rel, ".html") || strings.HasSuffix(rel, ".gohtml") || strings.HasSuffix(rel, ".tmpl") || strings.HasSuffix(rel, ".tsx") || strings.HasSuffix(rel, ".jsx") || strings.HasSuffix(rel, ".vue") || strings.HasSuffix(rel, ".svelte"))
		isView = isView || strings.HasSuffix(rel, ".txt") && a.selectedViewFile(rel)
		if !isGo && !isView {
			return nil
		}
		if isGo {
			if !a.selectedSource(rel) {
				return nil
			}
			match, err := bc.MatchFile(filepath.Dir(full), d.Name())
			if err != nil {
				return fmt.Errorf("build constraints %s: %w", rel, err)
			}
			if !match {
				return nil
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > a.opts.MaxFileBytes {
			return fmt.Errorf("source %s exceeds %d bytes", rel, a.opts.MaxFileBytes)
		}
		raw, err := readBounded(a.fs, rel, a.opts.MaxFileBytes)
		if err != nil {
			return err
		}
		a.sources[rel] = string(raw)
		if !isGo {
			return nil
		}
		var tree *ast.File
		if a.opts.cache != nil {
			tree, err = a.opts.cache.parse(rel, raw)
		} else {
			tree, err = parser.ParseFile(a.fset, rel, raw, parser.ParseComments|parser.AllErrors)
		}
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		pkg := a.packagePath(rel)
		sf := &sourceFile{rel: rel, pkg: pkg, tree: tree, text: string(raw), imports: map[string]string{}}
		for _, imp := range tree.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			name := path.Base(p)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "." {
				a.diag("dot-import", rel, a.line(imp), "Dot imports cannot be resolved without dependency type information")
			} else if name != "_" {
				sf.imports[name] = p
			}
		}
		a.files = append(a.files, sf)
		return nil
	})
}
func (a *analyzer) excluded(rel string) bool {
	for _, p := range a.opts.Exclude {
		p = strings.Trim(strings.TrimSpace(filepath.ToSlash(p)), "/")
		if rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
		if ok, _ := path.Match(p, rel); ok {
			return true
		}
	}
	return false
}
func (a *analyzer) line(n ast.Node) int {
	if n == nil {
		return 0
	}
	return a.fset.Position(n.Pos()).Line
}
func (a *analyzer) endLine(n ast.Node) int {
	if n == nil {
		return 0
	}
	return a.fset.Position(n.End()).Line
}
func (a *analyzer) diag(code, file string, line int, message string) {
	a.diagnostics = append(a.diagnostics, map[string]any{"code": code, "file": file, "line": line, "message": message, "severity": "warning"})
}
func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:10]) }
func (a *analyzer) edge(from, to, label, kind string) {
	if from == "" || to == "" {
		return
	}
	id := "edge::" + digest(from+"\x00"+to+"\x00"+kind+"\x00"+label)
	if a.edgeCall != nil && a.edgeOwner == from {
		if a.edgeSites == nil {
			a.edgeSites = map[string]map[*ast.CallExpr]string{}
		}
		sites := a.edgeSites[id]
		if sites == nil {
			sites = map[*ast.CallExpr]string{}
			a.edgeSites[id] = sites
		}
		if prior, ok := sites[a.edgeCall]; ok {
			id = prior
		} else {
			if occurrence := len(sites); occurrence > 0 {
				id += fmt.Sprintf("_%d", occurrence)
			}
			sites[a.edgeCall] = id
		}
	}
	a.edges[id] = brain.Edge{ID: id, Source: from, Target: to, Label: label, Type: kind}
}
func (a *analyzer) addNode(id, kind, label string, data map[string]any) *brain.Node {
	if n := a.nodes[id]; n != nil {
		return n
	}
	n := &brain.Node{ID: id, Type: kind, Label: label, Data: data}
	a.nodes[id] = n
	return n
}
func (a *analyzer) sourceData(f *sourceFile, n ast.Node, sym string) map[string]any {
	return map[string]any{"file": f.rel, "line": a.line(n), "startLine": a.line(n), "endLine": a.endLine(n), "fqcn": sym, "symbol": sym, "sourceLanguage": "go"}
}
func (a *analyzer) symbolNames() []string {
	keys := make([]string, 0, len(a.symbols))
	for k := range a.symbols {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (a *analyzer) readReport(name string) ([]byte, string, error) {
	full := name
	if !filepath.IsAbs(full) {
		full = filepath.Join(a.root, full)
	}
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return nil, "", err
	}
	rel, err := filepath.Rel(a.root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, "", fmt.Errorf("security report must be inside project")
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, "", fmt.Errorf("security report must be a regular file at most 16 MiB")
	}
	data, err := readBounded(a.fs, filepath.ToSlash(rel), 16<<20)
	return data, filepath.ToSlash(rel), err
}

// openAnalyzer opens the confined project and resolves its local module roots.
func openAnalyzer(ctx context.Context, root string, opts Options) (*analyzer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("project: %w", err)
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = 8 << 20
	}
	rootFS, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	mod, err := readBounded(rootFS, "go.mod", opts.MaxFileBytes)
	if err != nil {
		rootFS.Close()
		return nil, fmt.Errorf("read go.mod: %w", err)
	}
	module := moduleName(string(mod))
	if module == "" {
		rootFS.Close()
		return nil, fmt.Errorf("go.mod has no module directive")
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = 8 << 20
	}
	a := &analyzer{fs: rootFS, ctx: ctx, root: abs, module: module, opts: opts, fset: token.NewFileSet(), sources: map[string]string{}, symbols: map[string]*symbol{}, nodes: map[string]*brain.Node{}, edges: map[string]brain.Edge{}, diagnostics: []map[string]any{}, constants: map[string]string{}, globals: map[string]binding{}, apiPrefix: "/api", routeRoots: map[string]routeContext{}, routeHelpers: map[string]bool{}}
	if opts.cache != nil {
		a.fset = opts.cache.fset
	}
	a.sources["go.mod"] = string(mod)
	a.goRequirements(func(name, version string, _ bool) {
		if name == "go.laravel.com" {
			a.laravelVersion = version
		}
	})
	a.localModules = a.localModuleRoots()
	return a, nil
}
