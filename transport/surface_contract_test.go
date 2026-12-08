package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func nativeSurfaceEngine(t *testing.T, files map[string]string, opts scanner.Options) *Engine {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module app\n\ngo 1.27\n")
	for name, body := range files {
		writeTestFile(t, root, name, body)
	}
	cache := scanner.NewCache()
	engine, err := NewEngine(root, "", func(ctx context.Context) (*brain.Scan, error) { return cache.Scan(ctx, root, opts) })
	if err != nil {
		t.Fatal(err)
	}
	engine.DisableChurn = true
	engine.SourceFingerprint = func(ctx context.Context) (string, error) { return scanner.InputFingerprint(ctx, root, opts) }
	if _, err = engine.Refresh(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	return engine
}
func TestRealScannerMethodFlowUsesInspectorOwnerAndPromotion(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{"main.go": `package app
type Base struct{}
func(*Base)Run()int{return 42}
type Direct struct{}
func(*Direct)Run()int{return 10}
type Outer struct{*Base}
type Left struct{Base};type Right struct{Base};type Ambiguous struct{Left;Right}
type Blocked struct{Base;Run string}
func TopLevel()int{return 7}`}, scanner.Options{})
	h := e.Handler("localhost:5175")
	for _, tt := range []struct {
		owner, method, declaring string
		code                     int
	}{{"app.Direct", "Run", "app.Direct", 200}, {"app.Direct.Run", "Run", "app.Direct", 200}, {"app.Outer", "Run", "app.Base", 200}, {"app.Ambiguous", "Run", "", 404}, {"app.Blocked", "Run", "", 404}, {"app", "TopLevel", "app", 200}, {"app.Direct", "Absent", "", 404}} {
		t.Run(tt.owner+"."+tt.method, func(t *testing.T) {
			response := request(t, h, "GET", "api/method-flow?fqcn="+tt.owner+"&method="+tt.method, "", nil)
			if response.Code != tt.code {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if tt.code == 200 {
				body := decode(t, response)
				if body["declaringFqcn"] != tt.declaring || len(body["flowSteps"].([]any)) == 0 {
					t.Fatal(body)
				}
			}
		})
	}
}
func TestRealScannerCustomTemplateSourceAndRefresh(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{"main.go": `package app;import "go.laravel.com/web";func Page()*web.Response{return web.View("page",nil)}`,
		"templates/page.html": `{{template "old" .}}`, "templates/old.html": "old", "templates/new.html": "new", "private/unscanned.html": "private", ".env": "TOKEN=private"}, scanner.Options{ViewDirectories: []string{"templates"}, Exclude: []string{"private"}})
	h := e.Handler("localhost:5175")
	source := request(t, h, "GET", "api/source?path=templates/page.html", "", nil)
	if source.Code != 200 || decode(t, source)["content"] != `{{template "old" .}}` {
		t.Fatalf("source=%d %s", source.Code, source.Body.String())
	}
	for _, path := range []string{".env", "private/unscanned.html"} {
		response := request(t, h, "GET", "api/source?path="+path, "", nil)
		if response.Code == 200 {
			t.Fatalf("unselected input %s exposed", path)
		}
	}
	history := request(t, h, "GET", "api/file-history?path=templates/page.html", "", nil)
	if history.Code != 200 {
		t.Fatalf("history=%d %s", history.Code, history.Body.String())
	}
	if _, err := e.Tool(context.Background(), "brain_get_file_history", map[string]any{"nodeId": "view::page"}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, e.Project, "templates/page.html", `{{template "new" .}}`)
	fresh, err := e.Refresh(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Sources["templates/page.html"] != `{{template "new" .}}` {
		t.Fatalf("stale refresh: %v", fresh.Manifest["analysis"])
	}
	for _, edge := range fresh.Graph.Edges {
		if edge.Source == "view::page" && edge.Target == "view::old" {
			t.Fatal("stale dependency retained")
		}
	}
}
func TestRealScannerFingerprintCoversPackageTemplatesAndMetadata(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{"main.go": `package app;import "go.laravel.com/web";func Page()*web.Response{return web.View("pkg::page",nil)}`,
		"packages/views.go": `package packages
import("embed";"io/fs";"go.laravel.com")
//go:embed templates
var views embed.FS
func Register(r *laravel.Registrar){files,_:=fs.Sub(views,"templates");r.Views("pkg",files)}`,
		"packages/templates/page.html": "base", "package.json": `{"dependencies":{"react":"1"}}`}, scanner.Options{})
	for _, change := range []struct {
		path, body string
		remove     bool
	}{{"packages/templates/page.html", "changed", false}, {"resources/views/vendor/pkg/page.html", "override", false}, {"resources/views/vendor/pkg/page.html", "", true}, {"package.json", `{"dependencies":{"react":"2"}}`, false}} {
		t.Run(fmt.Sprint(change), func(t *testing.T) {
			before, err := e.InputFingerprint(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if change.remove {
				if err = os.Remove(filepath.Join(e.Project, change.path)); err != nil {
					t.Fatal(err)
				}
			} else {
				writeTestFile(t, e.Project, change.path, change.body)
			}
			after, err := e.InputFingerprint(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if before == after {
				t.Fatalf("input change not detected: %s", change.path)
			}
			got, err := e.Refresh(context.Background(), false)
			if err != nil {
				t.Fatal(err)
			}
			if change.path == "package.json" && !strings.Contains(stringMustJSON(t, got.Graph.Meta["packages"]), `"version":"2"`) {
				t.Fatal("stale dependency version")
			}
		})
	}
}

func stringMustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRealScannerWatchRetainsSnapshotAndRecoversAfterInvalidEdit(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{"main.go": "package app\nfunc Current()int{return 1}\n"}, scanner.Options{})
	before, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	failures := make(chan error, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Watch(ctx, time.Millisecond, func(err error) {
			select {
			case failures <- err:
			default:
			}
		})
	}()
	writeTestFile(t, e.Project, "main.go", "package app\nfunc (")
	select {
	case err := <-failures:
		if !strings.Contains(err.Error(), "parse") {
			t.Fatalf("wrong watch failure: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("watch did not report partial source")
	}
	current, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(current.Sources["main.go"], "return 1") {
		t.Fatal("partial source replaced good snapshot")
	}
	after, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("failed scan modified persisted snapshot")
	}
	writeTestFile(t, e.Project, "main.go", "package app\nfunc Current()int{return 2}\n")
	deadline := time.After(4 * time.Second)
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	recovered := false
	for !recovered {
		select {
		case <-deadline:
			t.Fatal("watch failed to recover after repair")
		case <-poll.C:
			current, err = e.Current()
			if err != nil {
				t.Fatal(err)
			}
			recovered = strings.Contains(current.Sources["main.go"], "return 2")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watch did not stop on cancellation")
	}
}

func TestRefreshRejectsInvalidTabBeforePublishing(t *testing.T) {
	e := testEngine(t)
	before, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	e.Scan = func(context.Context) (*brain.Scan, error) {
		s := sampleScan(e.Project)
		s.Tabs["broken"] = brain.Graph{Nodes: []brain.Node{}, Edges: []brain.Edge{{ID: "dangling", Source: "missing", Target: "also-missing", Type: "calls"}}}
		return s, nil
	}
	if _, err = e.Refresh(context.Background(), true); err == nil {
		t.Fatal("invalid tab was published")
	}
	after, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("invalid tab replaced persisted snapshot")
	}
	current, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := current.Tabs["broken"]; ok {
		t.Fatal("invalid tab replaced in-memory snapshot")
	}
}

func TestSelectedSourceNeverFallsBackWhenSelectionIsMissing(t *testing.T) {
	e := testEngine(t)
	if _, err := readSelectedSource(e.Project, "main.go", nil); err == nil {
		t.Fatal("missing input selection allowed an arbitrary source read")
	}
	if _, err := selectedFileHistory(context.Background(), e.Project, "main.go", nil); err == nil {
		t.Fatal("missing input selection allowed source history")
	}
}

func TestRealScannerCustomViewRootOverrideRefreshesWithoutVendorGo(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{
		"main.go": `package app;import "go.laravel.com/web";func Page()*web.Response{return web.View("pkg::page",nil)}`,
		"packages/views.go": `package packages
import("embed";"io/fs";"go.laravel.com")
//go:embed templates
var views embed.FS
func Register(r *laravel.Registrar){files,_:=fs.Sub(views,"templates");r.Views("pkg",files)}`,
		"packages/templates/page.html":    "base",
		"templates/vendor/pkg/ignored.go": "not Go dependency source",
		"vendor/thirdparty/bad.go":        "not Go dependency source",
	}, scanner.Options{ViewDirectories: []string{"templates"}})
	for _, body := range []string{"first", "updated", ""} {
		if body != "" {
			writeTestFile(t, e.Project, "templates/vendor/pkg/page.html", body)
		} else {
			if err := os.Remove(filepath.Join(e.Project, "templates/vendor/pkg/page.html")); err != nil {
				t.Fatal(err)
			}
		}
		s, err := e.Refresh(context.Background(), false)
		if err != nil {
			t.Fatal(err)
		}
		view := s.Graph.Node("view::pkg::page")
		if view == nil {
			t.Fatal("view missing")
		}
		want := "templates/vendor/pkg/page.html"
		if body == "" {
			want = "packages/templates/page.html"
		}
		if view.Data["file"] != want {
			t.Fatalf("override=%v want %s", view.Data["file"], want)
		}
		if body != "" && s.Sources[want] != body {
			t.Fatal("stale override content")
		}
		if _, ok := s.Sources["templates/vendor/pkg/ignored.go"]; ok {
			t.Fatal("template override root included vendor Go source")
		}
	}
}

func TestRealScannerExplicitHiddenViewRoot(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{
		"main.go":                `package app;import "go.laravel.com/web";func Page()*web.Response{return web.View("page",nil)}`,
		".views/mail/page.html":  "first",
		".views/mail/ignored.go": "not selected Go source",
		".private/secret.html":   "private",
	}, scanner.Options{ViewDirectories: []string{".views/*"}})
	current, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	n := current.Graph.Node("view::page")
	if n == nil || n.Data["file"] != ".views/mail/page.html" {
		t.Fatalf("explicit hidden view root missing: %v", n)
	}
	if _, ok := current.Sources[".private/secret.html"]; ok {
		t.Fatal("unselected private template read")
	}
	writeTestFile(t, e.Project, ".views/mail/page.html", "second")
	next, err := e.Refresh(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if next.Sources[".views/mail/page.html"] != "second" {
		t.Fatal("hidden template edit missed")
	}
}

func TestRealScannerTextTemplateSourceDoesNotExposePrivateText(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{"main.go": "package app", "templates/mail.txt": "receipt", "private.txt": "private"}, scanner.Options{ViewDirectories: []string{"templates"}})
	h := e.Handler("localhost:5175")
	for _, endpoint := range []string{"api/source", "api/file-history"} {
		response := request(t, h, "GET", endpoint+"?path=templates/mail.txt", "", nil)
		if response.Code != 200 {
			t.Fatalf("selected template %s=%d %s", endpoint, response.Code, response.Body.String())
		}
		response = request(t, h, "GET", endpoint+"?path=private.txt", "", nil)
		if response.Code == 200 {
			t.Fatalf("unselected private text exposed by %s", endpoint)
		}
	}
	writeTestFile(t, e.Project, "templates/mail.txt", "new receipt")
	if _, err := e.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	response := request(t, h, "GET", "api/source?path=templates/mail.txt", "", nil)
	if response.Code != 200 || decode(t, response)["content"] != "new receipt" {
		t.Fatal("selected text template stayed stale")
	}
}

func TestRealScannerSourceUsesSnapshotUntilSuccessfulRefresh(t *testing.T) {
	const before = "package app;func Value()int{return 1}"
	const after = "package app;func Value()int{return 2}"
	e := nativeSurfaceEngine(t, map[string]string{"main.go": before}, scanner.Options{})
	h := e.Handler("localhost:5175")
	writeTestFile(t, e.Project, "main.go", after)
	response := request(t, h, "GET", "api/source?path=main.go", "", nil)
	if response.Code != 200 || decode(t, response)["content"] != before {
		t.Fatal("source no longer matches displayed scan")
	}
	if live, err := ReadSource(e.Project, "main.go"); err != nil || live != after {
		t.Fatalf("standalone ReadSource lost live semantics: %s %v", live, err)
	}
	if history := request(t, h, "GET", "api/file-history?path=main.go", "", nil); history.Code != 200 {
		t.Fatal("selected source lost history access")
	}
	writeTestFile(t, e.Project, "main.go", "package app;func Value(")
	if _, err := e.Refresh(context.Background(), false); err == nil {
		t.Fatal("invalid edit accepted")
	}
	response = request(t, h, "GET", "api/source?path=main.go", "", nil)
	if response.Code != 200 || decode(t, response)["content"] != before {
		t.Fatal("failed refresh replaced last-good source view")
	}
	writeTestFile(t, e.Project, "main.go", after)
	if _, err := e.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	response = request(t, h, "GET", "api/source?path=main.go", "", nil)
	if response.Code != 200 || decode(t, response)["content"] != after {
		t.Fatal("successful refresh did not update source view")
	}
}

func TestRealScannerSourceNeverReadsConcurrentUnselectedSymlinkTarget(t *testing.T) {
	const selected = "package app;func Value()int{return 1}"
	e := nativeSurfaceEngine(t, map[string]string{"main.go": selected, "private/secret.go": "UNSELECTED_SECRET"}, scanner.Options{Exclude: []string{"private"}})
	h := e.Handler("localhost:5175")
	target := filepath.Join(e.Project, "main.go")
	staging := filepath.Join(e.Project, ".source-swap")
	done := make(chan error, 1)
	go func() {
		for range 300 {
			if err := os.Symlink("private/secret.go", staging); err != nil {
				done <- err
				return
			}
			if err := os.Rename(staging, target); err != nil {
				done <- err
				return
			}
			if err := os.WriteFile(staging, []byte(selected), 0600); err != nil {
				done <- err
				return
			}
			if err := os.Rename(staging, target); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for range 300 {
		response := request(t, h, "GET", "api/source?path=main.go", "", nil)
		if response.Code == 200 && decode(t, response)["content"] != selected {
			t.Error("source reopened unselected data after path authorization")
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("private/secret.go", target); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"api/source", "api/file-history"} {
		if response := request(t, h, "GET", endpoint+"?path=main.go", "", nil); response.Code == 200 {
			t.Fatalf("%s authorized unselected symlink target", endpoint)
		}
	}
}
