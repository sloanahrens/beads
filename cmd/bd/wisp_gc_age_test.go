package main

import (
	"context"
	"testing"
	"time"

	"github.com/steveyegge/beads/internal/types"
)

// wispGCAgeFakeReader embeds molReader and overrides only the methods
// findAbandonedWisps calls; anything else panics through the nil interface.
type wispGCAgeFakeReader struct {
	molReader
	issues []*types.Issue
}

func (f *wispGCAgeFakeReader) SearchIssues(context.Context, string, types.IssueFilter) ([]*types.Issue, error) {
	return f.issues, nil
}
func (f *wispGCAgeFakeReader) GetBlockedIssues(context.Context, types.WorkFilter) ([]*types.BlockedIssue, error) {
	return nil, nil
}
func (f *wispGCAgeFakeReader) FindActiveHookBeads(context.Context) (map[string]bool, error) {
	return nil, nil
}
func (f *wispGCAgeFakeReader) GetCustomStatusesDetailed(context.Context) ([]types.CustomStatus, error) {
	return nil, nil
}
func (f *wispGCAgeFakeReader) IsInfraTypeCtx(context.Context, types.IssueType) bool { return false }
func (f *wispGCAgeFakeReader) FindWispDependentsRecursive(context.Context, []string) (map[string]bool, error) {
	return nil, nil
}

// TestWispGCAgeBoundary pins both sides of the age threshold. updated_at is a
// whole-second DATETIME the store rounds to the nearest second, so GC rounds
// now the same way: a wisp written just before the call can be stored up to
// half a second ahead and must still count as age zero.
func TestWispGCAgeBoundary(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 12, 0, 0, 700_000_000, time.UTC)
	roundedUp := now.Round(time.Second)
	if !roundedUp.After(now) {
		t.Fatalf("fixed now %v does not round up", now)
	}
	cases := []struct {
		name          string
		age           time.Duration
		updatedAt     time.Time
		wantCollected bool
	}{
		{"0s: stored at now rounded up is collected", 0, roundedUp, true},
		{"0s: stored a second after now rounded up is kept", 0, roundedUp.Add(time.Second), false},
		{"1h: exactly one hour old is collected", time.Hour, roundedUp.Add(-time.Hour), true},
		{"1h: a second younger is kept", time.Hour, roundedUp.Add(-time.Hour + time.Second), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			issue := &types.Issue{ID: "be-wisp-age-1", Title: tc.name, Status: types.StatusOpen, IssueType: types.TypeTask, UpdatedAt: tc.updatedAt}
			got, err := findAbandonedWisps(context.Background(), &wispGCAgeFakeReader{issues: []*types.Issue{issue}}, false, tc.age, nil, now)
			if err != nil {
				t.Fatalf("findAbandonedWisps: %v", err)
			}
			collected := len(got) == 1 && got[0].ID == issue.ID
			if collected != tc.wantCollected {
				t.Errorf("collected = %v, want %v (got %d issues)", collected, tc.wantCollected, len(got))
			}
		})
	}
}
