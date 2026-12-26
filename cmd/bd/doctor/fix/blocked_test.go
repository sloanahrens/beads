//go:build cgo

package fix

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/steveyegge/beads/internal/configfile"
	"github.com/steveyegge/beads/internal/storage/dolt"
	"github.com/steveyegge/beads/internal/storage/issueops"
	"github.com/steveyegge/beads/internal/testutil"
	"github.com/steveyegge/beads/internal/types"
)

// openBlockedRepairStore opens a fresh Dolt database, set up as dep_keys_test.go does.
func openBlockedRepairStore(t *testing.T) *dolt.DoltStore {
	t.Helper()
	testutil.RequireDoltBinary(t)
	requireFixDoltContainer(t)
	beadsDir := filepath.Join(t.TempDir(), ".beads")
	if err := os.MkdirAll(beadsDir, 0755); err != nil {
		t.Fatalf("create .beads: %v", err)
	}
	if err := (&configfile.Config{Database: "dolt", Backend: configfile.BackendDolt}).Save(beadsDir); err != nil {
		t.Fatalf("save config: %v", err)
	}
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand: %v", err)
	}
	store, err := dolt.New(context.Background(), &dolt.Config{
		Path:            filepath.Join(beadsDir, "dolt"),
		Database:        "fixblocked_" + hex.EncodeToString(buf),
		CreateIfMissing: true,
		MaxOpenConns:    1,
		CommitterName:   "test",
		CommitterEmail:  "test@example.com",
	})
	if err != nil {
		t.Fatalf("dolt.New: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SetConfig(context.Background(), "issue_prefix", "bm"); err != nil {
		t.Fatalf("SetConfig(issue_prefix): %v", err)
	}
	return store
}

// seedBlockedRepairPair commits bm-w blocked on bm-x through the normal write path.
func seedBlockedRepairPair(ctx context.Context, t *testing.T, store *dolt.DoltStore) {
	t.Helper()
	for _, id := range []string{"bm-w", "bm-x"} {
		iss := &types.Issue{ID: id, Title: id, Status: types.StatusOpen, Priority: 2, IssueType: types.TypeTask}
		if err := store.CreateIssue(ctx, iss, "tester"); err != nil {
			t.Fatalf("seed issue %s: %v", id, err)
		}
	}
	dep := &types.Dependency{IssueID: "bm-w", DependsOnID: "bm-x", Type: types.DepBlocks}
	if err := store.AddDependency(ctx, dep, "tester"); err != nil {
		t.Fatalf("seed dependency: %v", err)
	}
	if _, err := store.UnderlyingDB().ExecContext(ctx, "CALL DOLT_COMMIT('-Am', 'seed blocked pair')"); err != nil && !issueops.IsNothingToCommitError(err) {
		t.Fatalf("commit seed: %v", err)
	}
}

// TestRepairBlockedState_RefusesDirtyIssues: the full repair stages the whole
// `issues` table, so it must refuse while `issues` has uncommitted edits.
func TestRepairBlockedState_RefusesDirtyIssues(t *testing.T) {
	t.Parallel()
	store := openBlockedRepairStore(t)
	ctx := t.Context()
	db := store.UnderlyingDB()
	seedBlockedRepairPair(ctx, t, store)

	// Unrelated dirty edit the operator has not committed.
	if _, err := db.ExecContext(ctx, "UPDATE issues SET title = 'uncommitted edit' WHERE id = 'bm-x'"); err != nil {
		t.Fatalf("dirty issues: %v", err)
	}

	changed, err := repairBlockedState(ctx, db)
	if !errors.Is(err, issueops.ErrBlockedRecomputeDirtyGraph) {
		t.Fatalf("want ErrBlockedRecomputeDirtyGraph, got changed=%d err=%v", changed, err)
	}
	if changed != 0 {
		t.Fatalf("refused repair must report 0 rows, got %d", changed)
	}
	// The edit must remain uncommitted in the working set, not swept into a commit.
	rows, err := db.QueryContext(ctx,
		"SELECT DISTINCT table_name FROM dolt_status WHERE table_name IN ('issues','dependencies') ORDER BY table_name")
	if err != nil {
		t.Fatalf("query dolt_status: %v", err)
	}
	defer rows.Close()
	var dirty []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan dolt_status: %v", err)
		}
		dirty = append(dirty, name)
	}
	if len(dirty) != 1 || dirty[0] != "issues" {
		t.Fatalf("issues edit must still be dirty (unswept), got dirty=%v", dirty)
	}
}

// TestRepairBlockedState_RefusesDirtyDependencies: is_blocked is derived from
// `dependencies`, so the repair must refuse while dependency edits are uncommitted.
func TestRepairBlockedState_RefusesDirtyDependencies(t *testing.T) {
	t.Parallel()
	store := openBlockedRepairStore(t)
	ctx := t.Context()
	db := store.UnderlyingDB()
	seedBlockedRepairPair(ctx, t, store)

	// Uncommitted dependency-graph edit.
	if _, err := db.ExecContext(ctx, "DELETE FROM dependencies WHERE issue_id = 'bm-w'"); err != nil {
		t.Fatalf("dirty dependencies: %v", err)
	}

	changed, err := repairBlockedState(ctx, db)
	if !errors.Is(err, issueops.ErrBlockedRecomputeDirtyGraph) {
		t.Fatalf("want ErrBlockedRecomputeDirtyGraph, got changed=%d err=%v", changed, err)
	}
	if changed != 0 {
		t.Fatalf("refused repair must report 0 rows, got %d", changed)
	}
}

// blockedRepairIsBlocked reads an issue's is_blocked flag.
func blockedRepairIsBlocked(ctx context.Context, t *testing.T, db *sql.DB, id string) bool {
	t.Helper()
	var blocked bool
	if err := db.QueryRowContext(ctx, "SELECT is_blocked FROM issues WHERE id = ?", id).Scan(&blocked); err != nil {
		t.Fatalf("read is_blocked of %s: %v", id, err)
	}
	return blocked
}

// assertBlockedRepairGraphClean fails if issues or dependencies have uncommitted edits.
func assertBlockedRepairGraphClean(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(DISTINCT table_name) FROM dolt_status WHERE table_name IN ('issues','dependencies')").Scan(&n); err != nil {
		t.Fatalf("query dolt_status: %v", err)
	}
	if n != 0 {
		t.Fatalf("committable graph must be clean, got %d dirty table(s)", n)
	}
}

// TestRepairBlockedState_AllowsDirtyWisps pins the deliberate exclusion of the
// dolt-ignored wisp tables from the guard: a stale committed flag must still be
// repaired while the wisp tables are perpetually dirty.
func TestRepairBlockedState_AllowsDirtyWisps(t *testing.T) {
	t.Parallel()
	store := openBlockedRepairStore(t)
	ctx := t.Context()
	db := store.UnderlyingDB()
	seedBlockedRepairPair(ctx, t, store)

	// A throwaway wisp leaves the dolt-ignored wisp tables perpetually dirty.
	scratch := &types.Issue{ID: "bm-wisp", Title: "scratch", Status: types.StatusOpen, Priority: 2, IssueType: types.TypeTask}
	if err := store.CreateIssue(ctx, scratch, "tester"); err != nil {
		t.Fatalf("create scratch issue: %v", err)
	}
	if err := store.UpdateIssue(ctx, "bm-wisp", map[string]interface{}{"no_history": true}, "tester"); err != nil {
		t.Fatalf("demote scratch to wisp: %v", err)
	}

	// Commit a stale is_blocked so only the ignored wisp tables remain dirty.
	if _, err := db.ExecContext(ctx, "UPDATE issues SET is_blocked = 0 WHERE id = 'bm-w'"); err != nil {
		t.Fatalf("corrupt is_blocked: %v", err)
	}
	if _, err := db.ExecContext(ctx, "CALL DOLT_COMMIT('-Am', 'commit stale flag + scratch demotion')"); err != nil && !issueops.IsNothingToCommitError(err) {
		t.Fatalf("commit stale flag: %v", err)
	}
	assertBlockedRepairGraphClean(ctx, t, db)

	changed, err := repairBlockedState(ctx, db)
	if err != nil {
		t.Fatalf("repair must run with only wisps dirty: %v", err)
	}
	if changed != 1 {
		t.Fatalf("want 1 row repaired, got %d", changed)
	}
	if !blockedRepairIsBlocked(ctx, t, db, "bm-w") {
		t.Fatal("bm-w must read blocked again after repair")
	}
}

// TestRepairBlockedState_RepairsAndCommitsWhenClean covers the changed>0 commit
// branch: on a clean tree a stale flag is repaired and committed, and a second
// pass corrects nothing.
func TestRepairBlockedState_RepairsAndCommitsWhenClean(t *testing.T) {
	t.Parallel()
	store := openBlockedRepairStore(t)
	ctx := t.Context()
	db := store.UnderlyingDB()
	seedBlockedRepairPair(ctx, t, store)

	// Commit a stale flag so the tree is clean going into the repair.
	if _, err := db.ExecContext(ctx, "UPDATE issues SET is_blocked = 0 WHERE id = 'bm-w'"); err != nil {
		t.Fatalf("corrupt is_blocked: %v", err)
	}
	if _, err := db.ExecContext(ctx, "CALL DOLT_COMMIT('-Am', 'commit stale flag')"); err != nil && !issueops.IsNothingToCommitError(err) {
		t.Fatalf("commit stale flag: %v", err)
	}

	changed, err := repairBlockedState(ctx, db)
	if err != nil {
		t.Fatalf("repair on clean tree: %v", err)
	}
	if changed != 1 {
		t.Fatalf("want 1 row repaired, got %d", changed)
	}
	if !blockedRepairIsBlocked(ctx, t, db, "bm-w") {
		t.Fatal("bm-w must read blocked again after repair")
	}
	assertBlockedRepairGraphClean(ctx, t, db)
	if again, err := repairBlockedState(ctx, db); err != nil || again != 0 {
		t.Fatalf("repair must be idempotent: got changed=%d err=%v", again, err)
	}
}
