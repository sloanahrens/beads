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

// cliTemplateBuilder builds the migrated template and its backup once and gives
// every caller the same result, error included. The steps are fields so a test
// can fail either without a Dolt server.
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

// build runs the template build once; a root set beforehand is its parent dir.
func (b *cliTemplateBuilder) build(srcDB string) error {
	b.once.Do(func() {
		b.builds++
		b.err = b.run(srcDB)
	})
	return b.err
}

func (b *cliTemplateBuilder) run(srcDB string) error {
	if b.root == "" {
		root, err := testTempDir("bd-cli-template-*")
		if err != nil {
			return err
		}
		b.root = root
	}
	b.srcDB, b.workspace = srcDB, filepath.Join(b.root, "workspace")
	b.backupURL = "file://" + filepath.Join(b.root, "backup")
	if err := os.MkdirAll(b.workspace, 0o750); err != nil {
		return err
	}
	if err := b.initStep(b.workspace, srcDB); err != nil {
		return fmt.Errorf("building template database %s: %w", srcDB, err)
	}
	if err := b.backupStep(srcDB, b.backupURL); err != nil {
		return fmt.Errorf("backing up template database %s: %w", srcDB, err)
	}
	return nil
}

// cleanupCLITemplate runs at TestMain teardown, with no *testing.T, so failures go to stderr.
func cleanupCLITemplate() {
	if cliTemplate.srcDB != "" && testDoltServerPort != 0 {
		if err := dropDatabaseOnServer(cliTemplate.srcDB, testDoltServerPort, false); err != nil {
			fmt.Fprintf(os.Stderr, "WARN: dropping CLI template database %s: %v\n", cliTemplate.srcDB, err)
		}
	}
	if err := os.RemoveAll(cliTemplate.root); err != nil {
		fmt.Fprintf(os.Stderr, "WARN: removing CLI template workspace %s: %v\n", cliTemplate.root, err)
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

// restoreCLITemplate restores the template backup into dbName and copies the
// template workspace into dir with dolt_database set to dbName; dbName is dropped at test end.
func restoreCLITemplate(t *testing.T, dir, dbName string) {
	t.Helper()
	if testDoltServerPort == 0 {
		t.Skip("skipping: Dolt test container not available")
	}
	if err := cliTemplate.build(newCLITestDatabaseName(t, "cli-template")); err != nil {
		t.Fatalf("building CLI template: %v", err)
	}
	t.Cleanup(func() {
		if err := dropDatabaseOnServer(dbName, testDoltServerPort, false); err != nil {
			t.Errorf("dropping test database %s: %v", dbName, err)
		}
	})
	if err := cliTemplateExec("", "CALL DOLT_BACKUP('restore', ?, ?)", cliTemplate.backupURL, dbName); err != nil {
		t.Fatalf("restoring CLI template into %s: %v", dbName, err)
	}
	if err := copyDirRecursive(cliTemplate.workspace, dir); err != nil {
		t.Fatalf("copying CLI template workspace to %s: %v", dir, err)
	}
	beadsDir := filepath.Join(dir, ".beads")
	cfg, err := configfile.Load(beadsDir)
	if err != nil || cfg == nil {
		t.Fatalf("loading metadata in %s: cfg=%v err=%v", dir, cfg, err)
	}
	cfg.DoltDatabase = dbName
	if err := cfg.Save(beadsDir); err != nil {
		t.Fatalf("setting dolt_database=%s in %s: %v", dbName, dir, err)
	}
}

// TestRestoreCLITemplateIsolatesDatabases checks that two restores share one
// template build and that a create in one database is absent from the other.
func TestRestoreCLITemplateIsolatesDatabases(t *testing.T) {
	t.Parallel()
	firstDir, secondDir := t.TempDir(), t.TempDir()
	restoreCLITemplate(t, firstDir, newCLITestDatabaseName(t, t.Name()+"/first"))
	restoreCLITemplate(t, secondDir, newCLITestDatabaseName(t, t.Name()+"/second"))
	if cliTemplate.builds != 1 {
		t.Fatalf("template build count = %d, want 1", cliTemplate.builds)
	}
	runBDInProcess(t, firstDir, "create", "only in first", "-p", "1")
	if out := runBDInProcess(t, secondDir, "list", "--json"); strings.Contains(out, "only in first") {
		t.Fatalf("second workspace lists the issue created in the first: %s", out)
	}
	if out := runBDInProcess(t, firstDir, "list", "--json"); !strings.Contains(out, "only in first") {
		t.Fatalf("first workspace does not list its own issue: %s", out)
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

// TestCLITemplateBuildFailureReachesEveryCaller fails the init step, then the
// backup step: the second build call returns the first call's error and the build
// does not run again.
func TestCLITemplateBuildFailureReachesEveryCaller(t *testing.T) {
	t.Parallel()
	const injected = "injected template step failure"
	fail := func(string, string) error { return errors.New(injected) }
	pass := func(string, string) error { return nil }
	for _, tc := range []struct {
		name                 string
		initStep, backupStep func(string, string) error
	}{{"init step", fail, pass}, {"backup step", pass, fail}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := cliTemplateBuilder{root: t.TempDir(), initStep: tc.initStep, backupStep: tc.backupStep}
			first, second := b.build("cli_template_unit"), b.build("cli_template_unit")
			if first == nil || second == nil || second.Error() != first.Error() || !strings.Contains(second.Error(), injected) {
				t.Fatalf("first call returned %v, second %v; want the same error containing %q", first, second, injected)
			}
			if b.builds != 1 {
				t.Fatalf("build ran %d times, want 1", b.builds)
			}
		})
	}
}
