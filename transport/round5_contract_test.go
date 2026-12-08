package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestMethodFlowScanOwnsReusableScannerResult(t *testing.T) {
	e := testEngine(t)
	reusable := sampleScan(e.Project)
	calls := 0
	e.Scan = func(context.Context) (*brain.Scan, error) {
		calls++
		reusable.Graph.Nodes[0].Label = "first"
		if calls > 1 {
			reusable.Graph.Nodes[0].Label = "second"
		}
		return reusable, nil
	}
	first, err := e.freshScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.freshScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.Graph.Nodes[0].Label != "first" || second.Graph.Nodes[0].Label != "second" {
		t.Fatal("a later scan changed the earlier method-flow snapshot")
	}
	second.Graph.Nodes[0].Data["consumer"] = true
	if reusable.Graph.Nodes[0].Data["consumer"] != nil {
		t.Fatal("method-flow consumer owns scanner metadata")
	}
}

func TestViewerAssetsRemainAvailableBeforeInitialScan(t *testing.T) {
	root := t.TempDir()
	e, err := NewEngine(root, "", func(context.Context) (*brain.Scan, error) { return sampleScan(root), nil })
	if err != nil {
		t.Fatal(err)
	}
	h := e.Handler("127.0.0.1:8000")
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:8000/_laravel-brain/"+path, strings.NewReader(body))
		if method == http.MethodPost {
			r.Header.Set("Origin", "http://127.0.0.1:8000")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<html") {
		t.Errorf("viewer shell unavailable before first scan: %d", w.Code)
	}
	if w := request("GET", "graph.json", ""); w.Code != 503 {
		t.Fatalf("missing graph falsely succeeds: %d", w.Code)
	}
	if w := request("POST", "api/scan", "{}"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request("GET", "graph.json", ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestViewerAuthorityUsesCanonicalHostAndDefaultPort(t *testing.T) {
	for _, sample := range []struct {
		scheme, trusted, supplied string
		allowed                   bool
	}{
		{"http", "LOCALHOST:80", "localhost", true},
		{"https", "localhost:443", "LOCALHOST", true},
		{"http", "127.0.0.1:80", "127.0.0.1", true},
		{"http", "localhost:8000", "LOCALHOST:8000", true},
		{"http", "localhost:8000", "localhost:8001", false},
		{"http", "localhost", "127.0.0.1", false},
		{"http", "localhost", "localhost.evil.test", false},
		{"http", "localhost", "localhost/path", false},
		{"http", "localhost", "localhost?query", false},
		{"http", "localhost", "user@localhost", false},
	} {
		t.Run(sample.scheme+":"+sample.trusted+"/"+sample.supplied, func(t *testing.T) {
			h := NewHandler(testEngine(t), HTTPOptions{Authority: sample.trusted, Scheme: sample.scheme})
			r := httptest.NewRequest("GET", sample.scheme+"://localhost/_laravel-brain/", nil)
			r.Host = sample.supplied
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if got := w.Code == http.StatusOK; got != sample.allowed {
				t.Fatalf("authority accepted=%v status=%d", got, w.Code)
			}
		})
	}
}
