package transport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type stressConfig struct {
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	Count       int               `json:"count"`
	Concurrency int               `json:"concurrency"`
	Headers     map[string]string `json:"headers"`
	Body        *string           `json:"body"`
	Timeout     float64           `json:"timeout"`
	IncludeCSRF bool              `json:"includeCsrf"`
}
type preparedStress struct {
	config stressConfig
	client *http.Client
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", r)) {
			return false
		}
	}
	return true
}
func validHeaderValue(value string) bool {
	for _, b := range []byte(value) {
		if b == '\r' || b == '\n' || b == 127 || b < 32 && b != '\t' {
			return false
		}
	}
	return true
}
func prepareStress(ctx context.Context, c stressConfig) (*preparedStress, error) {
	return prepareStressWithLookup(ctx, c, net.DefaultResolver.LookupIPAddr)
}

// Inject resolution so address approval and pinned dialing can be verified
// without relying on the machine's DNS or modifying the process resolver.
func prepareStressWithLookup(ctx context.Context, c stressConfig, lookup func(context.Context, string) ([]net.IPAddr, error)) (*preparedStress, error) {
	if c.Count < 1 || c.Count > 200 || c.Concurrency < 1 || c.Concurrency > 20 || math.IsNaN(c.Timeout) || math.IsInf(c.Timeout, 0) || c.Timeout < 1 || c.Timeout > 30 {
		return nil, errors.New("stress limits: count 1–200, concurrency 1–20, timeout 1–30 seconds")
	}
	if !validHeaderName(c.Method) || c.Method != strings.ToUpper(c.Method) || c.Method == "ANY" || c.Method == "UNKNOWN" {
		return nil, errors.New("unsupported HTTP method")
	}
	u, err := url.Parse(c.URL)
	if err != nil || !(u.Scheme == "http" || u.Scheme == "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("only local HTTP(S) URLs are allowed")
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	var addresses []net.IPAddr
	if ip != nil {
		addresses = []net.IPAddr{{IP: ip}}
	} else {
		if host != "localhost" && !strings.HasSuffix(host, ".test") && !strings.HasSuffix(host, ".local") {
			return nil, errors.New("stress target must be localhost, a loopback IP, *.test or *.local")
		}
		addresses, err = lookup(ctx, host)
		if err != nil {
			return nil, err
		}
	}
	if len(addresses) == 0 {
		return nil, errors.New("stress target has no addresses")
	}
	for _, a := range addresses {
		if !a.IP.IsLoopback() {
			return nil, errors.New("stress target must resolve only to loopback addresses")
		}
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	pinned := make([]string, 0, len(addresses))
	for _, address := range addresses {
		pinned = append(pinned, net.JoinHostPort(address.IP.String(), port))
	}
	// Validate headers before scheduling; forbid Host overrides of the approved target.
	request, err := http.NewRequestWithContext(ctx, c.Method, c.URL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range c.Headers {
		if strings.EqualFold(k, "Host") || !validHeaderName(k) || !validHeaderValue(v) {
			return nil, errors.New("invalid stress header")
		}
		request.Header.Set(k, v)
	}
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		// Try only the addresses approved above, without resolving again. A local
		// app may listen on just one address family. Share the connection budget
		// so an unresponsive first address cannot consume every retry's time.
		ctx, cancel := context.WithTimeout(ctx, time.Duration(c.Timeout*float64(time.Second)))
		defer cancel()
		deadline, _ := ctx.Deadline()
		var failures []error
		for i, target := range pinned {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			attempt, stop := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(pinned)-i))
			conn, err := (&net.Dialer{}).DialContext(attempt, network, target)
			stop()
			if err == nil {
				return conn, nil
			}
			failures = append(failures, err)
		}
		return nil, errors.Join(failures...)
	}, MaxIdleConnsPerHost: c.Concurrency}
	return &preparedStress{config: c, client: &http.Client{Transport: transport, Timeout: time.Duration(c.Timeout * float64(time.Second)), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (p *preparedStress) run(ctx context.Context) map[string]any {
	defer p.client.CloseIdleConnections()
	start := time.Now()
	type result struct {
		elapsed float64
		status  int
		err     error
	}
	results := make(chan result, p.config.Count)
	jobs := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < p.config.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				begin := time.Now()
				body := ""
				if p.config.Body != nil {
					body = *p.config.Body
				}
				r, err := http.NewRequestWithContext(ctx, p.config.Method, p.config.URL, strings.NewReader(body))
				status := 0
				if err == nil {
					for k, v := range p.config.Headers {
						r.Header.Set(k, v)
					}
					response, e := p.client.Do(r)
					err = e
					if response != nil {
						status = response.StatusCode
						_, readErr := io.Copy(io.Discard, response.Body)
						_ = response.Body.Close()
						if err == nil {
							err = readErr
						}
					}
				}
				results <- result{float64(time.Since(begin)) / float64(time.Millisecond), status, err}
			}
		}()
	}
	go func() {
		for i := 0; i < p.config.Count; i++ {
			jobs <- struct{}{}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	times := []float64{}
	statuses := map[string]int{}
	errorsList := []string{}
	succeeded := 0
	sum := 0.0
	for r := range results {
		times = append(times, r.elapsed)
		sum += r.elapsed
		if r.err != nil {
			errorsList = append(errorsList, r.err.Error())
		} else {
			statuses[strconv.Itoa(r.status)]++
			if r.status >= 200 && r.status < 400 {
				succeeded++
			}
		}
	}
	sort.Float64s(times)
	percentile := func(f float64) float64 { return times[max(0, int(math.Ceil(float64(len(times))*f))-1)] }
	wall := time.Since(start).Seconds()
	count := p.config.Count
	return map[string]any{"total": count, "succeeded": succeeded, "failed": count - succeeded, "successRate": float64(succeeded) / float64(count) * 100, "errorRate": float64(count-succeeded) / float64(count) * 100, "throughput": float64(count) / wall, "timing": map[string]any{"min": times[0], "max": times[len(times)-1], "avg": sum / float64(len(times)), "p50": percentile(.5), "p95": percentile(.95), "p99": percentile(.99)}, "statusDistribution": statuses, "errors": errorsList, "wallTimeMs": wall * 1000}
}
func (h *httpHandler) startStress(w http.ResponseWriter, r *http.Request, body map[string]any) {
	config := stressConfig{Timeout: 10}
	b, err := json.Marshal(body)
	if err == nil {
		err = json.Unmarshal(b, &config)
	}
	if err != nil {
		writeError(w, 422, err.Error())
		return
	}
	if config.Headers == nil {
		config.Headers = map[string]string{}
	}
	if config.IncludeCSRF && r.Header.Get("Cookie") != "" {
		hasCookie, hasToken := false, false
		for k := range config.Headers {
			hasCookie = hasCookie || strings.EqualFold(k, "Cookie")
			hasToken = hasToken || strings.EqualFold(k, "X-CSRF-TOKEN") || strings.EqualFold(k, "X-XSRF-TOKEN")
		}
		if !hasCookie {
			config.Headers["Cookie"] = r.Header.Get("Cookie")
		}
		if !hasToken {
			if cookie, err := r.Cookie("XSRF-TOKEN"); err == nil {
				token, err := url.QueryUnescape(cookie.Value)
				if err == nil {
					config.Headers["X-XSRF-TOKEN"] = token
				}
			}
		}
	}
	prepared, err := prepareStress(r.Context(), config)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	id := randomID()
	h.mu.Lock()
	if len(h.jobs) >= 32 {
		for key, job := range h.jobs {
			if job["status"] != "running" {
				delete(h.jobs, key)
			}
		}
	}
	if len(h.jobs) >= 32 {
		h.mu.Unlock()
		prepared.client.CloseIdleConnections()
		writeError(w, 429, "Too many running stress jobs")
		return
	}
	h.jobs[id] = map[string]any{"status": "running"}
	h.mu.Unlock()
	run := func(ctx context.Context) {
		result := prepared.run(ctx)
		h.mu.Lock()
		h.jobs[id] = map[string]any{"status": "done", "result": result}
		h.mu.Unlock()
	}
	if h.options.Background != nil {
		h.options.Background(r.Context(), run)
	} else {
		go run(h.options.Context)
	}
	writeJSON(w, 200, map[string]any{"jobId": id, "status": "running"})
}
