//go:build cgo && integration

package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/steveyegge/beads/internal/testutil"
	"gopkg.in/yaml.v3"
)

func TestDoltRemoteAddPersistsSyncRemoteToSharedWorktreeConfig(t *testing.T) {
	skipIfNoDolt(t)
	if runtime.GOOS == "windows" {
		t.Skip("Skipping worktree test on Windows")
	}

	bd := buildBDForInitTests(t)
	bareDir, worktreeDir := setupBareParentInitWorktree(t)
	bareBeadsDir := filepath.Join(bareDir, ".beads")
	port, err := testutil.FindFreePort()
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	homeDir := t.TempDir()
	// The later HOME entry wins over the inherited one (exec drops duplicate keys).
	sharedEnv := append(os.Environ(),
		"HOME="+homeDir,
		"XDG_CONFIG_HOME="+filepath.Join(homeDir, ".config"),
		"BEADS_DOLT_SHARED_SERVER=1",
		"BEADS_DOLT_SERVER_PORT="+strconv.Itoa(port),
	)
	t.Cleanup(func() {
		stop := exec.Command(bd, "dolt", "stop")
		stop.Dir = worktreeDir
		stop.Env = sharedEnv
		if err := stop.Run(); err != nil {
			t.Logf("bd dolt stop in cleanup failed: %v", err)
		}
	})

	initCmd := exec.Command(bd, "init", "--prefix", "remote-sync", "--skip-hooks", "--quiet")
	initCmd.Dir = worktreeDir
	initCmd.Env = sharedEnv
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("bd init from bare-parent worktree failed: %v\n%s", err, out)
	}

	remoteURL := "git+ssh://git@example.com/acme/beads.git"
	addCmd := exec.Command(bd, "dolt", "remote", "add", "origin", remoteURL)
	addCmd.Dir = worktreeDir
	addCmd.Env = sharedEnv
	addOut, err := addCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bd dolt remote add from bare-parent worktree failed: %v\n%s", err, addOut)
	}

	configPath := filepath.Join(bareBeadsDir, "config.yaml")
	content, err := os.ReadFile(configPath)
	diagnose := func() string {
		roots := map[string]fs.FS{
			"bare":     os.DirFS(bareDir),
			"worktree": os.DirFS(worktreeDir),
			"home":     os.DirFS(homeDir),
		}
		return fmt.Sprintf("\nbd dolt remote add output:\n%s\n%s", addOut, configDiagnostics(roots))
	}
	if err != nil {
		t.Fatalf("failed to read shared config.yaml: %v%s", err, diagnose())
	}
	// config.yaml nests the key (sync: then remote:), so decode it rather than
	// matching text.
	var shared struct {
		Sync struct {
			Remote string `yaml:"remote"`
		} `yaml:"sync"`
	}
	if err := yaml.Unmarshal(content, &shared); err != nil {
		t.Fatalf("parse shared config.yaml: %v%s", err, diagnose())
	}
	if shared.Sync.Remote != remoteURL {
		t.Fatalf("expected shared config.yaml sync.remote %q, got %q:\n%s%s", remoteURL, shared.Sync.Remote, string(content), diagnose())
	}

	if _, err := os.Stat(filepath.Join(worktreeDir, ".beads")); !os.IsNotExist(err) {
		t.Fatalf("expected no worktree-local .beads directory after remote add, got err=%v", err)
	}
}
