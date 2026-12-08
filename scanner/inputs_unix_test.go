//go:build unix

package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestInputFingerprintNeverOpensSpecialFiles(t *testing.T) {
	root := project(t, map[string]string{"main.go": "package app\nfunc Main(){}"})
	if err := syscall.Mkfifo(filepath.Join(root, "pending.go"), 0600); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 1)
	go func() {
		_, err := scanner.InputFingerprint(context.Background(), root, scanner.Options{})
		results <- err
	}()
	select {
	case err := <-results:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("fingerprint opened a source FIFO")
	}
	if err := os.Remove(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "go.mod"), 0600); err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := scanner.InputFingerprint(context.Background(), root, scanner.Options{})
		results <- err
	}()
	select {
	case err := <-results:
		if err == nil || !strings.Contains(err.Error(), "regular") {
			t.Fatalf("expected special-module error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("fingerprint opened a module FIFO")
	}
}
