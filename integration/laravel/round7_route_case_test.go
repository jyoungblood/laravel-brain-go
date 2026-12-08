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

func TestNativeRoutesPreservePathCase(t *testing.T) {
	opts := options(t, "local", "http://127.0.0.1:8000")
	opts.Routes.Bare = func(router *routing.Router, _ *config.Config) {
		router.Handle("GET /Case", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("upper")) }))
		router.Handle("GET /case", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("lower")) }))
	}
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for _, item := range []struct {
		path, body string
		status     int
	}{{"/Case", "upper", 200}, {"/case", "lower", 200}, {"/CASE", "", 404}} {
		request := httptest.NewRequest("GET", "http://127.0.0.1:8000"+item.path, nil)
		result := httptest.NewRecorder()
		app.ServeHTTP(result, request)
		if result.Code != item.status || item.body != "" && result.Body.String() != item.body {
			t.Errorf("path %s: status=%d body=%q", item.path, result.Code, result.Body.String())
		}
	}
}
