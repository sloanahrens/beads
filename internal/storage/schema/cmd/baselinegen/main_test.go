package main

import (
	"context"
	"errors"
	"os"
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
