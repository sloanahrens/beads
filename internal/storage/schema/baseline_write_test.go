package schema

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func baselineMock(t *testing.T) (DBConn, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db, mock
}

// expectRelations mocks the listing query for one TABLE_TYPE.
func expectRelations(mock sqlmock.Sqlmock, tableType string, names ...any) {
	rows := sqlmock.NewRows([]string{"TABLE_NAME"})
	for _, n := range names {
		rows.AddRow(n)
	}
	mock.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WithArgs(tableType).WillReturnRows(rows)
}

func expectShow(mock sqlmock.Sqlmock, stmt, name string, rows *sqlmock.Rows) {
	mock.ExpectQuery(regexp.QuoteMeta(stmt + " `" + name + "`")).WillReturnRows(rows)
}

// TestBaselineWriteOrdersTablesAndViews pins the order: tables by name, then
// their rows, then views by name. The exact match also proves the script has
// no CREATE DATABASE and no USE.
func TestBaselineWriteOrdersTablesAndViews(t *testing.T) {
	t.Parallel()
	db, mock := baselineMock(t)
	expectRelations(mock, "BASE TABLE", "wisps", "issues", "schema_migrations")
	expectRelations(mock, "VIEW", "v_open", "a_view")
	for _, table := range []string{"issues", "schema_migrations", "wisps"} {
		expectShow(mock, "SHOW CREATE TABLE", table,
			sqlmock.NewRows([]string{"Table", "Create Table"}).AddRow(table, "CREATE TABLE `"+table+"` (...)"))
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `issues`")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title"}))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `schema_migrations`")).
		WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(67))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `wisps`")).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	for _, view := range []string{"a_view", "v_open"} {
		expectShow(mock, "SHOW CREATE VIEW", view,
			sqlmock.NewRows([]string{"View", "Create View", "cs", "coll"}).AddRow(view, "CREATE VIEW `"+view+"` AS SELECT 1 FROM `issues`", "utf8mb4", "utf8mb4_bin"))
	}
	var out bytes.Buffer
	if err := WriteBaseline(context.Background(), db, &out); err != nil {
		t.Fatalf("WriteBaseline() error = %v", err)
	}
	want := "SET FOREIGN_KEY_CHECKS=0;\n" +
		"CREATE TABLE `issues` (...);\n" +
		"CREATE TABLE `schema_migrations` (...);\n" +
		"CREATE TABLE `wisps` (...);\n" +
		"INSERT INTO `schema_migrations` (`version`) VALUES ('67');\n" +
		"CREATE VIEW `a_view` AS SELECT 1 FROM `issues`;\n" +
		"CREATE VIEW `v_open` AS SELECT 1 FROM `issues`;\n"
	if got := out.String(); got != want {
		t.Fatalf("WriteBaseline() script =\n%s\nwant\n%s", got, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

// TestBaselineWriteRefusesPartialScript gives every error return a row: each
// names what failed, and the writer receives nothing.
func TestBaselineWriteRefusesPartialScript(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	onlyTable := func(m sqlmock.Sqlmock) { expectRelations(m, "BASE TABLE", "issues"); expectRelations(m, "VIEW") }
	onlyView := func(m sqlmock.Sqlmock) { expectRelations(m, "BASE TABLE"); expectRelations(m, "VIEW", "v_open") }
	cases := []struct {
		name   string
		setup  func(m sqlmock.Sqlmock)
		want   string
		writer io.Writer
	}{
		{"table listing query fails", func(m sqlmock.Sqlmock) { m.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WillReturnError(errBoom) }, "listing tables", nil},
		{"table listing scan fails", func(m sqlmock.Sqlmock) { expectRelations(m, "BASE TABLE", nil) }, "listing tables", nil},
		{"table listing row fails", func(m sqlmock.Sqlmock) {
			m.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WillReturnRows(
				sqlmock.NewRows([]string{"TABLE_NAME"}).AddRow("issues").RowError(0, errBoom))
		}, "listing tables", nil},
		{"view listing query fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE")
			m.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WillReturnError(errBoom)
		}, "listing views", nil},
		{"view listing scan fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE")
			expectRelations(m, "VIEW", nil)
		}, "listing views", nil},
		{"view listing row fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE")
			m.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WillReturnRows(
				sqlmock.NewRows([]string{"TABLE_NAME"}).AddRow("v_open").RowError(0, errBoom))
		}, "listing views", nil},
		{"SHOW CREATE TABLE query fails", func(m sqlmock.Sqlmock) {
			onlyTable(m)
			m.ExpectQuery(regexp.QuoteMeta("SHOW CREATE TABLE `issues`")).WillReturnError(errBoom)
		}, "SHOW CREATE TABLE issues", nil},
		{"SHOW CREATE TABLE scan fails", func(m sqlmock.Sqlmock) {
			onlyTable(m)
			expectShow(m, "SHOW CREATE TABLE", "issues", sqlmock.NewRows([]string{"Table"}).AddRow("issues"))
		}, "SHOW CREATE TABLE issues", nil},
		{"SHOW CREATE TABLE returns no row", func(m sqlmock.Sqlmock) {
			onlyTable(m)
			expectShow(m, "SHOW CREATE TABLE", "issues", sqlmock.NewRows([]string{"Table", "Create Table"}))
		}, "SHOW CREATE TABLE issues", nil},
		{"SHOW CREATE VIEW query fails", func(m sqlmock.Sqlmock) {
			onlyView(m)
			m.ExpectQuery(regexp.QuoteMeta("SHOW CREATE VIEW `v_open`")).WillReturnError(errBoom)
		}, "SHOW CREATE VIEW v_open", nil},
		{"SHOW CREATE VIEW scan fails", func(m sqlmock.Sqlmock) {
			onlyView(m)
			expectShow(m, "SHOW CREATE VIEW", "v_open", sqlmock.NewRows([]string{"View"}).AddRow("v_open"))
		}, "SHOW CREATE VIEW v_open", nil},
		{"SHOW CREATE VIEW returns no row", func(m sqlmock.Sqlmock) {
			onlyView(m)
			expectShow(m, "SHOW CREATE VIEW", "v_open", sqlmock.NewRows([]string{"View", "Create View", "cs", "coll"}))
		}, "SHOW CREATE VIEW v_open", nil},
		{"view references another view", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE")
			expectRelations(m, "VIEW", "b_view", "a_view")
			expectShow(m, "SHOW CREATE VIEW", "a_view", sqlmock.NewRows([]string{"View", "Create View", "cs", "coll"}).
				AddRow("a_view", "CREATE VIEW `a_view` AS SELECT * FROM `b_view`", "utf8mb4", "utf8mb4_bin"))
		}, "a_view references view b_view", nil},
		{"writer fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE")
			expectRelations(m, "VIEW")
		}, "writing script", failWriter{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, mock := baselineMock(t)
			tc.setup(mock)
			var out bytes.Buffer
			w := io.Writer(&out)
			if tc.writer != nil {
				w = tc.writer
			}
			err := WriteBaseline(context.Background(), db, w)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("WriteBaseline() error = %v, want one containing %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("WriteBaseline() wrote %q before failing, want nothing", out.String())
			}
		})
	}
}

// TestBaselineWriteRefusesLiveRows proves a row outside the tables migrations
// fill on an empty database refuses the script naming the table with nothing
// written, while a row in config is written.
func TestBaselineWriteRefusesLiveRows(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"issues", "events"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			out, err := baselineOneRow(t, table)
			want := "baseline: table " + table + " has rows; a baseline is generated from a database built empty by the migrations"
			if err == nil || err.Error() != want {
				t.Fatalf("WriteBaseline() error = %v, want %q", err, want)
			}
			if out.Len() != 0 {
				t.Fatalf("WriteBaseline() wrote %q before failing, want nothing", out.String())
			}
		})
	}
	t.Run("config is written", func(t *testing.T) {
		t.Parallel()
		out, err := baselineOneRow(t, "config")
		if err != nil {
			t.Fatalf("WriteBaseline() error = %v", err)
		}
		if want := "INSERT INTO `config` (`key`, `value`) VALUES ('compaction_enabled', 'false');\n"; !strings.Contains(out.String(), want) {
			t.Fatalf("WriteBaseline() script =\n%s\nwant containing %q", out.String(), want)
		}
	})
}

func baselineOneRow(t *testing.T, table string) (*bytes.Buffer, error) {
	t.Helper()
	db, mock := baselineMock(t)
	expectRelations(mock, "BASE TABLE", table)
	expectRelations(mock, "VIEW")
	expectShow(mock, "SHOW CREATE TABLE", table,
		sqlmock.NewRows([]string{"Table", "Create Table"}).AddRow(table, "CREATE TABLE `"+table+"` (...)"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM " + quoteIdent(table))).
		WillReturnRows(sqlmock.NewRows([]string{"key", "value"}).AddRow("compaction_enabled", "false"))
	var out bytes.Buffer
	err := WriteBaseline(context.Background(), db, &out)
	return &out, err
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }
