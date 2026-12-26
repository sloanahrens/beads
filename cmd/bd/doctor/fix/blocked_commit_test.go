package fix

import (
	"errors"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

	"github.com/steveyegge/beads/internal/storage"
)

func TestRepairBlockedState_LostCommitResponse(t *testing.T) {
	t.Parallel()

	t.Run("full blocked recompute", func(t *testing.T) {
		t.Parallel()
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
		if err != nil {
			t.Fatalf("sqlmock.New: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })

		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta("SELECT DISTINCT table_name FROM dolt_status WHERE table_name IN (?,?)")).
			WithArgs("issues", "dependencies").
			WillReturnRows(sqlmock.NewRows([]string{"table_name"}))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM issues")).
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM wisps")).
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
		responseLoss := errors.New("full recompute commit response lost")
		mock.ExpectCommit().WillReturnError(responseLoss)

		changed, err := repairBlockedState(t.Context(), db)
		if changed != 0 {
			t.Fatalf("repairBlockedState() changed = %d, want 0", changed)
		}
		if !errors.Is(err, responseLoss) {
			t.Fatalf("error = %v, want cause %v", err, responseLoss)
		}
		if !errors.Is(err, storage.ErrCommitIndeterminate) {
			t.Fatalf("error = %v, want storage.ErrCommitIndeterminate", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sqlmock expectations: %v", err)
		}
	})
}
