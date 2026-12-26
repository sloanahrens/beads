package schema

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// execCounter records every ExecContext call before delegating to the sqlmock
// connection, so a test can prove that no statement was sent even though
// sqlmock treats an unexpected call as an ordinary error.
type execCounter struct {
	DBConn
	queries []string
}

func (c *execCounter) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	c.queries = append(c.queries, query)
	return c.DBConn.ExecContext(ctx, query, args...)
}

func TestRecreateDatabaseRunsQuotedStepsInOrder(t *testing.T) {
	t.Parallel()
	conn, mock, cleanup := newMockConn(t)
	defer cleanup()
	counted := &execCounter{DBConn: conn}
	quoted := "`bd``test`"
	mock.ExpectExec(regexp.QuoteMeta("DROP DATABASE " + quoted)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("CREATE DATABASE " + quoted)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("USE " + quoted)).WillReturnResult(sqlmock.NewResult(0, 0))
	if err := recreateDatabase(context.Background(), counted, "bd`test"); err != nil {
		t.Fatalf("recreateDatabase: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestRecreateDatabaseEmptyNameSendsNothing(t *testing.T) {
	t.Parallel()
	conn, mock, cleanup := newMockConn(t)
	defer cleanup()
	counted := &execCounter{DBConn: conn}
	if err := recreateDatabase(context.Background(), counted, ""); err == nil {
		t.Fatal("want error for empty name")
	}
	if !slices.Equal(counted.queries, []string{}) {
		t.Fatalf("sent %q, want no statements", counted.queries)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestRecreateDatabaseStepFailureStops(t *testing.T) {
	t.Parallel()
	cause := errors.New("injected failure")
	steps := []string{"DROP DATABASE", "CREATE DATABASE", "USE"}
	for failAt, failed := range steps {
		t.Run(failed, func(t *testing.T) {
			t.Parallel()
			conn, mock, cleanup := newMockConn(t)
			defer cleanup()
			counted := &execCounter{DBConn: conn}
			for _, s := range steps[:failAt] {
				mock.ExpectExec(regexp.QuoteMeta(s + " `bd`")).WillReturnResult(sqlmock.NewResult(0, 0))
			}
			mock.ExpectExec(regexp.QuoteMeta(failed + " `bd`")).WillReturnError(cause)
			if err := recreateDatabase(context.Background(), counted, "bd"); !errors.Is(err, cause) {
				t.Fatalf("error = %v, want errors.Is of %v", err, cause)
			}
			var want []string
			for _, s := range steps[:failAt+1] {
				want = append(want, s+" `bd`")
			}
			if !slices.Equal(counted.queries, want) {
				t.Fatalf("sent %q, want exactly %q", counted.queries, want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("expectations: %v", err)
			}
		})
	}
}
