package transport

import (
	"context"
	"fmt"
	brain "github.com/jyoungblood/laravel-brain-go"
	"net/http"
	"strings"
	"testing"
)

func TestRound4HTTPBodyLimitsRejectBeforeRescan(t *testing.T) {
	for _, endpoint := range []string{"api/scan", "mcp"} {
		t.Run(endpoint, func(t *testing.T) {
			e := testEngine(t)
			calls := 0
			e.Scan = func(context.Context) (*brain.Scan, error) { calls++; return sampleScan(e.Project), nil }
			frame := "{}"
			if endpoint == "mcp" {
				frame = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"brain_rescan"}}`
			}
			bounded := frame + strings.Repeat(" ", MaxRequestBytes-len(frame))
			headers := map[string]string{"Origin": "http://localhost:5175", "Content-Type": "application/json"}
			h := e.Handler("localhost:5175")
			if response := request(t, h, http.MethodPost, endpoint, bounded, headers); response.Code != http.StatusOK {
				t.Fatalf("exact boundary rejected: %d %s", response.Code, response.Body.String())
			}
			if calls != 1 {
				t.Fatalf("exact boundary didn't execute once: %d", calls)
			}
			for _, extra := range []string{" ", "\n", `{}`} {
				response := request(t, h, http.MethodPost, endpoint, bounded+extra, headers)
				if response.Code != http.StatusRequestEntityTooLarge {
					t.Fatalf("over boundary accepted: %d", response.Code)
				}
			}
			if calls != 1 {
				t.Fatalf("oversized input invoked scanner: %d", calls)
			}
		})
	}
}

func TestRound4RejectedMethodsDoNotExecuteMutation(t *testing.T) {
	e := testEngine(t)
	calls := 0
	e.Scan = func(context.Context) (*brain.Scan, error) { calls++; return sampleScan(e.Project), nil }
	h := e.Handler("localhost:5175")
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		for _, endpoint := range []string{"api/scan", "mcp"} {
			t.Run(fmt.Sprintf("%s %s", method, endpoint), func(t *testing.T) {
				response := request(t, h, method, endpoint, `{}`, map[string]string{"Origin": "http://localhost:5175", "Content-Type": "application/json"})
				if response.Code != http.StatusMethodNotAllowed {
					t.Fatalf("method accepted: %d", response.Code)
				}
			})
		}
	}
	if calls != 0 {
		t.Fatalf("rejected method executed scanner %d times", calls)
	}
}
