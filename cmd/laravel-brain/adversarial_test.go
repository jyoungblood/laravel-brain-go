package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type failingOutput struct{}

func (failingOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestCLIVersionReportsOutputFailure(t *testing.T) {
	err := run(context.Background(), []string{"--version"}, strings.NewReader(""), failingOutput{}, io.Discard)
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("version suppressed output failure: %v", err)
	}
}
func TestCLIMCPFailedRescanPreservesSavedSnapshotAndServesGraph(t *testing.T) {
	root := cliProject(t)
	if _, _, err := invoke(t, "scan", "--project", root); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(root, ".brain", "snapshot.json")
	before, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "main.go"), []byte("package main;func ("), 0600); err != nil {
		t.Fatal(err)
	}
	var output, diagnostics bytes.Buffer
	input := strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"brain_rescan\"}}\n{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/call\",\"params\":{\"name\":\"brain_get_graph\"}}\n")
	if err = run(context.Background(), []string{"mcp", "--project", root}, input, &output, &diagnostics); err != nil {
		t.Fatal(err)
	}
	var replies []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var reply map[string]any
		if err = json.Unmarshal([]byte(line), &reply); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, reply)
	}
	if len(replies) != 2 || replies[0]["result"].(map[string]any)["isError"] != true || replies[1]["result"].(map[string]any)["isError"] != false {
		t.Fatal(output.String())
	}
	graph := replies[1]["result"].(map[string]any)["structuredContent"].(map[string]any)
	found := false
	for _, value := range graph["nodes"].([]any) {
		found = found || value.(map[string]any)["id"] == "fn::app.main"
	}
	if !found {
		t.Fatal("saved graph lost")
	}
	after, err := os.ReadFile(snapshot)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed rescan modified snapshot", err)
	}
	if diagnostics.Len() != 0 {
		t.Fatalf("MCP diagnostics unexpectedly emitted: %s", &diagnostics)
	}
}
func TestCLIRulesPreflightDoesNotPartiallyWrite(t *testing.T) {
	root := cliProject(t)
	if _, _, err := invoke(t, "scan", "--project", root); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "CODEX.md"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := invoke(t, "generate-rules", "--project", root, "--target", "agents", "--target", "codex", "--force"); err == nil {
		t.Fatal("directory accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("earlier target written", err)
	}
}

func TestCLIServeReportsStartupOutputFailure(t *testing.T) {
	root := cliProject(t)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	err := run(ctx, []string{"serve", "--project", root, "--port", "0"}, strings.NewReader(""), failingOutput{}, io.Discard)
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("server suppressed startup output failure: %v", err)
	}
}
