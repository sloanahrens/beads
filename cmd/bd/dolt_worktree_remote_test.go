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
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/testutil"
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
	sharedEnv := append(os.Environ(),
		"BEADS_DOLT_SHARED_SERVER=1",
		"BEADS_DOLT_SERVER_PORT="+strconv.Itoa(port),
	)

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
	if err != nil {
		t.Fatalf("failed to read shared config.yaml: %v%s", err, remoteAddDiagnostics(addOut, bareDir, worktreeDir))
	}
	if !strings.Contains(string(content), `sync.remote: "`+remoteURL+`"`) {
		t.Fatalf("expected shared config.yaml to contain sync.remote, got:\n%s%s", string(content), remoteAddDiagnostics(addOut, bareDir, worktreeDir))
	}

	if _, err := os.Stat(filepath.Join(worktreeDir, ".beads")); !os.IsNotExist(err) {
		t.Fatalf("expected no worktree-local .beads directory after remote add, got err=%v", err)
	}
}

// remoteAddDiagnostics names where bd dolt remote add wrote: its output and each
// config.yaml under the roots with its sync.remote lines or read error.
func remoteAddDiagnostics(addOut []byte, bareDir, worktreeDir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nbd dolt remote add output:\n%s", addOut)
	for _, root := range []string{bareDir, worktreeDir, os.Getenv("HOME")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				fmt.Fprintf(&b, "\nwalk %s: %v", path, walkErr)
			} else if d.Name() == "config.yaml" && !d.IsDir() {
				content, readErr := os.ReadFile(path)
				fmt.Fprintf(&b, "\n%s:", path)
				if readErr != nil {
					fmt.Fprintf(&b, " read error: %v", readErr)
				}
				for _, line := range strings.Split(string(content), "\n") {
					if strings.Contains(line, "sync.remote") {
						fmt.Fprintf(&b, "\n  %s", line)
					}
				}
			}
			return nil
		})
		if err != nil {
			fmt.Fprintf(&b, "\nwalk %s: %v", root, err)
		}
	}
	return b.String()
}
