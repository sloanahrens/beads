package schema

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

var literalQuoter = strings.NewReplacer(`\`, `\\`, "'", `''`, "\x00", `\0`, "\n", `\n`, "\r", `\r`, "\x1a", `\Z`)

// WriteBaseline writes the selected database as a SQL script: SET
// FOREIGN_KEY_CHECKS=0, CREATE TABLE for every base table (Dolt-ignored and
// cursor tables included), an INSERT per row, then CREATE VIEW for every view,
// each group sorted by name. It names no database. Nothing reaches w unless
// the whole script was read, and an error names the table or view that failed.
func WriteBaseline(ctx context.Context, db DBConn, w io.Writer) error {
	tables, err := listRelations(ctx, db, "BASE TABLE")
	if err != nil {
		return fmt.Errorf("baseline: listing tables: %w", err)
	}
	views, err := listRelations(ctx, db, "VIEW")
	if err != nil {
		return fmt.Errorf("baseline: listing views: %w", err)
	}
	var out bytes.Buffer
	out.WriteString("SET FOREIGN_KEY_CHECKS=0;\n")
	for _, table := range tables {
		ddl, err := showCreate(ctx, db, "SHOW CREATE TABLE "+quoteIdent(table), 2)
		if err != nil {
			return fmt.Errorf("baseline: SHOW CREATE TABLE %s: %w", table, err)
		}
		out.WriteString(ddl + ";\n")
	}
	for _, table := range tables {
		if err := writeRows(ctx, db, &out, table); err != nil {
			return err
		}
	}
	for _, view := range views {
		ddl, err := showCreate(ctx, db, "SHOW CREATE VIEW "+quoteIdent(view), 4)
		if err != nil {
			return fmt.Errorf("baseline: SHOW CREATE VIEW %s: %w", view, err)
		}
		out.WriteString(ddl + ";\n")
	}
	if _, err := w.Write(out.Bytes()); err != nil {
		return fmt.Errorf("baseline: writing script: %w", err)
	}
	return nil
}

// listRelations returns the sorted names of the selected database's relations
// of one TABLE_TYPE.
func listRelations(ctx context.Context, db DBConn, tableType string) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = ?", tableType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, rows.Err()
}

// showCreate returns the definition from a SHOW CREATE statement of cols columns.
func showCreate(ctx context.Context, db DBConn, stmt string, cols int) (string, error) {
	vals := make([]string, cols)
	ptrs := make([]any, cols)
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := db.QueryRowContext(ctx, stmt).Scan(ptrs...); err != nil {
		return "", err
	}
	return vals[1], nil
}

// writeRows appends one INSERT per row of table, naming its columns.
func writeRows(ctx context.Context, db DBConn, out *bytes.Buffer, table string) error {
	fail := func(err error) error { return fmt.Errorf("baseline: reading rows of %s: %w", table, err) }
	rows, err := db.QueryContext(ctx, "SELECT * FROM "+quoteIdent(table))
	if err != nil {
		return fail(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return fail(err)
	}
	types, err := rows.ColumnTypes()
	if err != nil {
		return fail(err)
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = quoteIdent(c)
	}
	prefix := "INSERT INTO " + quoteIdent(table) + " (" + strings.Join(names, ", ") + ") VALUES ("
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return fail(err)
		}
		lits := make([]string, len(vals))
		for i, v := range vals {
			lits[i] = sqlLiteral(v, isBinary(types[i].DatabaseTypeName()))
		}
		out.WriteString(prefix + strings.Join(lits, ", ") + ");\n")
	}
	if err := rows.Err(); err != nil {
		return fail(err)
	}
	return nil
}

// isBinary reports whether a driver type holds raw bytes, which need hex literals.
func isBinary(dbType string) bool {
	return strings.Contains(dbType, "BINARY") || strings.Contains(dbType, "BLOB") || dbType == "BIT" || dbType == "GEOMETRY"
}

func sqlLiteral(v any, binary bool) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		if binary {
			return "X'" + hex.EncodeToString(x) + "'"
		}
		return quoteString(string(x))
	case time.Time:
		return quoteString(x.Format("2006-01-02 15:04:05.999999"))
	default:
		return quoteString(fmt.Sprint(x))
	}
}

func quoteString(s string) string { return "'" + literalQuoter.Replace(s) + "'" }

func quoteIdent(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
