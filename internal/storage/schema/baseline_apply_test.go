package schema

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func baselineTestPatterns() []string {
	return append(append([]string{}, doltIgnorePatterns...), "events")
}

func baselineRun(t *testing.T, setup func(sqlmock.Sqlmock), opts ...MigrateLockOption) (int, error) {
	t.Helper()
	conn, mock, cleanup := newMockConn(t)
	defer cleanup()
	expectConvergedFastPathMiss(mock, "testdb")
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).
		WithArgs(MigrationLockName("testdb"), migrationLockAcquireTimeoutSeconds).
		WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	setup(mock)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).
		WithArgs(MigrationLockName("testdb")).
		WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
	applied, err := MigrateUpWithLock(context.Background(), conn, "testdb",
		append([]MigrateLockOption{WithDatabaseSelector(testDatabaseSelector)}, opts...)...)
	if e := mock.ExpectationsWereMet(); e != nil {
		t.Fatalf("unmet SQL expectations: %v (call error: %v)", e, err)
	}
	return applied, err
}

func expectBaselineProbe(m sqlmock.Sqlmock, table string) {
	rows := sqlmock.NewRows([]string{"TABLE_NAME"})
	if table != "" {
		rows.AddRow(table)
	}
	m.ExpectQuery(regexp.QuoteMeta("SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES")).WillReturnRows(rows)
}

func expectBaselineSeed(m sqlmock.Sqlmock, patterns []string) {
	m.ExpectQuery(regexp.QuoteMeta("SELECT pattern FROM dolt_ignore WHERE pattern IN (")).
		WillReturnError(errors.New("table not found: dolt_ignore"))
	for _, p := range patterns {
		m.ExpectExec(regexp.QuoteMeta("INSERT IGNORE INTO dolt_ignore VALUES (?, true)")).
			WithArgs(p).WillReturnResult(sqlmock.NewResult(0, 1))
	}
}

func expectBaselineExecs(m sqlmock.Sqlmock, script string) {
	for _, s := range splitSQLStatements(script) {
		m.ExpectExec(regexp.QuoteMeta(s.text)).WillReturnResult(sqlmock.NewResult(0, 0))
	}
}

func expectBaselineRestore(m sqlmock.Sqlmock) {
	m.ExpectExec(regexp.QuoteMeta("SET FOREIGN_KEY_CHECKS=1")).WillReturnResult(sqlmock.NewResult(0, 0))
}

func expectBaselineMarkerCreate(m sqlmock.Sqlmock) {
	m.ExpectExec(regexp.QuoteMeta("CREATE TABLE " + baselinePendingTable + " (id INT PRIMARY KEY)")).
		WillReturnResult(sqlmock.NewResult(0, 0))
}

func expectBaselineMarkerDrop(m sqlmock.Sqlmock) {
	m.ExpectExec(regexp.QuoteMeta("DROP TABLE " + baselinePendingTable)).
		WillReturnResult(sqlmock.NewResult(0, 0))
}

func expectBaselineCommit(m sqlmock.Sqlmock) {
	m.ExpectQuery(regexp.QuoteMeta("CALL DOLT_ADD('-A')")).WillReturnRows(sqlmock.NewRows([]string{"status"}))
	m.ExpectQuery(regexp.QuoteMeta("CALL DOLT_COMMIT('-m', 'schema: apply baseline')")).WillReturnRows(sqlmock.NewRows([]string{"hash"}))
}

// TestBaselineApplyEmptyDatabase applies the committed baseline through
// WithBaseline, commits it once, then lets MigrateUp probe the manifest state.
func TestBaselineApplyEmptyDatabase(t *testing.T) {
	t.Parallel()
	applied, err := baselineRun(t, func(m sqlmock.Sqlmock) {
		expectBaselineProbe(m, "")
		expectBaselineMarkerCreate(m)
		expectBaselineSeed(m, baselineTestPatterns())
		expectBaselineExecs(m, baselineSQL)
		expectBaselineRestore(m)
		expectBaselineMarkerDrop(m)
		expectBaselineCommit(m)
		expectBaselinePendingProbe(m, false)
		expectIgnorePatternSeedNoop(m, LatestVersion())
		expectNoMigrationWorkNeeded(m)
	}, WithBaseline())
	if err != nil || applied != 0 {
		t.Fatalf("MigrateUpWithLock() = (%d, %v), want (0, nil)", applied, err)
	}
}

// TestBaselineApplyShortManifestSeedsWithoutEvents proves a manifest below the
// events ignore flip (0062) seeds only the canonical patterns.
func TestBaselineApplyShortManifestSeedsWithoutEvents(t *testing.T) {
	t.Parallel()
	m := BuildBaselineManifest()
	m["main"], m["ignored"] = m["main"][:1], m["ignored"][:1]
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baselineRun(t, func(mock sqlmock.Sqlmock) {
		expectBaselineProbe(mock, "")
		expectBaselineMarkerCreate(mock)
		expectBaselineSeed(mock, doltIgnorePatterns)
		expectBaselineExecs(mock, "SELECT 1;")
		expectBaselineRestore(mock)
		expectBaselineMarkerDrop(mock)
		expectBaselineCommit(mock)
		expectBaselinePendingProbe(mock, false)
		expectIgnorePatternSeedNoop(mock, LatestVersion())
		expectNoMigrationWorkNeeded(mock)
	}, withBaselineSpec(baselineSpec{script: "SELECT 1;", manifest: manifest})); err != nil {
		t.Fatalf("MigrateUpWithLock() error = %v", err)
	}
}

// TestBaselineApplySkipsToMigrations covers the rows that leave the database to
// MigrateUp: a table exists, the option is absent, or the manifest is bad.
func TestBaselineApplySkipsToMigrations(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, table string
		manifest    []byte
		use         bool
		wantWarn    string
	}{
		{"tables present", "issues", nil, true, ""},
		{"without option", "", nil, false, ""},
		{"manifest is not json", "", []byte("{"), true, "reading manifest"},
		{"manifest fails check", "", []byte(`{"main":[]}`), true, `series "main" is empty or missing`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var warn bytes.Buffer
			var opts []MigrateLockOption
			if tc.use {
				opts = append(opts, withBaselineSpec(baselineSpec{
					script: "CREATE TABLE unused (id INT);", manifest: tc.manifest, warn: &warn,
				}))
			}
			_, err := baselineRun(t, func(m sqlmock.Sqlmock) {
				if tc.use {
					expectBaselineProbe(m, tc.table)
				}
				expectBaselinePendingProbe(m, false)
				expectIgnorePatternSeedNoop(m, LatestVersion())
				expectNoMigrationWorkNeeded(m)
			}, opts...)
			if err != nil {
				t.Fatalf("MigrateUpWithLock() error = %v", err)
			}
			if tc.wantWarn == "" && warn.Len() != 0 {
				t.Fatalf("unexpected warning %q", warn.String())
			}
			if tc.wantWarn != "" && !strings.Contains(warn.String(), tc.wantWarn) {
				t.Fatalf("warning = %q, want one containing %q", warn.String(), tc.wantWarn)
			}
		})
	}
}

// TestBaselineApplyFailures gives every error return its own row, including a
// failing baseline statement that must be named without retrying MigrateUp.
func TestBaselineApplyFailures(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	script := "SET FOREIGN_KEY_CHECKS=0;\nCREATE TABLE `broken` (`id` INT);\n"
	seed := func(m sqlmock.Sqlmock) {
		expectBaselineSeed(m, baselineTestPatterns())
		expectBaselineExecs(m, script)
	}
	cases := []struct {
		name  string
		setup func(sqlmock.Sqlmock)
		want  string
	}{
		{"table probe fails", func(m sqlmock.Sqlmock) {
			m.ExpectQuery(regexp.QuoteMeta("SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES")).WillReturnError(errBoom)
		}, "baseline listing tables"},
		{"marker create fails", func(m sqlmock.Sqlmock) {
			expectBaselineProbe(m, "")
			m.ExpectExec(regexp.QuoteMeta("CREATE TABLE " + baselinePendingTable + " (id INT PRIMARY KEY)")).WillReturnError(errBoom)
		}, "creating unfinished-baseline marker"},
		{"seed fails", func(m sqlmock.Sqlmock) {
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			m.ExpectQuery(regexp.QuoteMeta("SELECT pattern FROM dolt_ignore WHERE pattern IN (")).
				WillReturnError(errors.New("table not found: dolt_ignore"))
			m.ExpectExec(regexp.QuoteMeta("INSERT IGNORE INTO dolt_ignore VALUES (?, true)")).WillReturnError(errBoom)
		}, "seeding dolt_ignore pattern"},
		{"statement fails", func(m sqlmock.Sqlmock) {
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			expectBaselineSeed(m, baselineTestPatterns())
			m.ExpectExec(regexp.QuoteMeta("SET FOREIGN_KEY_CHECKS=0")).WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectExec(regexp.QuoteMeta("CREATE TABLE `broken` (`id` INT)")).WillReturnError(errBoom)
			expectBaselineRestore(m)
		}, "baseline statement \"CREATE TABLE `broken`"},
		{"restore fails", func(m sqlmock.Sqlmock) {
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			seed(m)
			m.ExpectExec(regexp.QuoteMeta("SET FOREIGN_KEY_CHECKS=1")).WillReturnError(errBoom)
		}, "restore FOREIGN_KEY_CHECKS"},
		{"marker drop fails", func(m sqlmock.Sqlmock) {
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			seed(m)
			expectBaselineRestore(m)
			m.ExpectExec(regexp.QuoteMeta("DROP TABLE " + baselinePendingTable)).WillReturnError(errBoom)
		}, "dropping unfinished-baseline marker"},
		{"stage fails", func(m sqlmock.Sqlmock) {
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			seed(m)
			expectBaselineRestore(m)
			expectBaselineMarkerDrop(m)
			m.ExpectQuery(regexp.QuoteMeta("CALL DOLT_ADD('-A')")).WillReturnError(errBoom)
		}, "baseline staging tables"},
		{"commit fails", func(m sqlmock.Sqlmock) {
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			seed(m)
			expectBaselineRestore(m)
			expectBaselineMarkerDrop(m)
			m.ExpectQuery(regexp.QuoteMeta("CALL DOLT_ADD('-A')")).WillReturnRows(sqlmock.NewRows([]string{"status"}))
			m.ExpectQuery(regexp.QuoteMeta("CALL DOLT_COMMIT('-m', 'schema: apply baseline')")).WillReturnError(errBoom)
		}, "baseline commit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := baselineRun(t, tc.setup,
				withBaselineSpec(baselineSpec{script: script, manifest: baselineManifestJSON}))
			if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("MigrateUpWithLock() error = %v, want %q wrapping %v", err, tc.want, errBoom)
			}
		})
	}
}

// TestBaselineApplyFailureLeavesMarker proves a script that fails part way
// leaves the unfinished-baseline marker in place: the failed open sends no DROP
// and no commit, and the next open refuses the database before migrating.
func TestBaselineApplyFailureLeavesMarker(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	script := "SET FOREIGN_KEY_CHECKS=0;\nCREATE TABLE `broken` (`id` INT);\n"
	if _, err := baselineRun(t, func(m sqlmock.Sqlmock) {
		expectBaselineProbe(m, "")
		expectBaselineMarkerCreate(m)
		expectBaselineSeed(m, baselineTestPatterns())
		m.ExpectExec(regexp.QuoteMeta("SET FOREIGN_KEY_CHECKS=0")).WillReturnResult(sqlmock.NewResult(0, 0))
		m.ExpectExec(regexp.QuoteMeta("CREATE TABLE `broken` (`id` INT)")).WillReturnError(errBoom)
		expectBaselineRestore(m)
	}, withBaselineSpec(baselineSpec{script: script, manifest: baselineManifestJSON})); !errors.Is(err, errBoom) {
		t.Fatalf("first MigrateUpWithLock() error = %v, want %v", err, errBoom)
	}
	applied, err := baselineRun(t, func(m sqlmock.Sqlmock) {
		expectBaselineProbe(m, baselinePendingTable)
		expectBaselinePendingProbe(m, true)
	}, WithBaseline())
	var pendingErr *BaselinePendingError
	if applied != 0 || !errors.As(err, &pendingErr) {
		t.Fatalf("next MigrateUpWithLock() = (%d, %v), want (0, *BaselinePendingError)", applied, err)
	}
}

// TestBaselineApplyDoesNotChain proves WithBaseline takes the locked-preparation
// slot: an earlier WithLockedPreparation is replaced and never runs.
func TestBaselineApplyDoesNotChain(t *testing.T) {
	t.Parallel()
	called := false
	if _, err := baselineRun(t, func(m sqlmock.Sqlmock) {
		expectBaselineProbe(m, "")
		expectBaselineMarkerCreate(m)
		expectBaselineSeed(m, baselineTestPatterns())
		expectBaselineExecs(m, "SELECT 1;")
		expectBaselineRestore(m)
		expectBaselineMarkerDrop(m)
		expectBaselineCommit(m)
		expectBaselinePendingProbe(m, false)
		expectIgnorePatternSeedNoop(m, LatestVersion())
		expectNoMigrationWorkNeeded(m)
	}, WithLockedPreparation(testBootstrapEndpoint, func(context.Context, *sql.Conn) (*FreshBootstrapHealCapability, error) {
		called = true
		return nil, nil
	}), withBaselineSpec(baselineSpec{script: "SELECT 1;", manifest: baselineManifestJSON})); err != nil {
		t.Fatalf("MigrateUpWithLock() error = %v", err)
	}
	if called {
		t.Fatal("earlier locked preparation ran after WithBaseline")
	}
}

// baselineRebuildRun is baselineRun; converged marks a call without fresh-bootstrap authority.
func baselineRebuildRun(t *testing.T, converged bool, setup func(sqlmock.Sqlmock), opts ...MigrateLockOption) (int, error) {
	conn, mock, cleanup := newMockConn(t)
	defer cleanup()
	if converged {
		expectConvergedFastPathMiss(mock, "testdb")
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).
		WithArgs(MigrationLockName("testdb"), migrationLockAcquireTimeoutSeconds).
		WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	setup(mock)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs(MigrationLockName("testdb")).
		WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
	applied, err := MigrateUpWithLock(context.Background(), conn, "testdb",
		append([]MigrateLockOption{WithDatabaseSelector(testDatabaseSelector)}, opts...)...)
	if e := mock.ExpectationsWereMet(); e != nil {
		t.Fatalf("unmet SQL expectations: %v (call error: %v)", e, err)
	}
	return applied, err
}

func TestBaselineRebuildOutcomes(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	spec := withBaselineSpec(baselineSpec{script: "SELECT 1;", manifest: baselineManifestJSON})
	fresh := func(head string) MigrateLockOption {
		c := &FreshBootstrapHealCapability{endpoint: testBootstrapEndpoint, serverUUID: testBootstrapServerUUID, databaseName: "testdb", initialHead: head}
		return WithFreshBootstrapHeal(c, testBootstrapEndpoint)
	}
	refused := func(m sqlmock.Sqlmock) {
		expectBaselineProbe(m, baselinePendingTable)
		expectBaselinePendingProbe(m, true)
	}
	rebuildable := func(m sqlmock.Sqlmock) {
		refused(m)
		expectPristineHead(m, testBootstrapInitialHead)
		expectFreshBootstrapIdentityMatch(m)
	}
	cases := []struct {
		name        string
		converged   bool
		opts        []MigrateLockOption
		setup       func(sqlmock.Sqlmock)
		wantPending bool
		wantErr     error
	}{
		{"rebuilds", false, []MigrateLockOption{fresh(testBootstrapInitialHead), spec}, func(m sqlmock.Sqlmock) {
			rebuildable(m)
			expectRecreate(m)
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			expectBaselineSeed(m, baselineTestPatterns())
			expectBaselineExecs(m, "SELECT 1;")
			expectBaselineRestore(m)
			expectBaselineMarkerDrop(m)
			expectBaselineCommit(m)
			expectIgnorePatternSeedNoop(m, LatestVersion())
			expectNoMigrationWorkNeeded(m)
		}, false, nil},
		{"no capability", true, []MigrateLockOption{spec}, refused, true, nil},
		{"HEAD differs", false, []MigrateLockOption{fresh(testBootstrapInitialHead), spec}, func(m sqlmock.Sqlmock) {
			refused(m)
			expectPristineHead(m, "later-commit")
		}, true, nil},
		{"no baseline option", false, []MigrateLockOption{fresh(testBootstrapInitialHead)}, func(m sqlmock.Sqlmock) { expectBaselinePendingProbe(m, true) }, true, nil},
		{"drop fails", false, []MigrateLockOption{fresh(testBootstrapInitialHead), spec}, func(m sqlmock.Sqlmock) {
			rebuildable(m)
			m.ExpectExec(regexp.QuoteMeta("DROP DATABASE `testdb`")).WillReturnError(errBoom)
		}, false, errBoom},
		{"second baseline fails", false, []MigrateLockOption{fresh(testBootstrapInitialHead), spec}, func(m sqlmock.Sqlmock) {
			rebuildable(m)
			expectRecreate(m)
			expectBaselineProbe(m, "")
			expectBaselineMarkerCreate(m)
			expectBaselineSeed(m, baselineTestPatterns())
			m.ExpectExec(regexp.QuoteMeta("SELECT 1")).WillReturnError(errBoom)
			expectBaselineRestore(m)
		}, false, errBoom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			applied, err := baselineRebuildRun(t, tc.converged, tc.setup, tc.opts...)
			_, pending := err.(*BaselinePendingError)
			switch {
			case tc.wantErr != nil && !errors.Is(err, tc.wantErr):
				t.Fatalf("MigrateUpWithLock() error = %v, want it to wrap %v", err, tc.wantErr)
			case tc.wantPending && !pending:
				t.Fatalf("MigrateUpWithLock() error = %v, want *BaselinePendingError", err)
			case tc.wantErr == nil && !tc.wantPending && (err != nil || applied != 0):
				t.Fatalf("MigrateUpWithLock() = (%d, %v), want (0, nil)", applied, err)
			}
		})
	}
}

func expectRecreate(m sqlmock.Sqlmock) {
	for _, q := range []string{"DROP DATABASE `testdb`", "CREATE DATABASE `testdb`", "USE `testdb`"} {
		m.ExpectExec(regexp.QuoteMeta(q)).WillReturnResult(sqlmock.NewResult(0, 0))
	}
}
