package feature_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"app/bootstrap"
	"app/packages/viewprobe"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/view"
)

func TestNativeCrossFileEmbeddedNamespaceAndHiddenTemplate(t *testing.T) {
	options := bootstrap.Options()
	options.Env = config.NewEnv(map[string]string{"APP_ENV": "testing", "APP_DEBUG": "false", "APP_BASE_PATH": t.TempDir(), "APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "DATABASE_URL": "sqlite::memory:", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory", "QUEUE_CONNECTION": "sync", "BROADCAST_CONNECTION": "discard", "MAIL_MAILER": "log", "OTEL_SDK_DISABLED": "true", "INERTIA_SSR": "false"})
	options.Views = fstest.MapFS{}
	options.Packages = []laravel.Package{viewprobe.Package{}}
	app := laraveltest.New(t, options)
	data, err := view.Render(app.Context(), "probe::greeting", map[string]any{"Name": "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != "Hello Ada! <footer>embedded across files</footer>" {
		t.Fatalf("runtime template=%q", got)
	}
}
