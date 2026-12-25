package schema

import (
	"context"
	"fmt"
)

// baselinePendingTable marks a database whose baseline started and did not
// finish: written before the first baseline statement, dropped after the last.
const baselinePendingTable = "bd_baseline_pending"

// BaselinePendingError reports a database holding the unfinished-baseline marker;
// the DDL cannot be rolled back, so the database must be dropped and re-initialized.
type BaselinePendingError struct{}

func (e *BaselinePendingError) Error() string {
	return "the database holds an unfinished baseline; it was empty when bd began, so drop the database and run bd init again"
}

// refuseBaselinePending returns *BaselinePendingError when db holds the
// marker. qualifier, when non-empty, is the quoted database name to probe; a
// probe failure is returned rather than read as clean.
func refuseBaselinePending(ctx context.Context, db DBConn, qualifier string) error {
	query := fmt.Sprintf("SHOW TABLES LIKE '%s'", baselinePendingTable)
	if qualifier != "" {
		query = fmt.Sprintf("SHOW TABLES FROM %s LIKE '%s'", qualifier, baselinePendingTable)
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("schema: probing unfinished baseline marker: %w", err)
	}
	defer func() { _ = rows.Close() }()
	pending := rows.Next()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("schema: probing unfinished baseline marker: %w", err)
	}
	if pending {
		return &BaselinePendingError{}
	}
	return nil
}
