package schema

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func expectPristineHead(mock sqlmock.Sqlmock, head string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT DOLT_HASHOF('HEAD')")).WillReturnRows(sqlmock.NewRows([]string{"head"}).AddRow(head))
}

// TestConsumeIfPristineConsumesOnceWhenAllMatch: a full match spends the capability once.
func TestConsumeIfPristineConsumesOnceWhenAllMatch(t *testing.T) {
	t.Parallel()
	conn, mock, done := newMockConn(t)
	defer done()
	ctx, c := context.Background(), testFreshBootstrapHealCapability()
	expectPristineHead(mock, testBootstrapInitialHead)
	expectFreshBootstrapIdentityMatch(mock)
	expectPristineHead(mock, testBootstrapInitialHead)
	if !c.consumeIfPristine(ctx, conn, "testdb", testBootstrapEndpoint) || !c.consumed.Load() {
		t.Fatal("matching capability: consumeIfPristine() = false or not spent, want true and spent")
	}
	if c.consumeIfPristine(ctx, conn, "testdb", testBootstrapEndpoint) {
		t.Fatal("second consumeIfPristine() = true, want false")
	}
}

func TestConsumeIfPristineNilCapabilityRefuses(t *testing.T) {
	t.Parallel()
	conn, _, done := newMockConn(t)
	defer done()
	var c *FreshBootstrapHealCapability
	if c.consumeIfPristine(context.Background(), conn, "testdb", testBootstrapEndpoint) {
		t.Fatal("nil consumeIfPristine() = true, want false")
	}
}

// TestConsumeIfPristineRefusesWithoutSpending: later probes match except for the
// row's own mismatch, so a skipped check returns true. The spent bit must be unchanged.
func TestConsumeIfPristineRefusesWithoutSpending(t *testing.T) {
	t.Parallel()
	headMatch := func(mock sqlmock.Sqlmock) {
		expectPristineHead(mock, testBootstrapInitialHead)
		expectFreshBootstrapIdentityMatch(mock)
	}
	tests := []struct {
		name     string
		database string
		endpoint string
		spent    bool
		expect   func(sqlmock.Sqlmock)
	}{
		{"HEAD differs", "testdb", testBootstrapEndpoint, false, func(mock sqlmock.Sqlmock) {
			expectPristineHead(mock, "later-commit")
			expectFreshBootstrapIdentityMatch(mock)
		}},
		{"HEAD query fails", "testdb", testBootstrapEndpoint, false, func(mock sqlmock.Sqlmock) { mock.ExpectQuery("DOLT_HASHOF").WillReturnError(errors.New("down")) }},
		{"server UUID differs", "testdb", testBootstrapEndpoint, false, func(mock sqlmock.Sqlmock) {
			expectPristineHead(mock, testBootstrapInitialHead)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT DATABASE(), @@server_uuid")).WillReturnRows(sqlmock.NewRows([]string{"database", "server_uuid"}).AddRow("testdb", "replacement-server"))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM dolt_log WHERE commit_hash = ?")).WithArgs(testBootstrapInitialHead).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		}},
		{"database name differs", "replacement", testBootstrapEndpoint, false, headMatch},
		{"endpoint differs", "testdb", "tcp:127.0.0.1:9999", false, headMatch},
		{"already spent", "testdb", testBootstrapEndpoint, true, headMatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			conn, mock, done := newMockConn(t)
			defer done()
			c := testFreshBootstrapHealCapability()
			c.consumed.Store(tt.spent)
			tt.expect(mock)
			if c.consumeIfPristine(context.Background(), conn, tt.database, tt.endpoint) || c.consumed.Load() != tt.spent {
				t.Fatalf("consumeIfPristine() = true or consumed changed, want false and consumed = %t", tt.spent)
			}
		})
	}
}
