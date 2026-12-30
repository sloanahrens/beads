package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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
				dropped, err = dropStaleDatabases(context.Background(), conn, stale, func(time.Duration) {})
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

// TestDropStaleDatabasesAbortTripSkipsPurge drives the abort trip through
// dropStaleDatabases: the check runs at the top of the next iteration, so
// cleanDatabasesMaxFailures failed drops need an eleventh name to trip it.
// finishCleanDatabases then keeps the returned error and skips the purge.
func TestDropStaleDatabasesAbortTripSkipsPurge(t *testing.T) {
	stale := make([]string, cleanDatabasesMaxFailures+1)
	for i := range stale {
		stale[i] = fmt.Sprintf("testdb_%02d", i)
	}
	conn := &fakeCleanDBConn{failSubstr: "DROP DATABASE"}
	var pauses []time.Duration
	var dropped int
	var err error
	captureGCOutput(t, func() {
		dropped, err = dropStaleDatabases(context.Background(), conn, stale, func(d time.Duration) {
			pauses = append(pauses, d)
		})
	})
	var aborted cleanDatabasesAbortError
	if !errors.As(err, &aborted) {
		t.Fatalf("drop error = %v, want cleanDatabasesAbortError", err)
	}
	if dropped != 0 {
		t.Errorf("dropped = %d, want 0", dropped)
	}
	if len(conn.execs) != cleanDatabasesMaxFailures {
		t.Fatalf("DROP execs = %d, want %d", len(conn.execs), cleanDatabasesMaxFailures)
	}
	if len(pauses) != 2 || pauses[0] != cleanDatabasesBatchPause || pauses[1] != cleanDatabasesBatchPause {
		t.Errorf("pauses = %v, want [%v %v]", pauses, cleanDatabasesBatchPause, cleanDatabasesBatchPause)
	}

	runErr := finishCleanDatabases(context.Background(), conn, cleanDatabasesOptions{purgeDropped: true}, dropped, err)
	if len(conn.execs) != cleanDatabasesMaxFailures {
		t.Fatalf("finishCleanDatabases issued %v, want no purge after abort", conn.execs[cleanDatabasesMaxFailures:])
	}
	if code, ok := exitCodeFromError(runErr); !ok || code == 0 {
		t.Fatalf("finish error = %v, want non-zero exit", runErr)
	}
}
