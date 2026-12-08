package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestInputFingerprintUsesSelectedBuildUniverseAndBounds(t *testing.T) {
	root := project(t, map[string]string{"main.go": "package app\nfunc Current(){}", "ignored/bad.go": "not Go", "hidden_test.go": "not Go", "vendor/bad.go": "not Go"})
	opts := scanner.Options{Exclude: []string{"ignored"}, MaxFileBytes: 128}
	before, err := scanner.InputFingerprint(context.Background(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "ignored/bad.go"), []byte(strings.Repeat("bad", 1000)), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := scanner.InputFingerprint(context.Background(), root, opts)
	if err != nil || before != after {
		t.Fatalf("excluded source affected fingerprint: %s %s %v", before, after, err)
	}
	if err = os.WriteFile(filepath.Join(root, "large.go"), []byte("package app\n//"+strings.Repeat("x", 256)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = scanner.InputFingerprint(context.Background(), root, opts); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("source size limit not enforced: %v", err)
	}
	if err = os.Remove(filepath.Join(root, "large.go")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err = os.WriteFile(filepath.Join(outside, "secret.go"), []byte("not valid source outside root"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	after, err = scanner.InputFingerprint(context.Background(), root, opts)
	if err != nil || before != after {
		t.Fatalf("outside symlink affected inputs: %s %s %v", before, after, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = scanner.InputFingerprint(ctx, root, opts); err != context.Canceled {
		t.Fatalf("cancellation=%v", err)
	}
}

func TestInputFingerprintSelectsTextTemplatesWithoutPrivateText(t *testing.T) {
	for _, custom := range []bool{false, true} {
		directory := "resources/views"
		opts := scanner.Options{}
		if custom {
			directory = "templates/mail"
			opts.ViewDirectories = []string{"templates/*"}
		}
		root := project(t, map[string]string{"main.go": "package app", directory + "/receipt.txt": "Hello", "private.txt": "private"})
		scan, err := scanner.Scan(context.Background(), root, opts)
		if err != nil {
			t.Fatal(err)
		}
		if scan.Sources[directory+"/receipt.txt"] != "Hello" {
			t.Fatal("selected text template not captured")
		}
		if _, exists := scan.Sources["private.txt"]; exists {
			t.Fatal("private text captured")
		}
		before, err := scanner.InputFingerprint(context.Background(), root, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "private.txt"), []byte("changed private"), 0600); err != nil {
			t.Fatal(err)
		}
		after, err := scanner.InputFingerprint(context.Background(), root, opts)
		if err != nil || before != after {
			t.Fatalf("private text affected fingerprint: %v", err)
		}
		if err = os.WriteFile(filepath.Join(root, directory, "receipt.txt"), []byte("Updated"), 0600); err != nil {
			t.Fatal(err)
		}
		after, err = scanner.InputFingerprint(context.Background(), root, opts)
		if err != nil || before == after {
			t.Fatalf("selected text edit was not tracked: %v", err)
		}
	}
}
