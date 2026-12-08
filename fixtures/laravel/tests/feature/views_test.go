package feature_test

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"app/bootstrap"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/view"
)

type templatePackage struct{ views fs.FS }

func (p *templatePackage) Register(r *laravel.Registrar) error {
	r.Views("inspire", p.views)
	return nil
}

// This checks framework behavior independently of Brain's template parser.
func TestNativeTemplateCompositionAndPackageOverride(t *testing.T) {
	for _, override := range []bool{false, true} {
		t.Run(map[bool]string{false: "package", true: "override"}[override], func(t *testing.T) {
			options := bootstrap.Options()
			options.Env = config.NewEnv(map[string]string{"APP_ENV": "testing", "APP_DEBUG": "false", "APP_BASE_PATH": t.TempDir(), "APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "DATABASE_URL": "sqlite::memory:", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory", "QUEUE_CONNECTION": "sync", "BROADCAST_CONNECTION": "discard", "MAIL_MAILER": "log", "OTEL_SDK_DISABLED": "true", "INERTIA_SSR": "false"})
			templates := fstest.MapFS{
				"page.html":            {Data: []byte(`{{template "layout" .}}{{define "content"}}{{template "inspire::quote" .}}{{template "components.card" (dict "Content" (render "inner" .))}}{{end}}{{define "inner"}}inner {{.Name}}{{end}}`)},
				"layout.html":          {Data: []byte(`<main>{{block "content" .}}default{{end}}</main>`)},
				"components/card.html": {Data: []byte(`<article>{{.Content}}</article>`)},
			}
			if override {
				templates["vendor/inspire/quote.html"] = &fstest.MapFile{Data: []byte("override ")}
			}
			options.Views = templates
			options.Packages = []laravel.Package{&templatePackage{views: fstest.MapFS{"quote.html": {Data: []byte("package ")}}}}
			app := laraveltest.New(t, options)
			body, err := view.Render(app.Context(), "page", map[string]any{"Name": "Ada"})
			if err != nil {
				t.Fatal(err)
			}
			prefix := "package "
			if override {
				prefix = "override "
			}
			want := "<main>" + prefix + "<article>inner Ada</article></main>"
			if strings.TrimSpace(string(body)) != want {
				t.Fatalf("render=%s want %s", body, want)
			}
		})
	}
}
