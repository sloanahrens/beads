//go:build cgo && integration

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/steveyegge/beads/internal/configfile"
	"github.com/steveyegge/beads/internal/storage/doltutil"
)

// cliTemplateState is the migrated workspace and Dolt backup restoreCLITemplate copies.
type cliTemplateState struct {
	root, workspace, backupURL, srcDB string
	err                               error
}

// cliTemplateBuilder builds the template once; initStep and backupStep are fields so tests can fail them.
type cliTemplateBuilder struct {
	once                              sync.Once
	builds                            int
	root, workspace, backupURL, srcDB string
	err                               error
	initStep                          func(dir, dbName string) error
	backupStep                        func(dbName, backupURL string) error
}

var cliTemplate = cliTemplateBuilder{
	initStep:   runCLITestInit,
	backupStep: func(dbName, url string) error { return cliTemplateExec(dbName, "CALL DOLT_BACKUP('sync-url', ?)", url) },
}

func init() { cliTemplateCleanup = cleanupCLITemplate }

// cleanupCLITemplate drops the template database and removes its workspace at
// TestMain teardown; the template outlives individual tests. Teardown has no
// *testing.T, so its failures go to stderr.
func cleanupCLITemplate() {
	if cliTemplate.srcDB != "" && testDoltServerPort != 0 {
		if err := dropDatabaseOnServer(cliTemplate.srcDB, testDoltServerPort, false); err != nil {
			fmt.Fprintf(os.Stderr, "WARN: dropping CLI template database %s: %v\n", cliTemplate.srcDB, err)
		}
	}
	if cliTemplate.root != "" {
		if err := os.RemoveAll(cliTemplate.root); err != nil {
			fmt.Fprintf(os.Stderr, "WARN: removing CLI template workspace %s: %v\n", cliTemplate.root, err)
		}
	}
}

func cliTemplateExec(dbName, query string, args ...any) error {
	dsn := doltutil.ServerDSN{Host: "127.0.0.1", Port: testDoltServerPort, User: "root", Database: dbName}.String()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), cliTestInitTimeout)
	defer cancel()
	_, err = db.ExecContext(ctx, query, args...)
	return err
}

// build runs the build once; a failed build removes its root and shares its error with every caller.
func (b *cliTemplateBuilder) build(srcDB string) (cliTemplateState, error) {
	b.once.Do(func() {
		b.builds++
		if b.root == "" {
			root, err := testTempDir("bd-cli-template-*")
			if err != nil {
				b.err = err
				return
			}
			b.root = root
		}
		b.srcDB, b.workspace, b.backupURL = srcDB, filepath.Join(b.root, "workspace"), "file://"+filepath.Join(b.root, "backup")
		err := os.MkdirAll(b.workspace, 0o750)
		if err == nil {
			err = b.initStep(b.workspace, srcDB)
		}
		if err == nil {
			if err = b.backupStep(srcDB, b.backupURL); err != nil {
				err = fmt.Errorf("backing up template database %s: %w", srcDB, err)
			}
		}
		if err != nil {
			if rmErr := os.RemoveAll(b.root); rmErr != nil {
				err = fmt.Errorf("%w; removing %s: %v", err, b.root, rmErr)
			}
		}
		b.err = err
	})
	return cliTemplateState{b.root, b.workspace, b.backupURL, b.srcDB, b.err}, b.err
}

// restoreCLITemplate restores the template backup into dbName and copies the
// template workspace into dir with dolt_database set to dbName. dbName is
// dropped when the test ends.
func restoreCLITemplate(t *testing.T, dir, dbName string) {
	t.Helper()
	if testDoltServerPort == 0 {
		t.Skip("skipping: Dolt test container not available")
	}
	tpl, err := cliTemplate.build(newCLITestDatabaseName(t, "cli-template"))
	if err != nil {
		t.Fatalf("building CLI template: %v", err)
	}
	if err := cliTemplateExec("", "CALL DOLT_BACKUP('restore', ?, ?)", tpl.backupURL, dbName); err != nil {
		t.Fatalf("restoring CLI template into %s: %v", dbName, err)
	}
	t.Cleanup(func() {
		if err := dropDatabaseOnServer(dbName, testDoltServerPort, false); err != nil {
			t.Errorf("dropping test database %s: %v", dbName, err)
		}
	})
	if err := copyDirRecursive(tpl.workspace, dir); err != nil {
		t.Fatalf("copying CLI template workspace to %s: %v", dir, err)
	}
	cfg, err := configfile.Load(filepath.Join(dir, ".beads"))
	if err != nil || cfg == nil {
		t.Fatalf("loading metadata in %s: cfg=%v err=%v", dir, cfg, err)
	}
	cfg.DoltDatabase = dbName
	if err := cfg.Save(filepath.Join(dir, ".beads")); err != nil {
		t.Fatalf("setting dolt_database=%s in %s: %v", dbName, dir, err)
	}
}

func cliTestIssueCount(t *testing.T, dir string) int {
	t.Helper()
	out := runBDInProcess(t, dir, "list", "--json")
	var issues []map[string]interface{}
	if err := unmarshalEnvelope([]byte(out), &issues); err != nil {
		t.Fatalf("Failed to parse list output: %v\nOutput: %s", err, out)
	}
	return len(issues)
}

// TestRestoreCLITemplateIsolatesDatabases verifies two restores share one
// template build and own separate databases.
func TestRestoreCLITemplateIsolatesDatabases(t *testing.T) {
	t.Parallel()
	if testDoltServerPort == 0 {
		t.Skip("skipping: Dolt test container not available")
	}
	firstDir, secondDir := t.TempDir(), t.TempDir()
	firstDB := newCLITestDatabaseName(t, t.Name()+"/first")
	secondDB := newCLITestDatabaseName(t, t.Name()+"/second")
	if firstDB == secondDB {
		t.Fatalf("both workspaces got database %q", firstDB)
	}
	restoreCLITemplate(t, firstDir, firstDB)
	restoreCLITemplate(t, secondDir, secondDB)
	if cliTemplate.builds != 1 {
		t.Fatalf("template build count = %d, want 1", cliTemplate.builds)
	}
	for _, tc := range []struct{ dir, wantDB string }{{firstDir, firstDB}, {secondDir, secondDB}} {
		cfg, err := configfile.Load(filepath.Join(tc.dir, ".beads"))
		if err != nil || cfg == nil || cfg.DoltDatabase != tc.wantDB {
			t.Fatalf("workspace %s metadata: cfg=%v err=%v, want dolt_database %q", tc.dir, cfg, err, tc.wantDB)
		}
	}
	runBDInProcess(t, firstDir, "create", "only in first", "-p", "1")
	if got := cliTestIssueCount(t, secondDir); got != 0 {
		t.Fatalf("second workspace sees %d issue(s) created in the first, want 0", got)
	}
	if got := cliTestIssueCount(t, firstDir); got != 1 {
		t.Fatalf("first workspace lists %d issue(s), want 1", got)
	}
}

// TestRunCLITestInitReturnsCommandOutput: bd init refuses the name, so the error carries its output.
func TestRunCLITestInitReturnsCommandOutput(t *testing.T) {
	t.Parallel()
	err := runCLITestInit(t.TempDir(), "bad name/with spaces")
	if _, out, ok := strings.Cut(fmt.Sprint(err), "\n"); err == nil || !ok || strings.TrimSpace(out) == "" {
		t.Fatalf("runCLITestInit error %v, want one with the command output", err)
	}
}

// TestCLITemplateBuildFailureReachesEveryCaller fails either step: the second caller gets the first error, once, root removed.
func TestCLITemplateBuildFailureReachesEveryCaller(t *testing.T) {
	t.Parallel()
	const injected = "injected template step failure"
	fail := func(string, string) error { return errors.New(injected) }
	pass := func(string, string) error { return nil }
	for _, tc := range []struct {
		name                 string
		initStep, backupStep func(string, string) error
	}{{"init step", fail, pass}, {"backup step", pass, fail}} {
		root := filepath.Join(t.TempDir(), "template")
		b := cliTemplateBuilder{root: root, initStep: tc.initStep, backupStep: tc.backupStep}
		_, firstErr := b.build("cli_template_unit")
		_, secondErr := b.build("cli_template_unit")
		if firstErr == nil || secondErr == nil || secondErr.Error() != firstErr.Error() || !strings.Contains(secondErr.Error(), injected) {
			t.Fatalf("%s: first returned %v, second %v; want the same error containing %q", tc.name, firstErr, secondErr, injected)
		}
		if b.builds != 1 {
			t.Fatalf("%s: build ran %d times, want 1", tc.name, b.builds)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: failed build left %s behind: %v", tc.name, root, err)
		}
	}
}
