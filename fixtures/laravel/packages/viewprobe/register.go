package viewprobe

import (
	laravel "go.laravel.com"
	"go.laravel.com/web"
	"io/fs"
)

type Package struct{}

// Register intentionally references a filesystem declared in another Go file.
func (Package) Register(registrar *laravel.Registrar) error {
	views, err := fs.Sub(templates, "views")
	if err != nil {
		return err
	}
	registrar.Views("probe", views)
	return nil
}

// Page supplies an ordinary application render target for source/runtime comparison.
func Page() *web.Response { return web.View("probe::greeting", map[string]any{"Name": "Ada"}) }
