package transport

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"

	brain "github.com/jyoungblood/laravel-brain-go"
)

// HTTPOptions binds every request to a trusted authority, never a forwarded header.
type HTTPOptions struct {
	Authority, Scheme string
	Assets            fs.FS
	Context           context.Context
	// Background lets an embedded application own asynchronous work and include
	// it in graceful shutdown. Nil uses a goroutine bound to Context.
	Background func(context.Context, func(context.Context))
}
type httpHandler struct {
	engine  *Engine
	options HTTPOptions
	mu      sync.RWMutex
	jobs    map[string]map[string]any
}

func (e *Engine) Handler(authority string) http.Handler {
	return NewHandler(e, HTTPOptions{Authority: authority})
}
func NewHandler(e *Engine, options HTTPOptions) http.Handler {
	if options.Scheme == "" {
		options.Scheme = "http"
	}
	if options.Assets == nil {
		options.Assets = brain.ViewerAssets()
	}
	if options.Context == nil {
		options.Context = context.Background()
	}
	return &httpHandler{engine: e, options: options, jobs: map[string]map[string]any{}}
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, err any) {
	writeJSON(w, status, map[string]any{"error": err})
}
func (h *httpHandler) sameOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || !(u.Scheme == "http" || u.Scheme == "https") {
		return false
	}
	expected, err := url.Parse(h.options.Scheme + "://" + h.options.Authority)
	if err != nil {
		return false
	}
	return originAuthority(u) == originAuthority(expected) && u.Scheme == expected.Scheme
}

// Host names are case-insensitive and explicit default ports denote the same
// authority. Parse only an authority here: paths and user info are not hosts.
func (h *httpHandler) matchesAuthority(host string) bool {
	parse := func(raw string) (*url.URL, bool) {
		u, err := url.Parse(h.options.Scheme + "://" + raw)
		return u, err == nil && raw != "" && u.Host == raw && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery
	}
	actual, ok := parse(host)
	if !ok {
		return false
	}
	expected, ok := parse(h.options.Authority)
	return ok && originAuthority(actual) == originAuthority(expected)
}

func originAuthority(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" || (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		return host
	}
	return net.JoinHostPort(host, port)
}
func readObject(w http.ResponseWriter, r *http.Request) (map[string]any, error) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxRequestBytes))
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return map[string]any{}, nil
	}
	var body map[string]any
	if err = json.Unmarshal(b, &body); err != nil {
		return nil, err
	}
	if body == nil {
		return nil, errors.New("JSON object required")
	}
	return body, nil
}
func (h *httpHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	if !h.matchesAuthority(r.Host) {
		writeError(w, 403, "Host does not match configured local viewer authority")
		return
	}
	if origin, ok := r.Header["Origin"]; ok && (len(origin) != 1 || !h.sameOrigin(origin[0])) {
		writeError(w, 403, "Cross-origin requests are not allowed")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(w, 403, "Cross-site requests are not allowed")
		return
	}
	if r.URL.Path == "/" {
		http.Redirect(w, r, "/_laravel-brain/", http.StatusFound)
		return
	}
	endpoint := strings.TrimPrefix(r.URL.Path, "/_laravel-brain/")
	if r.URL.Path == "/_laravel-brain" {
		endpoint = ""
	} else if endpoint == r.URL.Path {
		writeError(w, 404, "Not found")
		return
	}
	if endpoint == "mcp" {
		h.mcp(w, r)
		return
	}
	if r.Method == "POST" {
		source := r.Header.Get("Origin")
		if source == "" {
			source = r.Header.Get("Referer")
		}
		if !h.sameOrigin(source) {
			writeError(w, 403, "Cross-origin request blocked")
			return
		}
		body, err := readObject(w, r)
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				writeError(w, 413, "Request too large")
			} else {
				writeError(w, 422, "Invalid JSON: "+err.Error())
			}
			return
		}
		h.post(w, r, endpoint, body)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD, POST")
		writeError(w, 405, "Method not allowed")
		return
	}
	h.get(w, r, endpoint)
}
func (h *httpHandler) mcp(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		writeError(w, 405, "Stateless MCP supports POST; SSE sessions are not offered")
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		writeError(w, 415, "MCP requires application/json")
		return
	}
	if version := r.Header.Get("Mcp-Protocol-Version"); version != "" && !contains(protocolVersions, version) {
		writeError(w, 400, "Unsupported MCP protocol version")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxRequestBytes))
	if err != nil {
		writeError(w, 413, "Request too large")
		return
	}
	result := h.engine.MCPRequest(r.Context(), b)
	if result == nil {
		w.WriteHeader(202)
		return
	}
	status := 200
	if v, ok := result["error"].(map[string]any); ok && v["code"] == -32700 {
		status = 400
	}
	writeJSON(w, status, result)
}
func (h *httpHandler) post(w http.ResponseWriter, r *http.Request, endpoint string, body map[string]any) {
	switch endpoint {
	case "api/scan":
		scan, err := h.engine.Refresh(r.Context(), true)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"success": true, "message": "Project scan completed successfully.", "analyzedAt": scan.Manifest["analyzedAt"]})
	case "api/generate-rules":
		targets := []string{}
		if value, exists := body["targets"]; exists {
			list, ok := value.([]any)
			if !ok {
				writeError(w, 422, "targets must be an array")
				return
			}
			for _, x := range list {
				s, ok := x.(string)
				if !ok {
					writeError(w, 422, "targets must be strings")
					return
				}
				targets = append(targets, s)
			}
		}
		force := false
		if value, exists := body["force"]; exists {
			var ok bool
			force, ok = value.(bool)
			if !ok {
				writeError(w, 422, "force must be a boolean")
				return
			}
		}
		scan, err := h.engine.Current()
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		status, result, err := GenerateRules(scan, h.engine.Project, targets, force, false)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, status, result)
	case "api/stress-test":
		h.startStress(w, r, body)
	default:
		writeError(w, 404, "Unknown endpoint")
	}
}
func (h *httpHandler) get(w http.ResponseWriter, r *http.Request, endpoint string) {
	if strings.HasPrefix(endpoint, "api/stress-test/") {
		h.mu.RLock()
		job, ok := h.jobs[strings.TrimPrefix(endpoint, "api/stress-test/")]
		h.mu.RUnlock()
		if !ok {
			writeError(w, 404, "Unknown stress job")
			return
		}
		writeJSON(w, 200, job)
		return
	}
	if !snapshotEndpoint(endpoint) {
		h.asset(w, r, endpoint)
		return
	}
	scan, err := h.engine.Current()
	if err != nil {
		writeError(w, 503, err.Error())
		return
	}
	query := r.URL.Query()
	var result any
	switch endpoint {
	case ".graph-manifest.json":
		result = scan.Manifest
	case "graph.json":
		result = scan.Graph
	case "capabilities.json":
		result = scan.Capabilities
	case "diagnostics.json":
		result = scan.Diagnostics
	case "api/source":
		source, err := readSelectedSource(h.engine.Project, query.Get("path"), scan.Sources)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		result = map[string]any{"content": source}
	case "api/file-history":
		history, err := selectedFileHistory(r.Context(), h.engine.Project, query.Get("path"), scan.Sources)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		result = map[string]any{"history": history}
	case "api/usages":
		if query.Get("nodeId") == "" {
			writeError(w, 422, "nodeId is required")
			return
		}
		usages, usageErr := brain.Usages(&scan.Graph, query.Get("nodeId"))
		result, err = usages, usageErr
		if err == nil && usages == nil {
			writeError(w, 404, "Node not found")
			return
		}
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
	case "api/context":
		budget := 6000
		if raw := query.Get("budget"); raw != "" {
			budget, err = strconv.Atoi(raw)
			if err != nil || budget < 1 {
				writeError(w, 422, "budget must be a positive integer")
				return
			}
		}
		value, err := brain.Context(scan, query.Get("nodeId"), query.Get("route"), budget)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		if query.Get("format") == "json" {
			result = value
		} else {
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			_, _ = io.WriteString(w, stringValue(value["markdown"]))
			return
		}
	case "api/method-flow":
		if query.Get("fqcn") == "" || query.Get("method") == "" {
			writeError(w, 422, "fqcn and method are required")
			return
		}
		if h.engine.Scan == nil {
			writeError(w, 503, "Scanner unavailable")
			return
		}
		fresh, err := h.engine.freshScan(r.Context())
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		if target, declaring := methodFlowTarget(fresh.Graph, query.Get("fqcn"), query.Get("method")); target != nil {
			result = map[string]any{"flowSteps": target.Data["flowSteps"], "declaringFqcn": declaring}
		}
		if result == nil {
			writeError(w, 404, "Method not found")
			return
		}
	default:
		if strings.HasPrefix(endpoint, ".graph-") && strings.HasSuffix(endpoint, ".json") {
			id := strings.TrimSuffix(strings.TrimPrefix(endpoint, ".graph-"), ".json")
			g, ok := scan.Tabs[id]
			if !ok {
				writeError(w, 404, "Tab not found")
				return
			}
			result = g
			break
		}

	}
	writeJSON(w, 200, result)
}

// Static assets must load before a snapshot exists so the viewer can offer its
// initial-scan and error-recovery UI. Only data endpoints require current state.
func snapshotEndpoint(endpoint string) bool {
	switch endpoint {
	case ".graph-manifest.json", "graph.json", "capabilities.json", "diagnostics.json",
		"api/source", "api/file-history", "api/usages", "api/context", "api/method-flow":
		return true
	}
	return strings.HasPrefix(endpoint, ".graph-") && strings.HasSuffix(endpoint, ".json")
}

func (h *httpHandler) asset(w http.ResponseWriter, r *http.Request, endpoint string) {
	if strings.HasPrefix(endpoint, "api/") || strings.HasPrefix(endpoint, ".") || strings.Contains(endpoint, "..") || strings.Contains(endpoint, "\\") {
		writeError(w, 404, "Not found")
		return
	}
	asset := endpoint
	if asset == "" {
		asset = "index.html"
	}
	if !fs.ValidPath(asset) {
		writeError(w, 404, "Not found")
		return
	}
	b, err := fs.ReadFile(h.options.Assets, asset)
	if err != nil {
		writeError(w, 404, "Not found")
		return
	}
	contentType := mime.TypeByExtension(path.Ext(asset))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	if r.Method != "HEAD" {
		_, _ = w.Write(b)
	}
	return
}

func randomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
