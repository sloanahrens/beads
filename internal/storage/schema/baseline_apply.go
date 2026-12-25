package schema

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

//go:embed baseline/baseline.sql
var baselineSQL string

//go:embed baseline/manifest.json
var baselineManifestJSON []byte

// baselineSpec is the baseline WithBaseline applies; warn defaults to os.Stderr.
type baselineSpec struct {
	script   string
	manifest []byte
	warn     io.Writer
}

// WithBaseline returns a MigrateLockOption that applies the committed baseline
// to a database with no tables while the migration lock is held, before
// MigrateUp runs anything above the manifest. Applied after WithLockedPreparation,
// it chains onto that preparation.
func WithBaseline() MigrateLockOption {
	return withBaselineSpec(baselineSpec{script: baselineSQL, manifest: baselineManifestJSON})
}

func withBaselineSpec(spec baselineSpec) MigrateLockOption {
	return func(o *migrateLockOptions) {
		prev := o.lockedPreparation
		req := &lockedPreparationRequest{}
		if prev != nil {
			req.endpoint = prev.endpoint
		}
		req.fn = func(ctx context.Context, conn *sql.Conn) (*FreshBootstrapHealCapability, error) {
			var cap *FreshBootstrapHealCapability
			if prev != nil && prev.fn != nil {
				var err error
				if cap, err = prev.fn(ctx, conn); err != nil {
					return nil, err
				}
			}
			return cap, applyBaseline(ctx, conn, spec)
		}
		o.lockedPreparation = req
	}
}

// applyBaseline builds an empty database from spec: it marks the database with
// an unfinished-baseline marker, seeds dolt_ignore patterns, runs the script
// statement by statement, drops the marker, and commits once. A database
// holding any table is skipped; a manifest that fails to parse or fails
// CheckBaselineManifest is skipped with a warning. Either skip returns nil so
// MigrateUp runs as before. A script failure is returned naming the statement,
// leaving the marker in place; every later open refuses the database.
func applyBaseline(ctx context.Context, db DBConn, spec baselineSpec) error {
	var table string
	err := db.QueryRowContext(ctx,
		"SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() ORDER BY TABLE_NAME LIMIT 1",
	).Scan(&table)
	hasTables := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("schema: baseline listing tables: %w", err)
	}
	if hasTables {
		return nil
	}
	warn := spec.warn
	if warn == nil {
		warn = os.Stderr
	}
	var manifest BaselineManifest
	if err := json.Unmarshal(spec.manifest, &manifest); err != nil {
		fmt.Fprintf(warn, "warning: schema baseline skipped: reading manifest: %v\n", err)
		return nil
	}
	if err := CheckBaselineManifest(manifest); err != nil {
		fmt.Fprintf(warn, "warning: schema baseline skipped: %v\n", err)
		return nil
	}
	if _, err := db.ExecContext(ctx, "CREATE TABLE "+baselinePendingTable+" (id INT PRIMARY KEY)"); err != nil {
		return fmt.Errorf("schema: baseline creating unfinished-baseline marker: %w", err)
	}
	for _, pattern := range missingDoltIgnorePatterns(ctx, db, baselineIgnoreCandidates(manifest)) {
		if _, err := db.ExecContext(ctx, "INSERT IGNORE INTO dolt_ignore VALUES (?, true)", pattern); err != nil {
			return fmt.Errorf("schema: baseline seeding dolt_ignore pattern %q: %w", pattern, err)
		}
	}
	if err := execBaselineScript(ctx, db, spec.script); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "DROP TABLE "+baselinePendingTable); err != nil {
		return fmt.Errorf("schema: baseline dropping unfinished-baseline marker: %w", err)
	}
	if err := DrainCall(ctx, db, "CALL DOLT_ADD('-A')"); err != nil {
		return fmt.Errorf("schema: baseline staging tables: %w", err)
	}
	if err := DrainCall(ctx, db, "CALL DOLT_COMMIT('-m', 'schema: apply baseline')"); err != nil {
		return fmt.Errorf("schema: baseline commit: %w", err)
	}
	return nil
}

// baselineIgnoreCandidates is the pattern set a baseline must register before
// its script creates tables: the canonical patterns plus every version-gated
// pattern the manifest's main cursor has reached.
func baselineIgnoreCandidates(m BaselineManifest) []string {
	mainVersion := 0
	for _, e := range m["main"] {
		mainVersion = max(mainVersion, e.Version)
	}
	patterns := append([]string(nil), doltIgnorePatterns...)
	for _, g := range versionGatedDoltIgnorePatterns {
		if mainVersion >= g.minMainVersion {
			patterns = append(patterns, g.pattern)
		}
	}
	return patterns
}

// execBaselineScript runs each statement in script and always restores
// FOREIGN_KEY_CHECKS afterwards; a statement failure names the statement.
func execBaselineScript(ctx context.Context, db DBConn, script string) (err error) {
	defer func() {
		_, restoreErr := db.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=1")
		if restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("schema: baseline restore FOREIGN_KEY_CHECKS: %w", restoreErr))
		}
	}()
	for _, s := range splitSQLStatements(script) {
		if _, err = db.ExecContext(ctx, s.text); err != nil {
			return fmt.Errorf("schema: baseline statement %.60q at line %d: %w", s.text, s.line, err)
		}
	}
	return nil
}
