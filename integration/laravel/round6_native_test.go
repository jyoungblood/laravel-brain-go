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

func TestNativeHandleNormalizesRegisteredMethodTokens(t *testing.T) {
	opts := options(t, "local", "http://127.0.0.1:8000")
	opts.Routes.Bare = func(router *routing.Router, _ *config.Config) {
		router.Handle("probe /native-method", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	}
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for _, method := range []string{"PROBE", "probe"} {
		req := httptest.NewRequest(method, "http://127.0.0.1:8000/native-method", nil)
		res := httptest.NewRecorder()
		app.ServeHTTP(res, req)
		want := http.StatusNoContent
		if method == "probe" {
			want = http.StatusMethodNotAllowed
		}
		if res.Code != want {
			t.Fatalf("method %s: got %d, want %d", method, res.Code, want)
		}
	}
}
