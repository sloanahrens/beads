//go:build cgo

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/types"
)

func TestValidateIssueUpdatable(t *testing.T) {
	if err := validateIssueUpdatable("x", nil); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if err := validateIssueUpdatable("x", &types.Issue{IsTemplate: false}); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if err := validateIssueUpdatable("bd-1", &types.Issue{IsTemplate: true}); err == nil {
		t.Fatalf("expected error")
	}
}

func TestValidateIssueClosable(t *testing.T) {
	if err := validateIssueClosable("x", nil, "alice", false); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if err := validateIssueClosable("bd-1", &types.Issue{IsTemplate: true}, "alice", false); err == nil {
		t.Fatalf("expected template close error")
	}
	if err := validateIssueClosable("bd-2", &types.Issue{Status: types.StatusPinned}, "alice", false); err == nil {
		t.Fatalf("expected pinned close error")
	}
	if err := validateIssueClosable("bd-2", &types.Issue{Status: types.StatusPinned}, "alice", true); err != nil {
		t.Fatalf("expected pinned close to succeed with force, got %v", err)
	}

	// ga-z3vht: pinned=true protects the bead independently of status, so
	// `bd close` refuses it without --force on both the direct and proxied path.
	booleanPinned := &types.Issue{Status: types.StatusOpen, Pinned: true}
	if err := validateIssueClosable("bd-6", booleanPinned, "alice", false); err == nil {
		t.Fatalf("expected boolean-pinned close error")
	}
	if err := validateIssueClosable("bd-6", booleanPinned, "alice", true); err != nil {
		t.Fatalf("expected boolean-pinned close to succeed with force, got %v", err)
	}

	// ga-ktn9pe.4.8: a closed row carrying pinned=true is the residue left by a
	// forced close, and this guard still refuses it — closed status earns no
	// exemption from the boolean trigger. Idempotent re-close was restored by
	// ORDERING instead: cmd/bd/close.go and close_proxied_server.go skip close
	// validation entirely for a row already closed at resolve time, so this guard
	// is never reached on the no-op retry. Do not "simplify" it by exempting
	// closed here — that would also disarm the guard on live status transitions.
	closedPinnedResidue := &types.Issue{Status: types.StatusClosed, Pinned: true}
	if err := validateIssueClosable("bd-7", closedPinnedResidue, "alice", false); err == nil {
		t.Fatalf("expected closed+pinned residue to refuse a plain close")
	}
	if err := validateIssueClosable("bd-7", closedPinnedResidue, "alice", true); err != nil {
		t.Fatalf("expected closed+pinned residue close to succeed with force, got %v", err)
	}

	// be-035: actor != assignee must be refused without --force.
	mismatched := &types.Issue{Assignee: "bob"}
	if err := validateIssueClosable("bd-3", mismatched, "alice", false); err == nil {
		t.Fatalf("expected actor/assignee mismatch error")
	}
	// --force overrides the authority check.
	if err := validateIssueClosable("bd-3", mismatched, "alice", true); err != nil {
		t.Fatalf("expected close to succeed with force despite mismatch, got %v", err)
	}
	// Same-actor close is allowed.
	if err := validateIssueClosable("bd-4", &types.Issue{Assignee: "alice"}, "alice", false); err != nil {
		t.Fatalf("expected matching-assignee close to succeed, got %v", err)
	}
	// Unassigned beads can be closed by anyone (lots of bd's flow involves
	// closing beads nobody claimed).
	if err := validateIssueClosable("bd-5", &types.Issue{Assignee: ""}, "alice", false); err != nil {
		t.Fatalf("expected unassigned close to succeed, got %v", err)
	}
}

// hookedSeatStore adds the custom-status read a --status update makes.
type hookedSeatStore struct{ *descriptionGuardStore }

func (hookedSeatStore) GetCustomStatuses(context.Context) ([]string, error) { return nil, nil }

// TestHookedSeatUpdateCallSite runs updateCmd.RunE on a polecat's hooked bead as
// a crew actor: one row per guard flag, and one for --force.
func TestHookedSeatUpdateCallSite(t *testing.T) {
	tests := []struct {
		name    string
		flags   map[string]string
		refused bool
	}{
		{"assignee-only refused", map[string]string{"assignee": "beads/crew/seagull"}, true},
		{"status-only refused", map[string]string{"status": "open"}, true},
		{"--if-assignee passes", map[string]string{"assignee": "beads/crew/seagull", "if-assignee": "beads/polecats/abacus"}, false},
		{"--if-status passes", map[string]string{"status": "open", "if-status": "hooked"}, false},
		{"--claim passes", map[string]string{"assignee": "beads/crew/seagull", "claim": "true"}, false},
		{"--force passes", map[string]string{"assignee": "beads/crew/seagull", "force": "true"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lifecycle := newDescriptionUpdateEnv(t)
			lifecycle.issue.Status = types.StatusHooked
			lifecycle.issue.Assignee = "beads/polecats/abacus"
			store = hookedSeatStore{&descriptionGuardStore{issue: lifecycle.issue}}
			actor = "beads/crew/seagull"
			setUpdateFlags(t, tc.flags)

			var runErr error
			stderr := captureStderr(t, func() {
				runErr = updateCmd.RunE(updateCmd, []string{"test-desc"})
			})
			refused := strings.Contains(stderr, "hooked by polecat seat")
			if refused != tc.refused || (!refused && runErr != nil) {
				t.Fatalf("refused = %v, want %v; err = %v\nstderr:\n%s", refused, tc.refused, runErr, stderr)
			}
			wantWrites := 1
			if tc.refused {
				wantWrites = 0
			}
			if n := len(lifecycle.requests); n != wantWrites {
				t.Fatalf("performed %d mutation(s), want %d", n, wantWrites)
			}
		})
	}
}
