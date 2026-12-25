package schema

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
)

// fakeRows is a rowSource whose Columns, Scan and Err can fail.
type fakeRows struct {
	cols    []string
	colErr  error
	rows    [][]any
	pos     int
	scanErr error
	err     error
}

func (f *fakeRows) Columns() ([]string, error) { return f.cols, f.colErr }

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

// TestBaselineRowsRefusesPartialTable gives each error return of row reading
// a row; each names the table and writes nothing.
func TestBaselineRowsRefusesPartialTable(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	cases := []struct {
		name, table string
		src         *fakeRows
		queryErr    bool
		want        string
	}{
		{"query fails", "config", nil, true, "reading rows of config: boom"},
		{"columns fail", "config", &fakeRows{colErr: errBoom}, false, "reading rows of config: boom"},
		{"scan fails", "config", &fakeRows{cols: []string{"id"}, rows: [][]any{{int64(1)}}, scanErr: errBoom}, false, "reading rows of config: boom"},
		{"row error fails", "config", &fakeRows{cols: []string{"id"}, rows: [][]any{{int64(1)}}, err: errBoom}, false, "reading rows of config: boom"},
		{"table outside the allowed list has rows", "issues", &fakeRows{cols: []string{"id"}, rows: [][]any{{int64(1)}}}, false, "baseline: table issues has rows; a baseline is generated from a database built empty by the migrations"},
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
