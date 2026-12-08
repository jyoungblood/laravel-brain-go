//go:build braindev

package brainlaravel

import (
	"net/http"
	"net/http/httptest"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

func TestRound5CanonicalLoopbackAuthorities(t *testing.T) {
	for _, item := range []struct{ configured, request string }{
		{"http://LOCALHOST:80", "http://localhost"},
		{"http://127.0.0.1:80", "http://127.0.0.1"},
		{"https://localhost:443", "https://localhost"},
	} {
		t.Run(item.configured, func(t *testing.T) {
			app, err := laravel.New(options(t, "local", item.configured))
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			req := httptest.NewRequest("GET", item.request+"/_laravel-brain/.graph-manifest.json", nil)
			req.RemoteAddr = "127.0.0.1:1234"
			response := httptest.NewRecorder()
			app.ServeHTTP(response, req)
			if response.Code != 200 {
				t.Fatalf("valid browser authority rejected: %d %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestRound5NativeWildcardRuntimeContract(t *testing.T) {
	opts := options(t, "local", "http://127.0.0.1:8000")
	opts.Routes = laravel.Routes{Bare: func(route *routing.Router, _ *config.Config) {
		for _, pattern := range []string{"/files/{path...}", "/constructor/{constructor}", "/string/{toString}", "/prototype/{__proto__}"} {
			route.Handle("GET "+pattern, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		}
	}}
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for _, path := range []string{"/files/a/b", "/constructor/value", "/string/value", "/prototype/value"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8000"+path, nil))
		if w.Code != http.StatusNoContent {
			t.Errorf("native route %s status=%d", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8000/files/", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("native catch-all unexpectedly accepts an empty path: %d", w.Code)
	}
}
