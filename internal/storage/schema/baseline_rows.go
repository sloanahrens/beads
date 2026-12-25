package schema

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// rowSource is the part of *sql.Rows the row writer reads, so tests can fail
// Columns, ColumnTypes, Scan, Err and Close without a server.
type rowSource interface {
	Columns() ([]string, error)
	ColumnTypes() ([]*sql.ColumnType, error)
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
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

// writeTableRows writes one INSERT per row of table from src, sorted by their
// text so server row order does not show. A row outside baselineRowTable
// refuses; every error names table and nothing is written before it.
func writeTableRows(out *bytes.Buffer, table string, src rowSource) error {
	fail := func(err error) error { return fmt.Errorf("baseline: reading rows of %s: %w", table, err) }
	cols, err := src.Columns()
	if err != nil {
		return fail(err)
	}
	types, err := src.ColumnTypes()
	if err != nil {
		return fail(err)
	}
	if len(types) != len(cols) {
		return fail(fmt.Errorf("column types: got %d, want %d", len(types), len(cols)))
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
			lits[i] = sqlLiteral(v, types[i].DatabaseTypeName())
		}
		lines = append(lines, prefix+strings.Join(lits, ", ")+");\n")
	}
	if err := src.Err(); err != nil {
		return fail(err)
	}
	// database/sql closes rows itself at the end of Next, so for *sql.Rows this
	// returns nil; the check bites for a rowSource that reports a close error.
	if err := src.Close(); err != nil {
		return fail(err)
	}
	sort.Strings(lines)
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

// isDateTime reports whether a driver type is written with the fixed time
// '2000-01-01 00:00:00'. Among the tables allowed rows, the columns it applies
// to are schema_migrations.applied_at and ignored_schema_migrations.applied_at.
func isDateTime(dbType string) bool {
	return baseType(dbType) == "DATETIME" || baseType(dbType) == "TIMESTAMP"
}

// isBinary reports whether a driver type holds raw bytes, which need hex literals.
func isBinary(dbType string) bool {
	base := baseType(dbType)
	return strings.Contains(base, "BINARY") || strings.Contains(base, "BLOB") || base == "BIT" || base == "GEOMETRY"
}

// isNumeric reports whether a driver type is a numeric column, signed or
// UNSIGNED. It matches the type word, so POINT is not a number.
func isNumeric(dbType string) bool {
	for _, word := range strings.Fields(dbType) {
		switch baseType(word) {
		case "UNSIGNED", "SIGNED", "ZEROFILL":
		case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "BIGINT", "DECIMAL", "FLOAT", "DOUBLE", "YEAR":
			return true
		default:
			return false
		}
	}
	return false
}

func baseType(dbType string) string {
	base := strings.ToUpper(dbType)
	if i := strings.IndexByte(base, '('); i >= 0 {
		base = base[:i]
	}
	return base
}

// sqlLiteral quotes v as a SQL literal for a column of driver type dbType
// (see isDateTime, isNumeric and isBinary); NULL stays NULL, numbers stay
// unquoted and other times keep microseconds.
func sqlLiteral(v any, dbType string) string {
	if v == nil {
		return "NULL"
	}
	if isDateTime(dbType) {
		return "'2000-01-01 00:00:00'"
	}
	if isNumeric(dbType) {
		if b, ok := v.([]byte); ok {
			return string(b)
		}
		return fmt.Sprint(v)
	}
	switch x := v.(type) {
	case []byte:
		if isBinary(dbType) {
			return "X'" + hex.EncodeToString(x) + "'"
		}
		return quoteString(string(x))
	case time.Time:
		return quoteString(x.Format("2006-01-02 15:04:05.999999"))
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
