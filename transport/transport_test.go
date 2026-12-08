package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func writeTestFile(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
func sampleScan(root string) *brain.Scan {
	graph := brain.Graph{Meta: map[string]any{"project": "sample", "root": root}, Nodes: []brain.Node{
		{ID: "route::GET::/orders", Type: "route", Label: "GET /orders", Data: map[string]any{"method": "GET", "uri": "/orders", "name": "orders", "handler": "app/orders.Index", "file": "main.go", "security": map[string]any{"exposure": "public", "riskLevel": "high", "issues": []any{map[string]any{"type": "SQL_INJECTION", "severity": "high", "message": "unsafe"}}}}},
		{ID: "route::GET::/health", Type: "route", Label: "GET /health", Data: map[string]any{"method": "GET", "uri": "/health", "file": "main.go", "security": map[string]any{"exposure": "authed", "riskLevel": "none", "issues": []any{}}}},
		{ID: "fn::app/orders.Index", Type: "action", Label: "Index", Data: map[string]any{"file": "main.go", "fqcn": "app/orders", "method": "Index", "line": 2, "startLine": 2, "endLine": 2, "flowSteps": []any{map[string]any{"type": "return", "label": "ok"}}, "metrics": map[string]any{"cyclomaticComplexity": 3}}},
	}, Edges: []brain.Edge{{ID: "edge::a", Source: "route::GET::/orders", Target: "fn::app/orders.Index", Label: "calls", Type: "calls"}}}
	return brain.BuildScan(graph, map[string]string{"main.go": "package main\nfunc Index() {}\n"}, nil)
}
func testEngine(t *testing.T) *Engine {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "main.go", "package main\nfunc Index() {}\n")
	e, err := NewEngine(root, "", func(context.Context) (*brain.Scan, error) { return sampleScan(root), nil })
	if err != nil {
		t.Fatal(err)
	}
	e.DisableChurn = true
	if _, err = e.Refresh(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	return e
}
func request(t *testing.T, h http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://localhost:5175/_laravel-brain/"+path, strings.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("JSON: %s: %v", w.Body.String(), err)
	}
	return result
}

func TestSnapshotAtomicPublicationAndOwnership(t *testing.T) {
	e := testEngine(t)
	old, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Load(e.SnapshotPath, t.TempDir()); err == nil {
		t.Fatal("accepted foreign snapshot")
	}
	copy, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	copy.Graph.Nodes[0].Label = "corrupted"
	copy.Manifest["project"] = "corrupted"
	fresh, _ := e.Current()
	if fresh.Graph.Nodes[0].Label == "corrupted" || fresh.Manifest["project"] == "corrupted" {
		t.Fatal("published snapshot mutable")
	}
	e.Scan = func(context.Context) (*brain.Scan, error) { return nil, errors.New("parse failure") }
	if _, err = e.Refresh(context.Background(), true); err == nil {
		t.Fatal("scan failure ignored")
	}
	after, _ := os.ReadFile(e.SnapshotPath)
	if !bytes.Equal(old, after) {
		t.Fatal("failed scan destroyed snapshot")
	}
	e.Scan = func(context.Context) (*brain.Scan, error) {
		s := sampleScan(e.Project)
		s.Graph.Edges[0].Target = "missing"
		return s, nil
	}
	if _, err = e.Refresh(context.Background(), true); err == nil {
		t.Fatal("invalid graph published")
	}
	e.Scan = func(context.Context) (*brain.Scan, error) {
		writeTestFile(t, e.Project, "main.go", "package changed\n")
		return sampleScan(e.Project), nil
	}
	if _, err = e.Refresh(context.Background(), true); err == nil || !strings.Contains(err.Error(), "changed during scan") {
		t.Fatalf("concurrent edit: %v", err)
	}
	after, _ = os.ReadFile(e.SnapshotPath)
	if !bytes.Equal(old, after) {
		t.Fatal("concurrent edit replaced snapshot")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = e.Refresh(ctx, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	st, _ := os.Stat(e.SnapshotPath)
	if st.Mode().Perm() != 0600 {
		t.Fatalf("snapshot permissions: %o", st.Mode().Perm())
	}
}
func TestSnapshotReplacesTabsAndPreservesManifest(t *testing.T) {
	e := testEngine(t)
	base, _ := e.Current()
	if len(base.Tabs) == 0 {
		t.Fatal("fixture has no tabs")
	}
	e.Scan = func(context.Context) (*brain.Scan, error) {
		return &brain.Scan{Graph: brain.Graph{Meta: map[string]any{}, Nodes: []brain.Node{}, Edges: []brain.Edge{}}, Manifest: map[string]any{"tabs": []any{}, "project": "empty"}, Tabs: map[string]brain.Graph{}, Sources: map[string]string{}}, nil
	}
	if _, err := e.Refresh(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	saved, err := Load(e.SnapshotPath, e.Project)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Tabs) != 0 || saved.Manifest["project"] != "empty" {
		t.Fatal("stale tabs or lost manifest")
	}
	e.Scan = func(context.Context) (*brain.Scan, error) { return sampleScan(e.Project), nil }
	first, err := e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Graph.Nodes, again.Graph.Nodes) {
		t.Fatal("same nodes lost")
	}
	for _, raw := range again.Manifest["tabs"].([]any) {
		if raw.(map[string]any)["changeStatus"] != "unchanged" {
			t.Fatal("unchanged tabs not marked")
		}
	}
}
func TestFingerprintContentNotMtimeAndUnchangedReuse(t *testing.T) {
	e := testEngine(t)
	ctx := context.Background()
	a, err := e.InputFingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	e.Scan = func(context.Context) (*brain.Scan, error) { calls++; return sampleScan(e.Project), nil }
	if _, err = e.Refresh(ctx, false); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("unchanged scan rebuilt")
	}
	writeTestFile(t, e.Project, "notes.txt", "ignored")
	b, _ := e.InputFingerprint(ctx)
	if a != b {
		t.Fatal("irrelevant file invalidates")
	}
	st, _ := os.Stat(filepath.Join(e.Project, "main.go"))
	writeTestFile(t, e.Project, "main.go", "package main\nfunc Changed() {}\n")
	_ = os.Chtimes(filepath.Join(e.Project, "main.go"), st.ModTime(), st.ModTime())
	b, _ = e.InputFingerprint(ctx)
	if a == b {
		t.Fatal("content change missed")
	}
	if _, err = e.Refresh(ctx, false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("changed source not scanned")
	}
	writeTestFile(t, e.Project, "added.go", "package main")
	c, _ := e.InputFingerprint(ctx)
	if b == c {
		t.Fatal("addition missed")
	}
	_ = os.Remove(filepath.Join(e.Project, "added.go"))
	d, _ := e.InputFingerprint(ctx)
	if c == d || d != b {
		t.Fatal("deletion missed")
	}
	e.ConfigKey = "different tags"
	f, _ := e.InputFingerprint(ctx)
	if f == d {
		t.Fatal("configuration not fingerprinted")
	}
}
func TestConcurrentReadersAndRefreshes(t *testing.T) {
	e := testEngine(t)
	var active, maxActive atomic.Int32
	e.Scan = func(context.Context) (*brain.Scan, error) {
		n := active.Add(1)
		for current := maxActive.Load(); n > current; current = maxActive.Load() {
			if maxActive.CompareAndSwap(current, n) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		active.Add(-1)
		return sampleScan(e.Project), nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.Refresh(context.Background(), true); err != nil {
				t.Error(err)
			}
			if _, err := e.Current(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if maxActive.Load() != 1 {
		t.Fatal("refreshes overlapped")
	}
}
func TestMalformedSnapshotRejected(t *testing.T) {
	e := testEngine(t)
	for _, content := range []string{"{", `{"graph":{"meta":{},"nodes":[],"edges":[]}}`, `null`, `{} {}`} {
		writeTestFile(t, e.Project, "bad.json", content)
		if _, err := Load(filepath.Join(e.Project, "bad.json"), e.Project); err == nil {
			t.Fatalf("accepted %s", content)
		}
	}
}

func TestSourcePaths(t *testing.T) {
	e := testEngine(t)
	writeTestFile(t, e.Project, "resources/js/page.tsx", "export default 'page'")
	writeTestFile(t, e.Project, ".env", "SECRET=private")
	outside := t.TempDir()
	writeTestFile(t, outside, "secret.go", "secret")
	if err := os.Symlink(outside, filepath.Join(e.Project, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"main.go", filepath.Join(e.Project, "main.go"), "resources/js/page.tsx"} {
		if _, err := ReadSource(e.Project+"/./", path); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	for _, path := range []string{"", e.Project, "../main.go", ".env", "escape/secret.go", filepath.Join(outside, "secret.go"), "main.go/nope"} {
		if _, err := ReadSource(e.Project, path); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
	if _, err := SourcePath("/no/such/project", "/etc/passwd"); err == nil {
		t.Fatal("missing root accepted")
	}
	writeTestFile(t, e.Project, "invalid.go", string([]byte{0xff}))
	if _, err := ReadSource(e.Project, "invalid.go"); err == nil {
		t.Fatal("invalid UTF8 accepted")
	}
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	sibling := filepath.Join(parent, "project-evil-twin")
	writeTestFile(t, root, "main.go", "package main")
	writeTestFile(t, sibling, "main.go", "private")
	if _, err := ReadSource(root, filepath.Join(sibling, "main.go")); err == nil {
		t.Fatal("same-prefix sibling escaped project confinement")
	}
}
func TestSameOriginAndHost(t *testing.T) {
	e := testEngine(t)
	h := e.Handler("localhost:5175")
	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"origin", map[string]string{"Origin": "http://localhost:5175"}, 200}, {"referer", map[string]string{"Referer": "http://localhost:5175/_laravel-brain/"}, 200}, {"origin preferred", map[string]string{"Origin": "http://localhost:5175", "Referer": "https://evil.test"}, 200}, {"cross origin", map[string]string{"Origin": "https://evil.test"}, 403}, {"missing", nil, 403}, {"wrong port", map[string]string{"Origin": "http://localhost:9000"}, 403}, {"wrong scheme", map[string]string{"Origin": "https://localhost:5175"}, 403}, {"garbage", map[string]string{"Origin": "not-a-url"}, 403}, {"null origin", map[string]string{"Origin": "null"}, 403}, {"cross-site metadata", map[string]string{"Origin": "http://localhost:5175", "Sec-Fetch-Site": "cross-site"}, 403}, {"credentials", map[string]string{"Origin": "http://user@localhost:5175"}, 403}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := request(t, h, "POST", "api/scan", "{}", c.headers)
			if w.Code != c.want {
				t.Fatalf("%d: %s", w.Code, w.Body.String())
			}
		})
	}
	r := httptest.NewRequest("GET", "http://evil.test/_laravel-brain/graph.json", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("host rebinding accepted")
	}
	tlsHandler := NewHandler(e, HTTPOptions{Authority: "localhost:5175", Scheme: "https"})
	w = request(t, tlsHandler, "POST", "api/scan", "{}", map[string]string{"Origin": "https://localhost:5175"})
	if w.Code != 200 {
		t.Fatal("trusted TLS scheme ignored")
	}
}
func TestHTTPViewerAndEndpoints(t *testing.T) {
	e := testEngine(t)
	h := NewHandler(e, HTTPOptions{Authority: "localhost:5175", Assets: fstest.MapFS{"index.html": {Data: []byte("<main>Brain</main>")}, "assets/app.js": {Data: []byte("console.log('brain')")}}})
	for _, endpoint := range []string{"", "assets/app.js", ".graph-manifest.json", "graph.json", "capabilities.json", "diagnostics.json", "api/source?path=main.go", "api/context?format=json", "api/context", "api/usages?nodeId=fn::app/orders.Index", "api/method-flow?fqcn=app/orders&method=Index", "api/file-history?path=main.go"} {
		t.Run(endpoint, func(t *testing.T) {
			w := request(t, h, "GET", endpoint, "", nil)
			if w.Code != 200 {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("response protections missing")
			}
		})
	}
	s, _ := e.Current()
	for id := range s.Tabs {
		if w := request(t, h, "GET", ".graph-"+id+".json", "", nil); w.Code != 200 {
			t.Fatalf("tab %s unavailable", id)
		}
	}
	for _, endpoint := range []string{"api/unknown", ".graph-missing.json", "../.env", ".env", "missing.js"} {
		if w := request(t, h, "GET", endpoint, "", nil); w.Code != 404 {
			t.Fatalf("%s: %d", endpoint, w.Code)
		}
	}
	if w := request(t, h, "GET", "api/context?budget=bad", "", nil); w.Code != 422 {
		t.Fatal("invalid budget accepted")
	}
	if w := request(t, h, "PATCH", "graph.json", "", nil); w.Code != 405 {
		t.Fatal("unexpected method accepted")
	}
	for _, body := range []string{"{", "null", "[]"} {
		if w := request(t, h, "POST", "api/scan", body, map[string]string{"Origin": "http://localhost:5175"}); w.Code != 422 {
			t.Fatalf("malformed body %q accepted", body)
		}
	}
	if w := request(t, h, "POST", "api/scan", strings.Repeat("x", MaxRequestBytes+1), map[string]string{"Origin": "http://localhost:5175"}); w.Code != 413 {
		t.Fatal("oversized body accepted")
	}
}
func TestRulesPreflightOverwriteAndSymlinks(t *testing.T) {
	e := testEngine(t)
	scan, _ := e.Current()
	status, result, err := GenerateRules(scan, e.Project, nil, false, true)
	if err != nil || status != 200 || len(result["results"].([]map[string]any)) != 8 {
		t.Fatalf("dry run: %v %v", result, err)
	}
	if _, err = os.Stat(filepath.Join(e.Project, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote file")
	}
	status, _, err = GenerateRules(scan, e.Project, []string{"agents"}, false, false)
	if err != nil || status != 200 {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(filepath.Join(e.Project, "AGENTS.md"))
	if !bytes.Contains(content, []byte("Go")) {
		t.Fatal("rules language wrong")
	}
	status, _, err = GenerateRules(scan, e.Project, []string{"claude", "agents"}, false, false)
	if err != nil || status != 409 {
		t.Fatal("overwrite not blocked")
	}
	if _, err = os.Stat(filepath.Join(e.Project, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("partial write before conflict")
	}
	status, _, err = GenerateRules(scan, e.Project, []string{"agents"}, true, false)
	if err != nil || status != 200 {
		t.Fatal("explicit overwrite failed")
	}
	if _, _, err = GenerateRules(scan, e.Project, []string{"unknown"}, false, false); err == nil {
		t.Fatal("unknown target accepted")
	}
	outside := t.TempDir()
	if err = os.Symlink(outside, filepath.Join(e.Project, ".cursor")); err != nil {
		t.Fatal(err)
	}
	if _, _, err = GenerateRules(scan, e.Project, []string{"cursor"}, true, false); err == nil {
		t.Fatal("symlink traversal accepted")
	}
	if _, err = os.Stat(filepath.Join(outside, "rules")); !os.IsNotExist(err) {
		t.Fatal("outside project written")
	}
}
func TestStressValidationAndVerbs(t *testing.T) {
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "QUERY", "TRACE", "CONNECT", "X-CUSTOM"} {
		t.Run(method, func(t *testing.T) {
			p, err := prepareStress(context.Background(), stressConfig{Method: method, URL: "http://127.0.0.1:8123", Count: 1, Concurrency: 1, Timeout: 1})
			if err != nil {
				t.Fatal(err)
			}
			p.client.CloseIdleConnections()
		})
	}
	for _, method := range []string{"ANY", "UNKNOWN", "GET\r\n", "BAD METHOD", "", "get"} {
		if _, err := prepareStress(context.Background(), stressConfig{Method: method, URL: "http://127.0.0.1", Count: 1, Concurrency: 1, Timeout: 1}); err == nil {
			t.Fatalf("accepted verb %q", method)
		}
	}
	for _, u := range []string{"http://192.168.1.1", "https://example.com", "http://[2001:db8::1]", "file:///tmp/a", "http://user:secret@localhost", "http://127.0.0.1/#fragment"} {
		if _, err := prepareStress(context.Background(), stressConfig{Method: "GET", URL: u, Count: 1, Concurrency: 1, Timeout: 1}); err == nil {
			t.Fatalf("accepted target %s", u)
		}
	}
	for _, c := range []stressConfig{{Method: "GET", URL: "http://127.0.0.1", Count: 201, Concurrency: 1, Timeout: 1}, {Method: "GET", URL: "http://127.0.0.1", Count: 1, Concurrency: 21, Timeout: 1}, {Method: "GET", URL: "http://127.0.0.1", Count: 1, Concurrency: 1, Timeout: 31}, {Method: "GET", URL: "http://127.0.0.1", Count: 1, Concurrency: 1, Timeout: 1, Headers: map[string]string{"Host": "evil.test"}}} {
		if _, err := prepareStress(context.Background(), c); err == nil {
			t.Fatal("invalid limits or header accepted")
		}
	}
	if p, err := prepareStress(context.Background(), stressConfig{Method: "GET", URL: "http://[::1]:8123", Count: 1, Concurrency: 1, Timeout: 1}); err != nil {
		t.Fatal(err)
	} else {
		p.client.CloseIdleConnections()
	}
}
func TestStressResultAndRedirectBoundary(t *testing.T) {
	var calls, active, peak atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		n := active.Add(1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		active.Add(-1)
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "http://example.com/")
			w.WriteHeader(302)
			return
		}
		if r.Method != "QUERY" {
			t.Errorf("wrong method %s", r.Method)
		}
		w.WriteHeader(201)
		fmt.Fprint(w, "ok")
	}))
	defer target.Close()
	p, err := prepareStress(context.Background(), stressConfig{Method: "QUERY", URL: target.URL, Count: 8, Concurrency: 2, Timeout: 1})
	if err != nil {
		t.Fatal(err)
	}
	result := p.run(context.Background())
	if result["total"] != 8 || result["succeeded"] != 8 || result["failed"] != 0 || calls.Load() != 8 || peak.Load() > 2 {
		t.Fatalf("bad result %v", result)
	}
	if result["timing"].(map[string]any)["p95"].(float64) <= 0 {
		t.Fatal("missing timing")
	}
	p, err = prepareStress(context.Background(), stressConfig{Method: "GET", URL: target.URL + "/redirect", Count: 1, Concurrency: 1, Timeout: 1})
	if err != nil {
		t.Fatal(err)
	}
	result = p.run(context.Background())
	if result["statusDistribution"].(map[string]int)["302"] != 1 {
		t.Fatal("followed redirect")
	}
}
func TestStressHTTPJobAndCSRF(t *testing.T) {
	received := make(chan http.Header, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { received <- r.Header.Clone(); w.WriteHeader(204) }))
	defer target.Close()
	e := testEngine(t)
	h := e.Handler("localhost:5175")
	body := fmt.Sprintf(`{"method":"POST","url":%q,"count":1,"concurrency":1,"body":null,"includeCsrf":true,"headers":null}`, target.URL)
	w := request(t, h, "POST", "api/stress-test", body, map[string]string{"Origin": "http://localhost:5175", "Cookie": "XSRF-TOKEN=token%20value; session=abc"})
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	id := decode(t, w)["jobId"].(string)
	select {
	case headers := <-received:
		if headers.Get("X-XSRF-TOKEN") != "token%20value" && headers.Get("X-XSRF-TOKEN") != "token value" {
			t.Fatalf("token: %q", headers.Get("X-XSRF-TOKEN"))
		}
		if headers.Get("Cookie") == "" {
			t.Fatal("cookie not forwarded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stress request never sent")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		w = request(t, h, "GET", "api/stress-test/"+id, "", nil)
		if decode(t, w)["status"] == "done" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job did not finish")
}
func TestWatchStopsOnCancellation(t *testing.T) {
	e := testEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() { e.Watch(ctx, time.Second, nil); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watch did not stop")
	}
}

var _ = io.EOF

func TestSnapshotFreshStoreAndRewrittenTab(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "main.go", "package main")
	e, err := NewEngine(root, "", func(context.Context) (*brain.Scan, error) { return sampleScan(root), nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Current(); err == nil {
		t.Fatal("fresh store appeared populated")
	}
	if err = e.Load(); !os.IsNotExist(err) {
		t.Fatalf("fresh load: %v", err)
	}
	first, err := e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if first.Manifest["analysis"].(map[string]any)["mode"] != "full" {
		t.Fatal("initial mode")
	}
	unchanged, err := e.Refresh(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Manifest["analysis"].(map[string]any)["mode"] != "unchanged" {
		t.Fatal("unchanged mode")
	}
	e.Scan = func(context.Context) (*brain.Scan, error) {
		s := sampleScan(root)
		for id, g := range s.Tabs {
			if len(g.Nodes) > 0 {
				g.Nodes[0].Label = "rewritten"
				s.Tabs[id] = g
			}
		}
		return s, nil
	}
	fresh, err := e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Load(e.SnapshotPath, e.Project)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Tabs) != len(fresh.Tabs) {
		t.Fatal("tab count changed")
	}
	for id, g := range fresh.Tabs {
		if len(g.Nodes) > 0 && saved.Tabs[id].Nodes[0].Label != "rewritten" {
			t.Fatal("rewritten tab lost")
		}
	}
}
func TestSecurityReportFingerprint(t *testing.T) {
	e := testEngine(t)
	ctx := context.Background()
	e.ExtraInputs = []string{"security.json"}
	writeTestFile(t, e.Project, "security.json", `{"findings":[]}`)
	before, err := e.InputFingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, e.Project, "security.json", `{"findings":[],"changed":true}`)
	after, err := e.InputFingerprint(ctx)
	if err != nil || before == after {
		t.Fatal("report change missed")
	}
	e.ExtraInputs = []string{"../external.json"}
	if _, err = e.InputFingerprint(ctx); err == nil {
		t.Fatal("report path escape accepted")
	}
}

func TestSnapshotWriteFailureRetainsPublishedState(t *testing.T) {
	e := testEngine(t)
	before, _ := e.Current()
	e.SnapshotPath = t.TempDir()
	e.Scan = func(context.Context) (*brain.Scan, error) {
		s := sampleScan(e.Project)
		s.Manifest["project"] = "not-persisted"
		return s, nil
	}
	if _, err := e.Refresh(context.Background(), true); err == nil {
		t.Fatal("directory overwrite succeeded")
	}
	after, _ := e.Current()
	if after.Manifest["project"] != before.Manifest["project"] {
		t.Fatal("unpersisted state published")
	}
}
func TestOriginDefaultPortsAndHeaderTokens(t *testing.T) {
	e := testEngine(t)
	h := NewHandler(e, HTTPOptions{Authority: "localhost:80"}).(*httpHandler)
	if !h.sameOrigin("http://localhost") || !h.sameOrigin("http://LOCALHOST:80/page") {
		t.Fatal("equivalent origin rejected")
	}
	if h.sameOrigin("http://localhost:81") || h.sameOrigin("https://localhost") {
		t.Fatal("wrong origin accepted")
	}
	for _, name := range []string{"", "bad name", "bad:key", "é"} {
		if validHeaderName(name) {
			t.Fatalf("accepted invalid header %q", name)
		}
	}
	for _, value := range []string{"x\r\ny", "x\x00y"} {
		if validHeaderValue(value) {
			t.Fatalf("accepted invalid value %q", value)
		}
	}
}

func TestSnapshotSizeLimitRejectsWhitespaceAndPreservesFile(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	path := filepath.Join(root, "snapshot.json")
	data, err := json.Marshal(sampleScan(root))
	if err != nil {
		t.Fatal(err)
	}
	if err = AtomicWrite(path, data); err != nil {
		t.Fatal(err)
	}
	limit := int64(len(data) + 8)
	if _, err = loadSnapshot(path, root, limit); err != nil {
		t.Fatal(err)
	}
	padded := append(append([]byte{}, data...), []byte(strings.Repeat(" ", 9))...)
	if err = writeSnapshot(path, padded, limit); err == nil {
		t.Fatal("oversized snapshot persisted")
	}
	retained, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(retained, data) {
		t.Fatal("failed oversized write changed existing snapshot")
	}
	if err = AtomicWrite(path, padded); err != nil {
		t.Fatal(err)
	}
	if _, err = loadSnapshot(path, root, limit); err == nil {
		t.Fatal("valid JSON followed by excessive whitespace accepted")
	}
}
