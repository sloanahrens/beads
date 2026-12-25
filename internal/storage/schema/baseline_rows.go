package schema

import (
	"bytes"
	"context"
	"fmt"
	"strings"
)

// rowSource is the part of *sql.Rows the row writer reads, so tests can fail
// Columns, Scan and Err without a server.
type rowSource interface {
	Columns() ([]string, error)
	Next() bool
	Scan(dest ...any) error
	Err() error
}

// writeRows appends one INSERT per row of table, naming its columns. A row
// from a table outside baselineRowTable refuses the baseline, naming it.
func writeRows(ctx context.Context, db DBConn, out *bytes.Buffer, table string) error {
	rows, err := db.QueryContext(ctx, "SELECT * FROM "+quoteIdent(table))
	if err != nil {
		return fmt.Errorf("baseline: reading rows of %s: %w", table, err)
	}
	defer rows.Close()
	return writeTableRows(out, table, rows)
}

// writeTableRows writes one INSERT per row of table from src, naming its
// columns. A row from a table outside baselineRowTable refuses the baseline,
// naming it. Nothing reaches out until the read succeeds; every error names
// table.
func writeTableRows(out *bytes.Buffer, table string, src rowSource) error {
	fail := func(err error) error { return fmt.Errorf("baseline: reading rows of %s: %w", table, err) }
	cols, err := src.Columns()
	if err != nil {
		return fail(err)
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = quoteIdent(c)
	}
	prefix := "INSERT INTO " + quoteIdent(table) + " (" + strings.Join(names, ", ") + ") VALUES ("
	var lines []string
	for src.Next() {
		if !baselineRowTable(table) {
			return fmt.Errorf("baseline: table %s has rows; a baseline is generated from a database built empty by the migrations", table)
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := src.Scan(ptrs...); err != nil {
			return fail(err)
		}
		lits := make([]string, len(vals))
		for i, v := range vals {
			lits[i] = sqlLiteral(v)
		}
		lines = append(lines, prefix+strings.Join(lits, ", ")+");\n")
	}
	if err := src.Err(); err != nil {
		return fail(err)
	}
	for _, line := range lines {
		out.WriteString(line)
	}
	return nil
}

// baselineRowTable reports whether table is one migrations fill on an empty
// database; a new migration that seeds another table adds it here.
func baselineRowTable(table string) bool {
	switch table {
	case "bd_events_seq", "config", "custom_statuses", "custom_types",
		"dolt_ignore", "dolt_nonlocal_tables", "ignored_schema_migrations",
		"local_metadata", "metadata", "schema_migrations":
		return true
	}
	return false
}

// sqlLiteral quotes a value as a SQL string literal; NULL stays NULL and bytes
// become quoted strings.
func sqlLiteral(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return quoteString(string(x))
	default:
		return quoteString(fmt.Sprint(x))
	}
}

func quoteString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "'", "''")
	s = strings.ReplaceAll(s, "\x00", `\0`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\x1a", `\Z`)
	return "'" + s + "'"
}
