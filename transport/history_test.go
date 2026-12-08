package transport

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func runGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}
func gitRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "config", "user.name", "Test User")
	runGit(t, root, "config", "user.email", "test@example.com")
	runGit(t, root, "config", "commit.gpgsign", "false")
	return root
}
func commit(t *testing.T, root, path, content, message string) {
	t.Helper()
	writeTestFile(t, root, path, content)
	runGit(t, root, "add", "--", path)
	runGit(t, root, "commit", "-q", "-m", message)
}
func TestGitHistoryInitialLaterUntrackedAndPunctuation(t *testing.T) {
	root := gitRepo(t)
	ctx := context.Background()
	first := "package example\n// hello\n"
	second := "package example\n// goodbye\n"
	commit(t, root, "foo.go", first, "Add foo")
	history, err := FileHistory(ctx, root, "foo.go")
	if err != nil {
		t.Fatal(err)
	}
	if history["authorName"] != "Test User" || history["authorEmail"] != "test@example.com" || history["subject"] != "Add foo" || len(history["hash"].(string)) != 40 || !strings.Contains(history["diff"].(string), "new file mode") || history["newContent"] != first || history["oldContent"] != nil || history["truncated"] != false || history["remoteCommitUrl"] != nil {
		t.Fatalf("initial: %v", history)
	}
	if len(history["shortHash"].(string)) != 7 || !strings.Contains(history["diff"].(string), "--- /dev/null") || history["newContentTruncated"] != false || history["oldContentTruncated"] != false {
		t.Fatalf("initial commit detail: %v", history)
	}
	message := `fix: handle "quotes" & pipes | ok`
	commit(t, root, "foo.go", second, message)
	history, err = FileHistory(ctx, root, "foo.go")
	if err != nil {
		t.Fatal(err)
	}
	if history["subject"] != message || history["oldContent"] != first || history["newContent"] != second || !strings.Contains(history["diff"].(string), "-// hello") || !strings.Contains(history["diff"].(string), "+// goodbye") || strings.Contains(history["diff"].(string), "new file mode") {
		t.Fatalf("later: %v", history)
	}
	writeTestFile(t, root, "untracked.go", "package example")
	history, err = FileHistory(ctx, root, "untracked.go")
	if err != nil || history != nil {
		t.Fatalf("untracked: %v %v", history, err)
	}
	bare := t.TempDir()
	writeTestFile(t, bare, "foo.go", "package example")
	history, err = FileHistory(ctx, bare, "foo.go")
	if err != nil || history != nil {
		t.Fatal("nonrepository not graceful")
	}
}
func TestGitHistoryBoundedAndNested(t *testing.T) {
	root := gitRepo(t)
	content := "package example\n" + strings.Repeat("// line of source\n", 30000)
	commit(t, root, "app/big.go", content, "big")
	history, err := FileHistory(context.Background(), filepath.Join(root, "app"), "big.go")
	if err != nil {
		t.Fatal(err)
	}
	if history["truncated"] != true || history["newContentTruncated"] != true || !strings.Contains(history["diff"].(string), "[diff truncated") || len(history["newContent"].(string)) > 200000 {
		t.Fatalf("boundaries: %v", history["truncated"])
	}
	if !strings.HasPrefix(history["newContent"].(string), "package example") {
		t.Fatal("nested blob path wrong")
	}
}
func TestGitHistoryMerge(t *testing.T) {
	root := gitRepo(t)
	commit(t, root, "shared.go", "package example\n// base\n", "initial")
	runGit(t, root, "checkout", "-q", "-b", "branch-a")
	commit(t, root, "shared.go", "package example\n// branch\n", "branch")
	runGit(t, root, "checkout", "-q", "main")
	commit(t, root, "shared.go", "package example\n// main\n", "main")
	cmd := exec.Command("git", "-C", root, "merge", "--no-edit", "branch-a")
	if err := cmd.Run(); err == nil {
		t.Fatal("expected merge conflict")
	}
	writeTestFile(t, root, "shared.go", "package example\n// resolved\n")
	runGit(t, root, "add", "shared.go")
	runGit(t, root, "commit", "-q", "-m", "Resolve merge")
	history, err := FileHistory(context.Background(), root, "shared.go")
	if err != nil || history["subject"] != "Resolve merge" || history["authorName"] != "Test User" {
		t.Fatalf("merge: %v %v", history, err)
	}
	if _, ok := history["diff"].(string); !ok {
		t.Fatal("merge diff not string")
	}
}
func TestGitRemoteURLsStripCredentials(t *testing.T) {
	for _, c := range []struct{ remote, want string }{{"https://github.com/acme/widgets.git", "https://github.com/acme/widgets/commit/abc"}, {"git@github.com:acme/widgets.git", "https://github.com/acme/widgets/commit/abc"}, {"ssh://git@github.com/acme/widgets.git", "https://github.com/acme/widgets/commit/abc"}, {"git@gitlab.company.com:team/sub/widgets.git", "https://gitlab.company.com/team/sub/widgets/-/commit/abc"}, {"https://bitbucket.org/acme/widgets.git", "https://bitbucket.org/acme/widgets/commits/abc"}, {"https://oauth2:SECRETTOKEN@gitlab.company.com/acme/widgets.git?token=secret#fragment", "https://gitlab.company.com/acme/widgets/-/commit/abc"}} {
		if got := commitURL(c.remote, "abc"); got != c.want {
			t.Fatalf("%s -> %v", c.remote, got)
		}
	}
	for _, remote := range []string{"not-a-url", "file:///tmp/a", "https:///a"} {
		if got := commitURL(remote, "abc"); got != nil {
			t.Fatalf("accepted remote %s", remote)
		}
	}
}
func TestGitChurnCountsAuthorsWindowNestedAndBounds(t *testing.T) {
	root := gitRepo(t)
	ctx := context.Background()
	if got := Churn(ctx, root, "5 years ago", 200000); len(got) != 0 {
		t.Fatal("empty repo churn")
	}
	if got := Churn(ctx, t.TempDir(), "5 years ago", 200000); len(got) != 0 {
		t.Fatal("nonrepo churn")
	}
	commit(t, root, "foo.go", "package example\n// one", "first")
	runGit(t, root, "config", "user.name", "New Author")
	commit(t, root, "foo.go", "package example\n// two", "second")
	commit(t, root, "app/bar.go", "package bar", "bar")
	churn := Churn(ctx, root, "5 years ago", 200000)
	if churn["foo.go"]["commitCount"] != 2 || churn["foo.go"]["lastAuthor"] != "New Author" || churn["app/bar.go"]["commitCount"] != 1 {
		t.Fatalf("churn %v", churn)
	}
	if _, err := time.Parse("2006-01-02", churn["foo.go"]["lastChangedAt"].(string)); err != nil {
		t.Fatal(err)
	}
	nested := Churn(ctx, filepath.Join(root, "app"), "5 years ago", 200000)
	if len(nested) != 1 || nested["bar.go"]["commitCount"] != 1 {
		t.Fatalf("nested churn %v", nested)
	}
	if bounded := Churn(ctx, root, "5 years ago", 20); bounded == nil {
		t.Fatal("truncated output failed")
	}
	writeTestFile(t, root, "old.go", "package old")
	runGit(t, root, "add", "old.go")
	cmd := exec.Command("git", "-C", root, "commit", "-q", "-m", "old")
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2015-01-01T12:00:00Z", "GIT_COMMITTER_DATE=2015-01-01T12:00:00Z")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("old commit %s %v", output, err)
	}
	commit(t, root, "recent.go", "package recent", "recent")
	churn = Churn(ctx, root, "1 year ago", 200000)
	if churn["old.go"] != nil || churn["recent.go"]["commitCount"] != 1 {
		t.Fatalf("window %v", churn)
	}
}
func TestGitChurnExcludesMerges(t *testing.T) {
	root := gitRepo(t)
	commit(t, root, "shared.go", "package example\n// base", "initial")
	runGit(t, root, "checkout", "-q", "-b", "branch-a")
	commit(t, root, "other.go", "package example", "branch")
	runGit(t, root, "checkout", "-q", "main")
	commit(t, root, "shared.go", "package example\n// main", "main")
	runGit(t, root, "merge", "--no-edit", "branch-a")
	churn := Churn(context.Background(), root, "5 years ago", 200000)
	if churn["shared.go"]["commitCount"] != 2 || churn["other.go"]["commitCount"] != 1 {
		t.Fatalf("merge inflated churn %v", churn)
	}
}
func TestRankRiskMaximumStampMissingAndLimit(t *testing.T) {
	node := func(id, file string, cc int) brain.Node {
		data := map[string]any{"file": file}
		if cc > 0 {
			data["metrics"] = map[string]any{"cyclomaticComplexity": cc}
		}
		return brain.Node{ID: id, Type: "action", Data: data}
	}
	g := brain.Graph{Nodes: []brain.Node{node("a", "controller.go", 3), node("b", "controller.go", 9), node("model", "model.go", 0), node("missing", "untouched.go", 20), node("low", "low.go", 2), node("mid", "mid.go", 5)}}
	churn := map[string]map[string]any{"controller.go": {"commitCount": 10, "lastChangedAt": "2026-01-01"}, "model.go": {"commitCount": 5}, "low.go": {"commitCount": 1}, "mid.go": {"commitCount": 5}}
	ranked := RankRisk(&g, churn, 2)
	if len(ranked) != 2 || ranked[0]["file"] != "controller.go" || ranked[0]["riskScore"] != 90 || ranked[0]["maxComplexity"] != 9 || ranked[1]["file"] != "mid.go" {
		t.Fatalf("ranking %v", ranked)
	}
	if g.Nodes[2].Data["churn"] == nil || g.Nodes[3].Data["churn"] != nil {
		t.Fatal("churn stamps wrong")
	}
}
func TestEngineChurnInGraphTabsAndFingerprint(t *testing.T) {
	root := gitRepo(t)
	commit(t, root, "main.go", "package main\nfunc Index(){}", "first")
	e, err := NewEngine(root, "", func(context.Context) (*brain.Scan, error) { return sampleScan(root), nil })
	if err != nil {
		t.Fatal(err)
	}
	scan, err := e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	before, err := e.InputFingerprint(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "commit", "--allow-empty", "-q", "-m", "irrelevant empty")
	commit(t, root, "main.go", "package main\nfunc Index(){}\n// touched", "second")
	after, _ := e.InputFingerprint(context.Background())
	if before == after {
		t.Fatal("history change did not invalidate")
	}
	scan, err = e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	ranked := scan.Manifest["riskiestFiles"].([]any)
	if len(ranked) == 0 || ranked[0].(map[string]any)["riskScore"] != float64(6) {
		t.Fatalf("ranked %v", ranked)
	}
	found := false
	for _, g := range scan.Tabs {
		for _, n := range g.Nodes {
			if n.ID == "fn::app/orders.Index" {
				found = true
				if n.Data["churn"].(map[string]any)["commitCount"] != float64(2) {
					t.Fatal("tab churn missing")
				}
			}
		}
	}
	if !found {
		t.Fatal("no fixture tab method")
	}
	e.DisableChurn = true
	e.Scan = func(context.Context) (*brain.Scan, error) {
		s := sampleScan(root)
		delete(s.Manifest, "riskiestFiles")
		return s, nil
	}
	scan, err = e.Refresh(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := scan.Manifest["riskiestFiles"]; ok {
		t.Fatal("disabled churn still ranked")
	}
}

func TestHistoryActualOrigin(t *testing.T) {
	root := gitRepo(t)
	commit(t, root, "main.go", "package main", "initial")
	runGit(t, root, "remote", "add", "origin", "https://user:SECRETTOKEN@github.com/acme/repo.git")
	history, err := FileHistory(context.Background(), root, "main.go")
	if err != nil {
		t.Fatal(err)
	}
	if history["remoteCommitUrl"] != "https://github.com/acme/repo/commit/"+history["hash"].(string) {
		t.Fatalf("actual origin %v", history["remoteCommitUrl"])
	}
}
