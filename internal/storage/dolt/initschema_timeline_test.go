package dolt

import (
	"fmt"
	"strings"
	"testing"
)

var schemaInitCursorTables = []string{"schema_migrations", "ignored_schema_migrations"}

// formatSchemaInitTimeline renders a failed schema init's server database count and each cursor table's version and applied_at rows; a failed query prints its error in place of its section.
func formatSchemaInitTimeline(databaseCount int, countErr error, rows map[string][][2]string, errs map[string]error) string {
	lines := []string{fmt.Sprintf("server databases: %d", databaseCount)}
	if countErr != nil {
		lines[0] = fmt.Sprintf("server databases: query failed: %v", countErr)
	}
	for _, table := range schemaInitCursorTables {
		lines = append(lines, table+":")
		if err := errs[table]; err != nil {
			lines = append(lines, fmt.Sprintf("  query failed: %v", err))
			continue
		}
		for _, r := range rows[table] {
			lines = append(lines, fmt.Sprintf("  version=%s applied_at=%s", r[0], r[1]))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestSchemaInitTimeline(t *testing.T) {
	t.Parallel()
	rows := map[string][][2]string{"schema_migrations": {{"67", "2026-12-25 13:30:31"}}, "ignored_schema_migrations": {{"3", "2026-12-25 13:30:02"}}}
	got := formatSchemaInitTimeline(12, nil, rows, nil)
	want := "server databases: 12\nschema_migrations:\n  version=67 applied_at=2026-12-25 13:30:31\nignored_schema_migrations:\n  version=3 applied_at=2026-12-25 13:30:02\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSchemaInitTimelineQueryError(t *testing.T) {
	t.Parallel()
	got := formatSchemaInitTimeline(12, fmt.Errorf("count failed"), map[string][][2]string{"schema_migrations": {{"1", "2026-12-25 13:30:00"}}}, map[string]error{"schema_migrations": fmt.Errorf("unknown column applied_at")})
	want := "server databases: query failed: count failed\nschema_migrations:\n  query failed: unknown column applied_at\nignored_schema_migrations:\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
