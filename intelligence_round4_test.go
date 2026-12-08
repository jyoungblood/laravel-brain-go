package brain

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestContextReportsMandatoryMetadataBudgetOverflow(t *testing.T) {
	graph := Graph{Meta: map[string]any{"project": "budget", "packages": []map[string]any{
		{"ecosystem": "go", "name": "example.test/backend", "version": "v1"},
		{"ecosystem": "npm", "name": "@example/frontend", "version": "v1"},
	}}, Nodes: []Node{{ID: "main", Type: "service", Label: "Main", Data: map[string]any{}}}}
	scan := BuildScan(graph, nil, nil)
	for budget := 1; budget <= 200; budget++ {
		result, err := Context(scan, "", "", budget)
		if err != nil {
			t.Fatal(err)
		}
		markdown := result["markdown"].(string)
		if len(markdown) > budget*4 && result["structuralBudgetExceeded"] != true {
			t.Fatalf("budget %d exports %d bytes without overflow flag", budget, len(markdown))
		}
	}
}

func TestContextKeepsMarkdownFencesInsideGoSource(t *testing.T) {
	source := "package app\n/*\n```\n# Still source\n`````\n*/\n"
	if _, err := parser.ParseFile(token.NewFileSet(), "main.go", source, 0); err != nil {
		t.Fatal(err)
	}
	scan := BuildScan(Graph{Nodes: []Node{{ID: "main", Type: "service", Label: "Main", Data: map[string]any{"file": "main.go"}}}}, map[string]string{"main.go": source}, nil)
	result, err := Context(scan, "main", "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(result["markdown"].(string), "\n")
	start, width := -1, 0
	for i, line := range lines {
		if strings.HasSuffix(line, "go") && strings.Trim(strings.TrimSuffix(line, "go"), "`") == "" {
			start, width = i+1, len(line)-2
			break
		}
	}
	if start < 0 || width < 3 {
		t.Fatal("missing source code fence")
	}
	for i := start; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if len(line) >= width && strings.Trim(line, "`") == "" {
			if got := strings.Join(lines[start:i], "\n"); got != source {
				t.Fatalf("source fence closed early: %q", got)
			}
			return
		}
	}
	t.Fatal("source code fence never closes")
}
