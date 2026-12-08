// Package transport exposes Brain's local HTTP, MCP and snapshot interfaces.
package transport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	brain "github.com/jyoungblood/laravel-brain-go"
)

// Scanner reads source without running application code. The engine copies its
// result before enrichment and publication, so scanners may reuse cached results.
type Scanner func(context.Context) (*brain.Scan, error)

// Engine serializes refreshes and publishes complete snapshots atomically.
// Different processes should use different snapshot paths.
type Engine struct {
	Project       string
	SnapshotPath  string
	ConfigKey     string
	ExtraInputs   []string
	AlwaysRefresh bool
	DisableChurn  bool
	// SourceFingerprint should use the scanner's own input selector. The generic
	// fallback is retained for custom/non-Go scanners.
	SourceFingerprint func(context.Context) (string, error)
	Scan              Scanner
	mu                sync.RWMutex
	scanOnce          sync.Once
	scanGate          chan struct{}
	current           *brain.Scan
	fingerprint       string
}

func NewEngine(project, snapshot string, scan Scanner) (*Engine, error) {
	root, err := filepath.Abs(project)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errors.New("project must be a directory")
	}
	if snapshot == "" {
		snapshot = filepath.Join(root, ".brain", "snapshot.json")
	}
	return &Engine{Project: root, SnapshotPath: snapshot, Scan: scan}, nil
}

const maxSnapshotBytes = 128 << 20

// Load validates both the graph and its recorded project ownership.
func Load(path, project string) (*brain.Scan, error) {
	return loadSnapshot(path, project, maxSnapshotBytes)
}
func loadSnapshot(path, project string, limit int64) (*brain.Scan, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, errors.New("snapshot exceeds size limit")
	}
	var scan brain.Scan
	reader := &io.LimitedReader{R: f, N: limit + 1}
	decoder := json.NewDecoder(reader)
	if err = decoder.Decode(&scan); err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}
	var trailing any
	if err = decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("snapshot contains trailing or excessive data")
	}
	if reader.N == 0 {
		return nil, errors.New("snapshot exceeds size limit")
	}
	if err = scan.Graph.Validate(); err != nil {
		return nil, fmt.Errorf("invalid snapshot: %w", err)
	}
	root, err := filepath.Abs(project)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if scan.Graph.Meta["root"] != root {
		return nil, errors.New("snapshot belongs to a different project; rescan first")
	}
	if scan.Manifest == nil || scan.Tabs == nil {
		return nil, errors.New("snapshot has no manifest or tabs")
	}
	if err = validateTabs(scan.Tabs); err != nil {
		return nil, err
	}
	return &scan, nil
}

func validateTabs(tabs map[string]brain.Graph) error {
	if tabs == nil {
		return errors.New("snapshot has no tabs")
	}
	for id, graph := range tabs {
		if err := graph.Validate(); err != nil {
			return fmt.Errorf("invalid tab %s: %w", id, err)
		}
	}
	return nil
}

func cloneScan(s *brain.Scan) (*brain.Scan, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var result brain.Scan
	err = json.Unmarshal(b, &result)
	return &result, err
}

// Current returns a copy, preventing clients from mutating the published snapshot.
func (e *Engine) Current() (*brain.Scan, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.current == nil {
		return nil, errors.New("no snapshot loaded; run scan first")
	}
	return cloneScan(e.current)
}
func (e *Engine) Load() error {
	if err := e.acquireScan(context.Background()); err != nil {
		return err
	}
	defer e.releaseScan()
	s, err := Load(e.SnapshotPath, e.Project)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.current = s
	e.fingerprint = stringValue(s.Manifest["inputFingerprint"])
	return nil
}

// AtomicWrite syncs a private temporary file before renaming it over the destination.
func AtomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".brain-write-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func annotateChanges(old, fresh *brain.Scan) {
	if old == nil {
		return
	}
	fresh.Manifest["previousAnalyzedAt"] = old.Manifest["analyzedAt"]
	// BuildScan may use concrete slices; normalize only this metadata for consistent access.
	b, _ := json.Marshal(fresh.Manifest["tabs"])
	var tabs []map[string]any
	_ = json.Unmarshal(b, &tabs)
	for _, tab := range tabs {
		id := stringValue(tab["id"])
		prior, ok := old.Tabs[id]
		next := fresh.Tabs[id]
		status := "new"
		if ok {
			status = "changed"
			if sameGraphContent(prior, next) {
				status = "unchanged"
			}
		}
		tab["changeStatus"] = status
	}
	if tabs != nil {
		fresh.Manifest["tabs"] = tabs
	}
}

// A saved snapshot has JSON-decoded metadata, while a fresh scanner may use
// typed slices and integer values. Compare the representation users receive.
func sameGraphContent(left, right brain.Graph) bool {
	content := func(g brain.Graph) ([]byte, error) {
		return json.Marshal(struct {
			Nodes []brain.Node `json:"nodes"`
			Edges []brain.Edge `json:"edges"`
		}{g.Nodes, g.Edges})
	}
	a, err := content(left)
	if err != nil {
		return false
	}
	b, err := content(right)
	return err == nil && bytes.Equal(a, b)
}

// Refresh retains the previous snapshot on parse, consistency or persistence failure.
func (e *Engine) Refresh(ctx context.Context, force bool) (*brain.Scan, error) {
	if err := e.acquireScan(ctx); err != nil {
		return nil, err
	}
	defer e.releaseScan()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	before, err := e.InputFingerprint(ctx)
	if err != nil {
		return nil, err
	}
	e.mu.RLock()
	old := e.current
	previous := e.fingerprint
	e.mu.RUnlock()
	if !force && !e.AlwaysRefresh && old != nil && previous == before {
		copy, err := cloneScan(old)
		if err == nil {
			copy.Manifest["analysis"] = map[string]any{"mode": "unchanged", "reason": "source, configuration and history fingerprints unchanged"}
		}
		return copy, err
	}
	fresh, err := e.scanSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	// Enrichment must never mutate a scanner's reusable result or an earlier
	// published snapshot, including when persistence later fails.
	fresh, err = cloneScan(fresh)
	if err != nil {
		return nil, err
	}
	if fresh.Graph.Meta == nil {
		fresh.Graph.Meta = map[string]any{}
	}
	fresh.Graph.Meta["root"] = e.Project
	if fresh.Manifest == nil {
		fresh.Manifest = map[string]any{}
	}
	fresh.Manifest["inputFingerprint"] = before
	if fresh.Manifest["analysis"] == nil {
		fresh.Manifest["analysis"] = map[string]any{"mode": "full", "reason": "source changed or full rebuild requested"}
	}
	if fresh.Manifest["analyzedAt"] == nil {
		fresh.Manifest["analyzedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if !e.DisableChurn {
		annotateChurn(ctx, e.Project, fresh)
	}
	after, err := e.InputFingerprint(ctx)
	if err != nil {
		return nil, err
	}
	if before != after {
		return nil, errors.New("source changed during scan; previous snapshot retained; retry")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	annotateChanges(old, fresh)
	data, err := json.Marshal(fresh)
	if err != nil {
		return nil, err
	}
	if err = writeSnapshot(e.SnapshotPath, append(data, '\n'), maxSnapshotBytes); err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.current = fresh
	e.fingerprint = before
	e.mu.Unlock()
	return cloneScan(fresh)
}

// InputFingerprint hashes source bytes, rather than timestamps, and never follows symlinks.
func (e *Engine) InputFingerprint(ctx context.Context) (string, error) {
	hash := sha256.New()
	io.WriteString(hash, fmt.Sprintf("brain-go-snapshot-v1\x00%s\x00%t", e.ConfigKey, e.DisableChurn))
	for _, input := range e.ExtraInputs {
		if !filepath.IsLocal(input) {
			return "", errors.New("extra input must be project-relative")
		}
		root, err := os.OpenRoot(e.Project)
		if err != nil {
			return "", err
		}
		info, err := root.Stat(input)
		if err != nil {
			root.Close()
			return "", err
		}
		if !info.Mode().IsRegular() || info.Size() > 16<<20 {
			root.Close()
			return "", errors.New("extra input must be a regular file at most 16 MiB")
		}
		file, err := root.Open(input)
		if err != nil {
			root.Close()
			return "", err
		}
		io.WriteString(hash, input+"\x00")
		count, copyErr := io.Copy(hash, io.LimitReader(file, (16<<20)+1))
		err = copyErr
		if count > 16<<20 {
			err = errors.New("extra input exceeds 16 MiB")
		}
		file.Close()
		root.Close()
		if err != nil {
			return "", err
		}
		io.WriteString(hash, "\x00")
	}
	var err error
	if e.SourceFingerprint != nil {
		var selected string
		selected, err = e.SourceFingerprint(ctx)
		if err == nil {
			io.WriteString(hash, selected)
		}
	} else {
		err = filepath.WalkDir(e.Project, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			rel, err := filepath.Rel(e.Project, path)
			if err != nil {
				return err
			}
			if d.IsDir() {
				if rel != "." && (strings.HasPrefix(d.Name(), ".") || (d.Name() == "vendor" && !strings.HasSuffix(filepath.ToSlash(rel), "resources/views/vendor")) || d.Name() == "node_modules" || d.Name() == "target") {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			ext := filepath.Ext(path)
			if !(ext == ".go" || d.Name() == "go.mod" || d.Name() == "go.sum" || d.Name() == "package.json" || (sourceTemplateExtension(ext) && ext != ".txt")) {
				return nil
			}
			io.WriteString(hash, filepath.ToSlash(rel)+"\x00")
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			_, err = io.Copy(hash, f)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			io.WriteString(hash, "\x00")
			return nil
		})
	}
	if err != nil {
		return "", err
	}
	if !e.DisableChurn {
		history, _, _ := git(ctx, e.Project, 20000000, "log", "--no-merges", "--relative", "--since=90 days ago", "--format=%H", "--", "*.go")
		io.WriteString(hash, history)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (e *Engine) Watch(ctx context.Context, interval time.Duration, report func(error)) {
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, err := e.Refresh(ctx, false)
			if err != nil && report != nil {
				report(err)
			}
		}
	}
}
func stringValue(value any) string { s, _ := value.(string); return s }

func writeSnapshot(path string, data []byte, limit int64) error {
	if int64(len(data)) > limit {
		return errors.New("snapshot exceeds size limit")
	}
	return AtomicWrite(path, data)
}

// Waiting callers can abandon a queued scan without waiting for unrelated work.
// Refresh, live method inspection and snapshot loading share this same gate.
func (e *Engine) acquireScan(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.scanOnce.Do(func() { e.scanGate = make(chan struct{}, 1) })
	select {
	case e.scanGate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (e *Engine) releaseScan() { <-e.scanGate }
func (e *Engine) scanSnapshot(ctx context.Context) (*brain.Scan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if e.Scan == nil {
		return nil, errors.New("scanner is not configured")
	}
	scan, err := e.Scan(ctx)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if scan == nil {
		return nil, errors.New("scanner returned no snapshot")
	}
	if err = scan.Graph.Validate(); err != nil {
		return nil, err
	}
	if err = validateTabs(scan.Tabs); err != nil {
		return nil, err
	}
	return scan, nil
}
func (e *Engine) freshScan(ctx context.Context) (*brain.Scan, error) {
	if err := e.acquireScan(ctx); err != nil {
		return nil, err
	}
	defer e.releaseScan()
	scan, err := e.scanSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	// Method inspection consumes this result after releasing the scanner gate.
	// A later scan may reuse or mutate its own result, so return an owned copy.
	return cloneScan(scan)
}
