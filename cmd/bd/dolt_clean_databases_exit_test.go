package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/storage/versioncontrolops"
)

type fakeCleanDBConn struct {
	versioncontrolops.DBConn
	failSubstr string
	execs      []string
}

func (c *fakeCleanDBConn) ExecContext(_ context.Context, query string, _ ...any) (sql.Result, error) {
	c.execs = append(c.execs, query)
	if c.failSubstr != "" && strings.Contains(query, c.failSubstr) {
		return nil, errors.New("exec failed")
	}
	return nil, nil
}

func TestDropStaleDatabasesPartialFailureReturnsError(t *testing.T) {
	stale := []string{"testdb_a", "testdb_b", "testdb_c"}
	for _, tc := range []struct {
		name        string
		fail        string
		wantDropped int
		wantErr     bool
	}{
		{"all dropped", "", 3, false},
		{"one of three fails", "testdb_b", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeCleanDBConn{failSubstr: tc.fail}
			var dropped int
			var err error
			out := captureGCOutput(t, func() {
				dropped, err = dropStaleDatabases(context.Background(), conn, stale)
			})
			if dropped != tc.wantDropped {
				t.Fatalf("dropped = %d, want %d", dropped, tc.wantDropped)
			}
			if code, ok := exitCodeFromError(err); tc.wantErr && (!ok || code == 0) {
				t.Fatalf("drop error = %v, want non-zero exit", err)
			} else if !tc.wantErr && err != nil {
				t.Fatalf("drop error = %v, want nil", err)
			}
			if want := fmt.Sprintf("Dropped %d/3 stale databases.", tc.wantDropped); !strings.Contains(out, want) {
				t.Errorf("output missing %q:\n%s", want, out)
			}
		})
	}
}

func TestFinishCleanDatabasesPurgeOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		opts      cleanDatabasesOptions
		dropErr   error
		failPurge bool
		wantExecs int
	}{
		{"partial drop still purges", cleanDatabasesOptions{purgeDropped: true}, SilentExit(), false, 1},
		{"failing purge exits non-zero", cleanDatabasesOptions{purgeDropped: true}, nil, true, 1},
		{"successful purge", cleanDatabasesOptions{purgeDropped: true}, nil, false, 1},
		{"abort trip skips purge", cleanDatabasesOptions{purgeDropped: true}, cleanDatabasesAbortError{}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeCleanDBConn{}
			if tc.failPurge {
				conn.failSubstr = "DOLT_PURGE_DROPPED_DATABASES"
			}
			runErr := finishCleanDatabases(context.Background(), conn, tc.opts, 1, tc.dropErr)
			if len(conn.execs) != tc.wantExecs {
				t.Fatalf("execs = %v, want %d", conn.execs, tc.wantExecs)
			}
			if tc.failPurge || tc.dropErr != nil {
				if code, ok := exitCodeFromError(runErr); !ok || code == 0 {
					t.Fatalf("error = %v, want non-zero exit", runErr)
				}
			} else if runErr != nil {
				t.Fatalf("error = %v, want nil", runErr)
			}
		})
	}
}
