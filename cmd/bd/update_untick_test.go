package main

import (
	"strings"
	"testing"
)

// runAcceptanceUpdate wires the fake env and runs bd update with the given flags.
func runAcceptanceUpdate(t *testing.T, stored string, flags map[string]string) (*recordingUpdateLifecycle, error, string) {
	t.Helper()
	lifecycle := newDescriptionUpdateEnv(t)
	lifecycle.issue.AcceptanceCriteria = stored
	setUpdateFlags(t, flags)
	var runErr error
	stderr := captureStderr(t, func() { runErr = updateCmd.RunE(updateCmd, []string{"test-desc"}) })
	return lifecycle, runErr, stderr
}

// requireRefused: exit 1 naming the box, and no mutation.
func requireRefused(t *testing.T, lifecycle *recordingUpdateLifecycle, runErr error, stderr string) {
	t.Helper()
	if code, _ := exitCodeFromError(runErr); code != 1 || !strings.Contains(stderr, `"builds"`) || len(lifecycle.requests) != 0 {
		t.Fatalf("exit=%d requests=%d stderr=%q, want a refusal naming the box and no write", code, len(lifecycle.requests), stderr)
	}
}

// requireWritten: the acceptance patch carries want.
func requireWritten(t *testing.T, lifecycle *recordingUpdateLifecycle, runErr error, want string) {
	t.Helper()
	if runErr != nil {
		t.Fatalf("allowed rewrite failed: %v", runErr)
	}
	if got := lifecycle.requests[0].Patch.AcceptanceCriteria; !got.Set || got.Value != want {
		t.Errorf("acceptance patch = %+v, want %q", got, want)
	}
}

// TestUpdateAcceptanceRefusesUntick: an unticking rewrite is refused, names the box, writes nothing.
func TestUpdateAcceptanceRefusesUntick(t *testing.T) {
	lifecycle, runErr, stderr := runAcceptanceUpdate(t, "- [x] builds\n- [ ] docs", map[string]string{"acceptance": "- [ ] builds\n- [ ] docs"})
	requireRefused(t, lifecycle, runErr, stderr)
}

// TestUpdateAcceptanceUntickFlag: --untick is the deliberate override.
func TestUpdateAcceptanceUntickFlag(t *testing.T) {
	const rewrite = "- [ ] builds\n- [x] docs"
	lifecycle, runErr, _ := runAcceptanceUpdate(t, "- [x] builds\n- [ ] docs", map[string]string{"acceptance": rewrite, "untick": "true"})
	requireWritten(t, lifecycle, runErr, rewrite)
}

// TestUpdateAcceptanceUntickAllowedCases: keeping every tick, adding a tick,
// changing a box's text are written as today.
func TestUpdateAcceptanceUntickAllowedCases(t *testing.T) {
	tests := []struct{ name, stored, rewrite string }{
		{"keeps every tick", "- [x] builds\n- [x] docs", "- [x] builds\n- [x] docs"},
		{"ticks a box", "- [x] builds\n- [ ] docs", "- [x] builds\n- [x] docs"},
		{"changes a box's text", "- [x] builds", "- [ ] builds the binary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lifecycle, runErr, _ := runAcceptanceUpdate(t, tt.stored, map[string]string{"acceptance": tt.rewrite})
			requireWritten(t, lifecycle, runErr, tt.rewrite)
		})
	}
}

// TestUpdateAcceptanceUntickWithIfAcceptance: the compare-and-set does not
// stand the refusal aside, and a tick-only rewrite under it is written.
func TestUpdateAcceptanceUntickWithIfAcceptance(t *testing.T) {
	const stored = "- [x] builds\n- [ ] docs"
	tests := []struct {
		name, rewrite string
		flags         map[string]string
		wantWrite     bool
	}{
		{"untick refused", "- [ ] builds\n- [ ] docs", map[string]string{"if-acceptance": stored}, false},
		{"untick with --untick is written", "- [ ] builds\n- [ ] docs", map[string]string{"if-acceptance": stored, "untick": "true"}, true},
		{"tick-only rewrite is written", "- [x] builds\n- [x] docs", map[string]string{"if-acceptance": stored}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flags := tt.flags
			flags["acceptance"] = tt.rewrite
			lifecycle, runErr, stderr := runAcceptanceUpdate(t, stored, flags)
			if tt.wantWrite {
				requireWritten(t, lifecycle, runErr, tt.rewrite)
			} else {
				requireRefused(t, lifecycle, runErr, stderr)
			}
		})
	}
}
