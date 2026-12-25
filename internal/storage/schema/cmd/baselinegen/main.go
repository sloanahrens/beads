// Command baselinegen migrates an empty database and writes its baseline files into --out.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/steveyegge/beads/internal/storage/schema"
)

const listTablesQuery = "SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() ORDER BY TABLE_NAME LIMIT 1"

// parseArgs validates flags before opening anything; port 3307 (production) is refused.
func parseArgs(args []string) (string, string, error) {
	fs := flag.NewFlagSet("baselinegen", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dsn := fs.String("dsn", "", "MySQL DSN of an empty database")
	out := fs.String("out", "", "existing output directory")
	if err := fs.Parse(args); err != nil {
		return "", "", fmt.Errorf("baselinegen: parsing flags: %w", err)
	}
	for _, req := range []struct{ name, value string }{{"--dsn", *dsn}, {"--out", *out}} {
		if req.value == "" {
			return "", "", fmt.Errorf("baselinegen: %s is required", req.name)
		}
	}
	cfg, err := mysql.ParseDSN(*dsn)
	if err != nil {
		return "", "", fmt.Errorf("baselinegen: unreadable --dsn: %w", err)
	}
	if cfg.Net != "unix" {
		if _, port, err := net.SplitHostPort(cfg.Addr); err != nil {
			return "", "", fmt.Errorf("baselinegen: unreadable --dsn: %w", err)
		} else if port == "3307" {
			return "", "", errors.New("baselinegen: refusing --dsn on port 3307: that is the production server")
		}
	}
	return *dsn, *out, nil
}

// refuseExistingTable refuses a database already holding any table, naming one:
// a baseline is generated only from a database the migrations built empty.
func refuseExistingTable(ctx context.Context, db schema.DBConn) error {
	var name string
	err := db.QueryRowContext(ctx, listTablesQuery).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("baselinegen: listing tables: %w", err)
	}
	return fmt.Errorf("baselinegen: database already holds table %s; a baseline is generated only from a database built empty by the migrations", name)
}

func run(ctx context.Context, args []string) error {
	dsn, out, err := parseArgs(args)
	if err != nil {
		return err
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("baselinegen: opening database: %w", err)
	}
	defer db.Close()
	if err := refuseExistingTable(ctx, db); err != nil {
		return err
	}
	if _, err := schema.MigrateUp(ctx, db); err != nil {
		return fmt.Errorf("baselinegen: migrating: %w", err)
	}
	var script bytes.Buffer
	if err := schema.WriteBaseline(ctx, db, &script); err != nil {
		return err
	}
	data, err := json.MarshalIndent(schema.BuildBaselineManifest(), "", "  ")
	if err != nil {
		return fmt.Errorf("baselinegen: encoding manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out, "manifest.json"), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("baselinegen: writing manifest.json: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out, "baseline.sql"), script.Bytes(), 0o644); err != nil {
		if rmErr := os.Remove(filepath.Join(out, "baseline.sql")); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return fmt.Errorf("baselinegen: writing baseline.sql: %w; removing partial file: %w", err, rmErr)
		}
		return fmt.Errorf("baselinegen: writing baseline.sql: %w", err)
	}
	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
