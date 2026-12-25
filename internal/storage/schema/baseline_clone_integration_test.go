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
	"time"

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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var suffix [4]byte
	_, err := rand.Read(suffix[:])
	check(t, "setup: unique suffix", "", err)
	tag := "be_uiey_" + hex.EncodeToString(suffix[:])
	baselineDB, migrationDB, otherDB := tag+"_a", tag+"_b", tag+"_b1"
	admin := openDoltConn(t, ctx, "")
	connA := newDatabase(t, ctx, admin, baselineDB)
	buildBaselineDatabase(t, ctx, connA, baselineDB)
	connB := newDatabase(t, ctx, admin, migrationDB)
	_, err = MigrateUp(ctx, connB)
	check(t, "build migration B: MigrateUp", migrationDB, err)
	connB1 := newDatabase(t, ctx, admin, otherDB)
	// Property 1: the baseline-built and migration-built databases each push,
	// clone and pull on their own same-lineage remote. Remotes are paths inside
	// the Dolt container (not the host), named after the database.
	runSameLineageClonePushPull(t, ctx, connA, baselineDB)
	remoteB := runSameLineageClonePushPull(t, ctx, connB, migrationDB)
	// Property 2: independent A and migration-built B1 both pull migration-built B; each is refused as unrelated histories.
	_, err = MigrateUp(ctx, connB1)
	check(t, "build migration B1: MigrateUp", otherDB, err)
	doltCall(t, ctx, connA, baselineDB, "property 2: baseline A: add peer remote", "CALL DOLT_REMOTE('add', 'peer', ?)", remoteB)
	doltCall(t, ctx, connB1, otherDB, "property 2: migration B1: add peer remote", "CALL DOLT_REMOTE('add', 'peer', ?)", remoteB)
	requireUnrelatedPull(t, ctx, connA, baselineDB, "property 2: baseline A pulls B")
	requireUnrelatedPull(t, ctx, connB1, otherDB, "property 2: migration B1 pulls B")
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
func dropDatabase(t *testing.T, ctx context.Context, admin *sql.Conn, name string) {
	if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS `"+name+"`"); err != nil {
		t.Logf("cleanup (database %q): DROP DATABASE: %v", name, err)
	}
}
func newDatabase(t *testing.T, ctx context.Context, admin *sql.Conn, name string) *sql.Conn {
	t.Helper()
	_, err := admin.ExecContext(ctx, "CREATE DATABASE `"+name+"`")
	check(t, "setup: create database", name, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		dropDatabase(t, ctx, admin, name)
	})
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

// runSameLineageClonePushPull adds and pushes to a remote derived from db,
// clones it, writes one issue row on each side, commits, pushes, pulls into the
// clone and requires a conflict-free three-way merge holding both rows. It
// returns the remote URL.
func runSameLineageClonePushPull(t *testing.T, ctx context.Context, conn *sql.Conn, db string) string {
	t.Helper()
	remote := "file:///tmp/" + db + "_remote"
	cloneDB := db + "_clone"
	doltCall(t, ctx, conn, db, "same-lineage: add remote", "CALL DOLT_REMOTE('add', 'origin', ?)", remote)
	doltCall(t, ctx, conn, db, "same-lineage: initial push", "CALL DOLT_PUSH('origin', 'main')")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		dropDatabase(t, ctx, conn, cloneDB)
	})
	doltCall(t, ctx, conn, db, "same-lineage: DOLT_CLONE", "CALL DOLT_CLONE(?, ?)", remote, cloneDB)
	connClone := openDoltConn(t, ctx, cloneDB)
	_, err := conn.ExecContext(ctx, "INSERT INTO issues (id, title, description, design, acceptance_criteria, notes) VALUES ('a-side', 'issue a-side', '', '', '', '')")
	check(t, "same-lineage: write issue on origin", db, err)
	doltCall(t, ctx, conn, db, "same-lineage: commit issue on origin: add", "CALL DOLT_ADD('-A')")
	doltCall(t, ctx, conn, db, "same-lineage: commit issue on origin: commit", "CALL DOLT_COMMIT('-m', 'test: issue on origin')")
	doltCall(t, ctx, conn, db, "same-lineage: push issue from origin", "CALL DOLT_PUSH('origin', 'main')")
	_, err = connClone.ExecContext(ctx, "INSERT INTO issues (id, title, description, design, acceptance_criteria, notes) VALUES ('clone-side', 'issue clone-side', '', '', '', '')")
	check(t, "same-lineage: write issue on clone", cloneDB, err)
	doltCall(t, ctx, connClone, cloneDB, "same-lineage: commit issue on clone: add", "CALL DOLT_ADD('-A')")
	doltCall(t, ctx, connClone, cloneDB, "same-lineage: commit issue on clone: commit", "CALL DOLT_COMMIT('-m', 'test: issue on clone')")
	pullStep := "same-lineage: pull into clone"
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
	if n := countQuery(t, ctx, connClone, cloneDB, "same-lineage: merge result", "SELECT COUNT(*) FROM issues WHERE id IN (?, ?)", "a-side", "clone-side"); n != 2 {
		fatalf(t, "same-lineage: merge result", cloneDB, "merged issue count = %d, want 2", n)
	}
	return remote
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

// requireUnrelatedPull pulls peer/main into a database that shares no commit
// with it, and fails unless the pull is refused as unrelated histories and
// HEAD stays where it was.
func requireUnrelatedPull(t *testing.T, ctx context.Context, conn *sql.Conn, db, step string) {
	t.Helper()
	head := func() string {
		var h string
		check(t, step, db, conn.QueryRowContext(ctx, "SELECT HASHOF('HEAD')").Scan(&h))
		return h
	}
	before := head()
	_, pullErr := CallReturningRow(ctx, conn, "CALL DOLT_PULL('peer', 'main')")
	if pullErr == nil {
		fatalf(t, step, db, "pull succeeded, want it refused as unrelated histories")
	}
	msg := strings.ToLower(pullErr.Error())
	if !strings.Contains(msg, "no common ancestor") && !strings.Contains(msg, "can't find common ancestor") && !strings.Contains(msg, "cannot find common ancestor") {
		fatalf(t, step, db, "pull failed: %v", pullErr)
	}
	if after := head(); after != before {
		fatalf(t, step, db, "HEAD moved from %s to %s on a refused pull", before, after)
	}
}
