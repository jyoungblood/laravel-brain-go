//go:build braindev

package brainlaravel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

func TestIntegrationUsesDevelopmentBuildTagsAcrossRescans(t *testing.T) {
	opts := options(t, "local", "http://127.0.0.1:8000")
	root := opts.Packages[0].(*Package).options.Project
	opts.Packages[0].(*Package).options.BuildTags = []string{"special"}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("dev.go", "//go:build braindev\n\npackage main\nfunc DevelopmentOnly(){}\n")
	write("ordinary.go", "//go:build !braindev\n\npackage main\nfunc OrdinaryOnly(){}\n")
	write("special.go", "//go:build special\n\npackage main\nfunc AdditionalTag(){}\n")
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1:8000/_laravel-brain/"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", "http://127.0.0.1:8000")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	check := func(want string) {
		t.Helper()
		w := request("GET", "graph.json", "")
		var graph struct{ Nodes []struct{ ID string } }
		if err := json.Unmarshal(w.Body.Bytes(), &graph); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, node := range graph.Nodes {
			found = found || node.ID == "fn::example.test/app."+want
			if node.ID == "fn::example.test/app.OrdinaryOnly" {
				t.Error("integration selected ordinary-build source instead of active braindev source")
			}
		}
		if !found {
			t.Errorf("development symbol %s missing", want)
		}
	}
	check("DevelopmentOnly")
	check("AdditionalTag")
	// Fingerprinting must use the same active build selection as scanning.
	write("ordinary.go", "//go:build !braindev\n\npackage main\nfunc Broken(")
	write("dev.go", "//go:build braindev\n\npackage main\nfunc UpdatedDevelopment(){}\n")
	request("POST", "api/scan", "{}")
	check("UpdatedDevelopment")
	write("dev.go", "//go:build braindev\n\npackage main\nfunc MCPDevelopment(){}\n")
	w := request("POST", "mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"brain_rescan"}}`)
	if strings.Contains(w.Body.String(), `"isError":true`) {
		t.Fatal(w.Body.String())
	}
	check("MCPDevelopment")
}

func options(t *testing.T, environment, appURL string) laravel.Options {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/app\n\ngo 1.27.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": environment, "APP_URL": appURL, "APP_BASE_PATH": root,
			"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"OTEL_SDK_DISABLED": "true", "LOG_CHANNEL": "stderr",
		}),
		Packages: []laravel.Package{New(Options{Project: root})},
	}
}

func TestProductionAndStagingAreRejectedBeforeScanning(t *testing.T) {
	for _, env := range []string{"production", "staging", ""} {
		t.Run(env, func(t *testing.T) {
			opts := options(t, env, "http://127.0.0.1:8000")
			opts.Packages = []laravel.Package{New(Options{Project: "/does-not-exist"})}
			app, err := laravel.New(opts)
			if app != nil {
				app.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "development-only") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestNonLoopbackAppURLIsRejected(t *testing.T) {
	for _, raw := range []string{"https://example.com", "http://0.0.0.0:8000", "http://user@localhost:8000", "file:///tmp/app", "http://localhost:8000?bad=true"} {
		app, err := laravel.New(options(t, "local", raw))
		if app != nil {
			app.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Fatalf("URL %s: %v", raw, err)
		}
	}
}

func TestViewerUsesRealLaravelPackageRoutes(t *testing.T) {
	app, err := laravel.New(options(t, "local", "http://127.0.0.1:8000"))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for _, path := range []string{"/_laravel-brain/", "/_laravel-brain/.graph-manifest.json"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8000"+path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: status %d: %s", path, w.Code, w.Body.String())
		}
	}
}

func TestRemotePeerAndRebindingHostAreRejected(t *testing.T) {
	app, err := laravel.New(options(t, "testing", "http://127.0.0.1:8000"))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for _, tc := range []struct{ host, peer string }{{"127.0.0.1:8000", "192.0.2.1:1234"}, {"attacker.example:8000", "127.0.0.1:1234"}} {
		req := httptest.NewRequest("GET", "http://"+tc.host+"/_laravel-brain/.graph-manifest.json", nil)
		req.RemoteAddr = tc.peer
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%#v status %d", tc, w.Code)
		}
	}
}
