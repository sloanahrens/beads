package schema

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// TestSchemaInitLogLine drives the line writer: one tab-separated line per call,
// "-" for an empty label, control characters folded to spaces, and an error for
// an unwritable path.
func TestSchemaInitLogLine(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "init.log")
	if err := appendSchemaInitLine(path, "github.com/x/cmd/bd", 1500*time.Millisecond, false); err != nil {
		t.Fatal(err)
	}
	if err := appendSchemaInitLine(path, "", 20*time.Millisecond, true); err != nil {
		t.Fatal(err)
	}
	if err := appendSchemaInitLine(path, "a\tb\nc", 0, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "github.com/x/cmd/bd\t1500\tfalse\n-\t20\ttrue\na b c\t0\tfalse\n"; string(got) != want {
		t.Fatalf("init log = %q, want %q", got, want)
	}
	if err := appendSchemaInitLine(filepath.Join(t.TempDir(), "no-dir", "init.log"), "p", 0, false); err == nil {
		t.Fatal("unwritable path: error = nil, want an open error")
	}
}

// TestSchemaInitLogEntryState drives the production call path on sqlmock. A
// call entering on an empty database writes one line, a call entering on a
// migrated database writes none, and an unwritable log never changes the
// call's own error.
func TestSchemaInitLogEntryState(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	tests := []struct {
		name     string
		subdir   string // a missing subdirectory makes the log unwritable
		entry    func(sqlmock.Sqlmock)
		wantLine bool
	}{
		{"empty database writes one line", "", expectEntryMissing, true},
		{"migrated database writes none", "", expectEntryMigrated, false},
		{"unwritable log does not fail the call", "no-dir", expectEntryMissing, false},
		{"unreadable entry state writes no line", "", expectEntryUnreadable, false},
		{"session off the database without a selector writes no line", "", expectEntryOffDatabase, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			conn, err := db.Conn(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()

			tt.entry(mock)
			// The call body fails at its first read and at GET_LOCK, so the
			// observed work is the entry read and the log line.
			mock.ExpectQuery(regexp.QuoteMeta("SELECT DATABASE()")).WillReturnError(errBoom)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).WillReturnError(errBoom)

			logPath := filepath.Join(t.TempDir(), tt.subdir, "init.log")
			_, err = migrateUpWithLockLogged(context.Background(), conn, "testdb", logPath, "github.com/x/pkg")
			if !errors.Is(err, errBoom) {
				t.Fatalf("migrateUpWithLockLogged() error = %v, want the call's own error", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unmet sql expectations: %v", err)
			}

			got, readErr := os.ReadFile(logPath)
			if !tt.wantLine {
				if !os.IsNotExist(readErr) {
					t.Fatalf("init log = %q (%v), want no file", got, readErr)
				}
				return
			}
			if readErr != nil || !regexp.MustCompile(`^github\.com/x/pkg\t\d+\ttrue\n$`).Match(got) {
				t.Fatalf("init log = %q (%v), want one failed line", got, readErr)
			}
		})
	}
}

// expectEntryMissing mocks the entry read on a database that does not exist yet.
func expectEntryMissing(mock sqlmock.Sqlmock) {
	expectEntryExists(mock, 0)
}

// expectEntryMigrated mocks the entry read on a database at version 5 whose
// sentinel tables and columns all exist, so currentVersion reports 5.
func expectEntryMigrated(mock sqlmock.Sqlmock) {
	expectEntryExists(mock, 1)
	expectCurrentDatabase(mock, "testdb")
	expectGateCurrentVersion(mock, 5)
	for _, table := range mainSource.sentinelTables {
		expectTableProbe(mock, table, true)
	}
	for _, c := range mainSource.sentinelColumns {
		expectColumnProbe(mock, c.table, c.column, true)
	}
}

// expectEntryUnreadable mocks an entry read that fails: the call still runs,
// but no line is claimed.
func expectEntryUnreadable(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?")).
		WillReturnError(errors.New("probe"))
}

// expectEntryOffDatabase mocks an existing database with the session on another
// database and no selector to move it, which is unreadable from this session.
func expectEntryOffDatabase(mock sqlmock.Sqlmock) {
	expectEntryExists(mock, 1)
	expectCurrentDatabase(mock, "other")
}

func expectEntryExists(mock sqlmock.Sqlmock, exists int) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?")).
		WithArgs("testdb").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(exists))
}
