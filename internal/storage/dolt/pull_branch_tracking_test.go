package dolt

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/steveyegge/beads/internal/storage/doltutil"
)

// TestPullWithAutoResolve_BranchTrackingFallback verifies that when DOLT_PULL
// returns the GH#3144 branch-tracking error (repo_state.json 'branches' map
// is empty because the remote was added via `bd dolt remote add` rather than
// `dolt clone`), pullWithAutoResolve enters the DOLT_FETCH + DOLT_MERGE
// fallback path.
//
// This test covers the fallback error leg (DOLT_FETCH fails because the test
// store has no configured remote). The success path — where DOLT_FETCH and
// DOLT_MERGE both succeed — is exercised by
// TestPullWithAutoResolve_BranchTrackingFallbackSuccess in this file.
func TestPullWithAutoResolve_BranchTrackingFallback(t *testing.T) {
	// setupConcurrentTestStore keeps CREATE PROCEDURE and the pull connection on
	// one branch; setupTestStore's per-test branch is invisible to the pull's
	// fresh connection.
	store, cleanup := setupConcurrentTestStore(t)
	t.Cleanup(cleanup)

	ctx, cancel := testContext(t)
	defer cancel()

	// Create a stored procedure that injects the exact Dolt GH#3144 error text.
	// This reproduces the message DOLT_PULL emits when repo_state.json lacks
	// branch-tracking info for the remote, without requiring a real remote.
	const createSP = `
		CREATE PROCEDURE inject_tracking_error()
		BEGIN
			SIGNAL SQLSTATE 'HY000'
			SET MESSAGE_TEXT = 'Error 1105: You asked to pull from the remote origin, but did not specify a branch. Because this is not the default configured remote for your current branch, you must specify a branch.';
		END`
	if _, err := store.execContext(ctx, createSP); err != nil {
		t.Fatalf("CREATE PROCEDURE inject_tracking_error: %v", err)
	}
	defer func() {
		_, _ = store.execContext(context.Background(), "DROP PROCEDURE IF EXISTS inject_tracking_error")
	}()

	// pullWithAutoResolve executes the query inside a transaction, checks the
	// error with isBranchTrackingError, and — on match — falls back to
	// DOLT_FETCH(remote, s.branch). The test store's s.remote is "" (no
	// remote configured), so DOLT_FETCH immediately fails, producing the
	// "fetch from /" error that confirms the fallback was entered.
	err := store.pullWithAutoResolve(ctx, store.remote, "CALL inject_tracking_error()")

	// The error must come from the DOLT_FETCH attempt, not from the original
	// DOLT_PULL proxy. If the fallback was not triggered, the error would
	// surface a different message (e.g. the raw SIGNAL text).
	if err == nil {
		t.Fatal("expected an error from DOLT_FETCH (no remote configured), got nil")
	}
	if strings.Contains(err.Error(), "inject_tracking_error") && strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("stored procedure is not visible to pull long-timeout connection: %v", err)
	}
	if !strings.Contains(err.Error(), "fetch from") {
		t.Errorf("expected 'fetch from' error confirming fallback was triggered; got: %v", err)
	}
}

// TestPullWithAutoResolve_BranchTrackingFallbackSuccess covers the fallback's
// success leg. It runs no binary: it is SQL on the Dolt test server that
// TestMain starts for every untagged test in this package, with
// setupConcurrentTestStore starting an isolated server for this test.
func TestPullWithAutoResolve_BranchTrackingFallbackSuccess(t *testing.T) {
	store, cleanup := setupConcurrentTestStore(t)
	t.Cleanup(cleanup)

	ctx, cancel := testContext(t)
	defer cancel()

	// The test server is a container that cannot see host paths, so the
	// file:// remote lives in its /tmp. Build it from the store's main, then a
	// cloned peer commits the marker and pushes it back.
	peerDB := uniqueTestDBName(t)
	remoteURL := "file:///tmp/" + peerDB + "_remote"
	for _, q := range []string{
		"CALL DOLT_ADD('-A')",
		"CALL DOLT_COMMIT('--allow-empty', '-m', 'test: baseline')",
	} {
		if _, err := store.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("store %q: %v", q, err)
		}
	}
	if _, err := store.db.ExecContext(ctx, "CALL DOLT_REMOTE('add', 'origin', ?)", remoteURL); err != nil {
		t.Fatalf("add remote via DOLT_REMOTE: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "CALL DOLT_PUSH('origin', 'main')"); err != nil {
		t.Fatalf("push baseline to remote: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "CALL DOLT_CLONE(?, ?)", remoteURL, peerDB); err != nil {
		t.Fatalf("clone peer database: %v", err)
	}
	t.Cleanup(func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		if _, err := store.db.ExecContext(dropCtx, "DROP DATABASE IF EXISTS `"+peerDB+"`"); err != nil {
			t.Errorf("drop peer database: %v", err)
		}
	})
	peer, err := sql.Open("mysql", doltutil.ServerDSN{
		Host: "127.0.0.1", Port: store.cfg.ServerPort, User: "root", Database: peerDB,
	}.String())
	if err != nil {
		t.Fatalf("open peer connection: %v", err)
	}
	defer peer.Close()
	peer.SetMaxOpenConns(1)
	for _, q := range []string{
		"CREATE TABLE branch_tracking_marker (id INT PRIMARY KEY, value TEXT)",
		"INSERT INTO branch_tracking_marker VALUES (1, 'from remote')",
		"CALL DOLT_ADD('.')",
		"CALL DOLT_COMMIT('-Am', 'init: branch tracking marker')",
		"CALL DOLT_PUSH('origin', 'main')",
	} {
		if _, err := peer.ExecContext(ctx, q); err != nil {
			t.Fatalf("peer %q: %v", q, err)
		}
	}

	store.remote = "origin"
	store.branch = "main"

	tx, txErr := store.db.BeginTx(ctx, nil)
	if txErr != nil {
		t.Fatalf("begin tx for raw pull check: %v", txErr)
	}
	_, rawPullErr := tx.ExecContext(ctx, "CALL DOLT_PULL(?, ?)", "origin", "main")
	_ = tx.Rollback()
	if rawPullErr == nil {
		t.Skip("DOLT_PULL succeeded without tracking config; fallback path is not needed for this Dolt version")
	}
	if !isBranchTrackingError(rawPullErr) {
		t.Fatalf("DOLT_PULL failed with an unexpected non-tracking error: %v", rawPullErr)
	}

	if err := store.pullWithAutoResolve(ctx, "origin", "CALL DOLT_PULL(?, ?)", "origin", "main"); err != nil {
		t.Fatalf("pullWithAutoResolve fallback failed: %v", err)
	}

	var got string
	if err := store.db.QueryRowContext(ctx, "SELECT value FROM branch_tracking_marker WHERE id = 1").Scan(&got); err != nil {
		t.Fatalf("query pulled marker: %v", err)
	}
	if got != "from remote" {
		t.Fatalf("pulled marker value = %q, want %q", got, "from remote")
	}
}
