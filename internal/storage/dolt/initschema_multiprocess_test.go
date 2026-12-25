//go:build integration && !windows

package dolt

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/steveyegge/beads/internal/doltserver"
	"github.com/steveyegge/beads/internal/storage/doltutil"
	"github.com/steveyegge/beads/internal/testutil"
	"github.com/steveyegge/beads/internal/testutil/integration"
	"golang.org/x/sync/errgroup"
)

// TestHelperSchemaInit is the subprocess entry point for multi-process schema
// init tests. It is only executed when BEADS_SCHEMA_INIT_HELPER=1 is set.
// Each subprocess connects to the dolt server and calls initSchemaOnDB.
func TestHelperSchemaInit(t *testing.T) {
	if os.Getenv("BEADS_SCHEMA_INIT_HELPER") != "1" {
		return // Not a subprocess — skip.
	}

	port := os.Getenv("BEADS_SCHEMA_INIT_PORT")
	dbName := os.Getenv("BEADS_SCHEMA_INIT_DB")
	procID := os.Getenv("BEADS_SCHEMA_INIT_PROC_ID")
	start := time.Now()
	applied := 0
	// Runs on every exit path, including t.Fatal, so a failed run still reports timing.
	defer func() {
		fmt.Fprintf(os.Stdout, "SCHEMA_INIT proc=%s elapsed=%s applied=%d\n", procID, time.Since(start).Round(time.Millisecond), applied)
	}()

	if port == "" || dbName == "" {
		t.Fatal("FATAL: missing BEADS_SCHEMA_INIT_PORT or BEADS_SCHEMA_INIT_DB")
	}

	portNum, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("FATAL: invalid port %q: %v", port, err)
	}
	dsn := doltutil.ServerDSN{Host: "127.0.0.1", Port: portNum, User: "root", Database: dbName}.String()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("FATAL: sql.Open: %v", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)

	// Must leave room for the retry wrapper's full serverRetryMaxElapsed (30s)
	// budget on top of connect time, or the context cuts the retry short and
	// re-creates the failure it exists to absorb.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("FATAL: ping: %v", err)
	}

	// initSchemaOnDBWithRetry, not the raw initSchemaOnDB: every production
	// caller (DoltStore.initSchema, DoltStore.ApplySchemaMigrations) goes
	// through this wrapper, and the 5s GET_LOCK wait in
	// schema.MigrateUpWithLock is deliberately sized to fit inside its retry
	// budget — see migrationLockAcquireTimeoutSeconds. Racing the raw call and
	// demanding a first-try win asserts on a path no bd process ever takes:
	// with N processes on one fresh database, N-1 of them are supposed to lose
	// the lock and come back. #5880 made the same change in this file's
	// TestMultiProcessSchemaInit_DoltVerify and missed this subprocess helper.
	applied, err = initSchemaOnDBWithRetry(ctx, db)
	if err != nil {
		t.Fatalf("ERROR: initSchemaOnDBWithRetry: %v", err)
	}

	// initSchemaOnDB is idempotent, so the parent test only needs to know that
	// every subprocess reached a clean schema without corruption.
	fmt.Fprintf(os.Stdout, "OK proc=%s\n", procID)
}

// TestMultiProcessSchemaInit spawns N subprocesses that all call initSchemaOnDB
// on the same fresh database simultaneously. Verifies no journal corruption
// and schema integrity after concurrent initialization.
// Would have caught: GH#2672 (concurrent initSchemaOnDB corrupts fresh DB).
func TestMultiProcessSchemaInit(t *testing.T) {
	skipIfNoDolt(t)
	acquireTestSlot()
	t.Cleanup(releaseTestSlot)

	if testServerPort == 0 {
		testutil.SkipOrFailUnavailable(t, "no Dolt test server available")
	}

	modRoot := integration.ModuleRoot(t)
	diag := integration.NewDiagnostics(t, ".")
	diag.CaptureOnFailure()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// Build the test binary once.
	runner := integration.NewSubprocessRunner(modRoot, "./internal/storage/dolt/")
	testBin := runner.Build(t)

	// Create a fresh database.
	dbName := uniqueTestDBName(t)
	initDSN := doltutil.ServerDSN{Host: "127.0.0.1", Port: testServerPort, User: "root"}.String()
	initDB, err := sql.Open("mysql", initDSN)
	if err != nil {
		t.Fatalf("open init connection: %v", err)
	}
	defer initDB.Close()

	if _, err := initDB.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS `"+dbName+"`"); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		// Skip DROP — rapid cycles can crash the Dolt container.
	})

	// Spawn N subprocesses.
	const numProcs = 8
	portStr := strconv.Itoa(testServerPort)

	var successCount atomic.Int32
	// Each subprocess writes only its own slot. No sibling is cancelled on
	// failure, so every process's output and timing are collected. wall is the parent's view, which still exists when a child is killed
	// before its own SCHEMA_INIT line prints.
	outs := make([][]byte, numProcs)
	errs := make([]error, numProcs)
	wall := make([]time.Duration, numProcs)
	var wg sync.WaitGroup

	for i := 0; i < numProcs; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			procID := strconv.Itoa(i)
			// Same reasoning as the subprocess's own context: this bound has to
			// cover process start, connect, and the retry wrapper's whole 30s
			// budget, so it cannot itself be 30s.
			subCtx, subCancel := context.WithTimeout(ctx, 2*time.Minute)
			defer subCancel()

			cmd := exec.CommandContext(subCtx, testBin,
				"-test.run=^TestHelperSchemaInit$",
				"-test.v",
			)
			cmd.Env = integration.FilterEnv(os.Environ())
			cmd.Env = append(cmd.Env,
				"BEADS_SCHEMA_INIT_HELPER=1",
				"BEADS_SCHEMA_INIT_PORT="+portStr,
				"BEADS_SCHEMA_INIT_DB="+dbName,
				"BEADS_SCHEMA_INIT_PROC_ID="+procID,
				"BEADS_TEST_MODE=1",
			)
			began := time.Now()
			outs[i], errs[i] = cmd.CombinedOutput()
			wall[i] = time.Since(began).Round(time.Millisecond)
			if errs[i] == nil && strings.Contains(string(outs[i]), "OK proc=") {
				successCount.Add(1)
			}
		}()
	}
	wg.Wait()

	if int(successCount.Load()) != numProcs {
		for i := range numProcs {
			t.Logf("proc %d wall=%s exit=%v\n%s", i, wall[i], errs[i], outs[i])
		}
		var dbCount int
		countErr := initDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.schemata").Scan(&dbCount)
		rows := map[string][][2]string{}
		queryErrs := map[string]error{}
		for _, table := range schemaInitCursorTables {
			res, err := initDB.QueryContext(ctx, "SELECT version, applied_at FROM `"+dbName+"`.`"+table+"` ORDER BY version")
			if err != nil {
				queryErrs[table] = err
				continue
			}
			for res.Next() {
				var r [2]string
				if err := res.Scan(&r[0], &r[1]); err != nil {
					queryErrs[table] = err
					continue
				}
				rows[table] = append(rows[table], r)
			}
			if err := res.Err(); err != nil && queryErrs[table] == nil {
				queryErrs[table] = err
			}
		}
		t.Logf("schema init timeline:\n%s", formatSchemaInitTimeline(dbCount, countErr, rows, queryErrs))
		t.Fatalf("expected %d successful subprocesses, got %d", numProcs, successCount.Load())
	}
	t.Logf("All %d subprocesses completed successfully", numProcs)

	// Verify schema integrity.
	verifyDSN := doltutil.ServerDSN{Host: "127.0.0.1", Port: testServerPort, User: "root", Database: dbName}.String()
	verifyDB, err := sql.Open("mysql", verifyDSN)
	if err != nil {
		t.Fatalf("open verify connection: %v", err)
	}
	defer verifyDB.Close()

	verifyCtx, verifyCancel := context.WithTimeout(ctx, 10*time.Second)
	defer verifyCancel()

	// Check schema_migrations exists and is current.
	var version int
	err = verifyDB.QueryRowContext(verifyCtx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version)
	if err != nil {
		t.Fatalf("schema_migrations query failed: %v", err)
	}
	if version == 0 {
		t.Error("schema_migrations max version is 0 after concurrent init")
	}
	t.Logf("schema_migrations max version: %d", version)

	// Verify core tables exist.
	requiredTables := []string{"issues", "dependencies", "comments", "schema_migrations"}
	for _, table := range requiredTables {
		var count int
		err := verifyDB.QueryRowContext(verifyCtx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_name = ?", dbName, table).Scan(&count)
		if err != nil {
			t.Errorf("checking table %s: %v", table, err)
		} else if count == 0 {
			t.Errorf("required table %s is missing after concurrent init", table)
		}
	}
}

// TestMultiProcessSchemaInit_DoltVerify runs dolt verify on the data directory
// after concurrent schema initialization to detect journal corruption.
// Would have caught: GH#2430 (journal corruption after concurrent DDL).
func TestMultiProcessSchemaInit_DoltVerify(t *testing.T) {
	skipIfNoDolt(t)

	// This test requires a local dolt data directory, not a Docker container.
	// It starts its own server, runs concurrent inits, then runs dolt verify.
	doltPath := integration.RequireDolt(t)

	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")
	if err := os.MkdirAll(beadsDir, 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	doltDir := filepath.Join(beadsDir, "dolt")
	if err := os.MkdirAll(doltDir, 0700); err != nil {
		t.Fatalf("mkdir dolt: %v", err)
	}

	initCmd := exec.Command(doltPath, "init", "--name", "test", "--email", "test@example.com")
	initCmd.Dir = doltDir
	initCmd.Env = append(os.Environ(), "HOME="+tmpDir, "DOLT_ROOT_PATH="+tmpDir)
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("dolt init: %v\n%s", err, out)
	}

	// Start a local server.
	t.Setenv("BEADS_DOLT_SHARED_SERVER", "0")
	t.Setenv("BEADS_DOLT_AUTO_START", "1")

	// Regression coverage for a round-1 review finding: BEADS_DOLT_SERVER_PORT
	// is the top-priority, authoritative port source (see portSources in
	// internal/doltserver/doltserver.go) — an ambient value left by an
	// unrelated process on a shared host pointed doltserver.Start at that
	// process's port, and Start correctly refused to steal it, failing this
	// test for a reason unrelated to schema init. This test manages its own
	// throwaway server, so it isolates itself from ambient port config the
	// same way it already isolates BEADS_DOLT_SHARED_SERVER/
	// BEADS_DOLT_AUTO_START above.
	t.Setenv("BEADS_DOLT_SERVER_PORT", "")

	state, err := doltserver.Start(beadsDir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	reg := integration.NewProcessRegistry(t)
	if p, err := os.FindProcess(state.PID); err == nil {
		reg.Register(p)
	}
	t.Cleanup(func() {
		_ = doltserver.Stop(beadsDir)
		reg.Deregister(state.PID)
	})

	// Create a fresh database on the local server.
	dbName := uniqueTestDBName(t)
	adminDSN := doltutil.ServerDSN{Host: "127.0.0.1", Port: state.Port, User: "root"}.String()
	adminDB, err := sql.Open("mysql", adminDSN)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer adminDB.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS `"+dbName+"`"); err != nil {
		t.Fatalf("create database: %v", err)
	}

	// Run concurrent schema inits (in-process, since we need dolt verify after).
	const numConcurrent = 10
	dsn := doltutil.ServerDSN{Host: "127.0.0.1", Port: state.Port, User: "root", Database: dbName}.String()
	eg, egCtx := errgroup.WithContext(ctx)

	ready := make(chan struct{})
	for i := 0; i < numConcurrent; i++ {
		eg.Go(func() error {
			db, err := sql.Open("mysql", dsn)
			if err != nil {
				return err
			}
			defer db.Close()
			db.SetMaxOpenConns(2)
			<-ready
			// initSchemaOnDBWithRetry, not the raw initSchemaOnDB: real bd
			// processes racing for the migration lock go through this same
			// retry wrapper (store.go's initSchema), which exists precisely so
			// contended GET_LOCK attempts converge instead of one unlucky
			// waiter failing outright.
			_, err = initSchemaOnDBWithRetry(egCtx, db)
			return err
		})
	}
	close(ready)

	if err := eg.Wait(); err != nil {
		t.Fatalf("concurrent initSchemaOnDB: %v", err)
	}

	// Stop server before running dolt verify (verify needs exclusive access).
	if err := doltserver.Stop(beadsDir); err != nil {
		t.Logf("Stop before verify: %v", err)
	}
	reg.Deregister(state.PID)

	// Run dolt verify on the database directory.
	dbDir := filepath.Join(doltDir, dbName)
	if _, err := os.Stat(dbDir); os.IsNotExist(err) {
		// Database may be in the dolt root if not using multi-DB mode.
		dbDir = doltDir
	}

	verifyCmd := exec.Command(doltPath, "fsck")
	verifyCmd.Dir = dbDir
	verifyCmd.Env = append(os.Environ(), "HOME="+tmpDir, "DOLT_ROOT_PATH="+tmpDir)
	verifyOut, verifyErr := verifyCmd.CombinedOutput()
	if verifyErr != nil {
		t.Errorf("dolt verify FAILED (journal corruption detected): %v\n%s", verifyErr, verifyOut)
	} else {
		t.Logf("dolt verify passed: %s", strings.TrimSpace(string(verifyOut)))
	}
}
