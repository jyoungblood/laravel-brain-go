package transport

import (
	"context"
	"errors"
	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefreshCancellationDoesNotWaitForAnotherScanner(t *testing.T) {
	e := testEngine(t)
	entered, release := make(chan struct{}), make(chan struct{})
	e.Scan = func(context.Context) (*brain.Scan, error) {
		close(entered)
		<-release
		return sampleScan(e.Project), nil
	}
	first := make(chan error, 1)
	go func() { _, err := e.Refresh(context.Background(), true); first <- err }()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	second := make(chan error, 1)
	go func() { _, err := e.Refresh(ctx, true); second <- err }()
	time.Sleep(10 * time.Millisecond)
	cancel()
	select {
	case err := <-second:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("canceled refresh=%v", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Error("canceled request blocked behind unrelated scan")
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

func TestMethodFlowUsesTheEngineScannerSerialization(t *testing.T) {
	e := testEngine(t)
	entered, release := make(chan struct{}), make(chan struct{})
	var calls, active, maxActive atomic.Int32
	e.Scan = func(context.Context) (*brain.Scan, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for previous := maxActive.Load(); n > previous; previous = maxActive.Load() {
			if maxActive.CompareAndSwap(previous, n) {
				break
			}
		}
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return sampleScan(e.Project), nil
	}
	first := make(chan error, 1)
	go func() { _, err := e.Refresh(context.Background(), true); first <- err }()
	<-entered
	second := make(chan int, 1)
	go func() {
		second <- request(t, e.Handler("localhost:5175"), "GET", "api/method-flow?fqcn=app/orders&method=Index", "", nil).Code
	}()
	completed := false
	select {
	case status := <-second:
		completed = true
		t.Errorf("method-flow ran concurrently (status%d)", status)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if !completed {
		if status := <-second; status != 200 {
			t.Fatal(status)
		}
	}
	if maxActive.Load() != 1 {
		t.Fatalf("scanner concurrent calls=%d", maxActive.Load())
	}
}

func TestFileHistoryTreatsScannedPathsAsLiteral(t *testing.T) {
	root := gitRepo(t)
	commit(t, root, "literal[1].go", "package literal\n", "literal file")
	commit(t, root, "literal1.go", "package other\n", "unrelated pattern match")
	history, err := FileHistory(context.Background(), root, "literal[1].go")
	if err != nil || history == nil || history["subject"] != "literal file" || history["newContent"] != "package literal\n" {
		t.Fatalf("literal source resolved another history: %v %v", history, err)
	}
	if strings.Contains(history["diff"].(string), "package other") {
		t.Fatal("diff included another file")
	}
}

func TestSnapshotSourceSurvivesDeletionUntilRefreshSucceeds(t *testing.T) {
	const before = "package app;func Kept(){}"
	e := nativeSurfaceEngine(t, map[string]string{"kept.go": before, "main.go": "package app"}, scanner.Options{})
	if err := os.Remove(filepath.Join(e.Project, "kept.go")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, e.Project, "main.go", "package app;func (")
	if _, err := e.Refresh(context.Background(), false); err == nil {
		t.Fatal("invalid edit unexpectedly succeeded")
	}
	response := request(t, e.Handler("localhost:5175"), "GET", "api/source?path=kept.go", "", nil)
	if response.Code != 200 || decode(t, response)["content"] != before {
		t.Fatalf("last-good source unavailable: %d %s", response.Code, response.Body.String())
	}
	if _, err := ReadSource(e.Project, "kept.go"); !os.IsNotExist(err) {
		t.Fatalf("live source should remain missing: %v", err)
	}
}

func TestRulesPreflightRejectsDirectoryBeforeWritingAnyTarget(t *testing.T) {
	e := testEngine(t)
	if err := os.Mkdir(filepath.Join(e.Project, "CODEX.md"), 0700); err != nil {
		t.Fatal(err)
	}
	scan, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = GenerateRules(scan, e.Project, []string{"agents", "codex"}, true, false)
	if err == nil {
		t.Fatal("directory accepted as rules file")
	}
	if _, err = os.Stat(filepath.Join(e.Project, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("preflight failure still wrote earlier target: %v", err)
	}
}

func TestFileHistoryIgnoresInheritedGitRepositorySelection(t *testing.T) {
	root, other := gitRepo(t), gitRepo(t)
	commit(t, root, "work.go", "package selected\n", "selected history")
	commit(t, other, "work.go", "package unrelated\n", "unrelated history")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	history, err := FileHistory(context.Background(), root, "work.go")
	if err != nil || history == nil || history["subject"] != "selected history" {
		t.Fatalf("selected source used inherited repository: %v %v", history, err)
	}
}

func TestMethodFlowRejectsNilScannerResult(t *testing.T) {
	e := testEngine(t)
	e.Scan = func(context.Context) (*brain.Scan, error) { return nil, nil }
	response := request(t, e.Handler("localhost:5175"), "GET", "api/method-flow?fqcn=app/orders&method=Index", "", nil)
	if response.Code != 400 || !strings.Contains(response.Body.String(), "scanner returned no snapshot") {
		t.Fatalf("invalid scan status=%d %s", response.Code, response.Body.String())
	}
}

func TestFileHistoryIgnoresInheritedPathspecModes(t *testing.T) {
	root := gitRepo(t)
	commit(t, root, "work.go", "package selected\n", "selected history")
	for _, name := range []string{"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "1")
			history, err := FileHistory(context.Background(), root, "work.go")
			if err != nil || history == nil || history["subject"] != "selected history" {
				t.Fatalf("inherited pathspec mode changed selected history: %v %v", history, err)
			}
		})
	}
}
