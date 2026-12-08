package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIDiagnosticsPreserveJSONArtifactStream(t *testing.T) {
	root := cliProject(t)
	out, diagnostics, err := invoke(t, "scan", "--project", root, "--output", filepath.Join(root, "graph.json"))
	if err != nil || out != "" || !strings.Contains(diagnostics, "diagnostics") {
		t.Fatalf("scan stdout=%q stderr=%q error=%v", out, diagnostics, err)
	}
	out, diagnostics, err = invoke(t, "export-context", "--project", root, "--format", "json")
	if err != nil || !json.Valid([]byte(out)) {
		t.Fatalf("artifact corrupted: %q %q %v", out, diagnostics, err)
	}
	out, diagnostics, err = invoke(t, "export-context", "--project", root, "--not-a-real-flag")
	if err == nil || out != "" || diagnostics == "" {
		t.Fatalf("argument diagnostic channel: %q %q %v", out, diagnostics, err)
	}
}
