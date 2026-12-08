package transport

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestStressTriesEveryApprovedLoopbackAddress(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "app.test:") {
			t.Errorf("target Host changed: %q", r.Host)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()
	u, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	lookups := 0
	lookup := func(context.Context, string) ([]net.IPAddr, error) {
		lookups++
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.2")}, {IP: net.ParseIP("127.0.0.1")}}, nil
	}
	p, err := prepareStressWithLookup(context.Background(), stressConfig{Method: "GET", URL: "http://app.test:" + u.Port(), Count: 2, Concurrency: 1, Timeout: 1}, lookup)
	if err != nil {
		t.Fatal(err)
	}
	got := p.run(context.Background())
	if got["succeeded"] != 2 || lookups != 1 {
		t.Fatalf("approved-address fallback failed or DNS was repeated: result=%v lookups=%d", got, lookups)
	}
}

func TestStressNormalizesLocalDNSNamesBeforeApproval(t *testing.T) {
	for _, host := range []string{"LOCALHOST", "APP.TEST", "APP.LOCAL"} {
		t.Run(host, func(t *testing.T) {
			called := ""
			lookup := func(_ context.Context, name string) ([]net.IPAddr, error) {
				called = name
				return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
			}
			p, err := prepareStressWithLookup(context.Background(), stressConfig{Method: "GET", URL: "http://" + host + ":8123", Count: 1, Concurrency: 1, Timeout: 1}, lookup)
			if err != nil {
				t.Fatal(err)
			}
			defer p.client.CloseIdleConnections()
			if called != strings.ToLower(host) {
				t.Fatalf("lookup=%q", called)
			}
		})
	}
}

func TestStressRejectsMixedPublicAndLoopbackResolution(t *testing.T) {
	lookup := func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}, {IP: net.ParseIP("192.0.2.1")}}, nil
	}
	p, err := prepareStressWithLookup(context.Background(), stressConfig{Method: "GET", URL: "http://app.test:8123", Count: 1, Concurrency: 1, Timeout: 1}, lookup)
	if err == nil {
		p.client.CloseIdleConnections()
		t.Fatal("mixed public/loopback target approved")
	}
}
