package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	brain "github.com/jyoungblood/laravel-brain-go"
)

const Version = "0.1.0"
const MaxRequestBytes = 1 << 20

var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

type toolSpec struct {
	name, description string
	keys, required    []string
}

var toolSpecs = []toolSpec{
	{"brain_get_manifest", "Get route and architecture tabs", nil, nil},
	{"brain_get_context", "Get focused architecture context", []string{"nodeId", "route", "budget", "format"}, nil},
	{"brain_find_usages", "Find direct callers grouped by file", []string{"nodeId"}, []string{"nodeId"}},
	{"brain_get_route_security", "Get declared route security", []string{"exposure", "riskLevel", "uriContains"}, nil},
	{"brain_get_subgraph", "Get a tab by id", []string{"tabId"}, []string{"tabId"}},
	{"brain_get_graph", "Get graph nodes and edges", []string{"nodeTypes", "type"}, nil},
	{"brain_get_agent_rules", "Preview agent rules without writing", []string{"target"}, []string{"target"}},
	{"brain_get_file_history", "Get Git history for a scanned node", []string{"nodeId"}, []string{"nodeId"}},
	{"brain_get_riskiest_files", "Get churn × complexity ranking", []string{"limit"}, nil},
	{"brain_rescan", "Rescan Go source and persist a fresh snapshot", nil, nil},
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
func definition(spec toolSpec) map[string]any {
	props := map[string]any{}
	for _, key := range spec.keys {
		property := map[string]any{"type": "string"}
		switch key {
		case "budget", "limit":
			property = map[string]any{"type": "integer", "minimum": 1, "maximum": 1000000}
		case "nodeTypes":
			property = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
		case "format":
			property["enum"] = []string{"markdown", "json"}
			property["default"] = "markdown"
		case "target":
			targets := []string{}
			for _, t := range ruleTargets {
				targets = append(targets, t.Name)
			}
			property["enum"] = targets
		}
		props[key] = property
	}
	required := spec.required
	if required == nil {
		required = []string{}
	}
	return map[string]any{"name": spec.name, "description": spec.description, "inputSchema": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}, "annotations": map[string]any{"readOnlyHint": spec.name != "brain_rescan", "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}}
}
func validArguments(spec toolSpec, args map[string]any) bool {
	for _, key := range spec.required {
		if _, ok := args[key]; !ok {
			return false
		}
	}
	for key, value := range args {
		if !contains(spec.keys, key) {
			return false
		}
		switch key {
		case "budget", "limit":
			n, ok := integer(value)
			if !ok || n < 1 || n > 1000000 {
				return false
			}
		case "nodeTypes":
			values, ok := value.([]any)
			if !ok {
				return false
			}
			for _, v := range values {
				if _, ok := v.(string); !ok {
					return false
				}
			}
		default:
			s, ok := value.(string)
			if !ok {
				return false
			}
			if key == "format" && !contains([]string{"markdown", "json"}, s) {
				return false
			}
			if key == "target" {
				found := false
				for _, t := range ruleTargets {
					found = found || t.Name == s
				}
				if !found {
					return false
				}
			}
		}
	}
	return true
}
func integer(value any) (int, bool) {
	switch n := value.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	case json.Number:
		if !integralJSONNumber(n) {
			return 0, false
		}
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return integer(f)
	}
	return 0, false
}

// JSON Schema integers are mathematical integers, including 1.0 and 1e0.
// Classify the decimal spelling before conversion so tiny fractional parts
// cannot disappear through float rounding. Exponents are compared, not expanded.
func integralJSONNumber(number json.Number) bool {
	mantissa := string(number)
	exponent := int64(0)
	if at := strings.IndexAny(mantissa, "eE"); at >= 0 {
		// ParseInt saturates on overflow, which preserves this comparison with
		// the bounded number of digits in an incoming JSON message.
		exponent, _ = strconv.ParseInt(mantissa[at+1:], 10, 64)
		mantissa = mantissa[:at]
	}
	fractional := 0
	if dot := strings.IndexByte(mantissa, '.'); dot >= 0 {
		fractional = len(mantissa) - dot - 1
		mantissa = mantissa[:dot] + mantissa[dot+1:]
	}
	if strings.Trim(mantissa, "-0") == "" {
		return true
	}
	trailingZeros := len(mantissa) - len(strings.TrimRight(mantissa, "0"))
	return exponent >= int64(fractional-trailingZeros)
}
func intArgument(args map[string]any, key string, fallback int) int {
	n, ok := integer(args[key])
	if !ok {
		return fallback
	}
	return n
}

// Tool invokes one advertised tool. The engine owns its scan options for every rescan.
func (e *Engine) Tool(ctx context.Context, name string, args map[string]any) (any, error) {
	if name == "brain_rescan" {
		s, err := e.Refresh(ctx, true)
		if err != nil {
			return nil, err
		}
		result := s.Manifest
		result["nodes"] = result["totalNodes"]
		result["edges"] = result["totalEdges"]
		result["routes"] = result["totalRoutes"]
		result["filamentResources"] = 0
		for _, kind := range []string{"command", "channel"} {
			count := 0
			for _, n := range s.Graph.Nodes {
				if n.Type == kind {
					count++
				}
			}
			result[kind+"s"] = count
		}
		return result, nil
	}
	s, err := e.Current()
	if err != nil {
		return nil, err
	}
	arg := func(k string) string { return stringValue(args[k]) }
	switch name {
	case "brain_get_manifest":
		return s.Manifest, nil
	case "brain_get_context":
		return brain.Context(s, arg("nodeId"), arg("route"), intArgument(args, "budget", 6000))
	case "brain_find_usages":
		result, err := brain.Usages(&s.Graph, arg("nodeId"))
		if err == nil && result == nil {
			err = errors.New("node not found")
		}
		return result, err
	case "brain_get_route_security":
		routes := []map[string]any{}
		for _, n := range s.Graph.Nodes {
			if n.Type != "route" {
				continue
			}
			security, _ := n.Data["security"].(map[string]any)
			if arg("exposure") != "" && security["exposure"] != arg("exposure") {
				continue
			}
			if arg("riskLevel") != "" && security["riskLevel"] != arg("riskLevel") {
				continue
			}
			if !strings.Contains(stringValue(n.Data["uri"]), arg("uriContains")) {
				continue
			}
			exposure := security["exposure"]
			if exposure == nil {
				exposure = "unknown"
			}
			risk := security["riskLevel"]
			if risk == nil {
				risk = "none"
			}
			issues := security["issues"]
			if issues == nil {
				issues = []any{}
			}
			routes = append(routes, map[string]any{"routeId": n.ID, "method": n.Data["method"], "uri": n.Data["uri"], "name": n.Data["name"], "exposure": exposure, "riskLevel": risk, "issues": issues})
		}
		return map[string]any{"count": len(routes), "routes": routes}, nil
	case "brain_get_subgraph":
		id := arg("tabId")
		if id == "" {
			id = arg("id")
		}
		g, ok := s.Tabs[id]
		if !ok {
			return nil, errors.New("tab not found")
		}
		return g, nil
	case "brain_get_graph":
		types := []string{}
		// Tool is also called directly by Go integrations, where []string is
		// the natural representation of the JSON array accepted over MCP.
		switch values := args["nodeTypes"].(type) {
		case nil:
		case []string:
			types = append(types, values...)
		case []any:
			for _, value := range values {
				kind, ok := value.(string)
				if !ok {
					return nil, errors.New("nodeTypes must contain only strings")
				}
				types = append(types, kind)
			}
		default:
			return nil, errors.New("nodeTypes must be an array of strings")
		}
		if len(types) == 0 && arg("type") != "" {
			types = append(types, arg("type"))
		}
		if len(types) == 0 {
			return s.Graph, nil
		}
		ids := map[string]bool{}
		for _, n := range s.Graph.Nodes {
			if contains(types, n.Type) {
				ids[n.ID] = true
			}
		}
		return s.Graph.Slice(ids), nil
	case "brain_get_agent_rules":
		content, err := brain.Rules(s, arg("target"))
		return map[string]any{"content": content}, err
	case "brain_get_file_history":
		node := s.Graph.Node(arg("nodeId"))
		if node == nil {
			return nil, errors.New("node not found")
		}
		path := stringValue(node.Data["file"])
		if path == "" {
			return nil, errors.New("node has no source file")
		}
		history, err := selectedFileHistory(ctx, e.Project, path, s.Sources)
		return map[string]any{"history": history}, err
	case "brain_get_riskiest_files":
		files, _ := s.Manifest["riskiestFiles"].([]any)
		if files == nil {
			files = []any{}
		}
		limit := intArgument(args, "limit", 20)
		if limit < 1 {
			limit = 1
		}
		if limit < len(files) {
			files = files[:limit]
		}
		return map[string]any{"count": len(files), "files": files}, nil
	default:
		return nil, errors.New("unknown tool")
	}
}
func rpcError(id any, code int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}

// MCPRequest handles one JSON-RPC message. A nil response denotes a notification.
func (e *Engine) MCPRequest(ctx context.Context, data []byte) map[string]any {
	var raw any
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil {
		return rpcError(nil, -32700, "Parse error")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return rpcError(nil, -32700, "Parse error")
	}
	request, ok := raw.(map[string]any)
	if !ok {
		return rpcError(nil, -32600, "Invalid request")
	}
	id, hasID := request["id"]
	validID := !hasID
	switch value := id.(type) {
	case string:
		validID = true
	case json.Number:
		validID = integralJSONNumber(value)
	}
	method, isMethod := request["method"].(string)
	if request["jsonrpc"] != "2.0" || !isMethod || !validID {
		return rpcError(nil, -32600, "Invalid request")
	}
	if !hasID {
		return nil
	}
	params := map[string]any{}
	if value, exists := request["params"]; exists {
		var ok bool
		params, ok = value.(map[string]any)
		if !ok {
			return rpcError(id, -32602, "params must be an object")
		}
	}
	var result any
	switch method {
	case "initialize":
		version := stringValue(params["protocolVersion"])
		if !contains(protocolVersions, version) {
			version = protocolVersions[0]
		}
		result = map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}, "resources": map[string]any{}}, "serverInfo": map[string]any{"name": "laravel-brain", "version": Version}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		defs := []map[string]any{}
		for _, spec := range toolSpecs {
			defs = append(defs, definition(spec))
		}
		result = map[string]any{"tools": defs}
	case "tools/call":
		name := stringValue(params["name"])
		var spec *toolSpec
		for i := range toolSpecs {
			if toolSpecs[i].name == name {
				spec = &toolSpecs[i]
				break
			}
		}
		if spec == nil {
			return rpcError(id, -32602, "Unknown tool")
		}
		args := map[string]any{}
		if value, exists := params["arguments"]; exists {
			var ok bool
			args, ok = value.(map[string]any)
			if !ok {
				return rpcError(id, -32602, "arguments must be an object")
			}
		}
		if !validArguments(*spec, args) {
			return rpcError(id, -32602, "Invalid tool arguments; see tools/list inputSchema")
		}
		value, err := e.Tool(ctx, name, args)
		if err != nil {
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true}
		} else {
			b, err := json.Marshal(value)
			if err != nil {
				return rpcError(id, -32603, err.Error())
			}
			text := string(b)
			if m, ok := value.(map[string]any); ok {
				if name == "brain_get_context" && args["format"] != "json" {
					text = stringValue(m["markdown"])
				} else if name == "brain_get_agent_rules" {
					text = stringValue(m["content"])
				}
			}
			r := map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": false}
			if name != "brain_get_agent_rules" && name != "brain_get_context" && name != "brain_get_subgraph" {
				r["structuredContent"] = value
			}
			result = r
		}
	case "resources/list":
		result = map[string]any{"resources": []any{map[string]any{"uri": "brain://manifest", "name": "Brain manifest", "mimeType": "application/json"}}}
	case "resources/templates/list":
		result = map[string]any{"resourceTemplates": []any{map[string]any{"uriTemplate": "brain://subgraph/{id}", "name": "Brain subgraph", "mimeType": "application/json"}}}
	case "resources/read":
		uri, ok := params["uri"].(string)
		if !ok {
			return rpcError(id, -32602, "uri required")
		}
		var value any
		var err error
		if uri == "brain://manifest" {
			value, err = e.Tool(ctx, "brain_get_manifest", nil)
		} else if strings.HasPrefix(uri, "brain://subgraph/") {
			value, err = e.Tool(ctx, "brain_get_subgraph", map[string]any{"tabId": strings.TrimPrefix(uri, "brain://subgraph/")})
		} else {
			return rpcError(id, -32002, "Resource not found")
		}
		if err != nil {
			return rpcError(id, -32002, err.Error())
		}
		b, err := json.Marshal(value)
		if err != nil {
			return rpcError(id, -32603, err.Error())
		}
		result = map[string]any{"contents": []any{map[string]any{"uri": uri, "mimeType": "application/json", "text": string(b)}}}
	default:
		return rpcError(id, -32601, "Method not found")
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

// ServeStdio implements newline-delimited MCP without writing logs to stdout.
func (e *Engine) ServeStdio(ctx context.Context, input io.Reader, output io.Writer) error {
	done := make(chan struct{})
	defer close(done)
	if closer, ok := input.(io.ReadCloser); ok {
		go func() {
			select {
			case <-ctx.Done():
				_ = closer.Close()
			case <-done:
			}
		}()
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), MaxRequestBytes+1)
	writer := bufio.NewWriter(output)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := scanner.Bytes()
		if len(line) > MaxRequestBytes {
			return errors.New("MCP request exceeds 1 MiB")
		}
		if response := e.MCPRequest(ctx, line); response != nil {
			b, err := json.Marshal(response)
			if err != nil {
				return err
			}
			if _, err = fmt.Fprintln(writer, string(b)); err != nil {
				return err
			}
			if err = writer.Flush(); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read MCP frame (maximum 1 MiB): %w", err)
	}
	return nil
}
