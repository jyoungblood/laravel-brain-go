package scanner_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestNativeAbsentRulesCacheRefreshAndParseFailure(t *testing.T) {
	source := `package requests
import("go.laravel.com/validation";"go.laravel.com/validation/rule")
type Input struct{Name string}
func(f *Input)Ruled()validation.Rules{return validation.For(f,rule.Field(&f.Name,rule.Required))}`
	root := project(t, map[string]string{"requests/input.go": source})
	cache := scanner.NewCache()
	for i := 0; i < 2; i++ {
		s, err := cache.Scan(context.Background(), root, scanner.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if fixtureNode(t, s, "type::example.test/app/requests.Input").Data["validationRules"] != nil {
			t.Fatal("invented absent rules")
		}
		if i == 1 && s.Manifest["analysis"].(map[string]any)["parsedFiles"] != 0 {
			t.Fatal("negative syntax result not reused")
		}
	}
	file := filepath.Join(root, "requests/input.go")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte(strings.Replace(source, "Ruled()", "Rules()", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	s, err := cache.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if fixtureNode(t, s, "type::example.test/app/requests.Input").Data["validationRules"] == nil {
		t.Fatal("mtime/size collision left negative result stale")
	}
	if err = os.WriteFile(file, []byte("package requests;func ("), 0600); err != nil {
		t.Fatal(err)
	}
	if broken, err := cache.Scan(context.Background(), root, scanner.Options{}); err == nil || broken != nil {
		t.Fatal("invalid syntax accepted")
	}
	if err = os.WriteFile(file, []byte(strings.Replace(source, "Ruled()", "Rules()", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	repaired, err := cache.Scan(context.Background(), root, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if fixtureNode(t, repaired, "type::example.test/app/requests.Input").Data["validationRules"] == nil {
		t.Fatal("failure poisoned cache")
	}
}

func TestNativeRepeatedScheduleAnalysisDeduplicates(t *testing.T) {
	s := scanFiles(t, map[string]string{"commands/tasks.go": `package commands
import "go.laravel.com/schedule"
func Register(s *schedule.Schedule){s.Command("reports:nightly").Hourly()}
func First(s *schedule.Schedule){Register(s)}
func Second(s *schedule.Schedule){Register(s)}`})
	nodes := findKind(s, "schedule")
	if len(nodes) != 1 {
		t.Fatalf("schedule nodes=%d", len(nodes))
	}
	count := 0
	for _, tab := range s.Tabs {
		if tab.Meta["category"] == "Schedule" {
			count++
		}
	}
	// The manifest is authoritative for sidebar rows.
	var rows []map[string]any
	raw, err := json.Marshal(s.Manifest["tabs"])
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	count = 0
	for _, row := range rows {
		if row["category"] == "Schedule" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("schedule rows=%d: %s", count, fixtureJSON(t, s.Manifest["tabs"]))
	}
}
