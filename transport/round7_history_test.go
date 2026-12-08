package transport

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestHistoryRemainsAvailableForDeletedSnapshotSource(t *testing.T) {
	root := gitRepo(t)
	content := "package main\nfunc Index() {}\n"
	commit(t, root, "main.go", content, "initial")
	e, err := NewEngine(root, "", func(context.Context) (*brain.Scan, error) { return sampleScan(root), nil })
	if err != nil {
		t.Fatal(err)
	}
	e.DisableChurn = true
	if _, err := e.Refresh(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "main.go")); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "--", "main.go")
	runGit(t, root, "commit", "-q", "-m", "delete")
	response := request(t, e.Handler("localhost:5175"), "GET", "api/file-history?path=main.go", "", nil)
	if response.Code != 200 {
		t.Fatalf("deleted source history status=%d: %s", response.Code, response.Body.String())
	}
	history := decode(t, response)["history"].(map[string]any)
	if history["subject"] != "delete" || history["oldContent"] != content || history["newContent"] != nil {
		t.Fatalf("deletion history=%v", history)
	}
	result, err := e.Tool(context.Background(), "brain_get_file_history", map[string]any{"nodeId": "fn::app/orders.Index"})
	if err != nil || result.(map[string]any)["history"] == nil {
		t.Fatalf("MCP history=%v err=%v", result, err)
	}
	if w := request(t, e.Handler("localhost:5175"), "GET", "api/file-history?path=unselected.go", "", nil); w.Code != 400 {
		t.Fatal("unselected history accepted", w.Code)
	}
	writeTestFile(t, root, "unselected.go", "package main")
	if err := os.Symlink("unselected.go", filepath.Join(root, "main.go")); err != nil {
		t.Fatal(err)
	}
	if w := request(t, e.Handler("localhost:5175"), "GET", "api/file-history?path=main.go", "", nil); w.Code != 400 {
		t.Fatal("replacement symlink accepted", w.Code)
	}

}
