package versioncontrolops

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

var errFlattenBoom = errors.New("boom")

// expectMain queues mainState's reads: main's HEAD, then the dolt_status rows.
func expectMain(mock sqlmock.Sqlmock, head string, dirty ...string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT HASHOF('main')")).WillReturnRows(sqlmock.NewRows([]string{"h"}).AddRow(head))
	rows := sqlmock.NewRows([]string{"t"})
	for _, tbl := range dirty {
		rows.AddRow(tbl)
	}
	mock.ExpectQuery(regexp.QuoteMeta("FROM dolt_status s")).WillReturnRows(rows)
}

// TestFlatten runs Flatten through each guard and step. A failure, or a main
// changed before the reset, runs the cleanup and never the hard reset.
func TestFlatten(t *testing.T) {
	t.Parallel()
	stmts := []string{
		"CALL DOLT_CHECKOUT('flatten-tmp')", "CALL DOLT_RESET('--soft'", "CALL DOLT_COMMIT(",
		"CALL DOLT_CHECKOUT('main')", "CALL DOLT_RESET('--hard', 'flatten-tmp')", "CALL DOLT_BRANCH('-D', 'flatten-tmp')",
	}
	tests := []struct {
		name     string
		preDirty []string
		head     string
		dirty    []string
		failAt   int
		want     error
	}{
		{name: "dirty main refuses before the branch", preDirty: []string{"issues"}, head: "abc", failAt: -1, want: errDirtyMain},
		{name: "main HEAD moved", head: "def", failAt: -1, want: errWrittenDuringFlatten},
		{name: "working set became dirty", head: "abc", dirty: []string{"issues"}, failAt: -1, want: errWrittenDuringFlatten},
		{name: "checkout temp branch fails", head: "abc", failAt: 0, want: errFlattenBoom},
		{name: "soft reset fails", head: "abc", failAt: 1, want: errFlattenBoom},
		{name: "commit fails", head: "abc", failAt: 2, want: errFlattenBoom},
		{name: "checkout main fails", head: "abc", failAt: 3, want: errFlattenBoom},
		{name: "hard reset fails", head: "abc", failAt: 4, want: errFlattenBoom},
		{name: "delete temp branch fails", head: "abc", failAt: 5, want: errFlattenBoom},
		{name: "unchanged run resets main", head: "abc", failAt: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("sqlmock.New: %v", err)
			}
			defer db.Close()

			ok := sqlmock.NewResult(0, 0)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT commit_hash FROM dolt_log")).WillReturnRows(sqlmock.NewRows([]string{"h"}).AddRow("init"))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM dolt_log")).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))
			expectMain(mock, "abc", tt.preDirty...)
			if len(tt.preDirty) == 0 {
				mock.ExpectExec(regexp.QuoteMeta("CALL DOLT_BRANCH('flatten-tmp')")).WillReturnResult(ok)
				refused := tt.head != "abc" || len(tt.dirty) > 0
				for i, q := range stmts {
					if i == 4 {
						expectMain(mock, tt.head, tt.dirty...)
						if refused {
							break
						}
					}
					exp := mock.ExpectExec(regexp.QuoteMeta(q))
					if i == tt.failAt {
						exp.WillReturnError(errFlattenBoom)
						break
					}
					exp.WillReturnResult(ok)
				}
				if tt.failAt >= 0 || refused {
					mock.ExpectExec(regexp.QuoteMeta("CALL DOLT_CHECKOUT('main')")).WillReturnResult(ok)
					mock.ExpectExec(regexp.QuoteMeta("CALL DOLT_BRANCH('-D', 'flatten-tmp')")).WillReturnResult(ok)
				}
			}

			if err := Flatten(context.Background(), db); !errors.Is(err, tt.want) {
				t.Fatalf("Flatten = %v, want %v", err, tt.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
