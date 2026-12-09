package main

import (
	"strings"
	"testing"
)

// TestUpdateAcceptanceRefusesUntick: an unticking rewrite is refused, names the box, writes nothing.
func TestUpdateAcceptanceRefusesUntick(t *testing.T) {
	tests := []struct{ name, description, stored string }{
		{name: "criteria column", stored: "- [x] builds\n- [ ] docs"},
		{name: "description section", description: "## Acceptance\n\n- [x] builds\n- [ ] docs\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lifecycle := newDescriptionUpdateEnv(t)
			lifecycle.issue.Description, lifecycle.issue.AcceptanceCriteria = tt.description, tt.stored
			setUpdateFlags(t, map[string]string{"acceptance": "- [ ] builds\n- [ ] docs"})
			var runErr error
			stderr := captureStderr(t, func() { runErr = updateCmd.RunE(updateCmd, []string{"test-desc"}) })
			if code, _ := exitCodeFromError(runErr); code != 1 || !strings.Contains(stderr, `"builds"`) {
				t.Fatalf("exit=%d stderr=%q, want a refusal naming the box", code, stderr)
			}
			if len(lifecycle.requests) != 0 {
				t.Errorf("refused write made %d mutation(s), want none", len(lifecycle.requests))
			}
		})
	}
}

// TestUpdateAcceptanceUntickFlag: --untick is the deliberate override.
func TestUpdateAcceptanceUntickFlag(t *testing.T) {
	lifecycle := newDescriptionUpdateEnv(t)
	lifecycle.issue.AcceptanceCriteria = "- [x] builds\n- [ ] docs"
	setUpdateFlags(t, map[string]string{"acceptance": "- [ ] builds\n- [x] docs", "untick": "true"})
	if err := updateCmd.RunE(updateCmd, []string{"test-desc"}); err != nil {
		t.Fatalf("--untick rewrite failed: %v", err)
	}
	if got := lifecycle.requests[0].Patch.AcceptanceCriteria; !got.Set || got.Value != "- [ ] builds\n- [x] docs" {
		t.Errorf("acceptance patch = %+v, want the --untick rewrite", got)
	}
}

// TestUpdateAcceptanceUntickAllowedCases: keeping every tick, adding a tick, changing text are written.
func TestUpdateAcceptanceUntickAllowedCases(t *testing.T) {
	tests := []struct{ name, stored, rewrite string }{
		{name: "keeps every tick", stored: "- [x] builds\n- [x] docs", rewrite: "- [x] builds\n- [x] docs"},
		{name: "ticks a box", stored: "- [x] builds\n- [ ] docs", rewrite: "- [x] builds\n- [x] docs"},
		{name: "changes a box's text", stored: "- [x] builds", rewrite: "- [ ] builds the binary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lifecycle := newDescriptionUpdateEnv(t)
			lifecycle.issue.AcceptanceCriteria = tt.stored
			setUpdateFlags(t, map[string]string{"acceptance": tt.rewrite})
			if err := updateCmd.RunE(updateCmd, []string{"test-desc"}); err != nil {
				t.Fatalf("allowed rewrite failed: %v", err)
			}
			if got := lifecycle.requests[0].Patch.AcceptanceCriteria; !got.Set || got.Value != tt.rewrite {
				t.Errorf("acceptance patch = %+v, want %q", got, tt.rewrite)
			}
		})
	}
}
