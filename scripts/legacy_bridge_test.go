//go:build integration

package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestLegacySQLiteBridge keeps the release-free smoke test for
// scripts/migrate-legacy-to-current.sh running in a tier. It was reachable
// only through make test-migration, which no workflow runs.
func TestLegacySQLiteBridge(t *testing.T) {
	t.Parallel()

	repo := sourceRepoRoot(t)
	// Read every file the script and the bridge it drives consume so Go's
	// test cache invalidates when any of them changes.
	for _, rel := range []string{
		"scripts/migration-test/legacy-bridge-test.sh",
		"scripts/migrate-legacy-to-current.sh",
		"scripts/migration-test/lib/binary.sh",
	} {
		data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if len(data) == 0 {
			t.Fatalf("%s is empty", rel)
		}
	}

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatalf("bash is required to run the legacy SQLite bridge test: %v", err)
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Fatalf("jq is required to run the legacy SQLite bridge test: %v", err)
	}

	cmd := exec.Command(bash, filepath.Join(repo, "scripts", "migration-test", "legacy-bridge-test.sh"))
	cmd.Dir = repo
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"TMPDIR=" + t.TempDir(),
		"LC_ALL=C",
		"LANG=C",
		"BASH_ENV=",
		"ENV=",
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy-bridge-test.sh failed: %v\n%s", err, out)
	}
}
