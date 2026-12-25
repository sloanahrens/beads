package schema

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// WriteBaseline writes the selected database as a SQL script: SET
// FOREIGN_KEY_CHECKS=0, CREATE TABLE for every base table (Dolt-ignored wisp and
// cursor tables included), an INSERT per row of the tables migrations fill on an
// empty database, then CREATE VIEW for every view, tables and views sorted by
// name, naming no database. A row in any other table, or a view naming another
// view, is refused naming it. Nothing reaches w unless the whole script was
// read; an error names what failed.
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
		for _, other := range views {
			if other != view && namesIdent(ddl, other) {
				return fmt.Errorf("baseline: view %s references view %s", view, other)
			}
		}
		out.WriteString(ddl + ";\n")
	}
	if _, err := w.Write(out.Bytes()); err != nil {
		return fmt.Errorf("baseline: writing script: %w", err)
	}
	return nil
}

// listRelations returns the sorted names of relations of one TABLE_TYPE.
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
	err := db.QueryRowContext(ctx, stmt).Scan(ptrs...)
	return vals[1], err
}

// namesIdent reports whether ddl names ident, bare or quoted, ignoring case.
func namesIdent(ddl, ident string) bool {
	return regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_$])` + regexp.QuoteMeta(ident) + `($|[^A-Za-z0-9_$])`).MatchString(ddl)
}

func quoteIdent(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
