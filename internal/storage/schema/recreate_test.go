package schema

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRecreateDatabaseRunsQuotedStepsInOrder(t *testing.T) {
	t.Parallel()
	conn, mock, cleanup := newMockConn(t)
	defer cleanup()
	quoted := "`bd``test`"
	mock.ExpectExec(regexp.QuoteMeta("DROP DATABASE " + quoted)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("CREATE DATABASE " + quoted)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta("USE " + quoted)).WillReturnResult(sqlmock.NewResult(0, 0))
	if err := recreateDatabase(context.Background(), conn, "bd`test"); err != nil {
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
	if err := recreateDatabase(context.Background(), conn, ""); err == nil {
		t.Fatal("want error for empty name")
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
			for _, s := range steps[:failAt] {
				mock.ExpectExec(regexp.QuoteMeta(s + " `bd`")).WillReturnResult(sqlmock.NewResult(0, 0))
			}
			mock.ExpectExec(regexp.QuoteMeta(failed + " `bd`")).WillReturnError(cause)
			if err := recreateDatabase(context.Background(), conn, "bd"); !errors.Is(err, cause) {
				t.Fatalf("error = %v, want errors.Is of %v", err, cause)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("expectations: %v", err)
			}
		})
	}
}
