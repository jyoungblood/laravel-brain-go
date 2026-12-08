package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRound3CLIExistingSnapshotTracksContentAndConfiguration(t *testing.T) {
	root := cliProject(t)
	if err := os.Mkdir(filepath.Join(root, "extra"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "extra", "work.go"), []byte("package extra;func Work(){}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"scan", "--project", root, "--exclude", "extra"},
		{"scan", "--project", root, "--exclude", "extra", "--full"},
	} {
		if _, _, err := invoke(t, args...); err != nil {
			t.Fatal(err)
		}
	}
	out, _, err := invoke(t, "status", "--project", root)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal([]byte(out), &manifest); err != nil {
		t.Fatal(err)
	}
	for _, raw := range manifest["tabs"].([]any) {
		if raw.(map[string]any)["changeStatus"] != "unchanged" {
			t.Fatal("CLI restart invented tab changes for identical source")
		}
	}
	graph := filepath.Join(root, "graph.json")
	if _, _, err := invoke(t, "scan", "--project", root, "--output", graph); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(graph)
	if err != nil {
		t.Fatal(err)
	}
	var exported struct{ Nodes []struct{ ID string } }
	if err := json.Unmarshal(data, &exported); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, node := range exported.Nodes {
		found = found || node.ID == "fn::app/extra.Work"
	}
	if !found {
		t.Fatal("changed exclude configuration reused an incompatible saved scan")
	}
}
