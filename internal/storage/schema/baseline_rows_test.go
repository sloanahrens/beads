package schema

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// fakeRows is a rowSource whose Columns, ColumnTypes, Scan, Err and Close can fail.
type fakeRows struct {
	cols     []string
	colErr   error
	types    []*sql.ColumnType
	typesErr error
	rows     [][]any
	pos      int
	scanErr  error
	err      error
	closeErr error
}

func (f *fakeRows) Columns() ([]string, error) { return f.cols, f.colErr }

func (f *fakeRows) ColumnTypes() ([]*sql.ColumnType, error) { return f.types, f.typesErr }

func (f *fakeRows) Next() bool {
	if f.pos >= len(f.rows) {
		return false
	}
	f.pos++
	return true
}

func (f *fakeRows) Scan(dest ...any) error {
	if f.scanErr != nil {
		return f.scanErr
	}
	for i, v := range f.rows[f.pos-1] {
		*dest[i].(*any) = v
	}
	return nil
}

func (f *fakeRows) Err() error { return f.err }

func (f *fakeRows) Close() error { return f.closeErr }

// rowColumnTypes builds real *sql.ColumnType values from sqlmock metadata.
func rowColumnTypes(t *testing.T, cols ...*sqlmock.Column) []*sql.ColumnType {
	db, mock := baselineMock(t)
	mock.ExpectQuery("SELECT types").WillReturnRows(sqlmock.NewRowsWithColumnDefinition(cols...))
	rows, err := db.QueryContext(context.Background(), "SELECT types")
	if err != nil {
		t.Fatalf("QueryContext: %v", err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		t.Fatalf("ColumnTypes: %v", err)
	}
	return types
}

// TestBaselineRowsRefusesPartialTable gives each error return of row reading
// a row; each names the table and writes nothing.
func TestBaselineRowsRefusesPartialTable(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	oneType := rowColumnTypes(t, sqlmock.NewColumn("id").OfType("INT", int64(0)))
	cases := []struct {
		name, table string
		src         *fakeRows
		queryErr    bool
		want        string
	}{
		{"query fails", "config", nil, true, "reading rows of config: boom"},
		{"columns fail", "config", &fakeRows{colErr: errBoom}, false, "reading rows of config: boom"},
		{"column types fail", "config", &fakeRows{cols: []string{"id"}, typesErr: errBoom}, false, "reading rows of config: boom"},
		{"column type count mismatch", "config", &fakeRows{cols: []string{"id", "name"}, types: oneType}, false, "reading rows of config: column types: got 1, want 2"},
		{"scan fails", "config", &fakeRows{cols: []string{"id"}, types: oneType, rows: [][]any{{int64(1)}}, scanErr: errBoom}, false, "reading rows of config: boom"},
		{"row error fails", "config", &fakeRows{cols: []string{"id"}, types: oneType, rows: [][]any{{int64(1)}}, err: errBoom}, false, "reading rows of config: boom"},
		{"close fails after a full read", "config", &fakeRows{cols: []string{"id"}, types: oneType, rows: [][]any{{int64(1)}}, closeErr: errBoom}, false, "reading rows of config: boom"},
		{"table outside the allowed list has rows", "issues", &fakeRows{cols: []string{"id"}, types: oneType, rows: [][]any{{int64(1)}}}, false, "baseline: table issues has rows; a baseline is generated from a database built empty by the migrations"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			var err error
			if tc.queryErr {
				db, mock := baselineMock(t)
				mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM " + quoteIdent(tc.table))).WillReturnError(errBoom)
				err = writeRows(context.Background(), db, &out, tc.table)
			} else {
				err = writeTableRows(&out, tc.table, tc.src)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("row reading error = %v, want one containing %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("row reading wrote %q before failing, want nothing", out.String())
			}
		})
	}
}

// TestBaselineRowsSameBytesInAnyOrder feeds the same rows in opposite orders
// with different migration times: the bytes match, binary values use hex
// literals and DATETIME/TIMESTAMP columns carry the fixed time.
func TestBaselineRowsSameBytesInAnyOrder(t *testing.T) {
	t.Parallel()
	types := rowColumnTypes(t,
		sqlmock.NewColumn("id").OfType("INT", int64(0)),
		sqlmock.NewColumn("at").OfType("DATETIME", time.Time{}),
		sqlmock.NewColumn("ts").OfType("TIMESTAMP", time.Time{}),
		sqlmock.NewColumn("body").OfType("VARBINARY", []byte{}),
		sqlmock.NewColumn("note").OfType("TEXT", ""),
	)
	cols := []string{"id", "at", "ts", "body", "note"}
	a := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	b := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	first := &fakeRows{cols: cols, types: types, rows: [][]any{
		{int64(2), a, "2026-12-25 09:00:00", []byte{0x00, 0xff}, "b"},
		{int64(1), b, "2025-01-02 03:04:05", []byte{0x01}, "a'\n"},
	}}
	second := &fakeRows{cols: cols, types: types, rows: [][]any{
		{int64(1), a, "1999-01-01 00:00:00", []byte{0x01}, "a'\n"},
		{int64(2), b, "2000-01-01 00:00:00", []byte{0x00, 0xff}, "b"},
	}}
	var out1, out2 bytes.Buffer
	if err := writeTableRows(&out1, "config", first); err != nil {
		t.Fatalf("writeTableRows(first) error = %v", err)
	}
	if err := writeTableRows(&out2, "config", second); err != nil {
		t.Fatalf("writeTableRows(second) error = %v", err)
	}
	if out1.String() != out2.String() {
		t.Fatalf("two row orders differ:\n%s\nVS\n%s", out1.String(), out2.String())
	}
	want := "INSERT INTO `config` (`id`, `at`, `ts`, `body`, `note`) VALUES (1, '2000-01-01 00:00:00', '2000-01-01 00:00:00', X'01', 'a''\\n');\n" +
		"INSERT INTO `config` (`id`, `at`, `ts`, `body`, `note`) VALUES (2, '2000-01-01 00:00:00', '2000-01-01 00:00:00', X'00ff', 'b');\n"
	if out1.String() != want {
		t.Fatalf("writeTableRows() = %q, want %q", out1.String(), want)
	}
}

// TestBaselineRowsSQLForms writes one row with each kind of value in the SQL
// form of its column type: NULL, numbers as bytes or Go ints (signed or
// UNSIGNED) unquoted, binary as hex, text quoted, DATETIME as the fixed time,
// and POINT, which is not a number, quoted.
func TestBaselineRowsSQLForms(t *testing.T) {
	t.Parallel()
	types := rowColumnTypes(t,
		sqlmock.NewColumn("nil").OfType("TEXT", ""),
		sqlmock.NewColumn("bytes").OfType("INT", int64(0)),
		sqlmock.NewColumn("big").OfType("BIGINT", int64(0)),
		sqlmock.NewColumn("unsigned").OfType("UNSIGNED INT", int64(0)),
		sqlmock.NewColumn("body").OfType("VARBINARY", []byte{}),
		sqlmock.NewColumn("note").OfType("TEXT", ""),
		sqlmock.NewColumn("at").OfType("DATETIME", time.Time{}),
		sqlmock.NewColumn("pt").OfType("POINT", []byte{}),
	)
	cols := []string{"nil", "bytes", "big", "unsigned", "body", "note", "at", "pt"}
	src := &fakeRows{cols: cols, types: types, rows: [][]any{
		{nil, []byte("42"), int64(-7), []byte("4294967295"), []byte{0xab}, "it's", time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), []byte("1")},
	}}
	var out bytes.Buffer
	if err := writeTableRows(&out, "config", src); err != nil {
		t.Fatalf("writeTableRows() error = %v", err)
	}
	want := "INSERT INTO `config` (`nil`, `bytes`, `big`, `unsigned`, `body`, `note`, `at`, `pt`) VALUES (NULL, 42, -7, 4294967295, X'ab', 'it''s', '2000-01-01 00:00:00', '1');\n"
	if out.String() != want {
		t.Fatalf("writeTableRows() = %q, want %q", out.String(), want)
	}
}
