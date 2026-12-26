package schema

import (
	"context"
	"errors"
	"fmt"
)

// recreateDatabase runs DROP DATABASE, bare CREATE DATABASE, then USE on the
// backtick-quoted name (backticks doubled), in that order, with no IF EXISTS or
// IF NOT EXISTS. Because DROP is bare, it fails when the database is absent.
// An empty name sends nothing; a failed step names itself, wraps its cause, and
// stops. The caller must already hold the proof that the database may be
// dropped; this makes no such decision.
func recreateDatabase(ctx context.Context, db DBConn, name string) error {
	if name == "" {
		return errors.New("recreate database: empty name")
	}
	quoted := quoteIdent(name)
	for _, s := range []struct{ step, query string }{
		{"DROP DATABASE", "DROP DATABASE " + quoted},
		{"CREATE DATABASE", "CREATE DATABASE " + quoted},
		{"USE", "USE " + quoted},
	} {
		if _, err := db.ExecContext(ctx, s.query); err != nil {
			return fmt.Errorf("recreate database: %s: %w", s.step, err)
		}
	}
	return nil
}
