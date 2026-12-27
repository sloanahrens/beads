package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/steveyegge/beads/internal/types"
)

// wispPurgeFakeReader overrides only the reads findParentMolecules and
// filterOpenMoleculeSteps issue; other molReader methods panic through nil.
type wispPurgeFakeReader struct {
	molReader
	deps            map[string][]*types.Dependency
	issues          map[string]*types.Issue
	depsErr         error
	issuesErr       error
	calls, failCall int
}

func (f *wispPurgeFakeReader) GetDependencyRecordsForIssues(context.Context, []string) (map[string][]*types.Dependency, error) {
	return f.deps, f.depsErr
}
func (f *wispPurgeFakeReader) GetIssuesByIDs(_ context.Context, ids []string) ([]*types.Issue, error) {
	f.calls++
	if f.failCall == f.calls {
		return nil, f.issuesErr
	}
	var out []*types.Issue
	for _, id := range ids {
		if issue := f.issues[id]; issue != nil {
			out = append(out, issue)
		}
	}
	return out, nil
}
func TestWispPurgeClosedFilterOpenMolecules(t *testing.T) {
	t.Parallel()
	depErr, parentErr := errors.New("dependency read failed"), errors.New("parent read failed")
	openRoot := &types.Issue{ID: "open-mol", Status: types.StatusOpen, IssueType: types.TypeMolecule}
	closedRoot := &types.Issue{ID: "closed-mol", Status: types.StatusClosed, IssueType: types.TypeMolecule}
	openStep := &types.Issue{ID: "open-step", Status: types.StatusClosed, IssueType: types.TypeTask}
	closedStep := &types.Issue{ID: "closed-step", Status: types.StatusClosed, IssueType: types.TypeTask}
	orphan := &types.Issue{ID: "orphan-step", Status: types.StatusClosed, IssueType: types.TypeTask}
	newFake := func() *wispPurgeFakeReader {
		return &wispPurgeFakeReader{
			deps: map[string][]*types.Dependency{
				openStep.ID:   {{IssueID: openStep.ID, DependsOnID: openRoot.ID, Type: types.DepParentChild}},
				closedStep.ID: {{IssueID: closedStep.ID, DependsOnID: closedRoot.ID, Type: types.DepParentChild}},
			},
			issues: map[string]*types.Issue{openRoot.ID: openRoot, closedRoot.ID: closedRoot},
		}
	}
	cases := []struct {
		name     string
		depsErr  error
		failCall int
		inputs   []*types.Issue
		wantErr  error
		wantIDs  []string
		wantOpen int
	}{
		{"failing dependency read", depErr, 0, []*types.Issue{openStep, closedStep}, depErr, nil, 0},
		{"failing parent fetch", nil, 1, []*types.Issue{openStep, closedStep}, parentErr, nil, 0},
		{"failing parent status fetch", nil, 2, []*types.Issue{openStep, closedStep}, parentErr, nil, 0},
		{"step of open molecule is kept", nil, 0, []*types.Issue{openStep}, nil, nil, 1},
		{"step of closed molecule selected", nil, 0, []*types.Issue{closedStep}, nil, []string{closedStep.ID}, 0},
		{"standalone closed wisp selected", nil, 0, []*types.Issue{orphan}, nil, []string{orphan.ID}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFake()
			f.depsErr, f.failCall, f.issuesErr = tc.depsErr, tc.failCall, parentErr
			got, open, err := filterOpenMoleculeSteps(context.Background(), f, tc.inputs)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			var ids []string
			for _, issue := range got {
				ids = append(ids, issue.ID)
			}
			if !slices.Equal(ids, tc.wantIDs) || open != tc.wantOpen {
				t.Errorf("candidates = %v, openCount = %d; want %v, %d", ids, open, tc.wantIDs, tc.wantOpen)
			}
		})
	}
}
