package versioncontrolops

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var errDirtyMain = errors.New("flatten refused: main has uncommitted changes")
var errWrittenDuringFlatten = errors.New("the database was written during the flatten; nothing was changed; stop all writers before running flatten again")

// Flatten squashes all Dolt commit history into a single commit using the Tim
// Sehn recipe: branch flatten-tmp from main, soft-reset it to the initial
// commit, commit the snapshot, then hard-reset main to it and delete flatten-tmp.
//
// Flatten refuses before it branches if main has uncommitted changes that
// dolt_ignore does not cover. Before the hard reset, with main checked out
// again, it refuses with errWrittenDuringFlatten if main's HEAD or working set
// changed since it was read. That check is not a lock: a write between it and
// the reset is still discarded, so stop all writers before running Flatten.
// Any failure after the branch exists checks main out and deletes flatten-tmp.
//
// Callers should run PruneRemoteRefs and then DoltGC afterward to reclaim disk
// space from orphaned history — remote-tracking refs still anchor the
// pre-flatten chain, and GC alone reclaims nothing while they exist (bd-agctw).
//
// conn must be a single database connection (not a pooled *sql.DB) since the
// stored procedures rely on session-scoped state (current branch, working set).
func Flatten(ctx context.Context, conn DBConn) error {
	// Find the initial commit hash (oldest ancestor).
	var initialHash string
	if err := conn.QueryRowContext(ctx,
		"SELECT commit_hash FROM dolt_log ORDER BY date ASC LIMIT 1",
	).Scan(&initialHash); err != nil {
		return fmt.Errorf("find initial commit: %w", err)
	}

	// Count commits to check if flatten is needed.
	var commitCount int
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM dolt_log",
	).Scan(&commitCount); err != nil {
		return fmt.Errorf("count commits: %w", err)
	}
	if commitCount <= 1 {
		return nil // already flat
	}

	mainHead, dirty, err := mainState(ctx, conn)
	if err != nil {
		return err
	}
	if len(dirty) > 0 {
		return fmt.Errorf("%w in %s; commit or discard them first", errDirtyMain, strings.Join(dirty, ", "))
	}

	execSQL := func(name, query string, args ...interface{}) error {
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("flatten step %q: %w", name, err)
		}
		return nil
	}

	if err := execSQL("create temp branch", "CALL DOLT_BRANCH('flatten-tmp')"); err != nil {
		return err
	}

	steps := []struct {
		name  string
		query string
		args  []interface{}
	}{
		{"checkout temp branch", "CALL DOLT_CHECKOUT('flatten-tmp')", nil},
		{"soft reset to initial", "CALL DOLT_RESET('--soft', ?)", []interface{}{initialHash}},
		{"commit flattened snapshot", "CALL DOLT_COMMIT('-Am', 'flatten: squash all history into single commit')", nil},
		{"checkout main", "CALL DOLT_CHECKOUT('main')", nil},
		{"reset main to flattened", "CALL DOLT_RESET('--hard', 'flatten-tmp')", nil},
		{"delete temp branch", "CALL DOLT_BRANCH('-D', 'flatten-tmp')", nil},
	}
	for _, s := range steps {
		if s.name == "reset main to flattened" {
			now, tables, err := mainState(ctx, conn)
			if err == nil && (now != mainHead || len(tables) > 0) {
				err = fmt.Errorf("%w (main HEAD %s, now %s; uncommitted tables %v)", errWrittenDuringFlatten, mainHead, now, tables)
			}
			if err != nil {
				return abandonTempBranch(ctx, conn, err)
			}
		}
		if err := execSQL(s.name, s.query, s.args...); err != nil {
			return abandonTempBranch(ctx, conn, err)
		}
	}

	return nil
}

// mainState reads main's HEAD and the uncommitted tables dolt_ignore does not cover.
func mainState(ctx context.Context, conn DBConn) (string, []string, error) {
	var head string
	if err := conn.QueryRowContext(ctx, "SELECT HASHOF('main')").Scan(&head); err != nil {
		return "", nil, fmt.Errorf("read main HEAD: %w", err)
	}
	rows, err := conn.QueryContext(ctx, `SELECT s.table_name FROM dolt_status s WHERE NOT EXISTS (SELECT 1 FROM dolt_ignore di WHERE di.ignored = 1 AND s.table_name LIKE di.pattern)`)
	if err != nil {
		return "", nil, fmt.Errorf("query dolt_status: %w", err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return "", nil, fmt.Errorf("scan dolt_status: %w", err)
		}
		tables = append(tables, table)
	}
	return head, tables, rows.Err()
}

// abandonTempBranch checks main out and deletes flatten-tmp after a failure.
// A cleanup error is joined onto cause, not dropped.
func abandonTempBranch(ctx context.Context, conn DBConn, cause error) error {
	_, checkoutErr := conn.ExecContext(ctx, "CALL DOLT_CHECKOUT('main')")
	_, deleteErr := conn.ExecContext(ctx, "CALL DOLT_BRANCH('-D', 'flatten-tmp')")
	return errors.Join(cause, checkoutErr, deleteErr)
}
