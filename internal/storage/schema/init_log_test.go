package schema

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// TestSchemaInitLogLine drives the line writer: one tab-separated line per call
// with the entry as the fourth field, "-" for an empty label, control characters
// folded to spaces, and an error for an unwritable path.
func TestSchemaInitLogLine(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "init.log")
	if err := appendSchemaInitLine(path, "github.com/x/cmd/bd", 1500*time.Millisecond, false, schemaInitEntryEmpty); err != nil {
		t.Fatal(err)
	}
	if err := appendSchemaInitLine(path, "", 20*time.Millisecond, true, schemaInitEntryMigrated); err != nil {
		t.Fatal(err)
	}
	if err := appendSchemaInitLine(path, "a\tb\nc", 0, false, schemaInitEntryUnreadable); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path) // #nosec G304 -- path is the test's own file under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := "github.com/x/cmd/bd\t1500\tfalse\tempty\n-\t20\ttrue\tmigrated\na b c\t0\tfalse\tunreadable\n"; string(got) != want {
		t.Fatalf("init log = %q, want %q", got, want)
	}
	if err := appendSchemaInitLine(filepath.Join(t.TempDir(), "no-dir", "init.log"), "p", 0, false, schemaInitEntryEmpty); err == nil {
		t.Fatal("unwritable path: error = nil, want an open error")
	}
}

// TestSchemaInitLogEntryState drives the production call path on sqlmock. Every
// call writes one line whose entry field is empty, migrated or unreadable; an
// unreadable entry state warns on the warning writer, and every refusal leaves
// the call's own error unchanged.
func TestSchemaInitLogEntryState(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	tests := []struct {
		name      string
		subdir    string // a missing subdirectory makes the log unwritable
		entry     func(sqlmock.Sqlmock)
		wantEntry string // the line's fourth field; "" means no file
		wantWarn  string // a substring of the warning; "" means no warning
	}{
		{"empty database writes an empty line", "", expectEntryMissing, schemaInitEntryEmpty, ""},
		{"migrated database writes a migrated line", "", expectEntryMigrated, schemaInitEntryMigrated, ""},
		{"unwritable log warns and does not fail the call", "no-dir", expectEntryMissing, "", "warning: BD_SCHEMA_INIT_LOG: open "},
		{"unreadable entry state warns and writes an unreadable line", "", expectEntryUnreadable, schemaInitEntryUnreadable, "warning: BD_SCHEMA_INIT_LOG: entry state unreadable: probing database"},
		{"session off the database warns and writes an unreadable line", "", expectEntryOffDatabase, schemaInitEntryUnreadable, "warning: BD_SCHEMA_INIT_LOG: entry state unreadable: session is not on database"},
		{"database read fails warns and writes an unreadable line", "", expectEntryDatabaseFails, schemaInitEntryUnreadable, "warning: BD_SCHEMA_INIT_LOG: entry state unreadable: reading current database"},
		{"version read fails warns and writes an unreadable line", "", expectEntryVersionFails, schemaInitEntryUnreadable, "warning: BD_SCHEMA_INIT_LOG: entry state unreadable: reading schema_migrations version: version read failed"},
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
			// The sqlmock queue is the entry read (tt.entry) and then the
			// call body's own two statements. The body fails at its first read
			// and at GET_LOCK, so the observed work is the entry read and the
			// log line.
			mock.ExpectQuery(regexp.QuoteMeta("SELECT DATABASE()")).WillReturnError(errBoom)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).WillReturnError(errBoom)

			var warn bytes.Buffer
			logPath := filepath.Join(t.TempDir(), tt.subdir, "init.log")
			_, err = migrateUpWithLockLogged(context.Background(), conn, "testdb", logPath, "github.com/x/pkg", &warn)
			if !errors.Is(err, errBoom) {
				t.Fatalf("migrateUpWithLockLogged() error = %v, want the call's own error", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unmet sql expectations: %v", err)
			}
			if got := warn.String(); tt.wantWarn == "" && got != "" {
				t.Fatalf("warning = %q, want none", got)
			} else if !strings.Contains(got, tt.wantWarn) {
				t.Fatalf("warning = %q, want it to contain %q", got, tt.wantWarn)
			}

			got, readErr := os.ReadFile(logPath) // #nosec G304 -- logPath is the test's own file under t.TempDir()
			if tt.wantEntry == "" {
				if !os.IsNotExist(readErr) {
					t.Fatalf("init log = %q (%v), want no file", got, readErr)
				}
				return
			}
			wantLine := regexp.MustCompile(`^github\.com/x/pkg\t\d+\ttrue\t` + tt.wantEntry + `\n$`)
			if readErr != nil || !wantLine.Match(got) {
				t.Fatalf("init log = %q (%v), want one failed line with entry %q", got, readErr, tt.wantEntry)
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

// expectEntryUnreadable mocks an entry read that fails: the call still runs and
// its line says unreadable.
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

// expectEntryDatabaseFails mocks an existing database whose session cannot read
// its current database name.
func expectEntryDatabaseFails(mock sqlmock.Sqlmock) {
	expectEntryExists(mock, 1)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT DATABASE()")).WillReturnError(errors.New("database read failed"))
}

// expectEntryVersionFails mocks an entry read on a session on the database whose
// version query fails.
func expectEntryVersionFails(mock sqlmock.Sqlmock) {
	expectEntryExists(mock, 1)
	expectCurrentDatabase(mock, "testdb")
	expectCursorProbe(mock, "schema_migrations", true)
	mock.ExpectQuery(maxVersionQuery).WillReturnError(errors.New("version read failed"))
}

func expectEntryExists(mock sqlmock.Sqlmock, exists int) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = ?")).
		WithArgs("testdb").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(exists))
}
