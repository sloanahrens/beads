//go:build integration

package dolt

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/storage/schema"
)

func TestCLIBundleMatchesRuntimeCommittedSchema(t *testing.T) {
	skipIfNoDolt(t)

	ctx, cancel := testContext(t)
	defer cancel()

	baseDir := t.TempDir()
	cliDir := filepath.Join(baseDir, "cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatalf("create CLI schema dir: %v", err)
	}
	runCmd(t, cliDir, "dolt", "init")
	runDoltSQL(t, cliDir, schema.AllMigrationsSQL())

	dbName := uniqueTestDBName(t)
	runtimeDir := filepath.Join(baseDir, "runtime")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("create runtime schema dir: %v", err)
	}
	store, err := New(ctx, &Config{
		Path:            runtimeDir,
		CommitterName:   "test",
		CommitterEmail:  "test@example.com",
		ServerHost:      "127.0.0.1",
		ServerPort:      testServerPort,
		Database:        dbName,
		CreateIfMissing: true,
	})
	if err != nil {
		t.Fatalf("create runtime store: %v", err)
	}
	defer store.Close()
	defer func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), testTimeout)
		defer dropCancel()
		_, _ = store.db.ExecContext(dropCtx, fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", dbName))
	}()

	cliSnapshot := cliCommittedSchemaSnapshot(t, cliDir)
	runtimeSnapshot := runtimeCommittedSchemaSnapshot(t, store.db)
	if diff := firstSchemaSnapshotDiff(cliSnapshot, runtimeSnapshot); diff != "" {
		t.Fatalf("CLI bundle schema does not match runtime committed schema:\n%s", diff)
	}
	assertCLIOnUpdateClauses(t, cliDir, store.db)
}

func cliCommittedSchemaSnapshot(t *testing.T, dir string) []string {
	t.Helper()

	queries := committedSchemaSnapshotQueries()
	var snapshot []string
	for _, name := range sortedSnapshotQueryNames(queries) {
		for _, row := range queryCSV(t, dir, queries[name]) {
			snapshot = append(snapshot, name+"|"+row["line"])
		}
	}
	sort.Strings(snapshot)
	return snapshot
}

func runtimeCommittedSchemaSnapshot(t *testing.T, db *sql.DB) []string {
	t.Helper()

	ctx, cancel := testContext(t)
	defer cancel()

	queries := committedSchemaSnapshotQueries()
	var snapshot []string
	for _, name := range sortedSnapshotQueryNames(queries) {
		query := queries[name]
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			t.Fatalf("query runtime %s snapshot: %v", name, err)
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				rows.Close()
				t.Fatalf("scan runtime %s snapshot: %v", name, err)
			}
			snapshot = append(snapshot, name+"|"+line)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatalf("iterate runtime %s snapshot: %v", name, err)
		}
		rows.Close()
	}
	sort.Strings(snapshot)
	return snapshot
}

// sortedSnapshotQueryNames returns the query names in sorted order so both
// snapshot helpers issue queries in a fixed sequence. The runtime side reads
// through a session whose root only advances once a query has succeeded
// (be-itm5); ranging over the map directly let a different category run
// first on every invocation and made whichever one drew that slot read as
// spuriously empty.
func sortedSnapshotQueryNames(queries map[string]string) []string {
	names := make([]string, 0, len(queries))
	for name := range queries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// excludedSchemaTablePredicate returns the SQL predicate selecting the
// main-stream tables of the committed-schema parity oracle, for the named
// qualified table_name column (for example "t.table_name" or "c.table_name").
func excludedSchemaTablePredicate(tableColumn string) string {
	return fmt.Sprintf(`
  AND %[1]s NOT IN ('ignored_schema_migrations', 'local_metadata', 'repo_mtimes', 'wisps')
  AND LEFT(%[1]s, 5) <> 'wisp_'
  AND LEFT(%[1]s, 5) <> 'dolt_'`, tableColumn)
}

func committedSchemaSnapshotQueries() map[string]string {
	// The ignored-migration stream owns objects at two levels: whole tables
	// (wisps, excluded below by name/prefix) and individual columns bolted
	// onto an otherwise main-stream table (leases.granted_node, added by
	// migrations/ignored/0016_add_lease_granted_node.up.sql). Both levels are
	// intentionally excluded from the committed-schema parity oracle, which
	// compares the main migration stream only. CLI substitutions that touch
	// wisps still have focused coverage in internal/storage/schema tests.
	//
	// That exclusion has a real cost, paid once: migration 0065's
	// wisp_comments.text widening drifted for six days and this oracle could
	// not see it (ga-61ruw). Widening the filter is nonetheless not a filter
	// tweak, because schema.AllMigrationsSQL() walks the MAIN series only and
	// there is no ignored-series bundle to pair with it. Measured 2026-08-21
	// by applying bundle-only and bundle-plus-ignored-series through dolt
	// 2.3.1, the ignored plane owns at least: wisps.is_blocked (and
	// idx_wisps_is_blocked, idx_wisps_defer_until), the dropped uuid()
	// defaults on wisp_comments.id / wisp_dependencies.id / wisp_events.id,
	// wisp_events.old_value+new_value as LONGTEXT, leases.granted_node, and
	// ignored_schema_migrations itself. Every one of those would read as a
	// spurious "only in runtime" line. Covering the ephemeral plane properly
	// means giving the CLI side an ignored-series bundle, not deleting these
	// predicates. Until then the masking-proof source-level guard in
	// internal/storage/schema/cli_prepared_ddl.go is what covers the class
	// that got past this oracle.
	return map[string]string{
		"tables": `
SELECT CONCAT('table|', t.table_name, '|', t.table_type) AS line
FROM information_schema.tables t
WHERE t.table_schema = DATABASE()` + excludedSchemaTablePredicate("t.table_name"),
		"columns": `
SELECT CONCAT('column|', c.table_name, '|', LPAD(c.ordinal_position, 3, '0'), '|',
  c.column_name, '|', c.column_type, '|', c.is_nullable, '|',
  COALESCE(c.column_default, '<NULL>'), '|', TRIM(SUBSTRING_INDEX(LOWER(COALESCE(c.extra, '')), 'on update', 1)), '|',
  COALESCE(c.generation_expression, '')) AS line
FROM information_schema.columns c
JOIN information_schema.tables t
  ON t.table_schema = c.table_schema AND t.table_name = c.table_name
WHERE c.table_schema = DATABASE()` + excludedSchemaTablePredicate("t.table_name") + `
  AND NOT (c.table_name = 'leases' AND c.column_name = 'granted_node')`,
		"indexes": `
SELECT CONCAT('index|', s.table_name, '|', s.index_name, '|', LPAD(s.seq_in_index, 3, '0'), '|',
  s.column_name, '|', s.non_unique, '|', COALESCE(s.sub_part, ''), '|',
  COALESCE(s.nullable, ''), '|', s.index_type) AS line
FROM information_schema.statistics s
JOIN information_schema.tables t
  ON t.table_schema = s.table_schema AND t.table_name = s.table_name
WHERE s.table_schema = DATABASE()` + excludedSchemaTablePredicate("t.table_name"),
		"constraints": `
SELECT CONCAT('constraint|', tc.table_name, '|', tc.constraint_name, '|', tc.constraint_type, '|',
  LPAD(COALESCE(kcu.ordinal_position, 0), 3, '0'), '|',
  COALESCE(kcu.column_name, ''), '|', COALESCE(kcu.referenced_table_name, ''), '|',
  COALESCE(kcu.referenced_column_name, ''), '|', COALESCE(rc.update_rule, ''), '|',
  COALESCE(rc.delete_rule, '')) AS line
FROM information_schema.table_constraints tc
JOIN information_schema.tables t
  ON t.table_schema = tc.table_schema AND t.table_name = tc.table_name
LEFT JOIN information_schema.key_column_usage kcu
  ON kcu.constraint_schema = tc.constraint_schema
 AND kcu.table_name = tc.table_name
 AND kcu.constraint_name = tc.constraint_name
LEFT JOIN information_schema.referential_constraints rc
  ON rc.constraint_schema = tc.constraint_schema
 AND rc.constraint_name = tc.constraint_name
WHERE tc.constraint_schema = DATABASE()` + excludedSchemaTablePredicate("t.table_name"),
		"version": `
SELECT CONCAT('version|', COALESCE(MAX(version), 0)) AS line
FROM schema_migrations`,
	}
}

// assertCLIOnUpdateClauses queries the columns whose runtime extra carries
// ON UPDATE CURRENT_TIMESTAMP and checks each against the CLI SHOW CREATE
// TABLE text through cliOnUpdateViolations. The older CLI keeping the clause
// in SHOW CREATE TABLE while omitting it from information_schema.columns.extra
// is inferred from go-mysql-server, not observed locally; the next post-land
// integration run is what observes it.
func assertCLIOnUpdateClauses(t *testing.T, cliDir string, db *sql.DB) {
	t.Helper()
	ctx, cancel := testContext(t)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT c.table_name, c.column_name FROM information_schema.columns c
WHERE c.table_schema = DATABASE()`+excludedSchemaTablePredicate("c.table_name")+`
  AND NOT (c.table_name = 'leases' AND c.column_name = 'granted_node')
  AND LOWER(c.extra) LIKE '%on update current_timestamp%'
ORDER BY c.table_name, c.column_name`)
	if err != nil {
		t.Fatalf("query runtime on update columns: %v", err)
	}
	defer rows.Close()
	runtimeColumns := make(map[string][]string)
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatalf("scan runtime on update column: %v", err)
		}
		runtimeColumns[table] = append(runtimeColumns[table], column)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate runtime on update columns: %v", err)
	}
	cliShowCreate := make(map[string]string, len(runtimeColumns))
	for table := range runtimeColumns {
		var ddl string
		for _, row := range queryCSV(t, cliDir, "SHOW CREATE TABLE `"+strings.ReplaceAll(table, "`", "``")+"`") {
			for _, value := range row {
				ddl += value + "\n"
			}
		}
		cliShowCreate[table] = ddl
	}
	for _, msg := range cliOnUpdateViolations(runtimeColumns, cliShowCreate) {
		t.Errorf("%s", msg)
	}
}

// TestBaselineBuildParity proves a store open builds a freshly created
// database from the baseline and an existing empty database from migrations,
// and that both builds agree on every column, index, view, ignored table,
// cursor table and seed row.
func TestBaselineBuildParity(t *testing.T) {
	skipIfNoDolt(t)
	t.Parallel()
	acquireTestSlot()
	t.Cleanup(releaseTestSlot)

	port := isolatedDoltPort(t)
	ctx, cancel := testContext(t)
	defer cancel()

	newStore := func(name string) *DoltStore {
		store, err := New(ctx, &Config{
			Path:            filepath.Join(t.TempDir(), name),
			CommitterName:   "test",
			CommitterEmail:  "test@example.com",
			ServerHost:      "127.0.0.1",
			ServerPort:      port,
			Database:        name,
			CreateIfMissing: true,
		})
		if err != nil {
			t.Fatalf("open store %q: %v", name, err)
		}
		t.Cleanup(func() {
			dropCtx, dropCancel := context.WithTimeout(context.Background(), testTimeout)
			defer dropCancel()
			_, _ = store.db.ExecContext(dropCtx, fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", name))
			_ = store.Close()
		})
		return store
	}

	baselineStore := newStore(uniqueTestDBName(t))
	migrationName := uniqueTestDBName(t)
	createTestDatabase(t, port, migrationName)
	migrationStore := newStore(migrationName)

	commitCount := func(db *sql.DB, condition string) int {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM dolt_log WHERE "+condition).Scan(&n); err != nil {
			t.Fatalf("count dolt_log where %s: %v", condition, err)
		}
		return n
	}
	if n := commitCount(baselineStore.db, "message = 'schema: apply baseline'"); n != 1 {
		t.Fatalf("baseline-built database has %d baseline commits, want 1: store open did not build the database it created from the baseline", n)
	}
	if n := commitCount(migrationStore.db, "message = 'schema: apply baseline'"); n != 0 {
		t.Fatalf("migration-built database has %d baseline commits, want 0: store open passed the baseline option for a database it did not create", n)
	}
	if n := commitCount(baselineStore.db, "message LIKE 'schema: apply migration %'"); n != 0 {
		t.Fatalf("baseline-built database applied %d migrations, want 0", n)
	}
	if n := commitCount(migrationStore.db, "message LIKE 'schema: apply migration %'"); n == 0 {
		t.Fatalf("migration-built database applied no migrations")
	}

	if diff := parityDiff(paritySnapshot(t, ctx, baselineStore.db), paritySnapshot(t, ctx, migrationStore.db)); diff != "" {
		t.Fatalf("baseline-built and migration-built databases differ:\n%s", diff)
	}

	conn, err := baselineStore.db.Conn(ctx)
	if err != nil {
		t.Fatalf("pin baseline connection: %v", err)
	}
	defer conn.Close()
	if applied, err := schema.MigrateUp(ctx, conn); err != nil || applied != 0 {
		t.Fatalf("MigrateUp on baseline-built database = (%d, %v), want (0, nil)", applied, err)
	}
}

var paritySnapshotQueries = map[string]string{
	"column": `SELECT CONCAT(c.table_name, '|', LPAD(c.ordinal_position, 3, '0'), '|',
  c.column_name, '|', c.column_type, '|', c.is_nullable, '|',
  COALESCE(c.column_default, '<NULL>'), '|',
  TRIM(SUBSTRING_INDEX(LOWER(COALESCE(c.extra, '')), 'on update', 1)), '|',
  COALESCE(c.generation_expression, ''))
FROM information_schema.columns c WHERE c.table_schema = DATABASE()`,
	"index": `SELECT CONCAT(s.table_name, '|', s.index_name, '|', LPAD(s.seq_in_index, 3, '0'), '|',
  s.column_name, '|', s.non_unique, '|', COALESCE(s.sub_part, ''), '|',
  COALESCE(s.nullable, ''), '|', s.index_type)
FROM information_schema.statistics s WHERE s.table_schema = DATABASE()`,
	"ignored_table": `SELECT CONCAT(t.table_name, '|', t.table_type)
FROM information_schema.tables t WHERE t.table_schema = DATABASE()
  AND EXISTS (SELECT 1 FROM dolt_ignore i WHERE i.ignored = 1 AND t.table_name LIKE i.pattern)`,
}

// paritySnapshot captures schema metadata, both cursor tables and every
// table's seeded rows, masking timestamps and random ids.
func paritySnapshot(t *testing.T, ctx context.Context, db *sql.DB) []string {
	t.Helper()
	var lines []string
	for name, query := range paritySnapshotQueries {
		for _, row := range queryStringRows(t, ctx, db, query, 1) {
			lines = append(lines, name+"|"+row[0])
		}
	}
	// The baseline script's statement splitter turns newlines into spaces, so
	// view definitions differ from migrated ones only in insignificant SQL
	// whitespace; collapsing it keeps the view comparison strict otherwise.
	for _, row := range queryStringRows(t, ctx, db, `SELECT table_name,
  REGEXP_REPLACE(view_definition, '[ \\t\\r\\n]+', ' ')
FROM information_schema.views WHERE table_schema = DATABASE()`, 2) {
		lines = append(lines, "view|"+row[0]+"|"+row[1])
	}
	for _, row := range queryStringRows(t, ctx, db, `SELECT table_name
FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'`, 1) {
		lines = append(lines, rowSnapshotLines(t, ctx, db, row[0])...)
	}
	sort.Strings(lines)
	return lines
}

func queryStringRows(t *testing.T, ctx context.Context, db *sql.DB, query string, n int) [][]string {
	t.Helper()
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		t.Fatalf("snapshot query: %v", err)
	}
	defer rows.Close()
	var out [][]string
	for rows.Next() {
		row := make([]string, n)
		dest := make([]any, n)
		for i := range row {
			dest[i] = &row[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatalf("scan snapshot row: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate snapshot rows: %v", err)
	}
	return out
}

// rowSnapshotLines returns one line per row of table, with timestamp columns
// and UUID-shaped random ids replaced by fixed placeholders.
func rowSnapshotLines(t *testing.T, ctx context.Context, db *sql.DB, table string) []string {
	t.Helper()
	cols := queryStringRows(t, ctx, db, `SELECT column_name, data_type
FROM information_schema.columns
WHERE table_schema = DATABASE() AND table_name = '`+table+`' ORDER BY ordinal_position`, 2)
	exprs := make([]string, len(cols))
	for i, c := range cols {
		if strings.HasSuffix(strings.ToLower(c[0]), "_at") || strings.Contains(c[1], "time") || c[1] == "date" {
			exprs[i] = fmt.Sprintf("'%s=<timestamp>'", c[0])
			continue
		}
		exprs[i] = fmt.Sprintf("COALESCE(CASE WHEN CAST(`%[1]s` AS CHAR) REGEXP '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN '%[1]s=<random-id>' ELSE CONCAT('%[1]s=', CAST(`%[1]s` AS CHAR)) END, '%[1]s=<NULL>')", c[0])
	}
	query := "SELECT CONCAT('row|" + table + "|', CONCAT_WS('|', " + strings.Join(exprs, ", ") + ")) FROM `" + table + "`"
	var lines []string
	for _, row := range queryStringRows(t, ctx, db, query, 1) {
		lines = append(lines, row[0])
	}
	return lines
}

func parityDiff(baseline, migration []string) string {
	inBaseline := make(map[string]bool, len(baseline))
	inMigration := make(map[string]bool, len(migration))
	for _, s := range baseline {
		inBaseline[s] = true
	}
	for _, s := range migration {
		inMigration[s] = true
	}
	var diffs []string
	for _, s := range baseline {
		if !inMigration[s] {
			diffs = append(diffs, "only in baseline: "+s)
		}
	}
	for _, s := range migration {
		if !inBaseline[s] {
			diffs = append(diffs, "only in migration: "+s)
		}
	}
	if len(diffs) > 20 {
		diffs = append(diffs[:20], fmt.Sprintf("... %d more differences", len(diffs)-20))
	}
	return strings.Join(diffs, "\n")
}
