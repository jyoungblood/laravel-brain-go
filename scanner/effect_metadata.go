package scanner

import (
	"encoding/json"
	"go/ast"
	"path"
	"strings"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func (a *analyzer) decorateEffectMetadata() {
	for _, node := range a.nodes {
		for _, key := range []string{"cacheOps", "httpCalls"} {
			items, _ := node.Data[key].([]any)
			disabled := key == "cacheOps" && a.opts.DisableCacheOperations || key == "httpCalls" && a.opts.DisableHTTPCalls
			if disabled || len(items) == 0 {
				delete(node.Data, key)
				continue
			}
			seen := map[string]bool{}
			unique := []any{}
			for _, value := range items {
				operation, ok := value.(map[string]any)
				if !ok {
					continue
				}
				signature := map[string]any{}
				for k, v := range operation {
					if k != "line" && k != "startOffset" && k != "endOffset" {
						signature[k] = v
					}
				}
				bytes, _ := json.Marshal(signature)
				key := string(bytes)
				if !seen[key] {
					unique = append(unique, value)
					seen[key] = true
				}
			}
			node.Data[key] = unique
		}
	}
}
func (a *analyzer) middlewareExposure(name string, seen map[string]bool) string {
	if seen[name] {
		return ""
	}
	seen[name] = true
	for _, pattern := range a.opts.ExtraAuthMiddleware {
		if globMatches(pattern, name) {
			return "authed"
		}
	}
	switch name {
	case "go.laravel.com/auth.Authenticate", "go.laravel.com/auth.RequireVerifiedEmail", "go.laravel.com/auth.Via", "go.laravel.com/middleware.ValidateSignature":
		return "authed"
	case "go.laravel.com/auth.RedirectIfAuthenticated":
		return "guest"
	}
	s := a.symbols[name]
	if s == nil || s.typ == nil {
		return ""
	}
	if s.typ.Assign.IsValid() {
		return a.middlewareExposure(a.typeName(s.file, s.typ.Type), seen)
	}
	if a.symbols[name+".Handle"] != nil {
		return ""
	} // An override hides promoted middleware behavior.
	if st, ok := s.typ.Type.(*ast.StructType); ok {
		for _, field := range st.Fields.List {
			if len(field.Names) == 0 {
				if exposure := a.middlewareExposure(a.typeName(s.file, field.Type), seen); exposure != "" {
					return exposure
				}
			}
		}
	}
	return ""
}
func globMatches(pattern, value string) bool {
	matched, _ := path.Match(pattern, value)
	return matched
}
func (a *analyzer) decorateRouteSecurity() {
	graph := brain.Graph{Nodes: []brain.Node{}, Edges: []brain.Edge{}}
	for _, n := range a.nodes {
		graph.Nodes = append(graph.Nodes, *n)
	}
	for _, e := range a.edges {
		if a.nodes[e.Source] != nil && a.nodes[e.Target] != nil {
			graph.Edges = append(graph.Edges, e)
		}
	}
	for _, node := range a.nodes {
		if node.Type != "route" {
			continue
		}
		exposure := "public"
		throttled := false
		middleware, _ := node.Data["middleware"].([]string)
		for _, name := range middleware {
			if next := a.middlewareExposure(name, map[string]bool{}); next != "" {
				exposure = next
			}
			if strings.HasPrefix(name, "go.laravel.com/middleware.Throttle") {
				throttled = true
			}
		}
		reachable := graph.Reachable([]string{node.ID}, -1)
		for id := range reachable {
			if n := a.nodes[id]; n != nil {
				if n.Data["rateLimited"] == true {
					throttled = true
				}
			}
		}
		security, _ := node.Data["security"].(map[string]any)
		if security == nil {
			security = mapData("issues", []any{}, "riskLevel", "none")
		}
		security["exposure"] = exposure
		security["throttled"] = throttled
		node.Data["security"] = security
		uri, _ := node.Data["uri"].(string)
		name, _ := node.Data["name"].(string)
		method, _ := node.Data["method"].(string)
		trusted := false
		for _, pattern := range a.opts.TrustedRouteNames {
			trusted = trusted || globMatches(pattern, name)
		}
		for _, pattern := range a.opts.TrustedRouteURIs {
			trusted = trusted || globMatches(pattern, uri) || globMatches(strings.TrimPrefix(pattern, "/"), strings.TrimPrefix(uri, "/"))
		}
		add := func(code, severity, message string) {
			issues, _ := security["issues"].([]any)
			security["issues"] = append(issues, mapData("id", digest(node.ID+code), "type", code, "rule", code, "severity", severity, "message", message, "file", node.Data["file"], "line", node.Data["line"]))
		}
		if exposure == "public" && !trusted && (method == "POST" || method == "PUT" || method == "PATCH" || method == "DELETE") {
			add("PUBLIC_WRITE", "medium", "Public mutating route has no declared authentication middleware")
		}
		sensitive := false
		for _, word := range []string{"login", "register", "password", "forgot", "reset", "token"} {
			sensitive = sensitive || strings.Contains(strings.ToLower(uri), word)
		}
		if sensitive && !throttled {
			add("MISSING_THROTTLE", "medium", "Sensitive route has no declared throttle or reachable rate.Attempt call")
		}
	}
}
