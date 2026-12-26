//go:build cgo && integration

package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/steveyegge/beads/internal/configfile"
	"github.com/steveyegge/beads/internal/storage/dolt"
	"github.com/steveyegge/beads/internal/storage/doltutil"
)

func TestConfigValidateReadOnlyIsHermetic(t *testing.T) {
	port, err := strconv.Atoi(os.Getenv("BEADS_DOLT_PORT"))
	if err != nil || port <= 0 {
		t.Skip("shared Dolt test server is unavailable")
	}
	circuitDir := os.Getenv("BEADS_TEST_CIRCUIT_DIR")
	if !filepath.IsAbs(circuitDir) {
		t.Fatalf("suite circuit directory is not isolated: %q", circuitDir)
	}

	repoDir := t.TempDir()
	beadsDir := filepath.Join(repoDir, ".beads")
	doltPath := filepath.Join(beadsDir, "dolt")
	if err := os.MkdirAll(doltPath, 0o755); err != nil {
		t.Fatalf("create isolated Dolt path: %v", err)
	}
	database := fmt.Sprintf("readonly_canary_%d_%d", os.Getpid(), time.Now().UnixNano())
	cfg := &configfile.Config{
		Database:       "dolt",
		Backend:        configfile.BackendDolt,
		DoltMode:       configfile.DoltModeServer,
		DoltDatabase:   database,
		DoltServerHost: "127.0.0.1",
		DoltServerPort: port,
	}
	if err := cfg.Save(beadsDir); err != nil {
		t.Fatalf("save isolated metadata: %v", err)
	}
	store, err := dolt.New(context.Background(), &dolt.Config{
		Path:            doltPath,
		BeadsDir:        beadsDir,
		ServerHost:      "127.0.0.1",
		ServerPort:      port,
		Database:        database,
		CreateIfMissing: true,
	})
	if err != nil {
		t.Fatalf("create isolated database: %v", err)
	}
	if err := store.SetConfig(context.Background(), "issue_prefix", "readonly"); err != nil {
		_ = store.Close()
		t.Fatalf("seed isolated database config: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close isolated database: %v", err)
	}
	// The legacy guard refuses a .beads/dolt with no version witness, so the
	// canary starts from a workspace with no local Dolt directory.
	if err := os.RemoveAll(doltPath); err != nil {
		t.Fatalf("remove isolated Dolt path: %v", err)
	}
	t.Cleanup(func() {
		db, openErr := sql.Open("mysql", doltutil.ServerDSN{Host: "127.0.0.1", Port: port, User: "root"}.String())
		if openErr == nil {
			defer db.Close()
			_, _ = db.ExecContext(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", database)) //nolint:gosec // generated test name
		}
	})
	// federation.remote is required for `bd config validate` to pass since
	// the JSONL-removal change; without it the canary fails on validation
	// rather than exercising the hermeticity contract.
	if err := os.WriteFile(filepath.Join(beadsDir, "config.yaml"), []byte("issue-prefix: readonly\ndolt.auto-start: false\nfederation:\n  remote: https://github.com/example/beads-remote\n"), 0o644); err != nil {
		t.Fatalf("write isolated config: %v", err)
	}

	beforeBeads := snapshotReadonlyTree(t, beadsDir)
	beforeCircuit := snapshotReadonlyTree(t, circuitDir)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "xdg"), 0o755); err != nil {
		t.Fatalf("create isolated XDG home: %v", err)
	}
	// The canary must execute the current worktree source, never a caller-provided
	// prebuilt binary that may predate this candidate.
	t.Setenv("BEADS_TEST_BD_BINARY", "")
	bd := buildBDForTest(t)
	cmd := exec.Command(bd, "config", "validate", "--readonly")
	cmd.Dir = repoDir
	cmd.Env = readonlyCanaryEnv(home, beadsDir, circuitDir, port)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bd config validate --readonly: %v\n%s", err, output)
	}

	afterBeads := snapshotReadonlyTree(t, beadsDir)
	if err := compareReadonlyTrees(beforeBeads, afterBeads); err != nil {
		t.Fatalf("target .beads changed: %v\nbefore: %#v\nafter:  %#v\noutput: %s", err, beforeBeads, afterBeads, output)
	}
	afterCircuit := snapshotReadonlyTree(t, circuitDir)
	if !reflect.DeepEqual(afterCircuit, beforeCircuit) {
		t.Fatalf("test circuit state changed\nbefore: %#v\nafter:  %#v", beforeCircuit, afterCircuit)
	}
	for _, artifact := range []string{".local_version", "dolt-server.port", "dolt-server.pid", "dolt-server.log"} {
		if _, err := os.Lstat(filepath.Join(beadsDir, artifact)); !os.IsNotExist(err) {
			t.Fatalf("strict readonly created server/version artifact %s (stat error: %v)", artifact, err)
		}
	}
}

func compareReadonlyTrees(before, after readonlyTreeSnapshot) error {
	if before.Exists != after.Exists {
		return fmt.Errorf("snapshot existence changed: before=%v after=%v", before.Exists, after.Exists)
	}
	for path, want := range before.Entries {
		got, ok := after.Entries[path]
		if !ok {
			return fmt.Errorf("entry removed: %s", path)
		}
		if got != want {
			return fmt.Errorf("entry changed: %s before=%+v after=%+v", path, want, got)
		}
	}
	emptySHA := fmt.Sprintf("%x", sha256.Sum256(nil))
	for path, got := range after.Entries {
		if _, ok := before.Entries[path]; ok {
			continue
		}
		if path != "dolt.gate.lock" {
			return fmt.Errorf("unexpected added entry: %s", path)
		}
		if got.Mode != 0o600 {
			return fmt.Errorf("added %s has mode %v, want regular file mode 0600", path, got.Mode)
		}
		if got.SHA256 != emptySHA {
			return fmt.Errorf("added %s has SHA-256 %s, want empty content %s", path, got.SHA256, emptySHA)
		}
	}
	return nil
}

func TestCompareReadonlyTrees(t *testing.T) {
	t.Parallel()
	emptySHA := fmt.Sprintf("%x", sha256.Sum256(nil))
	base := readonlyTreeSnapshot{Exists: true, Entries: map[string]readonlyTreeEntry{
		"config.yaml": {Mode: 0o644, SHA256: "seed"},
	}}
	with := func(s readonlyTreeSnapshot, add, remove string, entry readonlyTreeEntry) readonlyTreeSnapshot {
		entries := maps.Clone(s.Entries)
		delete(entries, remove)
		if add != "" {
			entries[add] = entry
		}
		return readonlyTreeSnapshot{Exists: s.Exists, Entries: entries}
	}
	gate := readonlyTreeEntry{Mode: 0o600, SHA256: emptySHA}
	tests := []struct {
		name    string
		after   readonlyTreeSnapshot
		wantErr bool
	}{
		{name: "equal snapshots pass", after: base},
		{name: "empty 0600 gate file passes", after: with(base, "dolt.gate.lock", "", gate)},
		{name: "gate file with content fails", after: with(base, "dolt.gate.lock", "", readonlyTreeEntry{Mode: 0o600, SHA256: "content"}), wantErr: true},
		{name: "gate file with another mode fails", after: with(base, "dolt.gate.lock", "", readonlyTreeEntry{Mode: 0o644, SHA256: emptySHA}), wantErr: true},
		{name: "second new entry fails", after: with(with(base, "dolt.gate.lock", "", gate), "extra", "", gate), wantErr: true},
		{name: "removed entry fails", after: with(base, "", "config.yaml", readonlyTreeEntry{}), wantErr: true},
		{name: "changed entry fails", after: with(base, "config.yaml", "config.yaml", readonlyTreeEntry{Mode: 0o644, SHA256: "changed"}), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := compareReadonlyTrees(base, tc.after)
			if (err != nil) != tc.wantErr {
				t.Fatalf("compareReadonlyTrees() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
