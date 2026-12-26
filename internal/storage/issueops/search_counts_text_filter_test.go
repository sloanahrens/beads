package issueops

import (
	"context"
	"database/sql/driver"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/steveyegge/beads/internal/types"
)

var countsTestTime = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// repeatedIDs builds the counts-statement args: the by-IDs form binds the id
// list once per aggregate subquery (labels, dc, rc's three dependency
// branches, cc, pc, d, driver; nine blocks with wisp reverse deps off).
func repeatedIDs(ids []string, times int) []driver.Value {
	out := make([]driver.Value, 0, len(ids)*times)
	for i := 0; i < times; i++ {
		for _, id := range ids {
			out = append(out, id)
		}
	}
	return out
}

func oneCountsRow(id string) *sqlmock.Rows {
	return sqlmock.NewRows(countsRowColumns()).AddRow(countsRow(id, countsTestTime)...)
}

func checkMock(t *testing.T, mock sqlmock.Sqlmock) {
	t.Helper()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunFilterSearchQueryInTxDescriptionContainsReadsIDsFirst(t *testing.T) {
	t.Parallel()
	_, mock, tx := beginMockTx(t)
	// The id-only statement carries the text predicate and the page bound.
	mock.ExpectQuery(regexp.QuoteMeta(
		"SELECT issues.id FROM issues WHERE LOWER(description) LIKE ? ORDER BY priority ASC, created_at DESC, id ASC LIMIT 2")).
		WithArgs("%signal%").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("bd-b").AddRow("bd-a"))
	// Counts are read by ids only (no text predicate), and answered out of
	// order so the result order can only come from the id statement.
	mock.ExpectQuery(`(?s)^SELECT .*FROM issues i.*WHERE i\.id IN \(\?,\?\)\s*$`).
		WithArgs(repeatedIDs([]string{"bd-b", "bd-a"}, 9)...).
		WillReturnRows(sqlmock.NewRows(countsRowColumns()).
			AddRow(countsRow("bd-a", countsTestTime)...).
			AddRow(countsRow("bd-b", countsTestTime)...))

	got, err := runFilterSearchQueryInTx(context.Background(), tx, "",
		types.IssueFilter{DescriptionContains: "signal", Limit: 2}, IssuesFilterTables, false)
	if err != nil {
		t.Fatalf("runFilterSearchQueryInTx: %v", err)
	}
	if len(got) != 2 || got[0].Issue.ID != "bd-b" || got[1].Issue.ID != "bd-a" {
		t.Fatalf("got %d rows, want bd-b then bd-a in id order", len(got))
	}
	checkMock(t, mock)
}

func TestRunFilterSearchQueryInTxTextFilterPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		query   string
		filter  types.IssueFilter
		idSQL   string
		matched bool
	}{
		{"query string", "needle", types.IssueFilter{}, `LOWER\(description\) LIKE \? ESCAPE '\|'`, true},
		{"query string/no matching id", "needle", types.IssueFilter{}, `LOWER\(description\) LIKE \? ESCAPE '\|'`, false},
		{"TitleContains", "", types.IssueFilter{TitleContains: "needle"}, `LOWER\(title\) LIKE \?`, true},
		{"TitleContains/no matching id", "", types.IssueFilter{TitleContains: "needle"}, `LOWER\(title\) LIKE \?`, false},
		{"NotesContains", "", types.IssueFilter{NotesContains: "needle"}, `LOWER\(notes\) LIKE \?`, true},
		{"NotesContains/no matching id", "", types.IssueFilter{NotesContains: "needle"}, `LOWER\(notes\) LIKE \?`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, mock, tx := beginMockTx(t)
			idRows := sqlmock.NewRows([]string{"id"})
			want := 0
			if tc.matched {
				idRows.AddRow("bd-1")
				want = 1
			}
			mock.ExpectQuery(`(?s)^SELECT issues\.id FROM issues WHERE .*` + tc.idSQL).WillReturnRows(idRows)
			// No expectation for a matching-free result: any counts statement
			// sqlmock sees fails the test.
			if tc.matched {
				mock.ExpectQuery(`(?s)FROM issues i.*WHERE i\.id IN \(\?\)`).WillReturnRows(oneCountsRow("bd-1"))
			}
			got, err := runFilterSearchQueryInTx(context.Background(), tx, tc.query, tc.filter, IssuesFilterTables, false)
			if err != nil || len(got) != want {
				t.Fatalf("got %d rows, err %v; want %d", len(got), err, want)
			}
			checkMock(t, mock)
		})
	}
}

func TestRunFilterSearchQueryInTxTextFilterErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		err      error
		onCounts bool
	}{
		{"id statement error", errors.New("id query failed"), false},
		{"counts statement error", errors.New("counts query failed"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, mock, tx := beginMockTx(t)
			idQuery := mock.ExpectQuery(`(?s)^SELECT issues\.id FROM issues WHERE LOWER\(description\) LIKE \?`)
			if tc.onCounts {
				idQuery.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("bd-1"))
				mock.ExpectQuery(`(?s)FROM issues i.*WHERE i\.id IN \(\?\)`).WillReturnError(tc.err)
			} else {
				idQuery.WillReturnError(tc.err)
			}

			_, err := runFilterSearchQueryInTx(context.Background(), tx, "",
				types.IssueFilter{DescriptionContains: "x"}, IssuesFilterTables, false)
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			checkMock(t, mock)
		})
	}
}

func TestSearchIssuesWithCountsInTxTextFilterMissingWispTableKeepsIssues(t *testing.T) {
	t.Parallel()
	_, mock, tx := beginMockTx(t)
	mock.ExpectQuery(`SELECT 1 FROM wisp_dependencies LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))
	mock.ExpectQuery(`(?s)^SELECT issues\.id FROM issues WHERE LOWER\(description\) LIKE \?`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("bd-1"))
	mock.ExpectQuery(`(?s)FROM issues i.*WHERE i\.id IN \(\?\)`).WillReturnRows(oneCountsRow("bd-1"))
	mock.ExpectQuery(`SELECT 1 FROM wisps LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))
	// The wisps leg's id statement reports a missing optional wisp table.
	mock.ExpectQuery(`(?s)^SELECT wisps\.id FROM wisps WHERE LOWER\(description\) LIKE \?`).
		WillReturnError(tableNotFound("wisp_dependencies"))

	got, err := SearchIssuesWithCountsInTx(context.Background(), tx, "",
		types.IssueFilter{DescriptionContains: "gate", Limit: 5})
	if err != nil {
		t.Fatalf("SearchIssuesWithCountsInTx: %v", err)
	}
	if len(got) != 1 || got[0].Issue.ID != "bd-1" {
		t.Fatalf("got %d rows, want the issues row bd-1", len(got))
	}
	checkMock(t, mock)
}
