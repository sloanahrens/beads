package versioncontrolops

import (
	"context"

	"github.com/steveyegge/beads/internal/storage/issueops"
)

// BlockedRecomputeCommitMsg is the Dolt commit message the FULL is_blocked
// repair lands under. Every storage mode commits the repair under this exact
// message, so a reader of dolt_log cannot tell which mode ran it — which is the
// point: the repair is mode-independent (bd-6dnrw.37) and its history entry
// must be too.
const BlockedRecomputeCommitMsg = "bd: recompute is_blocked (full)"

// BlockedRecomputeStagedTables is the exact staging set of the repair commit.
//
// ONLY `issues`. is_blocked lives on issues and wisps, but the wisp tables are
// dolt_ignore'd and can never be staged, and staging anything wider would sweep
// an unrelated dirty working set into a commit whose whole content is supposed
// to be a derived flag. A fresh map per call because StageAndCommit's parameter
// is a mutable set.
func BlockedRecomputeStagedTables() map[string]bool {
	return map[string]bool{"issues": true}
}

// GuardedRecomputeAllBlockedInTx is the entire in-transaction body of the full
// is_blocked repair, shared verbatim by every mode's wrapper: refuse a dirty
// graph, then recompute every issue and wisp, returning the number of rows
// corrected.
//
// The guard runs as the FIRST statement inside the caller's transaction on
// purpose — it must observe exactly the working set the recompute will read, or
// it is guarding a different database than the one being repaired.
//
// Idempotent: a consistent database corrects nothing and returns 0.
func GuardedRecomputeAllBlockedInTx(ctx context.Context, tx issueops.DBTX) (int64, error) {
	if err := issueops.GuardBlockedRecomputeWorkingSet(ctx, tx); err != nil {
		return 0, err
	}
	return issueops.RecomputeAllIsBlockedInTx(ctx, tx)
}
