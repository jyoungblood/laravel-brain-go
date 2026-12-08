package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cliProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module app\n\ngo 1.27\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main(){}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}
func invoke(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, errout bytes.Buffer
	err := run(context.Background(), args, strings.NewReader(""), &out, &errout)
	return out.String(), errout.String(), err
}
func TestCLIHelpVersionAndValidation(t *testing.T) {
	for _, args := range [][]string{{}, {"--help"}, {"--version"}, {"scan", "--help"}, {"serve", "--help"}, {"catalogue", "--help"}} {
		out, errout, err := invoke(t, args...)
		if err != nil || out+errout == "" {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{{"unknown"}, {"scan", "--unknown"}, {"scan", "extra"}, {"catalogue"}} {
		if _, _, err := invoke(t, args...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	root := cliProject(t)
	if _, _, err := invoke(t, "serve", "--project", root, "--port", "65536"); err == nil {
		t.Fatal("invalid port accepted")
	}
}
func TestCLIScanStatusContextRulesAndAliases(t *testing.T) {
	root := cliProject(t)
	out, errout, err := invoke(t, "brain:scan", "--project", root, "--output", filepath.Join(root, "graph.json"))
	if err != nil {
		t.Fatal(err)
	}
	if out != "" || !strings.Contains(errout, "nodes") {
		t.Fatalf("scan channels %q %q", out, errout)
	}
	if _, err = os.Stat(filepath.Join(root, ".brain", "snapshot.json")); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(root, "graph.json")); err != nil {
		t.Fatal(err)
	}
	out, _, err = invoke(t, "status", "--project", root)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err = json.Unmarshal([]byte(out), &manifest); err != nil || manifest["totalNodes"].(float64) < 1 {
		t.Fatalf("manifest %s %v", out, err)
	}
	for _, format := range []string{"markdown", "json"} {
		out, _, err = invoke(t, "brain:export-context", "--project", root, "--format", format)
		if err != nil || out == "" {
			t.Fatalf("context %s %v", format, err)
		}
	}
	if _, _, err = invoke(t, "export-context", "--project", root, "--format", "xml"); err == nil {
		t.Fatal("invalid context format")
	}
	if _, _, err = invoke(t, "export-context", "--project", root, "--budget", "0"); err == nil {
		t.Fatal("invalid budget")
	}
	out, _, err = invoke(t, "brain:generate-rules", "--project", root, "--target", "agents", "--dry-run")
	if err != nil || !strings.Contains(out, "AGENTS.md") {
		t.Fatalf("dry rules %s %v", out, err)
	}
	if _, err = os.Stat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("dry rules wrote file")
	}
	if _, _, err = invoke(t, "generate-rules", "--project", root, "--target", "agents"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = invoke(t, "generate-rules", "--project", root, "--target", "agents"); err == nil {
		t.Fatal("rules silently overwritten")
	}
	if _, _, err = invoke(t, "generate-rules", "--project", root, "--target", "agents", "--force"); err != nil {
		t.Fatal(err)
	}
}
func TestCLIMCPChannelsAndExplicitSecurityReport(t *testing.T) {
	root := cliProject(t)
	if err := os.WriteFile(filepath.Join(root, "security.json"), []byte(`{"findings":[{"file":"main.go","line":2,"ruleId":"TEST","message":"external finding","severity":"low"}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := invoke(t, "scan", "--project", root, "--security-report", "security.json"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".brain", "snapshot.json"))
	if err != nil || !bytes.Contains(data, []byte("external finding")) {
		t.Fatal("report missing")
	}
	var out, errout bytes.Buffer
	input := strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\"}}\n{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/call\",\"params\":{\"name\":\"brain_rescan\"}}\n")
	if err = run(context.Background(), []string{"mcp", "--project", root, "--security-report", "security.json"}, input, &out, &errout); err != nil {
		t.Fatal(err)
	}
	if len(strings.Split(strings.TrimSpace(out.String()), "\n")) != 2 || errout.Len() != 0 {
		t.Fatalf("MCP stdout polluted %s %s", out.String(), errout.String())
	}
	data, _ = os.ReadFile(filepath.Join(root, ".brain", "snapshot.json"))
	if !bytes.Contains(data, []byte("external finding")) {
		t.Fatal("MCP dropped config")
	}
}
func TestCLIRequiresExplicitDatabaseEnvironment(t *testing.T) {
	root := cliProject(t)
	t.Setenv("BRAIN_TEST_DATABASE_UNSET", "")
	for _, command := range []string{"scan", "catalogue"} {
		if _, _, err := invoke(t, command, "--project", root, "--database-driver", "sqlite", "--database-env", "BRAIN_TEST_DATABASE_UNSET"); err == nil || !strings.Contains(err.Error(), "unset") {
			t.Fatalf("%s: %v", command, err)
		}
	}
}

func TestCLIEffectConfigurationInvalidatesSnapshot(t *testing.T) {
	root := cliProject(t)
	body := `package main
import("context";"go.laravel.com/cache";h "go.laravel.com/httpclient")
func main(){ctx:=context.Background();cache.Get[int](ctx,"key");h.Get(ctx,"https://test.invalid")}`
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	graph := filepath.Join(root, "graph.json")
	if _, _, err := invoke(t, "scan", "--project", root, "--output", graph); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(graph)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(before, []byte(`"httpCalls"`)) || !bytes.Contains(before, []byte(`"cacheOps"`)) {
		t.Fatal("default effects absent")
	}
	if _, _, err = invoke(t, "scan", "--project", root, "--output", graph, "--no-http-calls", "--no-cache-operations", "--auth-middleware", "app.Guard", "--trusted-route-name", "webhooks.*", "--trusted-route-uri", "/callbacks/*", "--channel-registrar", "app.RegisterChannel", "--dispatch-helper", "app.DispatchJob"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(graph)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(after, []byte(`"httpCalls"`)) || bytes.Contains(after, []byte(`"cacheOps"`)) {
		t.Fatal("changed scanner options reused stale effects")
	}
}

func TestCLISourceAndViewDirectoryConfiguration(t *testing.T) {
	root := cliProject(t)
	for name, body := range map[string]string{"handlers/show.go": `package handlers
import "go.laravel.com/web"
func Show(r *web.Request)*web.Response{return web.View("custom",nil)}`,
		"templates/custom.html": "<h1>custom</h1>"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	graph := filepath.Join(root, "graph.json")
	if _, _, err := invoke(t, "scan", "--project", root, "--output", graph, "--source-dir", "handlers", "--view-dir", "templates"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(graph)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("templates/custom.html")) || bytes.Contains(data, []byte("fn::app.main")) {
		t.Fatalf("source/view options ignored: %s", data)
	}
	if _, _, err := invoke(t, "scan", "--project", root, "--output", graph, "--source-dir", "handlers", "--view-dir", "missing"); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(graph)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("templates/custom.html")) {
		t.Fatal("view-dir configuration reused stale resolved view")
	}
}

func TestCLIContextNodeTakesPrecedenceOverRoute(t *testing.T) {
	root := cliProject(t)
	if _, _, err := invoke(t, "scan", "--project", root); err != nil {
		t.Fatal(err)
	}
	out, _, err := invoke(t, "export-context", "--project", root, "--node", "fn::app.main", "--route", "/missing", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(out), &value); err != nil {
		t.Fatal(err)
	}
	if value["nodeId"] != "fn::app.main" || !strings.Contains(value["markdown"].(string), "func main()") {
		t.Fatal("CLI context did not select requested node")
	}
}
