package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	mysql "github.com/go-sql-driver/mysql"
)

func TestRunRefusesInvalidArgumentsWithoutWriting(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, want string
		args       func(out string) []string
	}{
		{"unknown flag", "parsing flags", func(out string) []string { return []string{"--bogus", "--out", out} }},
		{"missing dsn", "--dsn", func(out string) []string { return []string{"--out", out} }},
		{"missing out", "--out", func(string) []string { return []string{"--dsn", "user@tcp(127.0.0.1:3306)/beads"} }},
		{"unreadable dsn", "unreadable --dsn", func(out string) []string { return []string{"--dsn", "not-a-dsn", "--out", out} }},
		{"unreadable address", "unreadable --dsn", func(out string) []string { return []string{"--dsn", "user@tcp4(127.0.0.1)/beads", "--out", out} }},
		{"blank host", "unreadable --dsn", func(out string) []string { return []string{"--dsn", "user@tcp(:3306)/beads", "--out", out} }},
		{"non-numeric port", "unreadable --dsn", func(out string) []string { return []string{"--dsn", "user@tcp(127.0.0.1:mysql)/beads", "--out", out} }},
		{"production port", "3307", func(out string) []string { return []string{"--dsn", "user@tcp(127.0.0.1:3307)/beads", "--out", out} }},
		{"ipv6 production port", "3307", func(out string) []string { return []string{"--dsn", "user@tcp([::1]:3307)/beads", "--out", out} }},
		{"unsupported tls", "tls=skip-verify", func(out string) []string {
			return []string{"--dsn", "user@tcp(127.0.0.1:3306)/beads?tls=skip-verify", "--out", out}
		}},
		{"no database", "no database", func(out string) []string { return []string{"--dsn", "user@tcp(127.0.0.1:3306)/", "--out", out} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := t.TempDir()
			if err := run(context.Background(), tt.args(out)); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("run() error = %v, want error naming %q", err, tt.want)
			}
			if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
				t.Fatalf("os.ReadDir(%q) = %v, %v; want no files", out, entries, err)
			}
		})
	}
}

func TestParseArgsRebuildsDSN(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, dsn, net, addr, user, passwd, database, tls string
	}{
		{"no parameters", "user:secret@tcp(127.0.0.1:3306)/beads", "tcp", "127.0.0.1:3306", "user", "secret", "beads", "false"},
		{"ipv4 explicit port", "user@tcp(127.0.0.1:13306)/beads", "tcp", "127.0.0.1:13306", "user", "", "beads", "false"},
		{"ipv6", "user@tcp([::1]:13306)/beads", "tcp", "[::1]:13306", "user", "", "beads", "false"},
		{"default port", "user@tcp(127.0.0.1)/beads", "tcp", "127.0.0.1:3306", "user", "", "beads", "false"},
		{"unix socket", "user@unix(/tmp/dolt.sock)/beads", "unix", "/tmp/dolt.sock", "user", "", "beads", "false"},
		{"tls true", "user@tcp(127.0.0.1:3306)/beads?tls=true", "tcp", "127.0.0.1:3306", "user", "", "beads", "true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dsn, database, _, err := parseArgs([]string{"--dsn", tt.dsn, "--out", "/out"})
			if err != nil || database != tt.database {
				t.Fatalf("parseArgs() database = %q, err = %v; want database %q", database, err, tt.database)
			}
			cfg, err := mysql.ParseDSN(dsn)
			if err != nil {
				t.Fatalf("ParseDSN(%q) error = %v", dsn, err)
			}
			if !cfg.MultiStatements || !cfg.ParseTime {
				t.Errorf("parsed DSN multiStatements = %v, parseTime = %v; want both true", cfg.MultiStatements, cfg.ParseTime)
			}
			if cfg.Net != tt.net || cfg.Addr != tt.addr || cfg.User != tt.user || cfg.Passwd != tt.passwd || cfg.DBName != tt.database || cfg.TLSConfig != tt.tls {
				t.Errorf("parsed DSN = {net %q addr %q user %q db %q tls %q}, want net %q addr %q user %q db %q tls %q", cfg.Net, cfg.Addr, cfg.User, cfg.DBName, cfg.TLSConfig, tt.net, tt.addr, tt.user, tt.database, tt.tls)
			}
		})
	}
}

func TestWriteOutputs(t *testing.T) {
	t.Parallel()
	writeErr, renameErr := errors.New("write failed"), errors.New("rename failed")
	torn := "torn pair: baseline.sql is new, manifest.json is old"
	old := map[string]string{baselineName: "old baseline", manifestName: "old manifest"}
	updated := map[string]string{baselineName: "new baseline", manifestName: "new manifest"}
	at := func(call int, calls []int) bool {
		for _, want := range calls {
			if call == want {
				return true
			}
		}
		return false
	}
	tests := []struct {
		name                                            string
		wantErr                                         []string
		failWriteAt, failRenameAt                       []int
		want                                            map[string]string
		wantDir                                         string
		noOld, blockRemoval, breakBaselineRemove, isDir bool
		wantNoRenames                                   bool
	}{
		{name: "first write fails", wantErr: []string{"writing " + baselineName}, failWriteAt: []int{1}, want: old},
		{name: "second write fails", wantErr: []string{"writing " + manifestName}, failWriteAt: []int{2}, want: old},
		{name: "first rename fails", wantErr: []string{"renaming " + baselineName + " into place", "rename call 1"}, failRenameAt: []int{1}, want: old},
		{
			name: "second rename fails with earlier pair", wantErr: []string{"renaming " + manifestName + " into place", "rename call 2"},
			failRenameAt: []int{2}, want: old,
		},
		{
			name: "second rename fails with empty out", wantErr: []string{"renaming " + manifestName + " into place", "rename call 2"},
			failRenameAt: []int{2}, noOld: true, want: map[string]string{},
		},
		{
			name:         "put-back rename fails",
			wantErr:      []string{"rename call 2", "rename call 3", "putting " + baselineName + " back", torn},
			failRenameAt: []int{2, 3},
			want:         map[string]string{baselineName: updated[baselineName], manifestName: old[manifestName]},
		},
		{
			name:         "put-back write fails",
			wantErr:      []string{"rename call 2", "putting " + baselineName + " back", torn},
			failRenameAt: []int{2}, failWriteAt: []int{3},
			want: map[string]string{baselineName: updated[baselineName], manifestName: old[manifestName]},
		},
		{
			name:         "put-back removal fails",
			wantErr:      []string{"rename call 2", "putting " + baselineName + " back", torn},
			failRenameAt: []int{2}, noOld: true, breakBaselineRemove: true, want: map[string]string{}, wantDir: baselineName,
		},
		{
			name: "unreadable earlier baseline", wantErr: []string{"reading existing " + baselineName},
			isDir: true, want: map[string]string{}, wantDir: baselineName, wantNoRenames: true,
		},
		{name: "removal fails", wantErr: []string{"removing temporary file"}, want: old, blockRemoval: true},
		{name: "both succeed", want: updated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := t.TempDir()
			if tt.isDir {
				if err := os.Mkdir(filepath.Join(out, baselineName), 0o700); err != nil {
					t.Fatal(err)
				}
			} else if !tt.noOld {
				for name, content := range old {
					if err := os.WriteFile(filepath.Join(out, name), []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			writeCalls, renameCalls := 0, 0
			write := func(path string, data []byte, perm os.FileMode) error {
				writeCalls++
				if tt.blockRemoval {
					if err := os.MkdirAll(filepath.Join(path, "keep"), 0o700); err != nil {
						return err
					}
					return writeErr
				}
				if perm != 0o600 {
					t.Errorf("write(%s) mode = %v, want 0600", path, perm)
				}
				if err := os.WriteFile(path, data, perm); err != nil {
					return err
				}
				if at(writeCalls, tt.failWriteAt) {
					return writeErr
				}
				return nil
			}
			rename := func(oldpath, newpath string) error {
				renameCalls++
				if tt.breakBaselineRemove && renameCalls == 2 {
					if err := os.Remove(filepath.Join(out, baselineName)); err != nil {
						return err
					}
					if err := os.MkdirAll(filepath.Join(out, baselineName, "keep"), 0o700); err != nil {
						return err
					}
				}
				if at(renameCalls, tt.failRenameAt) {
					return fmt.Errorf("rename call %d failed: %w", renameCalls, renameErr)
				}
				return os.Rename(oldpath, newpath)
			}
			err := writeOutputs(out, []byte(updated[baselineName]), []byte(updated[manifestName]), write, rename)
			if len(tt.wantErr) == 0 && err != nil {
				t.Fatalf("writeOutputs() error = %v, want nil", err)
			}
			for _, want := range tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("writeOutputs() error = %v, want error naming %q", err, want)
				}
			}
			if tt.wantNoRenames && renameCalls != 0 {
				t.Errorf("rename called %d times, want 0", renameCalls)
			}
			if tt.blockRemoval {
				if err := os.RemoveAll(filepath.Join(out, "."+baselineName+".tmp")); err != nil {
					t.Fatal(err)
				}
			}
			entries, err := os.ReadDir(out)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, entry := range entries {
				got[entry.Name()] = entry.IsDir()
			}
			wantCount := len(tt.want)
			if tt.wantDir != "" {
				wantCount++
				if isDir, ok := got[tt.wantDir]; !ok || !isDir {
					t.Errorf("os.ReadDir(%q) lacks directory %s: %v", out, tt.wantDir, got)
				}
			}
			if len(got) != wantCount {
				t.Fatalf("os.ReadDir(%q) = %v; want files %v and directory %q", out, got, tt.want, tt.wantDir)
			}
			for name, want := range tt.want {
				if isDir, ok := got[name]; !ok || isDir {
					t.Errorf("os.ReadDir(%q) lacks file %s: %v", out, name, got)
					continue
				}
				gotContent, err := os.ReadFile(filepath.Join(out, name))
				if err != nil {
					t.Fatal(err)
				}
				if string(gotContent) != want {
					t.Errorf("%s = %q, want %q", name, gotContent, want)
				}
			}
		})
	}
}

func TestGenerateRefusesExistingTableBeforeMigrating(t *testing.T) {
	t.Parallel()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	mock.ExpectQuery(regexp.QuoteMeta(listTablesQuery)).WillReturnRows(sqlmock.NewRows([]string{"TABLE_NAME"}).AddRow("issues"))
	out := t.TempDir()
	if err := generate(ctx, conn, "beads", out, os.WriteFile, os.Rename); err == nil || !strings.Contains(err.Error(), "already holds table") {
		t.Fatalf("generate() error = %v, want the table refusal", err)
	}
	if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
		t.Fatalf("os.ReadDir(%q) = %v, %v; want no files", out, entries, err)
	}
}

func TestGenerateCreatesOutBeforeQuery(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, want string
		table      bool
	}{
		{"out under a regular file", "creating --out", false},
		{"missing out refuses existing table", "already holds table", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			ctx := context.Background()
			conn, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { conn.Close() })
			out := filepath.Join(t.TempDir(), "baseline")
			query := mock.ExpectQuery(regexp.QuoteMeta(listTablesQuery))
			if tt.table {
				query.WillReturnRows(sqlmock.NewRows([]string{"TABLE_NAME"}).AddRow("issues"))
			} else {
				blocker := filepath.Join(t.TempDir(), "file")
				if err := os.WriteFile(blocker, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				out = filepath.Join(blocker, "baseline")
			}
			err = generate(ctx, conn, "beads", out, os.WriteFile, os.Rename)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("generate() error = %v, want error naming %q", err, tt.want)
			}
			// An unfulfilled expectation proves no query was issued on the creating failure.
			if metErr := mock.ExpectationsWereMet(); (tt.table && metErr != nil) || (!tt.table && metErr == nil) {
				t.Fatalf("ExpectationsWereMet() = %v; want query issued = %v", metErr, tt.table)
			}
			info, statErr := os.Stat(out)
			if tt.table && (statErr != nil || !info.IsDir()) {
				t.Fatalf("os.Stat(%q) = %v, %v; want the created directory", out, info, statErr)
			}
			if !tt.table && statErr == nil {
				t.Fatalf("os.Stat(%q) = %v; want no directory", out, info)
			}
		})
	}
}

func TestGenerateMigratesWithLock(t *testing.T) {
	t.Parallel()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	mock.ExpectQuery(regexp.QuoteMeta(listTablesQuery)).WillReturnRows(sqlmock.NewRows([]string{"TABLE_NAME"}))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT DATABASE()")).WillReturnRows(sqlmock.NewRows([]string{"DATABASE()"}).AddRow("other"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?, ?)")).WithArgs("bd_schema_init:beads", 5).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(0))
	out := t.TempDir()
	if err := generate(ctx, conn, "beads", out, os.WriteFile, os.Rename); err == nil || !strings.Contains(err.Error(), "acquire migration lock") {
		t.Fatalf("generate() error = %v, want the migration lock refusal", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRefuseExistingTable(t *testing.T) {
	t.Parallel()
	queryErr := errors.New("query failed")
	tests := []struct {
		name, want string
		setup      func(*sqlmock.ExpectedQuery)
	}{
		{"existing table", "already holds table issues", func(e *sqlmock.ExpectedQuery) {
			e.WillReturnRows(sqlmock.NewRows([]string{"TABLE_NAME"}).AddRow("issues"))
		}},
		{"query fails", "query failed", func(e *sqlmock.ExpectedQuery) { e.WillReturnError(queryErr) }},
		{"empty database", "", func(e *sqlmock.ExpectedQuery) { e.WillReturnRows(sqlmock.NewRows([]string{"TABLE_NAME"})) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			tt.setup(mock.ExpectQuery(regexp.QuoteMeta(listTablesQuery)))
			err = refuseExistingTable(context.Background(), db)
			if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("refuseExistingTable() error = %v, want %q", err, tt.want)
			}
		})
	}
}
