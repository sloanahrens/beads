package issueops

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/steveyegge/beads/internal/storage/sqlbuild"
)

func countsRowColumns() []string {
	return append(fullColumnNames(), "labels_json", "dep_count", "rdep_count", "comment_count", "parent_id", "deps_json")
}

func countsRow(id string, createdAt time.Time) []driver.Value {
	return append(fullRow(id, createdAt), nil, 0, 0, 0, nil, nil)
}

func TestReadCountsRowsForIDsInTxReturnsRowsInIDOrder(t *testing.T) {
	t.Parallel()
	_, mock, tx := beginMockTx(t)

	created := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// Rows come back in another order, and bd-missing has no row.
	mock.ExpectQuery(`(?s)FROM issues i.*WHERE i\.id IN \(\?,\?,\?,\?\)`).
		WillReturnRows(sqlmock.NewRows(countsRowColumns()).
			AddRow(countsRow("bd-c", created)...).
			AddRow(countsRow("bd-a", created)...).
			AddRow(countsRow("bd-b", created)...))

	got, err := readCountsRowsForIDsInTx(context.Background(), tx, IssuesFilterTables,
		[]string{"bd-a", "bd-missing", "bd-b", "bd-c"}, false, sqlbuild.CountsHydration{})
	if err != nil {
		t.Fatalf("readCountsRowsForIDsInTx: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d rows, want 3 (bd-missing left out)", len(got))
	}
	for i, want := range []string{"bd-a", "bd-b", "bd-c"} {
		if got[i].Issue.ID != want {
			t.Errorf("got[%d].Issue.ID = %q, want %q", i, got[i].Issue.ID, want)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestReadCountsRowsForIDsInTxEmptyIDsRunsNoStatement(t *testing.T) {
	t.Parallel()
	_, mock, tx := beginMockTx(t)

	got, err := readCountsRowsForIDsInTx(context.Background(), tx, IssuesFilterTables, nil, false, sqlbuild.CountsHydration{})
	if err != nil {
		t.Fatalf("readCountsRowsForIDsInTx(empty): %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d rows for empty ids, want 0", len(got))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestReadCountsRowsForIDsInTxReturnsChunkError(t *testing.T) {
	t.Parallel()
	_, mock, tx := beginMockTx(t)

	created := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ids := make([]string, sqlbuild.QueryBatchSize+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("bd-%d", i)
	}
	mock.ExpectQuery(`(?s)FROM issues i`).
		WillReturnRows(sqlmock.NewRows(countsRowColumns()).AddRow(countsRow(ids[0], created)...))
	boom := errors.New("connection refused")
	mock.ExpectQuery(`(?s)FROM issues i`).WillReturnError(boom)

	got, err := readCountsRowsForIDsInTx(context.Background(), tx, IssuesFilterTables, ids, false, sqlbuild.CountsHydration{})
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want %v", err, boom)
	}
	if len(got) != 0 {
		t.Fatalf("got %d rows despite chunk error, want 0", len(got))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestGetReadyWorkWithCountsInTxReadsPageInReadyOrder(t *testing.T) {
	t.Parallel()
	_, mock, tx := beginMockTx(t)

	created := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`SELECT 1 FROM wisp_dependencies LIMIT 1`).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(`SELECT id FROM issues`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("bd-a").AddRow("bd-missing").AddRow("bd-b"))
	mock.ExpectQuery(`(?s)FROM issues i.*WHERE i\.id IN \(\?,\?,\?\)`).
		WillReturnRows(sqlmock.NewRows(countsRowColumns()).
			AddRow(countsRow("bd-b", created)...).
			AddRow(countsRow("bd-a", created)...))
	mock.ExpectQuery(`SELECT 1 FROM wisps LIMIT 1`).WillReturnError(sql.ErrNoRows)

	filter := readyFilter()
	filter.Limit = 3
	got, err := GetReadyWorkWithCountsInTx(context.Background(), tx, filter)
	if err != nil {
		t.Fatalf("GetReadyWorkWithCountsInTx: %v", err)
	}
	if len(got) != 2 || got[0].Issue.ID != "bd-a" || got[1].Issue.ID != "bd-b" {
		t.Fatalf("got %v, want bd-a then bd-b", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}
