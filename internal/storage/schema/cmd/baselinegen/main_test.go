package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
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
		{"production port", "3307", func(out string) []string { return []string{"--dsn", "user@tcp(127.0.0.1:3307)/beads", "--out", out} }},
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

func TestWriteOutputs(t *testing.T) {
	t.Parallel()
	writeErr, renameErr := errors.New("write failed"), errors.New("rename failed")
	old := map[string]string{baselineName: "old baseline", manifestName: "old manifest"}
	updated := map[string]string{baselineName: "new baseline", manifestName: "new manifest"}
	tests := []struct {
		name, wantErr         string
		failWrite, failRename int
		want                  map[string]string
		blockRemoval          bool
	}{
		{"first write fails", baselineName, 1, 0, old, false},
		{"second write fails", manifestName, 2, 0, old, false},
		{"rename fails", baselineName, 0, 1, old, false},
		{"removal fails", "removing temporary file", 0, 0, old, true},
		{"both succeed", "", 0, 0, updated, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := t.TempDir()
			for name, content := range old {
				if err := os.WriteFile(filepath.Join(out, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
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
				if writeCalls == tt.failWrite {
					return writeErr
				}
				return nil
			}
			rename := func(oldpath, newpath string) error {
				renameCalls++
				if renameCalls == tt.failRename {
					return renameErr
				}
				return os.Rename(oldpath, newpath)
			}
			err := writeOutputs(out, []byte(updated[baselineName]), []byte(updated[manifestName]), write, rename)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("writeOutputs() error = %v, want nil", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("writeOutputs() error = %v, want error naming %q", err, tt.wantErr)
			}
			if tt.blockRemoval {
				if err := os.RemoveAll(filepath.Join(out, "."+baselineName+".tmp")); err != nil {
					t.Fatal(err)
				}
			}
			entries, err := os.ReadDir(out)
			if err != nil || len(entries) != len(tt.want) {
				t.Fatalf("os.ReadDir(%q) = %v, %v; want only %v", out, entries, err, tt.want)
			}
			for name, want := range tt.want {
				got, err := os.ReadFile(filepath.Join(out, name))
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != want {
					t.Errorf("%s = %q, want %q", name, got, want)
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
	mock.ExpectQuery(regexp.QuoteMeta(listTablesQuery)).WillReturnRows(sqlmock.NewRows([]string{"TABLE_NAME"}).AddRow("issues"))
	out := t.TempDir()
	if err := generate(context.Background(), db, out, os.WriteFile, os.Rename); err == nil || !strings.Contains(err.Error(), "already holds table") {
		t.Fatalf("generate() error = %v, want the table refusal", err)
	}
	if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
		t.Fatalf("os.ReadDir(%q) = %v, %v; want no files", out, entries, err)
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
