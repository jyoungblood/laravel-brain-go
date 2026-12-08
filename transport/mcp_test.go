package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func rpc(t *testing.T, e *Engine, method string, params any) map[string]any {
	t.Helper()
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	return e.MCPRequest(context.Background(), b)
}
func TestMCPNegotiationResourcesAndNotifications(t *testing.T) {
	e := testEngine(t)
	for _, version := range append(protocolVersions, "future") {
		reply := rpc(t, e, "initialize", map[string]any{"protocolVersion": version})
		result := reply["result"].(map[string]any)
		expected := version
		if version == "future" {
			expected = protocolVersions[0]
		}
		if result["protocolVersion"] != expected {
			t.Fatal("negotiation failed")
		}
	}
	for _, method := range []string{"ping", "tools/list", "resources/list", "resources/templates/list"} {
		reply := rpc(t, e, method, map[string]any{})
		if reply["result"] == nil {
			t.Fatalf("%s: %v", method, reply)
		}
	}
	listed := rpc(t, e, "tools/list", map[string]any{})["result"].(map[string]any)["tools"].([]map[string]any)
	if len(listed) != 10 {
		t.Fatalf("%d tools", len(listed))
	}
	for _, tool := range listed {
		schema := tool["inputSchema"].(map[string]any)
		if schema["additionalProperties"] != false {
			t.Fatal("loose tool schema")
		}
	}
	for _, uri := range []string{"brain://manifest"} {
		r := rpc(t, e, "resources/read", map[string]any{"uri": uri})
		if r["result"] == nil {
			t.Fatalf("resource: %v", r)
		}
	}
	scan, _ := e.Current()
	for id := range scan.Tabs {
		r := rpc(t, e, "resources/read", map[string]any{"uri": "brain://subgraph/" + id})
		if r["result"] == nil {
			t.Fatalf("tab resource: %v", r)
		}
	}
	for _, frame := range []string{`{"jsonrpc":"2.0","method":"notifications/initialized"}`, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7}}`} {
		if r := e.MCPRequest(context.Background(), []byte(frame)); r != nil {
			t.Fatal("notification got response")
		}
	}
}
func TestMCPValidationAndErrors(t *testing.T) {
	e := testEngine(t)
	cases := []struct {
		frame string
		code  int
	}{{`{`, -32700}, {`{} {}`, -32700}, {`[]`, -32600}, {`null`, -32600}, {`{"jsonrpc":"1.0","id":1,"method":"ping"}`, -32600}, {`{"jsonrpc":"2.0","id":{},"method":"ping"}`, -32600}, {`{"jsonrpc":"2.0","id":1,"method":"ping","params":[]}`, -32602}, {`{"jsonrpc":"2.0","id":1,"method":"missing"}`, -32601}}
	for _, c := range cases {
		r := e.MCPRequest(context.Background(), []byte(c.frame))
		if r["error"].(map[string]any)["code"] != c.code {
			t.Fatalf("%s: %v", c.frame, r)
		}
	}
	for _, params := range []map[string]any{{"name": "missing"}, {"name": "brain_find_usages", "arguments": map[string]any{}}, {"name": "brain_get_graph", "arguments": map[string]any{"nodeTypes": []any{2}}}, {"name": "brain_get_context", "arguments": map[string]any{"budget": -1}}, {"name": "brain_get_context", "arguments": map[string]any{"budget": 1.5}}, {"name": "brain_get_context", "arguments": map[string]any{"budget": 1000001}}, {"name": "brain_get_context", "arguments": map[string]any{"format": "xml"}}, {"name": "brain_get_agent_rules", "arguments": map[string]any{"target": "unknown"}}, {"name": "brain_get_graph", "arguments": map[string]any{"surprise": true}}, {"name": "brain_get_graph", "arguments": []any{}}} {
		reply := rpc(t, e, "tools/call", params)
		if reply["error"] == nil {
			t.Fatalf("invalid arguments accepted: %v", params)
		}
	}
	reply := rpc(t, e, "tools/call", map[string]any{"name": "brain_find_usages", "arguments": map[string]any{"nodeId": "missing"}})
	if reply["result"].(map[string]any)["isError"] != true {
		t.Fatal("tool failure not isError")
	}
	if reply = rpc(t, e, "resources/read", map[string]any{"uri": "brain://missing"}); reply["error"].(map[string]any)["code"] != -32002 {
		t.Fatal("resource miss contract")
	}
}
func TestMCPAllToolsAndSharedScan(t *testing.T) {
	e := testEngine(t)
	s, _ := e.Current()
	tab := ""
	for id := range s.Tabs {
		tab = id
		break
	}
	tests := map[string]map[string]any{"brain_get_manifest": {}, "brain_get_context": {"route": "/orders"}, "brain_find_usages": {"nodeId": "fn::app/orders.Index"}, "brain_get_route_security": {}, "brain_get_subgraph": {"tabId": tab}, "brain_get_graph": {"nodeTypes": []any{"route"}}, "brain_get_agent_rules": {"target": "agents"}, "brain_get_file_history": {"nodeId": "fn::app/orders.Index"}, "brain_get_riskiest_files": {"limit": 1}, "brain_rescan": {}}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			response := rpc(t, e, "tools/call", map[string]any{"name": name, "arguments": args})
			result, ok := response["result"].(map[string]any)
			if !ok || result["isError"] != false {
				t.Fatalf("%v", response)
			}
			content := result["content"].([]any)
			if len(content) != 1 || content[0].(map[string]any)["type"] != "text" {
				t.Fatal("bad content block")
			}
		})
	}
	result, err := e.Tool(context.Background(), "brain_get_graph", map[string]any{"type": "route"})
	if err != nil {
		t.Fatal(err)
	}
	g := result.(brain.Graph)
	if len(g.Nodes) != 2 || len(g.Edges) != 0 {
		t.Fatal("filtered graph retains dangling edges")
	}
	e.Scan = func(context.Context) (*brain.Scan, error) {
		fresh := sampleScan(e.Project)
		fresh.Manifest["project"] = "rescanned"
		return fresh, nil
	}
	if _, err = e.Tool(context.Background(), "brain_rescan", nil); err != nil {
		t.Fatal(err)
	}
	fresh, _ := e.Current()
	saved, _ := Load(e.SnapshotPath, e.Project)
	if fresh.Manifest["project"] != "rescanned" || saved.Manifest["project"] != "rescanned" {
		t.Fatal("MCP rescan did not publish shared snapshot")
	}
}
func TestRouteSecurityFilters(t *testing.T) {
	e := testEngine(t)
	cases := []struct {
		name  string
		args  map[string]any
		count int
		uri   string
	}{{"all", nil, 2, ""}, {"exposure", map[string]any{"exposure": "authed"}, 1, "/health"}, {"risk", map[string]any{"riskLevel": "high"}, 1, "/orders"}, {"uri", map[string]any{"uriContains": "orders"}, 1, "/orders"}, {"and", map[string]any{"exposure": "public", "riskLevel": "high", "uriContains": "orders"}, 1, "/orders"}, {"and no match", map[string]any{"exposure": "authed", "riskLevel": "high"}, 0, ""}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			result, err := e.Tool(context.Background(), "brain_get_route_security", c.args)
			if err != nil {
				t.Fatal(err)
			}
			m := result.(map[string]any)
			routes := m["routes"].([]map[string]any)
			if m["count"] != c.count || len(routes) != c.count {
				t.Fatalf("%v", m)
			}
			if c.uri != "" && routes[0]["uri"] != c.uri {
				t.Fatal("wrong route")
			}
			if c.name == "risk" && len(routes[0]["issues"].([]any)) != 1 {
				t.Fatal("issues omitted")
			}
		})
	}
	e.mu.Lock()
	e.current.Graph.Nodes = []brain.Node{{ID: "legacy", Type: "route", Data: map[string]any{"uri": "/legacy"}}, {ID: "service", Type: "service", Data: map[string]any{}}}
	e.mu.Unlock()
	result, _ := e.Tool(context.Background(), "brain_get_route_security", nil)
	rows := result.(map[string]any)["routes"].([]map[string]any)
	if len(rows) != 1 || rows[0]["exposure"] != "unknown" || rows[0]["riskLevel"] != "none" || len(rows[0]["issues"].([]any)) != 0 {
		t.Fatalf("legacy defaults: %v", rows)
	}
	e.mu.Lock()
	e.current.Graph.Nodes = []brain.Node{}
	e.mu.Unlock()
	result, _ = e.Tool(context.Background(), "brain_get_route_security", nil)
	if len(result.(map[string]any)["routes"].([]map[string]any)) != 0 {
		t.Fatal("empty graph not empty")
	}
}
func TestHistoryToolMissingNodesAndRiskLimits(t *testing.T) {
	e := testEngine(t)
	for _, id := range []string{"missing", "no-file", "no-data"} {
		e.mu.Lock()
		e.current.Graph.Nodes = append(e.current.Graph.Nodes, brain.Node{ID: "no-file", Type: "service", Data: map[string]any{}}, brain.Node{ID: "no-data", Type: "service"})
		e.mu.Unlock()
		if _, err := e.Tool(context.Background(), "brain_get_file_history", map[string]any{"nodeId": id}); err == nil {
			t.Fatalf("accepted %s", id)
		}
	}
	e.mu.Lock()
	e.current.Graph.Nodes = []brain.Node{}
	e.mu.Unlock()
	if _, err := e.Tool(context.Background(), "brain_get_file_history", map[string]any{"nodeId": "anything"}); err == nil {
		t.Fatal("empty graph resolved a source file")
	}
	e.mu.Lock()
	e.current.Manifest["riskiestFiles"] = []any{map[string]any{"file": "a.go", "riskScore": 90}, map[string]any{"file": "b.go", "riskScore": 20}}
	e.mu.Unlock()
	result, err := e.Tool(context.Background(), "brain_get_riskiest_files", map[string]any{"limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	m := result.(map[string]any)
	if m["count"] != 1 || m["files"].([]any)[0].(map[string]any)["file"] != "a.go" {
		t.Fatal("risk limit")
	}
	for _, bad := range []any{nil, "not-array"} {
		e.mu.Lock()
		e.current.Manifest["riskiestFiles"] = bad
		e.mu.Unlock()
		result, err = e.Tool(context.Background(), "brain_get_riskiest_files", nil)
		if err != nil || result.(map[string]any)["count"] != 0 {
			t.Fatalf("missing risk: %v %v", result, err)
		}
	}
}
func TestMCPStdioFrames(t *testing.T) {
	e := testEngine(t)
	input := strings.NewReader("{bad}\n{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\n{\"jsonrpc\":\"2.0\",\"id\":\"abc\",\"method\":\"ping\"}\n")
	var output bytes.Buffer
	if err := e.ServeStdio(context.Background(), input, &output); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("unexpected output %s", output.String())
	}
	var response map[string]any
	_ = json.Unmarshal([]byte(lines[1]), &response)
	if response["id"] != "abc" {
		t.Fatal("ID not preserved")
	}
	if err := e.ServeStdio(context.Background(), strings.NewReader(strings.Repeat("x", MaxRequestBytes+2)), &bytes.Buffer{}); err == nil {
		t.Fatal("unbounded frame accepted")
	}
}
func TestMCPHTTPProtocol(t *testing.T) {
	e := testEngine(t)
	h := e.Handler("localhost:5175")
	for _, c := range []struct {
		method, body, contentType, version string
		status                             int
	}{{"GET", "", "", "", 405}, {"POST", "{}", "text/plain", "", 415}, {"POST", "{}", "application/json", "future", 400}, {"POST", "{", "application/json", "", 400}, {"POST", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, "application/json", "", 202}, {"POST", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "application/json", "2025-06-18", 200}} {
		t.Run(fmt.Sprintf("%s-%d", c.method, c.status), func(t *testing.T) {
			w := request(t, h, c.method, "mcp", c.body, map[string]string{"Content-Type": c.contentType, "MCP-Protocol-Version": c.version})
			if w.Code != c.status {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
	if w := request(t, h, "POST", "mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.test"}); w.Code != 403 {
		t.Fatal("MCP cross-origin accepted")
	}
}

func TestMCPStdioCancellationClosesBlockedInput(t *testing.T) {
	e := testEngine(t)
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.ServeStdio(ctx, reader, &bytes.Buffer{}) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked stdio did not cancel")
	}
}
