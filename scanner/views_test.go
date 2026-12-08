package scanner_test

import (
	"context"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func viewFiles() map[string]string {
	return map[string]string{
		"handlers/page.go": `package handlers
import "go.laravel.com/web"
func Page()*web.Response{return web.View("dashboard",nil)}
func Aside()*web.Response{return web.View("sidebar",nil)}
func Dynamic(name string)*web.Response{return web.View(name,nil)}`,
		"resources/views/dashboard.html":         `{{template "layout" .}}{{define "content"}}{{if .}}{{template "components.card" .}}{{else}}{{template "partials.header" .}}{{end}}{{range .}}{{template "components.card" .}}{{end}}{{render "inner" .}}{{end}}{{define "inner"}}{{template "components.logo" .}}{{end}}{{/* {{template "commented" .}} */}}{{template "missing" .}}`,
		"resources/views/layout.html":            `{{block "content" .}}default{{end}}`,
		"resources/views/components/card.html":   `{{template "components.button" .}}`,
		"resources/views/components/button.html": `button`,
		"resources/views/components/logo.html":   `logo`,
		"resources/views/partials/header.html":   `{{template "components.logo" .}}`,
		"resources/views/sidebar.html":           `{{template "components.button" .}}`,
		"resources/views/orphan.html":            `{{template "components.button" .}}`,
		"resources/views/commented.html":         `ignored`,
	}
}

func TestNativeViewComposition(t *testing.T) {
	s := scanFiles(t, viewFiles())
	for _, e := range [][2]string{{"dashboard", "layout"}, {"dashboard", "components.card"}, {"dashboard", "partials.header"}, {"dashboard", "components.logo"}, {"components.card", "components.button"}, {"sidebar", "components.button"}, {"partials.header", "components.logo"}} {
		fixtureEdge(t, s, "view::"+e[0], "view::"+e[1], "view-include")
	}
	for _, id := range []string{"view::orphan", "view::commented", "view::missing", "view::inner", "view::content"} {
		for _, n := range s.Graph.Nodes {
			if n.ID == id {
				t.Errorf("unexpected node %s", id)
			}
		}
	}
	count := 0
	for _, e := range s.Graph.Edges {
		if e.Source == "view::dashboard" && e.Target == "view::components.card" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("duplicate child edges: %d", count)
	}
	if !hasDiagnostic(s, "missing-view") || !hasDiagnostic(s, "dynamic-view") {
		t.Fatal("missing uncertainty diagnostics")
	}
}

func TestNativeViewCyclesAndInvalidSyntax(t *testing.T) {
	files := viewFiles()
	files["resources/views/components/button.html"] = `{{template "components.card" .}}`
	files["resources/views/sidebar.html"] = `{{if}}`
	s := scanFiles(t, files)
	fixtureEdge(t, s, "view::components.button", "view::components.card", "view-include")
	if !hasDiagnostic(s, "invalid-view") {
		t.Fatal("invalid template silently ignored")
	}
}

func TestNativeViewCustomRootsAndAmbiguity(t *testing.T) {
	files := map[string]string{"handlers/page.go": `package handlers;import "go.laravel.com/web";func Page()*web.Response{return web.View("orders.index",nil)}`,
		"packages/orders/resources/views/orders/index.html":    `{{template "invoices.line" .}}{{template "absent" .}}`,
		"packages/invoices/resources/views/invoices/line.html": `invoice`}
	root := project(t, files)
	s, err := scanner.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if fixtureNode(t, s, "view::orders.index").Data["exists"] != false {
		t.Fatal("guessed unconfigured root")
	}
	s, err = scanner.Scan(context.Background(), root, scanner.Options{ViewDirectories: []string{"packages/*/resources/views"}})
	if err != nil {
		t.Fatal(err)
	}
	fixtureEdge(t, s, "view::orders.index", "view::invoices.line", "view-include")
	if !hasDiagnostic(s, "missing-view") {
		t.Fatal("missing include not diagnosed")
	}
	files["packages/invoices/resources/views/orders/index.html"] = `conflicting`
	root = project(t, files)
	s, err = scanner.Scan(context.Background(), root, scanner.Options{ViewDirectories: []string{"packages/*/resources/views"}})
	if err != nil {
		t.Fatal(err)
	}
	if fixtureNode(t, s, "view::orders.index").Data["exists"] != false || !hasDiagnostic(s, "ambiguous-view") {
		t.Fatal("ambiguous path guessed")
	}
}

func TestNativeViewNamespaceRegistrationAndOverrides(t *testing.T) {
	for _, override := range []bool{false, true} {
		t.Run(map[bool]string{false: "registered", true: "override"}[override], func(t *testing.T) {
			files := map[string]string{
				"handlers/page.go": `package handlers;import "go.laravel.com/web";func Page()*web.Response{return web.View("inspire::quote",nil)};func Unknown()*web.Response{return web.View("inspire-pro::quote",nil)}`,
				"packages/quotes/package.go": `package quotes
import("embed";"io/fs";"go.laravel.com")
//go:embed views
var views embed.FS
type Quotes struct{}
func(*Quotes)Register(app *laravel.Registrar)error{files,err:=fs.Sub(views,"views");if err!=nil{return err};app.Views("inspire",files);return nil}`,
				"packages/quotes/views/quote.html":     `{{template "components.card" .}}`,
				"resources/views/components/card.html": `card`,
			}
			want := "packages/quotes/views/quote.html"
			if override {
				want = "resources/views/vendor/inspire/quote.html"
				files[want] = `override`
			}
			s := scanFiles(t, files)
			if got := fixtureNode(t, s, "view::inspire::quote").Data["file"]; got != want {
				t.Fatalf("path=%v want %s", got, want)
			}
			if fixtureNode(t, s, "view::inspire-pro::quote").Data["exists"] != false {
				t.Fatal("namespace prefix guessed")
			}
		})
	}
}
