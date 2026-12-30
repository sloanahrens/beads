package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/storage"
)

type flattenStubStore struct {
	storage.DoltStorage
	gcErr error
}

func (s *flattenStubStore) Log(context.Context, int) ([]storage.CommitInfo, error) {
	return []storage.CommitInfo{{Hash: "h1"}, {Hash: "h2"}}, nil
}
func (s *flattenStubStore) Flatten(context.Context) error { return nil }
func (s *flattenStubStore) DoltGC(context.Context) error  { return s.gcErr }

func withFlattenStore(t *testing.T, stub storage.DoltStorage, json bool) {
	oldStore, oldForce, oldDryRun, oldJSON := store, flattenForce, flattenDryRun, jsonOutput
	t.Cleanup(func() {
		store, flattenForce, flattenDryRun, jsonOutput = oldStore, oldForce, oldDryRun, oldJSON
	})
	store, flattenForce, flattenDryRun, jsonOutput = stub, true, false, json
}

// TestFlattenDoltGCFailureExitsNonZero pins the post-squash exit, JSON and
// text contract when Dolt GC fails after the squash.
func TestFlattenDoltGCFailureExitsNonZero(t *testing.T) {
	stub := &flattenStubStore{gcErr: errors.New("dolt gc exploded")}
	for _, jsonMode := range []bool{false, true} {
		withFlattenStore(t, stub, jsonMode)
		var runErr error
		out := captureGCOutput(t, func() { runErr = flattenCmd.RunE(flattenCmd, nil) })
		if code, ok := exitCodeFromError(runErr); !ok || code == 0 {
			t.Fatalf("json=%v: bd flatten error = %v, want non-zero", jsonMode, runErr)
		}
		if jsonMode && (!strings.Contains(out, `"success": false`) || !strings.Contains(out, `"gc_error": "dolt gc exploded"`)) {
			t.Errorf("json missing success false/gc_error:\n%s", out)
		}
		if !jsonMode && (!strings.Contains(out, "Flattened 2 commits") || !strings.Contains(out, "Dolt GC failed")) {
			t.Errorf("text does not report the squash and GC failure:\n%s", out)
		}
	}
}
