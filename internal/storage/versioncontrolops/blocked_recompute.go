package versioncontrolops

import (
	"context"

	"github.com/steveyegge/beads/internal/storage/issueops"
)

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
