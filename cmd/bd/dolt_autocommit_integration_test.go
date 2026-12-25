//go:build cgo && integration

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func setupGitRepoForIntegration(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "init", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, out)
	}
	for _, args := range [][]string{
		{"-C", dir, "config", "user.email", "test@example.com"},
		{"-C", dir, "config", "user.name", "Test User"},
	} {
		cmd = exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
}

func isDoltBackendUnavailable(output string) bool {
	return strings.Contains(output, "dolt backend") ||
		strings.Contains(output, "server not available") ||
		strings.Contains(output, "server not running") ||
		strings.Contains(output, "connection refused")
}

func doltHeadCommit(t *testing.T, dir string, env []string) string {
	t.Helper()
	out, err := runBDExecAllowErrorWithEnv(t, dir, env, "--json", "vc", "status")
	if err != nil {
		t.Fatalf("bd vc status failed: %v\n%s", err, out)
	}
	var m map[string]any
	if err := unmarshalEnvelope([]byte(out), &m); err != nil {
		// Some commands can emit warnings; try from first '{'
		if idx := strings.Index(out, "{"); idx >= 0 {
			if err2 := unmarshalEnvelope([]byte(out[idx:]), &m); err2 != nil {
				t.Fatalf("failed to parse vc status JSON: %v\n%s", err2, out)
			}
		} else {
			t.Fatalf("failed to parse vc status JSON: %v\n%s", err, out)
		}
	}
	commit, _ := m["commit"].(string)
	if commit == "" {
		t.Fatalf("missing commit in vc status output:\n%s", out)
	}
	return commit
}

// doltHeadAuthor reads the author of HEAD through bd, so it works on a
// workspace whose database lives on the shared server and has no local
// Dolt repository. dolt_log starts at HEAD, so LIMIT 1 is the newest commit.
func doltHeadAuthor(t *testing.T, dir string, env []string) string {
	t.Helper()

	out, err := runBDExecAllowErrorWithEnv(t, dir, env, "--json", "sql", "SELECT committer, email FROM dolt_log LIMIT 1")
	if err != nil {
		t.Fatalf("bd sql over dolt_log failed: %v\n%s", err, out)
	}
	jsonStart := strings.Index(out, "{")
	if jsonStart < 0 {
		t.Fatalf("no JSON envelope in bd sql output:\n%s", out)
	}
	var rows []struct {
		Committer string `json:"committer"`
		Email     string `json:"email"`
	}
	if err := unmarshalEnvelope([]byte(out[jsonStart:]), &rows); err != nil {
		t.Fatalf("parse dolt_log rows: %v\n%s", err, out)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 dolt_log row, got %d:\n%s", len(rows), out)
	}
	return fmt.Sprintf("%s <%s>", rows[0].Committer, rows[0].Email)
}

func TestDoltAutoCommit_On_WritesAdvanceHead(t *testing.T) {
	if testDoltServerPort == 0 {
		t.Skip("skipping: Dolt test container not available")
	}
	if runtime.GOOS == windowsOS {
		t.Skip("dolt integration test not supported on windows")
	}

	tmpDir := createTempDirWithCleanup(t)
	setupGitRepoForIntegration(t, tmpDir)

	env := append(os.Environ(), "BEADS_TEST_MODE=1")

	initOut, initErr := runBDExecAllowErrorWithEnv(t, tmpDir, env, "init", "--backend", "dolt", "--prefix", "test", "--quiet")
	if initErr != nil {
		if isDoltBackendUnavailable(initOut) {
			t.Skipf("dolt backend not available: %s", initOut)
		}
		t.Fatalf("bd init --backend dolt failed: %v\n%s", initErr, initOut)
	}

	before := doltHeadCommit(t, tmpDir, env)

	// Explicitly enable auto-commit=on (default is now "batch" in embedded mode).
	out, err := runBDExecAllowErrorWithEnv(t, tmpDir, env, "--dolt-auto-commit", "on", "create", "Auto-commit test", "--json")
	if err != nil {
		t.Fatalf("bd create failed: %v\n%s", err, out)
	}

	after := doltHeadCommit(t, tmpDir, env)
	if after == before {
		t.Fatalf("expected Dolt HEAD to change after write; before=%s after=%s", before, after)
	}

	// Commit author should be deterministic (not the authenticated SQL user like root@%).
	expectedName := os.Getenv("GIT_AUTHOR_NAME")
	if expectedName == "" {
		expectedName = "beads"
	}
	expectedEmail := os.Getenv("GIT_AUTHOR_EMAIL")
	if expectedEmail == "" {
		expectedEmail = "beads@local"
	}
	expectedAuthor := fmt.Sprintf("%s <%s>", expectedName, expectedEmail)
	if got := doltHeadAuthor(t, tmpDir, env); got != expectedAuthor {
		t.Fatalf("expected Dolt commit author %q, got %q", expectedAuthor, got)
	}

	// A read-only command should not create another commit.
	out, err = runBDExecAllowErrorWithEnv(t, tmpDir, env, "--dolt-auto-commit", "on", "list")
	if err != nil {
		t.Fatalf("bd list failed: %v\n%s", err, out)
	}
	afterList := doltHeadCommit(t, tmpDir, env)
	if afterList != after {
		t.Fatalf("expected Dolt HEAD unchanged after read command; before=%s after=%s", after, afterList)
	}
}

func TestDoltAutoCommit_Batch_DefersCommit(t *testing.T) {
	if testDoltServerPort == 0 {
		t.Skip("skipping: Dolt test container not available")
	}
	if runtime.GOOS == windowsOS {
		t.Skip("dolt integration test not supported on windows")
	}

	tmpDir := createTempDirWithCleanup(t)
	setupGitRepoForIntegration(t, tmpDir)

	env := append(os.Environ(), "BEADS_TEST_MODE=1")

	initOut, initErr := runBDExecAllowErrorWithEnv(t, tmpDir, env, "init", "--backend", "dolt", "--prefix", "test", "--quiet")
	if initErr != nil {
		if isDoltBackendUnavailable(initOut) {
			t.Skipf("dolt backend not available: %s", initOut)
		}
		t.Fatalf("bd init --backend dolt failed: %v\n%s", initErr, initOut)
	}

	before := doltHeadCommit(t, tmpDir, env)

	// In batch mode (default for embedded), writes should NOT advance HEAD.
	out, err := runBDExecAllowErrorWithEnv(t, tmpDir, env, "--dolt-auto-commit", "batch", "create", "Batch test 1", "--json")
	if err != nil {
		t.Fatalf("bd create failed: %v\n%s", err, out)
	}

	afterCreate := doltHeadCommit(t, tmpDir, env)
	if afterCreate != before {
		t.Fatalf("expected Dolt HEAD unchanged in batch mode; before=%s after=%s", before, afterCreate)
	}

	// Create another issue — still deferred.
	out, err = runBDExecAllowErrorWithEnv(t, tmpDir, env, "--dolt-auto-commit", "batch", "create", "Batch test 2", "--json")
	if err != nil {
		t.Fatalf("bd create (2) failed: %v\n%s", err, out)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := unmarshalEnvelope([]byte(out[strings.Index(out, "{"):]), &created); err != nil || created.ID == "" {
		t.Fatalf("parse create JSON id: %v\n%s", err, out)
	}
	secondID := created.ID

	afterCreate2 := doltHeadCommit(t, tmpDir, env)
	if afterCreate2 != before {
		t.Fatalf("expected Dolt HEAD still unchanged; before=%s after=%s", before, afterCreate2)
	}

	// Delete rides the issueops facade, not transactHonoringAutoCommit — it
	// must defer too (the bd-4wamg review caught it passing a bare rootCtx).
	out, err = runBDExecAllowErrorWithEnv(t, tmpDir, env, "--dolt-auto-commit", "batch", "delete", secondID, "--force")
	if err != nil {
		t.Fatalf("bd delete failed: %v\n%s", err, out)
	}

	afterDelete := doltHeadCommit(t, tmpDir, env)
	if afterDelete != before {
		t.Fatalf("expected Dolt HEAD unchanged after batch-mode delete; before=%s after=%s", before, afterDelete)
	}

	// An explicit "bd dolt commit" should commit all accumulated changes.
	out, err = runBDExecAllowErrorWithEnv(t, tmpDir, env, "--dolt-auto-commit", "batch", "dolt", "commit")
	if err != nil {
		t.Fatalf("bd dolt commit failed: %v\n%s", err, out)
	}

	afterCommit := doltHeadCommit(t, tmpDir, env)
	if afterCommit == before {
		t.Fatalf("expected Dolt HEAD to advance after explicit commit; before=%s after=%s", before, afterCommit)
	}
}

func TestDoltAutoCommit_Off_DoesNotAdvanceHead(t *testing.T) {
	if testDoltServerPort == 0 {
		t.Skip("skipping: Dolt test container not available")
	}
	if runtime.GOOS == windowsOS {
		t.Skip("dolt integration test not supported on windows")
	}

	tmpDir := createTempDirWithCleanup(t)
	setupGitRepoForIntegration(t, tmpDir)

	env := append(os.Environ(), "BEADS_TEST_MODE=1")

	initOut, initErr := runBDExecAllowErrorWithEnv(t, tmpDir, env, "init", "--backend", "dolt", "--prefix", "test", "--quiet")
	if initErr != nil {
		if isDoltBackendUnavailable(initOut) {
			t.Skipf("dolt backend not available: %s", initOut)
		}
		t.Fatalf("bd init --backend dolt failed: %v\n%s", initErr, initOut)
	}

	before := doltHeadCommit(t, tmpDir, env)

	// Disable auto-commit via persistent flag (must come before subcommand).
	out, err := runBDExecAllowErrorWithEnv(t, tmpDir, env, "--dolt-auto-commit", "off", "create", "Auto-commit off", "--json")
	if err != nil {
		t.Fatalf("bd create failed: %v\n%s", err, out)
	}

	after := doltHeadCommit(t, tmpDir, env)
	if after != before {
		t.Fatalf("expected Dolt HEAD unchanged with auto-commit off; before=%s after=%s", before, after)
	}
}
