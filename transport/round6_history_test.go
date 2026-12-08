package transport

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFileHistoryPreservesWhitespaceInProjectPrefix(t *testing.T) {
	for _, directory := range []string{" app", "\tapp", "\napp"} {
		t.Run(directory, func(t *testing.T) {
			root := gitRepo(t)
			file := filepath.Join(directory, "handler.go")
			first, second := "package example\n// first\n", "package example\n// second\n"
			commit(t, root, file, first, "first")
			commit(t, root, file, second, "second")
			got, err := FileHistory(context.Background(), filepath.Join(root, directory), "handler.go")
			if err != nil {
				t.Fatal(err)
			}
			if got["oldContent"] != first || got["newContent"] != second {
				t.Fatalf("nested history lost source content: old=%q new=%q", got["oldContent"], got["newContent"])
			}
		})
	}
}
