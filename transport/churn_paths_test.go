package transport

import (
	"context"
	"testing"
)

func TestGitChurnPreservesUnusualSourcePaths(t *testing.T) {
	root := gitRepo(t)
	paths := []string{"@@handler.go", "quote\"handler.go", "tab\thandler.go", "line\nbreak.go", "ordinary.go", "\nleading.go", "日本.go"}
	for _, path := range paths {
		writeTestFile(t, root, path, "package example\n")
	}
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-q", "-m", "add unusual paths")
	commit(t, root, paths[0], "package example\n// changed\n", "change marker path")
	got := Churn(context.Background(), root, "5 years ago", 200000)
	if len(got) != len(paths) {
		t.Errorf("path count = %d, want %d: %#v", len(got), len(paths), got)
	}
	for _, path := range paths {
		want := 1
		if path == paths[0] {
			want = 2
		}
		if got[path]["commitCount"] != want || got[path]["lastAuthor"] != "Test User" {
			t.Errorf("churn for %q = %#v, want %d commits by Test User", path, got[path], want)
		}
	}
}

func TestGitChurnTruncationNeverInventsPaths(t *testing.T) {
	text := "\x002026-12-07\x00New Author\x00\n@@handler.go\x00line\nbreak.go\x00\x002026-12-06\x00Old Author\x00\n@@handler.go\x00"
	for limit := 0; limit <= len(text); limit++ {
		got := parseChurn(text[:limit])
		for path, row := range got {
			if path != "@@handler.go" && path != "line\nbreak.go" {
				t.Fatalf("limit %d invented path %q", limit, path)
			}
			if row["lastAuthor"] != "New Author" || row["lastChangedAt"] != "2026-12-07" {
				t.Fatalf("limit %d corrupted newest metadata: %#v", limit, row)
			}
		}
	}
	if got := parseChurn(text); got["@@handler.go"]["commitCount"] != 2 || got["line\nbreak.go"]["commitCount"] != 1 {
		t.Fatal(got)
	}
}
