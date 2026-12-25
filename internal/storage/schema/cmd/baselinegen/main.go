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

const baselineName, manifestName = "baseline.sql", "manifest.json"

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
	return generate(ctx, db, out, os.WriteFile, os.Rename)
}

// generate refuses a database holding a table before migrating, then writes both baseline files.
func generate(ctx context.Context, db schema.DBConn, out string, write func(string, []byte, os.FileMode) error, rename func(string, string) error) error {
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
	return writeOutputs(out, script.Bytes(), append(data, '\n'), write, rename)
}

// writeOutputs writes baseline.sql then manifest.json through 0600 temp names in out,
// renames them in order after both writes, and removes them naming the file on error.
func writeOutputs(out string, baseline, manifest []byte, write func(string, []byte, os.FileMode) error, rename func(string, string) error) error {
	names, datas := []string{baselineName, manifestName}, [][]byte{baseline, manifest}
	temp := func(name string) string { return filepath.Join(out, "."+name+".tmp") }
	cleanup := func(cause error) error {
		for _, name := range names {
			if err := os.Remove(temp(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				cause = fmt.Errorf("%w; removing temporary file %s: %w", cause, temp(name), err)
			}
		}
		return cause
	}
	for i, name := range names {
		if err := write(temp(name), datas[i], 0o600); err != nil {
			return cleanup(fmt.Errorf("baselinegen: writing %s: %w", name, err))
		}
	}
	for _, name := range names {
		if err := rename(temp(name), filepath.Join(out, name)); err != nil {
			return cleanup(fmt.Errorf("baselinegen: renaming %s into place: %w", name, err))
		}
	}
	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
