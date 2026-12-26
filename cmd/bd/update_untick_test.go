package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/storage"
)

// acceptanceUpdateCase is one bd update --acceptance run.
type acceptanceUpdateCase struct {
	name, stored, rewrite string
	flags                 map[string]string
	refused               bool
}

func runAcceptanceCases(t *testing.T, cases []acceptanceUpdateCase) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			lifecycle := newDescriptionUpdateEnv(t)
			lifecycle.issue.AcceptanceCriteria = tt.stored
			flags := map[string]string{"acceptance": tt.rewrite}
			for k, v := range tt.flags {
				flags[k] = v
			}
			setUpdateFlags(t, flags)
			var runErr error
			stderr := captureStderr(t, func() { runErr = updateCmd.RunE(updateCmd, []string{"test-desc"}) })
			if tt.refused {
				if code, _ := exitCodeFromError(runErr); code != 1 || !strings.Contains(stderr, `"builds"`) || len(lifecycle.requests) != 0 {
					t.Fatalf("exit=%d requests=%d stderr=%q, want a refusal naming the box and no write", code, len(lifecycle.requests), stderr)
				}
				return
			}
			if runErr != nil {
				t.Fatalf("allowed rewrite failed: %v", runErr)
			}
			if got := lifecycle.requests[0].Patch.AcceptanceCriteria; !got.Set || got.Value != tt.rewrite {
				t.Errorf("acceptance patch = %+v, want %q", got, tt.rewrite)
			}
		})
	}
}

// TestUpdateAcceptanceRefusesUntick: an unticking rewrite is refused, names the box, writes nothing.
func TestUpdateAcceptanceRefusesUntick(t *testing.T) {
	runAcceptanceCases(t, []acceptanceUpdateCase{
		{name: "untick refused", stored: "- [x] builds\n- [ ] docs", rewrite: "- [ ] builds\n- [ ] docs", refused: true},
	})
}

// TestUpdateAcceptanceUntickFlag: --untick is the deliberate override.
func TestUpdateAcceptanceUntickFlag(t *testing.T) {
	runAcceptanceCases(t, []acceptanceUpdateCase{
		{name: "untick with --untick", stored: "- [x] builds\n- [ ] docs", rewrite: "- [ ] builds\n- [x] docs", flags: map[string]string{"untick": "true"}},
	})
}

// TestUpdateAcceptanceUntickAllowedCases: keeping every tick, adding a tick and changing a box's text are all written.
func TestUpdateAcceptanceUntickAllowedCases(t *testing.T) {
	runAcceptanceCases(t, []acceptanceUpdateCase{
		{name: "keeps every tick", stored: "- [x] builds\n- [x] docs", rewrite: "- [x] builds\n- [x] docs"},
		{name: "ticks a box", stored: "- [x] builds\n- [ ] docs", rewrite: "- [x] builds\n- [x] docs"},
		{name: "changes a box's text", stored: "- [x] builds", rewrite: "- [ ] builds the binary"},
	})
}

// TestUpdateAcceptanceUntickWithIfAcceptance: --if-acceptance is judged the same, and a tick-only rewrite is written.
func TestUpdateAcceptanceUntickWithIfAcceptance(t *testing.T) {
	const stored, ifAcceptance = "- [x] builds\n- [ ] docs", "if-acceptance"
	runAcceptanceCases(t, []acceptanceUpdateCase{
		{name: "untick refused", stored: stored, rewrite: "- [ ] builds\n- [ ] docs", flags: map[string]string{ifAcceptance: stored}, refused: true},
		{name: "untick with --untick is written", stored: stored, rewrite: "- [ ] builds\n- [ ] docs", flags: map[string]string{ifAcceptance: stored, "untick": "true"}},
		{name: "tick-only rewrite is written", stored: stored, rewrite: "- [x] builds\n- [x] docs", flags: map[string]string{ifAcceptance: stored}},
	})
}

// TestAcceptanceWriteRefusalUntickGuard pins the order acceptanceWriteRefusal
// judges an --acceptance write in: a stale --if-acceptance guard is the
// mismatch whether or not a tick is lost, and only a matching or absent guard
// reaches the untick refusal.
func TestAcceptanceWriteRefusalUntickGuard(t *testing.T) {
	t.Parallel()
	type want int
	const (
		write want = iota
		untickRefused
		guardMismatch
	)
	stored := "- [x] builds\n- [ ] docs"
	stale := "- [ ] builds\n- [ ] docs"
	lostTick := "- [ ] builds\n- [ ] docs"
	kept := "- [x] builds\n- [x] docs"
	storedSum := sha256.Sum256([]byte(stored))
	storedDigest := hex.EncodeToString(storedSum[:])
	tests := []struct {
		name        string
		replacement string
		expected    *string
		untick      bool
		want        want
	}{
		{name: "stale guard with a lost tick", replacement: lostTick, expected: &stale, want: guardMismatch},
		{name: "stale guard without a lost tick", replacement: kept, expected: &stale, want: guardMismatch},
		{name: "stale guard with a lost tick and --untick", replacement: lostTick, expected: &stale, untick: true, want: guardMismatch},
		{name: "matching guard with a lost tick", replacement: lostTick, expected: &stored, want: untickRefused},
		{name: "matching sha256 guard with a lost tick", replacement: lostTick, expected: &storedDigest, want: untickRefused},
		{name: "no guard with a lost tick", replacement: lostTick, want: untickRefused},
		{name: "matching guard without a lost tick", replacement: kept, expected: &stored, want: write},
		{name: "no guard without a lost tick", replacement: kept, want: write},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := acceptanceWriteRefusal(stored, tt.replacement, tt.expected, tt.untick)
			switch tt.want {
			case guardMismatch:
				if !errors.Is(err, storage.ErrAcceptanceMismatch) {
					t.Fatalf("err = %v, want ErrAcceptanceMismatch", err)
				}
			case untickRefused:
				if err == nil || errors.Is(err, storage.ErrAcceptanceMismatch) {
					t.Fatalf("err = %v, want an untick refusal that is not a guard mismatch", err)
				}
			case write:
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
			}
		})
	}
}
