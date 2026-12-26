//go:build integration

package schema

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/steveyegge/beads/internal/testutil"
)

// rebuildEndpoint is the connection identity every open in these tests passes.
const rebuildEndpoint = "tcp:baseline-rebuild-integration"

// uniqueRebuildDatabase returns a database name no other test shares.
func uniqueRebuildDatabase(t *testing.T) string {
	t.Helper()
	var suffix [4]byte
	_, err := rand.Read(suffix[:])
	check(t, "setup: unique suffix", "", err)
	return "be_4lvo_" + hex.EncodeToString(suffix[:])
}

// TestBaselineRebuildAfterInterruptedBaselineOnRealServer proves the rebuild of
// a half-built fresh database: a failed baseline leaves the marker, and the same
// capability rebuilds the database from the real baseline on a real server.
func TestBaselineRebuildAfterInterruptedBaselineOnRealServer(t *testing.T) {
	t.Parallel()
	testutil.RequireDoltContainer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	name := uniqueRebuildDatabase(t)
	admin := openDoltConn(t, ctx, "")
	conn := newDatabase(t, ctx, admin, name)
	capability, err := CaptureFreshBootstrapHealCapability(ctx, conn, rebuildEndpoint, name)
	check(t, "rebuild: capture capability", name, err)

	// The repeated CREATE TABLE fails the first open after the marker is written.
	broken := "CREATE TABLE `rebuild_probe` (`id` INT);\nCREATE TABLE `rebuild_probe` (`id` INT);\n"
	_, err = MigrateUpWithLock(ctx, conn, name, WithFreshBootstrapHeal(capability, rebuildEndpoint),
		withBaselineSpec(baselineSpec{script: broken, manifest: baselineManifestJSON}))
	if err == nil || !strings.Contains(err.Error(), "baseline statement") {
		fatalf(t, "rebuild: first open", name, "MigrateUpWithLock error = %v, want a failing baseline statement", err)
	}

	// The same capability and the real baseline: the marker is found, the
	// database is rebuilt and the baseline completes.
	_, err = MigrateUpWithLock(ctx, conn, name, WithFreshBootstrapHeal(capability, rebuildEndpoint), WithBaseline())
	check(t, "rebuild: second open", name, err)
	if n := countQuery(t, ctx, conn, name, "rebuild: marker table",
		"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_name = ?",
		name, baselinePendingTable); n != 0 {
		fatalf(t, "rebuild: marker table", name, "marker table count = %d, want 0", n)
	}
}

// TestBaselinePendingRefusesExistingDatabaseKeepsRows proves an existing database
// holding the marker is refused without a capability, and its rows survive.
func TestBaselinePendingRefusesExistingDatabaseKeepsRows(t *testing.T) {
	t.Parallel()
	testutil.RequireDoltContainer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	name := uniqueRebuildDatabase(t)
	admin := openDoltConn(t, ctx, "")
	conn := newDatabase(t, ctx, admin, name)
	for _, query := range []string{
		"CREATE TABLE `" + baselinePendingTable + "` (`id` INT PRIMARY KEY)",
		"CREATE TABLE `rows_kept` (`id` INT PRIMARY KEY, `v` VARCHAR(16))",
		"INSERT INTO `rows_kept` (`id`, `v`) VALUES (1, 'kept')",
	} {
		_, err := conn.ExecContext(ctx, query)
		check(t, "existing: setup", name, err)
	}

	_, err := MigrateUpWithLock(ctx, conn, name, WithBaseline())
	var pendingErr *BaselinePendingError
	if !errors.As(err, &pendingErr) {
		fatalf(t, "existing: open", name, "MigrateUpWithLock error = %v, want *BaselinePendingError", err)
	}
	if n := countQuery(t, ctx, conn, name, "existing: row",
		"SELECT COUNT(*) FROM `rows_kept` WHERE `v` = 'kept'"); n != 1 {
		fatalf(t, "existing: row", name, "kept row count = %d, want 1", n)
	}
}
