package schema

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// expectBaselinePendingProbe mocks the unfinished-baseline marker probe the
// locked path runs after preparation and before the first MigrateUp.
func expectBaselinePendingProbe(mock sqlmock.Sqlmock, pending bool) {
	rows := sqlmock.NewRows([]string{"Tables_in_db"})
	if pending {
		rows.AddRow(baselinePendingTable)
	}
	mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES LIKE '" + baselinePendingTable + "'")).WillReturnRows(rows)
}

// TestMigrateUpWithLockRefusesUnfinishedBaseline: a database holding the
// marker never reaches a migration statement on the locked path.
func TestMigrateUpWithLockRefusesUnfinishedBaseline(t *testing.T) {
	t.Parallel()
	conn, mock, cleanup := newMockConn(t)
	defer cleanup()
	lockName := MigrationLockName("testdb")
	expectConvergedFastPathMiss(mock, "testdb")
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).
		WithArgs(lockName, migrationLockAcquireTimeoutSeconds).
		WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	expectBaselinePendingProbe(mock, true)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).
		WithArgs(lockName).
		WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))

	applied, err := MigrateUpWithLock(context.Background(), conn, "testdb",
		WithDatabaseSelector(testDatabaseSelector))
	var pendingErr *BaselinePendingError
	if applied != 0 || !errors.As(err, &pendingErr) || !strings.Contains(err.Error(), "drop the database and run bd init again") {
		t.Fatalf("MigrateUpWithLock() = (%d, %v), want (0, *BaselinePendingError)", applied, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations (no migration statement may run on a refused database): %v", err)
	}
}

// TestMigrateUpWithLockReturnsBaselineProbeError: an unreadable marker probe
// is returned, not read as clean.
func TestMigrateUpWithLockReturnsBaselineProbeError(t *testing.T) {
	t.Parallel()
	conn, mock, cleanup := newMockConn(t)
	defer cleanup()
	probeErr := errors.New("marker probe failed")
	lockName := MigrationLockName("testdb")
	expectConvergedFastPathMiss(mock, "testdb")
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).
		WithArgs(lockName, migrationLockAcquireTimeoutSeconds).
		WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SHOW TABLES LIKE '" + baselinePendingTable + "'")).
		WillReturnError(probeErr)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).
		WithArgs(lockName).
		WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))

	applied, err := MigrateUpWithLock(context.Background(), conn, "testdb",
		WithDatabaseSelector(testDatabaseSelector))
	if applied != 0 || !errors.Is(err, probeErr) || !strings.Contains(err.Error(), "probing unfinished baseline marker") {
		t.Fatalf("MigrateUpWithLock() = (%d, %v), want (0, probe error %v)", applied, err, probeErr)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations (no migration statement may run after a failed probe): %v", err)
	}
}

// TestRefuseBaselinePending covers the qualifier form and the probe's read
// failures.
func TestRefuseBaselinePending(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	cases := []struct {
		name, qualifier, query string
		queryErr, wantErr      error
		rows                   func() *sqlmock.Rows
		wantPending            bool
	}{
		{"marker in qualified database", "`testdb`", "SHOW TABLES FROM `testdb` LIKE 'bd_baseline_pending'", nil, nil,
			func() *sqlmock.Rows {
				return sqlmock.NewRows([]string{"Tables_in_testdb"}).AddRow(baselinePendingTable)
			}, true},
		{"no marker", "`testdb`", "SHOW TABLES FROM `testdb` LIKE 'bd_baseline_pending'", nil, nil,
			func() *sqlmock.Rows { return sqlmock.NewRows([]string{"Tables_in_testdb"}) }, false},
		{"query fails", "", "SHOW TABLES LIKE 'bd_baseline_pending'", errBoom, errBoom, nil, false},
		{"row read fails", "", "SHOW TABLES LIKE 'bd_baseline_pending'", nil, errBoom,
			func() *sqlmock.Rows {
				return sqlmock.NewRows([]string{"Tables_in_db"}).AddRow(baselinePendingTable).RowError(0, errBoom)
			}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, mock := newMockDB(t)
			q := mock.ExpectQuery(regexp.QuoteMeta(tc.query))
			if tc.queryErr != nil {
				q.WillReturnError(tc.queryErr)
			} else {
				q.WillReturnRows(tc.rows())
			}
			err := refuseBaselinePending(context.Background(), db, tc.qualifier)
			var pendingErr *BaselinePendingError
			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) || !strings.Contains(err.Error(), "probing unfinished baseline marker") {
					t.Fatalf("refuseBaselinePending() error = %v, want %v", err, tc.wantErr)
				}
			case tc.wantPending:
				if !errors.As(err, &pendingErr) || !strings.Contains(err.Error(), "drop the database and run bd init again") {
					t.Fatalf("refuseBaselinePending() error = %v, want *BaselinePendingError", err)
				}
			case err != nil:
				t.Fatalf("refuseBaselinePending() error = %v, want nil", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unmet SQL expectations: %v", err)
			}
		})
	}
}
