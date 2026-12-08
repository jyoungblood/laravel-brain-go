package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestRound3MCPIntegerClassifierMatchesExactDecimalOracle(t *testing.T) {
	for whole := 0; whole <= 7; whole++ {
		for fraction := 0; fraction < 1000; fraction += 17 {
			for exponent := -12; exponent <= 12; exponent++ {
				for _, sign := range []string{"", "-"} {
					spelling := fmt.Sprintf("%s%d.%03de%d", sign, whole, fraction, exponent)
					exact, ok := new(big.Rat).SetString(spelling)
					if !ok {
						t.Fatalf("oracle rejected JSON number %s", spelling)
					}
					if got := integralJSONNumber(json.Number(spelling)); got != exact.IsInt() {
						t.Fatalf("%s integral=%v want %v", spelling, got, exact.IsInt())
					}
					got, valid := integer(json.Number(spelling))
					wantValue := exact.Num().Int64()
					wantValid := exact.IsInt() && int64(int(wantValue)) == wantValue
					if valid != wantValid || valid && int64(got) != wantValue {
						t.Fatalf("%s converted to (%d,%v), exact=%s", spelling, got, valid, exact)
					}
				}
			}
		}
	}
}

func TestRound3ReloadedSnapshotUnchangedTabs(t *testing.T) {
	e := testEngine(t)
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}
	fresh, err := e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	tabs := fresh.Manifest["tabs"].([]any)
	if len(tabs) == 0 {
		t.Fatal("fixture has no tabs")
	}
	for _, entry := range tabs {
		tab := entry.(map[string]any)
		if tab["changeStatus"] != "unchanged" {
			t.Errorf("unchanged saved tab %v marked %v", tab["id"], tab["changeStatus"])
		}
	}
	e.Scan = func(context.Context) (*brain.Scan, error) {
		changed := sampleScan(e.Project)
		changed.Graph.Nodes[0].Label = "Changed route"
		for id, tab := range changed.Tabs {
			if len(tab.Nodes) > 0 {
				tab.Nodes[0].Label = "Changed route"
				changed.Tabs[id] = tab
			}
		}
		return changed, nil
	}
	changed, err := e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range changed.Manifest["tabs"].([]any) {
		if entry.(map[string]any)["changeStatus"] != "changed" {
			t.Fatal("changed graph content was ignored")
		}
	}
}

func TestRound3MCPIntegralJSONArguments(t *testing.T) {
	e := testEngine(t)
	for _, number := range []string{"1", "1.0", "1e0", "10e-1"} {
		t.Run(number, func(t *testing.T) {
			frame := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"brain_get_riskiest_files","arguments":{"limit":%s}}}`, number)
			response := e.MCPRequest(context.Background(), []byte(frame))
			if response["error"] != nil {
				t.Fatalf("schema-valid integer rejected: %v", response)
			}
		})
	}
	for _, number := range []string{"0", "1.00000000000000000001", "1e-100000000000000000000", "1e100000000000000000000", "1000001", "-1"} {
		frame := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"brain_get_riskiest_files","arguments":{"limit":%s}}}`, number)
		response := e.MCPRequest(context.Background(), []byte(frame))
		if response["error"] == nil {
			t.Errorf("invalid integer limit accepted: %s", number)
		}
	}
}

func TestRound3MCPRejectsInvalidRequestIDsWithoutRescanning(t *testing.T) {
	e := testEngine(t)
	before, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	scans := 0
	e.Scan = func(context.Context) (*brain.Scan, error) { scans++; return sampleScan(e.Project), nil }
	for _, id := range []string{"null", "1.5", "true", "{}"} {
		t.Run(id, func(t *testing.T) {
			frame := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"method":"tools/call","params":{"name":"brain_rescan"}}`, id)
			response := e.MCPRequest(context.Background(), []byte(frame))
			if response["error"] == nil {
				t.Fatalf("invalid MCP ID was accepted: %s", id)
			}
			if code := response["error"].(map[string]any)["code"]; code != -32600 {
				t.Fatalf("unexpected invalid request code: %v", code)
			}
		})
	}
	after, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	if scans != 0 || string(before) != string(after) {
		t.Fatal("invalid request IDs changed the saved snapshot")
	}
	for _, id := range []string{`"request-1"`, "1", "1.0", "1e0"} {
		frame := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"method":"ping"}`, id)
		response := e.MCPRequest(context.Background(), []byte(frame))
		if response["error"] != nil {
			t.Errorf("valid request ID rejected: %s %v", id, response)
		}
		encoded, _ := json.Marshal(response["id"])
		if string(encoded) != id {
			t.Errorf("ID changed: %s -> %s", id, encoded)
		}
	}
}
