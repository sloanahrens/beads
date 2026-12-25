package domain

import (
	"context"
	"errors"
	"testing"

	"github.com/steveyegge/beads/internal/types"
)

// crossPrefixEdgeRepo counts the writes and answers the reads an edge add makes
// with "nothing in the way". Other methods are the embedded nil interface, so a
// refusal that reached one would panic.
type crossPrefixEdgeRepo struct {
	DependencySQLRepository
	inserts int
}

func (r *crossPrefixEdgeRepo) ValidateBlockingHierarchy(context.Context, *types.Dependency) error {
	return nil
}
func (r *crossPrefixEdgeRepo) HasCycle(context.Context, string, string) (bool, error) {
	return false, nil
}
func (r *crossPrefixEdgeRepo) WispSourceIDs(context.Context, []string) (map[string]struct{}, error) {
	return nil, nil
}
func (r *crossPrefixEdgeRepo) CycleThroughEdges(context.Context, [][2]string) (string, error) {
	return "", nil
}
func (r *crossPrefixEdgeRepo) Insert(context.Context, *types.Dependency, string, DepInsertOpts) error {
	r.inserts++
	return nil
}

// TestAddDependencyRefusesCrossPrefix pins that each add path refuses a plain
// cross-prefix target with ErrCrossPrefixDependency before writing anything, as
// issueops.AddDependencyInTx does. The last two rows are controls that must
// still be written.
func TestAddDependencyRefusesCrossPrefix(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	blocks := func(issueID, dependsOnID string) []*types.Dependency {
		return []*types.Dependency{{IssueID: issueID, DependsOnID: dependsOnID, Type: types.DepBlocks}}
	}
	single := func(uc DependencyUseCase, deps []*types.Dependency) error {
		return uc.AddDependency(ctx, deps[0], "actor")
	}
	wisp := func(uc DependencyUseCase, deps []*types.Dependency) error {
		return uc.AddWispDependency(ctx, deps[0], "actor")
	}
	batch := func(uc DependencyUseCase, deps []*types.Dependency) error {
		_, err := uc.AddDependencies(ctx, deps, "actor", BulkAddDepsOpts{})
		return err
	}

	tests := []struct {
		name        string
		add         func(DependencyUseCase, []*types.Dependency) error
		deps        []*types.Dependency
		wantErr     error
		wantInserts int
	}{
		{"AddDependency refuses a cross-prefix target", single, blocks("bd-1", "other-2"), ErrCrossPrefixDependency, 0},
		{"AddWispDependency refuses a cross-prefix target", wisp, blocks("bd-1", "other-2"), ErrCrossPrefixDependency, 0},
		{"AddDependencies writes none of a batch holding one", batch, append(blocks("bd-1", "bd-3"), blocks("bd-1", "other-2")...), ErrCrossPrefixDependency, 0},
		{"same-prefix target is written", single, blocks("bd-1", "bd-2"), nil, 1},
		{"external: target is written", single, blocks("bd-1", "external:other:cap"), nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := &crossPrefixEdgeRepo{}
			if err := tt.add(NewDependencyUseCase(repo), tt.deps); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if repo.inserts != tt.wantInserts {
				t.Fatalf("inserts = %d, want %d", repo.inserts, tt.wantInserts)
			}
		})
	}
}
