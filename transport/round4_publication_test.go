package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	brain "github.com/jyoungblood/laravel-brain-go"
	"os"
	"testing"
)

func TestRound4CancellationDuringScanRetainsPublishedSnapshot(t *testing.T) {
	e := testEngine(t)
	before, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Scan = func(context.Context) (*brain.Scan, error) {
		cancel()
		next := sampleScan(e.Project)
		next.Manifest["project"] = "cancelled"
		return next, nil
	}
	if _, err := e.Refresh(ctx, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled scan published with error=%v", err)
	}
	after, err := os.ReadFile(e.SnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("cancellation replaced persisted snapshot")
	}
	current, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	if current.Manifest["project"] == "cancelled" {
		t.Error("cancellation replaced in-memory snapshot")
	}
}

func TestRound4ReusedScannerSnapshotCannotMutateFailedPublication(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "main.go", "package main")
	shared := sampleScan(root)
	e, err := NewEngine(root, "", func(context.Context) (*brain.Scan, error) { return shared, nil })
	if err != nil {
		t.Fatal(err)
	}
	e.DisableChurn = true
	if _, err := e.Refresh(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	before, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	prior, _ := json.Marshal(before)
	e.SnapshotPath = t.TempDir()
	if _, err := e.Refresh(context.Background(), true); err == nil {
		t.Fatal("directory accepted as snapshot file")
	}
	after, err := e.Current()
	if err != nil {
		t.Fatal(err)
	}
	current, _ := json.Marshal(after)
	if !bytes.Equal(prior, current) {
		t.Fatal("failed refresh mutated published snapshot through reused scanner result")
	}
}
