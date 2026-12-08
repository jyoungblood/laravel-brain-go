package scanner

import (
	"context"
	"testing"
)

func TestNativeMailTemplatesKeepHTMLAndTextRegistriesSeparate(t *testing.T) {
	root := effectsProject(t, map[string]string{
		"mail.go":                      `package app;import("context";"go.laravel.com/mail");func Send(ctx context.Context)error{return mail.Send(ctx,mail.Message{View:"receipt",TextView:"receipt"})}`,
		"resources/views/receipt.html": `<b>{{template "part" .}}</b>`,
		"resources/views/receipt.txt":  `plain {{template "part" .}}`,
		"resources/views/part.html":    "HTML part",
		"resources/views/part.txt":     "text part",
	})
	scan, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		id, file, language string
		text               bool
	}{
		{"view::receipt", "resources/views/receipt.html", "html", false},
		{"view::part", "resources/views/part.html", "html", false},
		{"view::text::receipt", "resources/views/receipt.txt", "text", true},
		{"view::text::part", "resources/views/part.txt", "text", true},
	} {
		node := effectsFind(t, scan, item.id)
		if node.Data["file"] != item.file || node.Data["sourceLanguage"] != item.language || node.Data["textTemplate"] != item.text {
			t.Fatalf("template=%v", node.Data)
		}
	}
	for _, pair := range [][2]string{{"view::receipt", "view::part"}, {"view::text::receipt", "view::text::part"}} {
		found := false
		for _, edge := range scan.Graph.Edges {
			if edge.Source == pair[0] && edge.Target == pair[1] && edge.Type == "view-include" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing separate include %v", pair)
		}
	}
}

func TestNativeMailTextTemplatesRespectEmbedAndNamespaceBoundaries(t *testing.T) {
	root := effectsProject(t, map[string]string{
		"assets/embed.go": `package assets;import "embed"
//go:embed all:templates
var Files embed.FS`,
		"assets/register.go":                 `package assets;import("io/fs";"go.laravel.com");func Register(r *laravel.Registrar){files,_:=fs.Sub(Files,"templates");r.Views("pkg",files)}`,
		"assets/templates/message.txt":       `{{template "pkg::.parts.footer" .}}`,
		"assets/templates/.parts/footer.txt": "hidden text footer",
		"resources/views/htmlOnly.html":      "HTML only",
		"resources/views/textOnly.txt":       "text only",
		"mail.go":                            `package app;import("context";"go.laravel.com/mail";"go.laravel.com/web");func Send(ctx context.Context){mail.Send(ctx,mail.Message{TextView:"pkg::message"});mail.Send(ctx,mail.Message{View:"textOnly",TextView:"htmlOnly"})};func Page()*web.Response{return web.View("textOnly",nil)}`,
	})
	scan, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ id, file string }{
		{"view::text::pkg::message", "assets/templates/message.txt"},
		{"view::text::pkg::.parts.footer", "assets/templates/.parts/footer.txt"},
	} {
		node := effectsFind(t, scan, item.id)
		if node.Data["file"] != item.file || node.Data["exists"] != true {
			t.Fatalf("text template=%v", node.Data)
		}
	}
	for _, id := range []string{"view::textOnly", "view::text::htmlOnly"} {
		if node := effectsFind(t, scan, id); node.Data["exists"] != false {
			t.Fatalf("mixed registries=%v", node.Data)
		}
	}
	if scan.Sources["assets/templates/.parts/footer.txt"] != "hidden text footer" {
		t.Fatal("hidden embedded text input lost")
	}
}
