package scanner

import (
	"context"
	"testing"
)

func TestNativeViewAuditExtensionsAndDottedNames(t *testing.T) {
	for _, item := range []struct {
		name   string
		files  map[string]string
		exists bool
		path   string
	}{
		{"unsupported gohtml", map[string]string{"resources/views/page.gohtml": "<p>not loaded</p>"}, false, ""},
		{"unsupported tmpl", map[string]string{"resources/views/page.tmpl": "<p>not loaded</p>"}, false, ""},
		{"HTML render ignores text template", map[string]string{"resources/views/page.txt": "plain"}, false, ""},
		{"flat dotted name", map[string]string{"resources/views/nested.page.html": "<p>valid</p>"}, true, "resources/views/nested.page.html"},
		{"logical-name collision", map[string]string{"resources/views/nested.page.html": "one", "resources/views/nested/page.html": "two"}, false, ""},
	} {
		t.Run(item.name, func(t *testing.T) {
			name := "page"
			if item.name == "flat dotted name" || item.name == "logical-name collision" {
				name = "nested.page"
			}
			item.files["handlers/show.go"] = `package handlers
import "go.laravel.com/web"
func Show()*web.Response{return web.View("` + name + `",nil)}`
			root := effectsProject(t, item.files)
			scan, err := Scan(context.Background(), root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			node := effectsFind(t, scan, "view::"+name)
			if node.Data["exists"] != item.exists || node.Data["file"] != item.path {
				t.Fatalf("view evidence %v", node.Data)
			}
		})
	}
}
func TestNativeViewAuditNamespaceNeedsEmbeddedSource(t *testing.T) {
	for _, registered := range []bool{false, true} {
		files := map[string]string{"handlers/show.go": `package handlers
import "go.laravel.com/web"
func Show()*web.Response{return web.View("pkg::hidden",nil)}`,
			"resources/views/vendor/pkg/hidden.html": "override"}
		if registered {
			files["packages/views.go"] = `package packages
import("embed";"io/fs";"go.laravel.com")
//go:embed templates/allowed.html
var views embed.FS
func Register(r *laravel.Registrar){templates,_:=fs.Sub(views,"templates");r.Views("pkg",templates)}`
			files["packages/templates/allowed.html"] = "embedded"
			files["packages/templates/hidden.html"] = "exists on disk but is not embedded"
		}
		root := effectsProject(t, files)
		scan, err := Scan(context.Background(), root, Options{})
		if err != nil {
			t.Fatal(err)
		}
		node := effectsFind(t, scan, "view::pkg::hidden")
		if node.Data["exists"] != false {
			t.Fatalf("unregistered/unembedded namespace view claimed registered=%v: %v", registered, node.Data)
		}
	}
}

func TestNativeViewAuditDirectoryEmbedHiddenFiles(t *testing.T) {
	for _, pattern := range []string{"templates", "all:templates", "templates/*.html"} {
		files := map[string]string{"handlers/show.go": `package handlers
import "go.laravel.com/web"
func Show()*web.Response{return web.View("pkg::_hidden",nil)}`,
			"packages/views.go": `package packages
import("embed";"io/fs";"go.laravel.com")
//go:embed ` + pattern + `
var views embed.FS
func Register(r *laravel.Registrar){templates,_:=fs.Sub(views,"templates");r.Views("pkg",templates)}`,
			"packages/templates/_hidden.html": "hidden unless explicit or all: embed",
			"packages/templates/visible.html": "visible"}
		root := effectsProject(t, files)
		scan, err := Scan(context.Background(), root, Options{})
		if err != nil {
			t.Fatal(err)
		}
		n := effectsFind(t, scan, "view::pkg::_hidden")
		if n.Data["exists"] != (pattern != "templates") {
			t.Fatalf("embed %q claims %v", pattern, n.Data)
		}
	}
}
