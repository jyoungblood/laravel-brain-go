package feature_test

import (
	"encoding/json"
	"os"
	"testing"

	"app/tests"
)

// The release checker consumes runtime inventories independently of Brain's scan.
func TestReleaseRuntimeInventory(t *testing.T) {
	client := tests.New(t)
	routes := client.Command("route:list --json").AssertSuccessful().Stdout
	schedules := client.Command("schedule:list --json").AssertSuccessful().Stdout
	for _, output := range []string{routes, schedules} {
		if !json.Valid([]byte(output)) {
			t.Fatalf("invalid runtime inventory: %s", output)
		}
	}
	if path := os.Getenv("BRAIN_RELEASE_RUNTIME"); path != "" {
		data, err := json.MarshalIndent(map[string]json.RawMessage{
			"routes": json.RawMessage(routes), "schedules": json.RawMessage(schedules),
		}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
