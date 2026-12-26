//go:build cgo && integration

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/testutil"
)

// initExecTestDB initializes a test database using the bd binary and returns the temp dir.
// The database is one of its own on the shared test server, dropped at cleanup.
func initExecTestDB(t *testing.T) string {
	t.Helper()
	if testDoltServerPort == 0 {
		testutil.SkipOrFailUnavailable(t, "Dolt test server not available")
	}
	tmpDir := createTempDirWithCleanup(t)
	initCmd := exec.Command(testBD, withUniqueInitDatabase(t, []string{"init", "--prefix", "test", "--quiet"})...)
	initCmd.Dir = tmpDir
	initCmd.Env = os.Environ()
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("init failed: %v\n%s", err, out)
	}
	return tmpDir
}

// createExecTestIssue creates a test issue using the bd binary and returns the ID.
func createExecTestIssue(t *testing.T, tmpDir, title string) string {
	t.Helper()
	createCmd := exec.Command(testBD, "create", title, "-p", "1", "--json")
	createCmd.Dir = tmpDir
	createCmd.Env = os.Environ()
	out, err := createCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("create failed: %v\n%s", err, out)
	}
	jsonStart := strings.Index(string(out), "{")
	if jsonStart < 0 {
		t.Fatalf("No JSON in create output: %s", out)
	}
	var issue map[string]interface{}
	if err := unmarshalEnvelope(out[jsonStart:], &issue); err != nil {
		t.Fatalf("parse create JSON: %v\n%s", err, out)
	}
	return issue["id"].(string)
}
