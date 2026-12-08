package scanner

import (
	"context"
	"strings"
	"testing"
)

func TestNamespaceViewsResolveGoFilesystemDeclarations(t *testing.T) {
	embedSource := `package assets
import "embed"
//go:embed views other
var Files embed.FS
const Namespace="pkg"`
	for _, test := range []struct {
		name, registration, extra, view, path string
		known                                 bool
	}{
		{"imported embedded variable", `files,err:=fs.Sub(assets.Files,"views");if err!=nil{return err};r.Views(assets.Namespace,files);return nil`, "", "pkg::page", "assets/views/page.html", true},
		{"aliases retain identity", `files:=assets.Files;sub,err:=fs.Sub(files,"views");if err!=nil{return err};alias:=r;name:="p"+"kg";alias.Views(name,sub);return nil`, "", "pkg::page", "assets/views/page.html", true},
		{"global sub filesystem", `r.Views("pkg",assets.Views);return nil`, `package assets;import "io/fs";var Views,_=fs.Sub(Files,"views")`, "pkg::page", "assets/views/page.html", true},
		{"helper returns filesystem", `files,err:=assets.Views();if err!=nil{return err};r.Views("pkg",files);return nil`, `package assets;import "io/fs";func Views()(fs.FS,error){files,err:=fs.Sub(Files,"views");if err!=nil{return nil,err};return files,nil}`, "pkg::page", "assets/views/page.html", true},
		{"registrar helper receives filesystem", `files,_:=fs.Sub(assets.Files,"views");assets.RegisterViews(r,files);return nil`, `package assets;import("io/fs";"go.laravel.com");func RegisterViews(r *laravel.Registrar,files fs.FS){r.Views("pkg",files)}`, "pkg::page", "assets/views/page.html", true},
		{"generic filesystem helper", `files,_:=fs.Sub(assets.Files,"views");r.Views("pkg",assets.Identity[fs.FS](files));return nil`, `package assets;import "io/fs";func Identity[T fs.FS](files T)fs.FS{return files}`, "pkg::page", "assets/views/page.html", true},
		{"compound namespace", `name:="p";name+="kg";files,_:=fs.Sub(assets.Files,"views");r.Views(name,files);return nil`, "", "pkg::page", "assets/views/page.html", true},
		{"direct filesystem", `r.Views("pkg",assets.Files);return nil`, "", "pkg::views.page", "assets/views/page.html", true},
		{"sub of sub", `top,_:=fs.Sub(assets.Files,"views");sub,_:=fs.Sub(top,"nested");r.Views("pkg",sub);return nil`, "", "pkg::child", "assets/views/nested/child.html", true},
		{"conditional different filesystems", `files,_:=fs.Sub(assets.Files,"views");if choose{files,_=fs.Sub(assets.Files,"other")};r.Views("pkg",files);return nil`, "", "pkg::page", "", false},
		{"conditional equal filesystems", `var files fs.FS;if choose{files,_=fs.Sub(assets.Files,"views")}else{files,_=fs.Sub(assets.Files,"views")};r.Views("pkg",files);return nil`, "", "pkg::page", "assets/views/page.html", true},
		{"mutable package filesystem", `files,_:=fs.Sub(assets.Files,"views");r.Views("pkg",files);return nil`, `package assets;import "embed";func Change(){Files=embed.FS{}}`, "pkg::page", "", false},
		{"invalid sub path", `files,_:=fs.Sub(assets.Files,"../views");r.Views("pkg",files);return nil`, "", "pkg::page", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := map[string]string{"assets/embed.go": embedSource, "assets/views/page.html": "hello", "assets/other/page.html": "other", "assets/views/nested/child.html": "child",
				"package.go": `package app
import("io/fs";"go.laravel.com";"app/assets";"go.laravel.com/web")
type Package struct{}
func(*Package)Register(r *laravel.Registrar)error{choose:=unknown();` + test.registration + `}
func Show()*web.Response{return web.View("` + test.view + `",nil)}`}
			if test.extra != "" {
				files["assets/helpers.go"] = test.extra
			}
			root := effectsProject(t, files)
			scan, err := Scan(context.Background(), root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			n := effectsFind(t, scan, "view::"+test.view)
			if n.Data["exists"] != test.known || n.Data["file"] != test.path {
				t.Fatalf("filesystem evidence=%v", n.Data)
			}
		})
	}
}

func TestNamespaceViewsSamePackageAcrossFilesAndShadowing(t *testing.T) {
	for _, body := range []struct {
		name, code string
		known      bool
	}{
		{"cross-file declaration", `files,_:=fs.Sub(views,"views");r.Views("pkg",files)`, true},
		{"nested shadow leaves outer binding", `files,_:=fs.Sub(views,"views");{files:=unknown();_ = files};r.Views("pkg",files)`, true},
		{"shadowed filesystem", `views:=unknown();files,_:=fs.Sub(views,"views");r.Views("pkg",files)`, false},
		{"shadowed fs import", `fs:=fake{};files,_:=fs.Sub(views,"views");r.Views("pkg",files)`, false},
		{"shadowed registrar", `{r:=fake{};files,_:=fs.Sub(views,"views");r.Views("pkg",files)}`, false},
	} {
		t.Run(body.name, func(t *testing.T) {
			root := effectsProject(t, map[string]string{
				"quotes/embed.go": `package quotes;import "embed"
//go:embed views
var views embed.FS`,
				"quotes/register.go":     `package quotes;import("io/fs";"go.laravel.com");type Quotes struct{};func(*Quotes)Register(r *laravel.Registrar)error{` + body.code + `;return nil}`,
				"quotes/views/page.html": "hello",
				"handlers.go":            `package app;import "go.laravel.com/web";func Show()*web.Response{return web.View("pkg::page",nil)}`,
			})
			s, err := Scan(context.Background(), root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			node := effectsFind(t, s, "view::pkg::page")
			if node.Data["exists"] != body.known {
				t.Fatalf("namespace=%v", node.Data)
			}
		})
	}
}

func TestEmbeddedHiddenTemplateInputsMatchGoEmbed(t *testing.T) {
	for _, pattern := range []string{"views", "all:views", "views/.parts/*.html"} {
		t.Run(pattern, func(t *testing.T) {
			root := effectsProject(t, map[string]string{
				"quotes/embed.go": `package quotes;import "embed"
//go:embed ` + pattern + `
var views embed.FS`,
				"quotes/register.go":              `package quotes;import("io/fs";"go.laravel.com");func Register(r *laravel.Registrar){files,_:=fs.Sub(views,"views");r.Views("pkg",files)}`,
				"quotes/views/.parts/footer.html": "hidden footer", "quotes/views/page.html": "visible",
				"handlers.go": `package app;import "go.laravel.com/web";func Show()*web.Response{return web.View("pkg::.parts.footer",nil)}`,
			})
			scan, err := Scan(context.Background(), root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			node := effectsFind(t, scan, "view::pkg::.parts.footer")
			want := pattern != "views"
			if node.Data["exists"] != want {
				t.Fatalf("%s => %v", pattern, node.Data)
			}
			_, captured := scan.Sources["quotes/views/.parts/footer.html"]
			if captured != want {
				t.Fatalf("hidden source captured=%v want=%v", captured, want)
			}
		})
	}
}

func TestRealFixtureCrossFileEmbeddedNamespace(t *testing.T) {
	scan, err := Scan(context.Background(), "../fixtures/laravel", Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ name, file string }{{"probe::greeting", "packages/viewprobe/views/greeting.html"}, {"probe::.parts.footer", "packages/viewprobe/views/.parts/footer.html"}} {
		node := effectsFind(t, scan, "view::"+item.name)
		if node.Data["exists"] != true || node.Data["file"] != item.file {
			t.Fatalf("native runtime template mismatch: %v", node.Data)
		}
	}
	found := false
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "view::probe::greeting" && edge.Target == "view::probe::.parts.footer" && edge.Type == "view-include" {
			found = true
		}
	}
	if !found {
		t.Fatal("hidden embedded template dependency missing")
	}
}

func TestApplicationViewsFollowExplicitEmbeddedFilesystem(t *testing.T) {
	for _, view := range []string{"page", "unembedded"} {
		t.Run(view, func(t *testing.T) {
			root := effectsProject(t, map[string]string{
				"assets/embed.go": `package assets;import "embed"
//go:embed templates/page.html
var Files embed.FS`,
				"assets/views.go":            `package assets;import "io/fs";func Views()fs.FS{files,err:=fs.Sub(Files,"templates");if err!=nil{panic(err)};return files}`,
				"assets/templates/page.html": "actual embedded page", "assets/templates/unembedded.html": "not included",
				"resources/views/page.html": "wrong conventional page", "resources/views/unembedded.html": "must not invent this view",
				"bootstrap.go": `package app;import("app/assets";"go.laravel.com");func Options()laravel.Options{return laravel.Options{Views:assets.Views()}}`,
				"handlers.go":  `package app;import "go.laravel.com/web";func Show()*web.Response{return web.View("` + view + `",nil)}`,
			})
			scan, err := Scan(context.Background(), root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			node := effectsFind(t, scan, "view::"+view)
			if node.Data["exists"] != (view == "page") {
				t.Fatalf("explicit Views evidence=%v", node.Data)
			}
			if view == "page" && node.Data["file"] != "assets/templates/page.html" {
				t.Fatal(node.Data)
			}
		})
	}
}

func TestApplicationViewsResolveLexicalFilesystemValues(t *testing.T) {
	for _, test := range []struct {
		name, options string
		known         bool
	}{
		{"local sub", `func Options()laravel.Options{files,_:=fs.Sub(Files,"templates");return laravel.Options{Views:files}}`, true},
		{"argument literal", `func New(){files,_:=fs.Sub(Files,"templates");laravel.New(laravel.Options{Views:files})}`, true},
		{"local aliases", `func Options()laravel.Options{files,_:=fs.Sub(Files,"templates");alias:=files;{files:=unknown();_ = files};return laravel.Options{Views:alias}}`, true},
		{"shadowed local", `func Options()laravel.Options{files,_:=fs.Sub(Files,"templates");{files:=unknown();return laravel.Options{Views:files}}}`, false},
		{"conditional filesystems", `func Options()laravel.Options{files,_:=fs.Sub(Files,"templates");if unknown(){files,_=fs.Sub(Files,"other")};return laravel.Options{Views:files}}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := effectsProject(t, map[string]string{
				"assets/embed.go": `package assets;import "embed"
//go:embed templates other
var Files embed.FS`,
				"assets/options.go":          `package assets;import("io/fs";"go.laravel.com");` + test.options,
				"assets/templates/page.html": "actual", "assets/other/page.html": "other",
				"resources/views/page.html": "incorrect default",
				"handler.go":                `package app;import "go.laravel.com/web";func Page()*web.Response{return web.View("page",nil)}`,
			})
			scan, err := Scan(context.Background(), root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			node := effectsFind(t, scan, "view::page")
			if node.Data["exists"] != test.known {
				t.Fatalf("view=%v", node.Data)
			}
			if test.known && node.Data["file"] != "assets/templates/page.html" {
				t.Fatalf("view=%v", node.Data)
			}
		})
	}
}

func TestEmbeddedViewsRecognizeExactTypeAliases(t *testing.T) {
	for _, test := range []struct {
		name, declaration string
		known             bool
	}{
		{"local alias", "type Filesystem = embed.FS;var files Filesystem", true},
		{"imported alias with declared package name", "var files filesystem.Filesystem", true},
		{"defined type is not an alias", "type Filesystem embed.FS;var files Filesystem", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			// Directives attach to the variable, not the alias declaration.
			declaration := test.declaration
			index := strings.Index(declaration, "var files")
			declaration = declaration[:index] + "\n//go:embed all:views\n" + declaration[index:]
			root := effectsProject(t, map[string]string{
				"types/types.go":                `package filesystem;import "embed";type Filesystem=embed.FS`,
				"assets/embed.go":               `package assets;import("embed";"app/types");` + declaration,
				"assets/register.go":            `package assets;import("io/fs";"go.laravel.com");func Register(r *laravel.Registrar){views,_:=fs.Sub(files,"views");r.Views("pkg",views)}`,
				"assets/views/.parts/page.html": "alias template",
				"handler.go":                    `package app;import "go.laravel.com/web";func Page()*web.Response{return web.View("pkg::.parts.page",nil)}`,
			})
			scan, err := Scan(context.Background(), root, Options{})
			if err != nil {
				t.Fatal(err)
			}
			node := effectsFind(t, scan, "view::pkg::.parts.page")
			if node.Data["exists"] != test.known {
				t.Fatalf("alias view=%v", node.Data)
			}
			_, captured := scan.Sources["assets/views/.parts/page.html"]
			if captured != test.known {
				t.Fatalf("alias input=%v", captured)
			}
		})
	}
}
