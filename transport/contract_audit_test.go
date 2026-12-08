package transport

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestRealScannerContextNodePrecedenceAcrossHTTPAndMCP(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{
		"work.go":  "package app;func Work()int{return 17}",
		"other.go": "package app;func Unrelated()int{return 29}",
	}, scanner.Options{})
	h := e.Handler("localhost:5175")
	response := request(t, h, "GET", "api/context?nodeId=fn::app.Work&route=/missing&format=json", "", nil)
	if response.Code != 200 {
		t.Fatalf("context=%d %s", response.Code, response.Body.String())
	}
	check := func(value map[string]any) {
		t.Helper()
		if value["nodeId"] != "fn::app.Work" || len(value["nodes"].([]any)) != 1 {
			t.Fatalf("incorrect focal selection: %#v", value)
		}
		markdown := value["markdown"].(string)
		if !strings.Contains(markdown, "return 17") || strings.Contains(markdown, "return 29") {
			t.Fatal("context source did not match focal node")
		}
	}
	check(decode(t, response))
	reply := rpc(t, e, "tools/call", map[string]any{"name": "brain_get_context", "arguments": map[string]any{"nodeId": "fn::app.Work", "route": "/missing", "format": "json"}})
	result, ok := reply["result"].(map[string]any)
	if !ok || result["isError"] != false {
		t.Fatalf("MCP context failed: %#v", reply)
	}
	content := result["content"].([]any)[0].(map[string]any)["text"].(string)
	var value map[string]any
	if err := json.Unmarshal([]byte(content), &value); err != nil {
		t.Fatal(err)
	}
	check(value)
}

func TestRealScannerHTTPMissingSelectionsMatchAPIContract(t *testing.T) {
	e := nativeSurfaceEngine(t, map[string]string{"main.go": "package app;type Service struct{};func(Service)Run(){}"}, scanner.Options{})
	h := e.Handler("localhost:5175")
	for _, test := range []struct {
		path string
		want int
	}{
		{"api/usages", 422},
		{"api/usages?nodeId=missing", 404},
		{"api/method-flow", 422},
		{"api/method-flow?fqcn=app.Service", 422},
		{"api/method-flow?method=Run", 422},
		{"api/method-flow?fqcn=app.Service&method=Absent", 404},
	} {
		response := request(t, h, "GET", test.path, "", nil)
		if response.Code != test.want {
			t.Errorf("%s status=%d want %d; %s", test.path, response.Code, test.want, response.Body.String())
		}
	}
}

func TestRealScannerHistoryResolvesNodeAcrossHTTPAndMCP(t *testing.T) {
	const before = "package app;func Work()int{return 1}"
	const after = "package app;func Work()int{return 2}"
	e := nativeSurfaceEngine(t, map[string]string{"main.go": "package app;func Unrelated(){}", "work.go": before}, scanner.Options{})
	runGit(t, e.Project, "init", "-q", "-b", "main")
	runGit(t, e.Project, "config", "user.name", "Test User")
	runGit(t, e.Project, "config", "user.email", "test@example.com")
	runGit(t, e.Project, "config", "commit.gpgsign", "false")
	commit(t, e.Project, "main.go", "package app;func Unrelated(){}", "Unrelated source")
	commit(t, e.Project, "work.go", before, "Add work")
	commit(t, e.Project, "work.go", after, "Change work")
	if _, err := e.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	scan, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	node := scan.Graph.Node("fn::app.Work")
	if node == nil {
		t.Fatal("real function missing")
	}
	h := e.Handler("localhost:5175")
	path := stringValue(node.Data["file"])
	response := request(t, h, "GET", "api/file-history?path="+url.QueryEscape(path), "", nil)
	if response.Code != 200 {
		t.Fatalf("history=%d %s", response.Code, response.Body.String())
	}
	httpHistory := decode(t, response)["history"].(map[string]any)
	reply := rpc(t, e, "tools/call", map[string]any{"name": "brain_get_file_history", "arguments": map[string]any{"nodeId": node.ID}})
	result, ok := reply["result"].(map[string]any)
	if !ok || result["isError"] != false {
		t.Fatalf("MCP history failed: %#v", reply)
	}
	mcpHistory := result["structuredContent"].(map[string]any)["history"].(map[string]any)
	for _, history := range []map[string]any{httpHistory, mcpHistory} {
		if history["subject"] != "Change work" || history["authorName"] != "Test User" || history["oldContent"] != before || history["newContent"] != after || history["hash"] != httpHistory["hash"] {
			t.Fatalf("node resolved incorrect file/history: %#v", history)
		}
	}
	response = request(t, h, "GET", "api/source?path="+url.QueryEscape(path), "", nil)
	if response.Code != 200 || decode(t, response)["content"] != after {
		t.Fatal("source and committed history disagree")
	}
}
