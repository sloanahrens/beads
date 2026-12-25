//go:build integration

package schema

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	"github.com/steveyegge/beads/internal/storage/doltutil"
	"github.com/steveyegge/beads/internal/testutil"
)

// TestMain continues on container failure so Docker-free tests still run; RequireDoltContainer skips or fails this test, and the integration tier exits in EnsureDoltContainerForTestMain.
func TestMain(m *testing.M) {
	if err := testutil.EnsureDoltContainerForTestMain(); err != nil {
		fmt.Fprintf(os.Stderr, "WARN: %v\n", err)
		os.Exit(m.Run())
	}
	code := m.Run()
	testutil.TerminateDoltContainer()
	os.Exit(code)
}
func TestBaselineClonePushPullMatchesMigration(t *testing.T) {
	// be-2kdd's first risk: a baseline-built database (dolt_ignore seeded,
	// baseline.sql run, MigrateUp, committed) clones, pushes and pulls like a
	// migration-built one, across independent histories too.
	t.Parallel()
	testutil.RequireDoltContainer(t)
	ctx := context.Background()
	if dl, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, dl)
		defer cancel()
	}
	var suffix [4]byte
	_, err := rand.Read(suffix[:])
	check(t, "setup: unique suffix", "", err)
	tag := "be_uiey_" + hex.EncodeToString(suffix[:])
	baselineDB, migrationDB, otherDB, cloneDB := tag+"_a", tag+"_b", tag+"_b1", tag+"_clone"
	admin := openDoltConn(t, ctx, "")
	connA := newDatabase(t, ctx, admin, baselineDB)
	buildBaselineDatabase(t, ctx, connA, baselineDB)
	connB := newDatabase(t, ctx, admin, migrationDB)
	_, err = MigrateUp(ctx, connB)
	check(t, "build migration B: MigrateUp", migrationDB, err)
	connB1 := newDatabase(t, ctx, admin, otherDB)
	// Property 1: clone A; write an issue row on each side, commit, push, pull.
	// Remotes are paths inside the Dolt container (not the host), tagged per run; the container is terminated at TestMain exit.
	remoteA := "file:///tmp/" + tag + "_remote_a"
	doltCall(t, ctx, connA, baselineDB, "property 1: clone A: add remote", "CALL DOLT_REMOTE('add', 'origin', ?)", remoteA)
	doltCall(t, ctx, connA, baselineDB, "property 1: clone A: initial push", "CALL DOLT_PUSH('origin', 'main')")
	t.Cleanup(func() { dropDatabase(t, admin, cloneDB) })
	doltCall(t, ctx, connA, baselineDB, "property 1: clone A: DOLT_CLONE", "CALL DOLT_CLONE(?, ?)", remoteA, cloneDB)
	connClone := openDoltConn(t, ctx, cloneDB)
	_, err = connA.ExecContext(ctx, "INSERT INTO issues (id, title, description, design, acceptance_criteria, notes) VALUES ('a-side', 'issue a-side', '', '', '', '')")
	check(t, "property 1: write issue on A", baselineDB, err)
	doltCall(t, ctx, connA, baselineDB, "property 1: commit issue on A: add", "CALL DOLT_ADD('-A')")
	doltCall(t, ctx, connA, baselineDB, "property 1: commit issue on A: commit", "CALL DOLT_COMMIT('-m', 'test: issue on baseline A')")
	doltCall(t, ctx, connA, baselineDB, "property 1: push issue from A", "CALL DOLT_PUSH('origin', 'main')")
	_, err = connClone.ExecContext(ctx, "INSERT INTO issues (id, title, description, design, acceptance_criteria, notes) VALUES ('clone-side', 'issue clone-side', '', '', '', '')")
	check(t, "property 1: write issue on clone", cloneDB, err)
	doltCall(t, ctx, connClone, cloneDB, "property 1: commit issue on clone: add", "CALL DOLT_ADD('-A')")
	doltCall(t, ctx, connClone, cloneDB, "property 1: commit issue on clone: commit", "CALL DOLT_COMMIT('-m', 'test: issue on clone')")
	pullStep := "property 1: pull into clone"
	row, pullErr := CallReturningRow(ctx, connClone, "CALL DOLT_PULL('origin', 'main')")
	check(t, pullStep, cloneDB, pullErr)
	ff, ffOK := row.Int("fast_forward")
	conflicts, confOK := row.Int("conflicts")
	if !ffOK || ff != 0 || !confOK || conflicts != 0 {
		fatalf(t, pullStep, cloneDB, "want three-way merge with no conflicts: fast_forward=%d(present %t) conflicts=%d(present %t) row=%v", ff, ffOK, conflicts, confOK, row)
	}
	for _, table := range []string{"dolt_conflicts", "dolt_schema_conflicts"} {
		if n := countQuery(t, ctx, connClone, cloneDB, pullStep, "SELECT COUNT(*) FROM "+table); n != 0 {
			fatalf(t, pullStep, cloneDB, "%s has %d rows, want 0", table, n)
		}
	}
	if n := countQuery(t, ctx, connClone, cloneDB, "property 1: merge result", "SELECT COUNT(*) FROM issues WHERE id IN (?, ?)", "a-side", "clone-side"); n != 2 {
		fatalf(t, "property 1: merge result", cloneDB, "merged issue count = %d, want 2", n)
	}
	// Property 2: independent A pulls migration-built B, compared with B1 pulling B.
	remoteB := "file:///tmp/" + tag + "_remote_b"
	doltCall(t, ctx, connB, migrationDB, "property 2: migration B: add remote", "CALL DOLT_REMOTE('add', 'origin', ?)", remoteB)
	_, err = connB.ExecContext(ctx, "INSERT INTO issues (id, title, description, design, acceptance_criteria, notes) VALUES ('b-side', 'issue b-side', '', '', '', '')")
	check(t, "property 2: write issue on B", migrationDB, err)
	doltCall(t, ctx, connB, migrationDB, "property 2: commit issue on B: add", "CALL DOLT_ADD('-A')")
	doltCall(t, ctx, connB, migrationDB, "property 2: commit issue on B: commit", "CALL DOLT_COMMIT('-m', 'test: issue on migration B')")
	doltCall(t, ctx, connB, migrationDB, "property 2: migration B: push", "CALL DOLT_PUSH('origin', 'main')")
	_, err = MigrateUp(ctx, connB1)
	check(t, "build migration B1: MigrateUp", otherDB, err)
	doltCall(t, ctx, connA, baselineDB, "property 2: baseline A: add peer remote", "CALL DOLT_REMOTE('add', 'peer', ?)", remoteB)
	doltCall(t, ctx, connB1, otherDB, "property 2: migration B1: add peer remote", "CALL DOLT_REMOTE('add', 'peer', ?)", remoteB)
	outA := pullOutcome(t, ctx, connA, baselineDB, "property 2: baseline A pulls B")
	outB1 := pullOutcome(t, ctx, connB1, otherDB, "property 2: migration B1 pulls B")
	if outA != outB1 {
		fatalf(t, "property 2: differential pull", baselineDB+" vs "+otherDB,
			"pulling migration-built %s ended %s for baseline-built %s, but %s for migration-built %s", migrationDB, outA, baselineDB, outB1, otherDB)
	}
}
func fatalf(t *testing.T, step, db, format string, args ...any) {
	t.Helper()
	t.Fatalf("step %q (database %q): %s", step, db, fmt.Sprintf(format, args...))
}
func check(t *testing.T, step, db string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("step %q (database %q): %v", step, db, err)
	}
}
func openDoltConn(t *testing.T, ctx context.Context, database string) *sql.Conn {
	t.Helper()
	dsn := doltutil.ServerDSN{Host: "127.0.0.1", Port: testutil.DoltContainerPortInt(), User: "root", Database: database}.String()
	db, err := sql.Open("mysql", dsn)
	check(t, "setup: connect", database, err)
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		fatalf(t, "setup: connect", database, "open connection: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		_ = db.Close()
	})
	check(t, "setup: connect", database, conn.PingContext(ctx))
	return conn
}
func dropDatabase(t *testing.T, admin *sql.Conn, name string) {
	if _, err := admin.ExecContext(context.Background(), "DROP DATABASE IF EXISTS `"+name+"`"); err != nil {
		t.Logf("cleanup (database %q): DROP DATABASE: %v", name, err)
	}
}
func newDatabase(t *testing.T, ctx context.Context, admin *sql.Conn, name string) *sql.Conn {
	t.Helper()
	_, err := admin.ExecContext(ctx, "CREATE DATABASE `"+name+"`")
	check(t, "setup: create database", name, err)
	t.Cleanup(func() { dropDatabase(t, admin, name) })
	return openDoltConn(t, ctx, name)
}
func buildBaselineDatabase(t *testing.T, ctx context.Context, conn *sql.Conn, db string) {
	t.Helper()
	_, err := seedDoltIgnorePatterns(ctx, conn)
	check(t, "build baseline: seed dolt_ignore patterns", db, err)
	script, err := os.ReadFile(filepath.Join("baseline", "baseline.sql"))
	check(t, "build baseline: read baseline.sql", db, err)
	_, err = conn.ExecContext(ctx, string(script))
	check(t, "build baseline: execute baseline.sql", db, err)
	_, err = conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=1")
	check(t, "build baseline: restore FOREIGN_KEY_CHECKS", db, err)
	_, err = MigrateUp(ctx, conn)
	check(t, "build baseline: MigrateUp", db, err)
	doltCall(t, ctx, conn, db, "build baseline: commit: add", "CALL DOLT_ADD('-A')")
	doltCall(t, ctx, conn, db, "build baseline: commit: commit", "CALL DOLT_COMMIT('-m', 'schema: baseline from committed script')")
}
func doltCall(t *testing.T, ctx context.Context, conn *sql.Conn, db, step, query string, args ...any) CallRow {
	t.Helper()
	row, err := CallReturningRow(ctx, conn, query, args...)
	check(t, step, db, err)
	if status, ok := row.Int("status"); ok && status != 0 {
		msg, _ := row.Str("message")
		fatalf(t, step, db, "%s returned status %d: %s", query, status, msg)
	}
	return row
}
func countQuery(t *testing.T, ctx context.Context, conn *sql.Conn, db, step, query string, args ...any) int {
	t.Helper()
	var n int
	check(t, step, db, conn.QueryRowContext(ctx, query, args...).Scan(&n))
	return n
}
func pullOutcome(t *testing.T, ctx context.Context, conn *sql.Conn, db, step string) string {
	t.Helper()
	head := func() string {
		var h string
		check(t, step, db, conn.QueryRowContext(ctx, "SELECT HASHOF('HEAD')").Scan(&h))
		return h
	}
	beforeHead, beforeIssues := head(), countQuery(t, ctx, conn, db, step, "SELECT COUNT(*) FROM issues")
	_, pullErr := CallReturningRow(ctx, conn, "CALL DOLT_PULL('peer', 'main')")
	if pullErr != nil {
		msg := strings.ToLower(pullErr.Error())
		if !strings.Contains(msg, "no common ancestor") && !strings.Contains(msg, "can't find common ancestor") && !strings.Contains(msg, "cannot find common ancestor") {
			fatalf(t, step, db, "pull failed: %v", pullErr)
		}
		return "unrelated-history"
	}
	if n := countQuery(t, ctx, conn, db, step, "SELECT COUNT(*) FROM issues WHERE id = ?", "b-side"); n != 1 {
		fatalf(t, step, db, "pulled b-side issue row count = %d, want 1", n)
	}
	afterHead, afterIssues := head(), countQuery(t, ctx, conn, db, step, "SELECT COUNT(*) FROM issues")
	return fmt.Sprintf("merged headMoved=%t issuesDelta=%d dataConflicts=%d schemaConflicts=%d",
		beforeHead != afterHead, afterIssues-beforeIssues,
		countQuery(t, ctx, conn, db, step, "SELECT COUNT(*) FROM dolt_conflicts"),
		countQuery(t, ctx, conn, db, step, "SELECT COUNT(*) FROM dolt_schema_conflicts"))
}
