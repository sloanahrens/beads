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
	"strconv"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/steveyegge/beads/internal/storage/doltutil"
	"github.com/steveyegge/beads/internal/storage/schema"
)

const listTablesQuery = "SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() ORDER BY TABLE_NAME LIMIT 1"

const baselineName, manifestName = "baseline.sql", "manifest.json"

// parseArgs validates flags, refusing port 3307, and returns a doltutil.ServerDSN-rebuilt DSN and its database name.
func parseArgs(args []string) (string, string, string, error) {
	fs := flag.NewFlagSet("baselinegen", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dsn := fs.String("dsn", "", "MySQL DSN of an empty database; multiStatements is added and other parameters are dropped")
	out := fs.String("out", "", "output directory, created if absent")
	if err := fs.Parse(args); err != nil {
		return "", "", "", fmt.Errorf("baselinegen: parsing flags: %w", err)
	}
	for _, req := range []struct{ name, value string }{{"--dsn", *dsn}, {"--out", *out}} {
		if req.value == "" {
			return "", "", "", fmt.Errorf("baselinegen: %s is required", req.name)
		}
	}
	cfg, err := mysql.ParseDSN(*dsn)
	if err != nil {
		return "", "", "", fmt.Errorf("baselinegen: unreadable --dsn: %w", err)
	}
	if cfg.DBName == "" {
		return "", "", "", errors.New("baselinegen: refusing --dsn that names no database")
	}
	if cfg.TLSConfig != "" && cfg.TLSConfig != "false" && cfg.TLSConfig != "true" {
		return "", "", "", fmt.Errorf("baselinegen: refusing --dsn tls=%s: only tls=true, tls=false or absent is accepted", cfg.TLSConfig)
	}
	sdsn := doltutil.ServerDSN{User: cfg.User, Password: cfg.Passwd, Database: cfg.DBName, TLS: cfg.TLSConfig == "true"}
	if cfg.Net == "unix" && cfg.Addr != "" {
		sdsn.Socket = cfg.Addr
	} else {
		host, portStr, splitErr := net.SplitHostPort(cfg.Addr)
		port, portErr := strconv.Atoi(portStr)
		if splitErr != nil || portErr != nil || host == "" {
			return "", "", "", fmt.Errorf("baselinegen: unreadable --dsn: address %q is not host:port", cfg.Addr)
		}
		if port == 3307 {
			return "", "", "", errors.New("baselinegen: refusing --dsn on port 3307: that is the production server")
		}
		sdsn.Host, sdsn.Port = host, port
	}
	return sdsn.String(), cfg.DBName, *out, nil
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
	dsn, database, out, err := parseArgs(args)
	if err != nil {
		return err
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("baselinegen: opening database: %w", err)
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("baselinegen: pinning connection: %w", err)
	}
	defer conn.Close()
	return generate(ctx, conn, database, out, os.WriteFile, os.Rename)
}

// generate creates out, refuses a database holding a table before migrating, then writes both baseline files.
func generate(ctx context.Context, conn *sql.Conn, database, out string, write func(string, []byte, os.FileMode) error, rename func(string, string) error) error {
	if err := os.MkdirAll(out, 0o750); err != nil {
		return fmt.Errorf("baselinegen: creating --out %s: %w", out, err)
	}
	if err := refuseExistingTable(ctx, conn); err != nil {
		return err
	}
	if _, err := schema.MigrateUpWithLock(ctx, conn, database); err != nil {
		return fmt.Errorf("baselinegen: migrating: %w", err)
	}
	var script bytes.Buffer
	if err := schema.WriteBaseline(ctx, conn, &script); err != nil {
		return err
	}
	data, err := json.MarshalIndent(schema.BuildBaselineManifest(), "", "  ")
	if err != nil {
		return fmt.Errorf("baselinegen: encoding manifest: %w", err)
	}
	return writeOutputs(out, script.Bytes(), append(data, '\n'), write, rename)
}

// writeOutputs writes baseline.sql then manifest.json through 0600 temp names in out,
// renames them into place after both writes succeed (baseline.sql first), and on a
// failed manifest.json rename puts the earlier baseline.sql back: its saved bytes are
// written to the temporary name and renamed into place, or the new file is removed when
// there was none. If that put-back fails the error joins both causes and reports a torn
// pair. A process killed between the two renames is not covered: the files are in git,
// and the step that runs this commits only after exit 0. On any error writeOutputs
// removes its temporary files and names the file in the error.
func writeOutputs(out string, baseline, manifest []byte, write func(string, []byte, os.FileMode) error, rename func(string, string) error) error {
	names, datas := []string{baselineName, manifestName}, [][]byte{baseline, manifest}
	target := func(name string) string { return filepath.Join(out, name) }
	temp := func(name string) string { return filepath.Join(out, "."+name+".tmp") }
	remove := func(path string) error {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	cleanup := func(cause error) error {
		for _, name := range names {
			if err := remove(temp(name)); err != nil {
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
	earlier, readErr := os.ReadFile(target(baselineName))
	hadEarlier := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return cleanup(fmt.Errorf("baselinegen: reading existing %s: %w", baselineName, readErr))
	}
	if err := rename(temp(baselineName), target(baselineName)); err != nil {
		return cleanup(fmt.Errorf("baselinegen: renaming %s into place: %w", baselineName, err))
	}
	if err := rename(temp(manifestName), target(manifestName)); err != nil {
		cause := fmt.Errorf("baselinegen: renaming %s into place: %w", manifestName, err)
		var putBackErr error
		if hadEarlier {
			if putBackErr = write(temp(baselineName), earlier, 0o600); putBackErr == nil {
				putBackErr = rename(temp(baselineName), target(baselineName))
			}
		} else {
			putBackErr = remove(target(baselineName))
		}
		if putBackErr != nil {
			return cleanup(errors.Join(cause,
				fmt.Errorf("baselinegen: putting %s back: %w", baselineName, putBackErr),
				errors.New("torn pair: baseline.sql is new, manifest.json is old")))
		}
		return cleanup(cause)
	}
	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
