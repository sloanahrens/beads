package schema

import (
	"bytes"
	"context"
	"errors"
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

// TestBaselineWriteOrdersTablesRowsAndViews pins the order: tables by name,
// then their rows, then views by name. The exact match also proves the script
// has no CREATE DATABASE and no USE.
func TestBaselineWriteOrdersTablesRowsAndViews(t *testing.T) {
	t.Parallel()
	db, mock := baselineMock(t)
	expectRelations(mock, "BASE TABLE", "wisps", "issues", "schema_migrations")
	expectRelations(mock, "VIEW", "v_open", "a_view")
	for _, table := range []string{"issues", "schema_migrations", "wisps"} {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW CREATE TABLE `" + table + "`")).WillReturnRows(
			sqlmock.NewRows([]string{"Table", "Create Table"}).AddRow(table, "CREATE TABLE `"+table+"` (...)"))
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `issues`")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title"}).AddRow("i-1", "it's").AddRow("i-2", nil))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `schema_migrations`")).
		WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(67))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `wisps`")).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	for _, view := range []string{"a_view", "v_open"} {
		mock.ExpectQuery(regexp.QuoteMeta("SHOW CREATE VIEW `" + view + "`")).WillReturnRows(
			sqlmock.NewRows([]string{"View", "Create View", "cs", "coll"}).AddRow(view, "CREATE VIEW `"+view+"` AS SELECT 1", "utf8mb4", "utf8mb4_bin"))
	}

	var out bytes.Buffer
	if err := WriteBaseline(context.Background(), db, &out); err != nil {
		t.Fatalf("WriteBaseline() error = %v", err)
	}
	want := "SET FOREIGN_KEY_CHECKS=0;\n" +
		"CREATE TABLE `issues` (...);\n" +
		"CREATE TABLE `schema_migrations` (...);\n" +
		"CREATE TABLE `wisps` (...);\n" +
		"INSERT INTO `issues` (`id`, `title`) VALUES ('i-1', 'it''s');\n" +
		"INSERT INTO `issues` (`id`, `title`) VALUES ('i-2', NULL);\n" +
		"INSERT INTO `schema_migrations` (`version`) VALUES ('67');\n" +
		"CREATE VIEW `a_view` AS SELECT 1;\n" +
		"CREATE VIEW `v_open` AS SELECT 1;\n"
	if got := out.String(); got != want {
		t.Fatalf("WriteBaseline() script =\n%s\nwant\n%s", got, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}

// TestBaselineWriteRendersValuesAsLiterals checks text escaping, and that a
// VARBINARY column is written as a hex literal.
func TestBaselineWriteRendersValuesAsLiterals(t *testing.T) {
	t.Parallel()
	db, mock := baselineMock(t)
	expectRelations(mock, "BASE TABLE", "notes")
	expectRelations(mock, "VIEW")
	mock.ExpectQuery(regexp.QuoteMeta("SHOW CREATE TABLE `notes`")).WillReturnRows(
		sqlmock.NewRows([]string{"Table", "Create Table"}).AddRow("notes", "CREATE TABLE `notes` (...)"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `notes`")).WillReturnRows(
		sqlmock.NewRowsWithColumnDefinition(
			sqlmock.NewColumn("body").OfType("VARBINARY", []byte{}),
			sqlmock.NewColumn("note").OfType("TEXT", ""),
		).AddRow([]byte{0x00, 0xff}, "a\\b'c\nd\x00"))

	var out bytes.Buffer
	if err := WriteBaseline(context.Background(), db, &out); err != nil {
		t.Fatalf("WriteBaseline() error = %v", err)
	}
	want := "INSERT INTO `notes` (`body`, `note`) VALUES (X'00ff', " + `'a\\b''c\nd\0'` + ");\n"
	if !strings.Contains(out.String(), want) {
		t.Fatalf("WriteBaseline() script = %q, want it to contain %q", out.String(), want)
	}
}

// TestBaselineWriteRefusesPartialScript drives each error return. Each case
// must name the table or view that failed, and w must receive nothing.
func TestBaselineWriteRefusesPartialScript(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	noViews := func(m sqlmock.Sqlmock) { expectRelations(m, "VIEW") }
	showIssues := func(m sqlmock.Sqlmock, rows *sqlmock.Rows) {
		m.ExpectQuery(regexp.QuoteMeta("SHOW CREATE TABLE `issues`")).WillReturnRows(rows)
	}
	issuesDDL := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"Table", "Create Table"}).AddRow("issues", "CREATE TABLE `issues` (...)")
	}
	cases := []struct {
		name  string
		setup func(m sqlmock.Sqlmock)
		want  string
	}{
		{"table listing query fails", func(m sqlmock.Sqlmock) {
			m.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WillReturnError(errBoom)
		}, "listing tables"},
		{"table listing row is NULL", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE", nil)
		}, "listing tables"},
		{"table listing row read fails", func(m sqlmock.Sqlmock) {
			m.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WillReturnRows(
				sqlmock.NewRows([]string{"TABLE_NAME"}).AddRow("issues").RowError(0, errBoom))
		}, "listing tables"},
		{"view listing query fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE")
			m.ExpectQuery(regexp.QuoteMeta("TABLE_TYPE = ?")).WithArgs("VIEW").WillReturnError(errBoom)
		}, "listing views"},
		{"SHOW CREATE TABLE fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE", "issues")
			noViews(m)
			m.ExpectQuery(regexp.QuoteMeta("SHOW CREATE TABLE `issues`")).WillReturnError(errBoom)
		}, "SHOW CREATE TABLE issues"},
		{"SHOW CREATE TABLE returns no row", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE", "issues")
			noViews(m)
			showIssues(m, sqlmock.NewRows([]string{"Table", "Create Table"}))
		}, "SHOW CREATE TABLE issues"},
		{"row query fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE", "issues")
			noViews(m)
			showIssues(m, issuesDDL())
			m.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `issues`")).WillReturnError(errBoom)
		}, "reading rows of issues"},
		{"row read fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE", "issues")
			noViews(m)
			showIssues(m, issuesDDL())
			m.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `issues`")).WillReturnRows(
				sqlmock.NewRows([]string{"id"}).AddRow("i-1").RowError(0, errBoom))
		}, "reading rows of issues"},
		{"SHOW CREATE VIEW fails", func(m sqlmock.Sqlmock) {
			expectRelations(m, "BASE TABLE")
			expectRelations(m, "VIEW", "v_open")
			m.ExpectQuery(regexp.QuoteMeta("SHOW CREATE VIEW `v_open`")).WillReturnError(errBoom)
		}, "SHOW CREATE VIEW v_open"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, mock := baselineMock(t)
			tc.setup(mock)

			var out bytes.Buffer
			err := WriteBaseline(context.Background(), db, &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("WriteBaseline() error = %v, want one containing %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("WriteBaseline() wrote %q before failing, want nothing", out.String())
			}
		})
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

// TestBaselineWriteReturnsWriterError covers the one error return that is not
// a query: the finished script cannot reach w.
func TestBaselineWriteReturnsWriterError(t *testing.T) {
	t.Parallel()
	db, mock := baselineMock(t)
	expectRelations(mock, "BASE TABLE")
	expectRelations(mock, "VIEW")
	if err := WriteBaseline(context.Background(), db, failWriter{}); err == nil || !strings.Contains(err.Error(), "writing script") {
		t.Fatalf("WriteBaseline() error = %v, want one naming writing script", err)
	}
}
