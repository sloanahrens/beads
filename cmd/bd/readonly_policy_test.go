package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/steveyegge/beads/internal/storage"
)

func TestEffectiveRootStorePolicy(t *testing.T) {
	tests := []struct {
		name             string
		command          string
		strictReadonly   bool
		wantReadOnly     bool
		wantDisableStart bool
		wantMaintenance  bool
	}{
		{
			name:            "ordinary write command",
			command:         "create",
			wantMaintenance: true,
		},
		{
			name:            "classified read keeps compatibility maintenance",
			command:         "search",
			wantReadOnly:    true,
			wantMaintenance: true,
		},
		{
			name:             "strict readonly governs unclassified command",
			command:          "create",
			strictReadonly:   true,
			wantReadOnly:     true,
			wantDisableStart: true,
			wantMaintenance:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			policy := effectiveRootStorePolicy(tc.command, tc.strictReadonly)
			if policy.readOnly != tc.wantReadOnly {
				t.Fatalf("readOnly = %v, want %v", policy.readOnly, tc.wantReadOnly)
			}
			if policy.disableAutoStart != tc.wantDisableStart {
				t.Fatalf("disableAutoStart = %v, want %v", policy.disableAutoStart, tc.wantDisableStart)
			}
			if policy.runMaintenance != tc.wantMaintenance {
				t.Fatalf("runMaintenance = %v, want %v", policy.runMaintenance, tc.wantMaintenance)
			}
		})
	}
}

type strictReadonlyPostRunStore struct {
	storage.DoltStorage
	metadataWrites int
	closeCalls     int
}

func (s *strictReadonlyPostRunStore) SetLocalMetadata(context.Context, string, string) error {
	s.metadataWrites++
	return nil
}

func (s *strictReadonlyPostRunStore) Close() error {
	s.closeCalls++
	return nil
}

type readonlyTreeEntry struct {
	Mode   fs.FileMode
	SHA256 string
}

type readonlyTreeSnapshot struct {
	Exists  bool
	Entries map[string]readonlyTreeEntry
}

func snapshotReadonlyTree(t *testing.T, root string) readonlyTreeSnapshot {
	t.Helper()
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return readonlyTreeSnapshot{}
	} else if err != nil {
		t.Fatalf("stat snapshot root %s: %v", root, err)
	}

	snapshot := readonlyTreeSnapshot{Exists: true, Entries: make(map[string]readonlyTreeEntry)}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		item := readonlyTreeEntry{Mode: info.Mode()}
		switch {
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			item.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			item.SHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(target)))
		}
		snapshot.Entries[rel] = item
		return nil
	}); err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return snapshot
}

func readonlyCanaryEnv(home, beadsDir, circuitDir string, port int) []string {
	replace := map[string]bool{
		"HOME": true, "XDG_CONFIG_HOME": true,
		"BEADS_DIR": true, "BEADS_DB": true, "BD_DB": true,
		"BEADS_DOLT_PORT": true, "BEADS_DOLT_SERVER_PORT": true, "BEADS_DOLT_AUTO_START": true,
		"BEADS_TEST_MODE": true, "BEADS_TEST_CIRCUIT_DIR": true,
		"BD_OTEL_METRICS_URL": true, "BD_OTEL_LOGS_URL": true, "BD_OTEL_STDOUT": true,
	}
	env := make([]string, 0, len(os.Environ())+16)
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if !replace[key] {
			env = append(env, value)
		}
	}
	return append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "xdg"),
		"BEADS_DIR="+beadsDir,
		"BEADS_DB=", "BD_DB=",
		"BEADS_DOLT_SERVER_PORT="+strconv.Itoa(port),
		"BEADS_DOLT_PORT="+strconv.Itoa(port),
		"BEADS_DOLT_AUTO_START=0",
		"BEADS_TEST_MODE=1",
		"BEADS_TEST_CIRCUIT_DIR="+circuitDir,
		"BD_OTEL_METRICS_URL=", "BD_OTEL_LOGS_URL=", "BD_OTEL_STDOUT=false",
		"BEADS_TEST_IGNORE_REPO_CONFIG=1",
	)
}

func TestPersistentPostRunStrictReadonlySuppressesMaintenance(t *testing.T) {
	originalStore := store
	originalReadonly := readonlyMode
	originalRootCtx := rootCtx
	originalRootCancel := rootCancel
	originalCommandSpan := commandSpan
	originalProfileFile := profileFile
	originalTraceFile := traceFile
	storeMutex.Lock()
	originalStoreActive := storeActive
	storeMutex.Unlock()
	originalDoltAutoCommit := doltAutoCommit
	originalDidWrite := commandDidWrite.Load()
	originalDidExplicitCommit := commandDidExplicitDoltCommit
	originalDidWriteTipMetadata := commandDidWriteTipMetadata
	originalTipIDsWereNil := commandTipIDsShown == nil
	originalTipIDsShown := make(map[string]struct{}, len(commandTipIDsShown))
	for id := range commandTipIDsShown {
		originalTipIDsShown[id] = struct{}{}
	}
	originalBackup := runPostRunAutoBackup
	originalExport := runPostRunAutoExport
	originalPush := runPostRunAutoPush
	t.Cleanup(func() {
		store = originalStore
		readonlyMode = originalReadonly
		rootCtx = originalRootCtx
		rootCancel = originalRootCancel
		commandSpan = originalCommandSpan
		profileFile = originalProfileFile
		traceFile = originalTraceFile
		storeMutex.Lock()
		storeActive = originalStoreActive
		storeMutex.Unlock()
		doltAutoCommit = originalDoltAutoCommit
		commandDidWrite.Store(originalDidWrite)
		commandDidExplicitDoltCommit = originalDidExplicitCommit
		commandDidWriteTipMetadata = originalDidWriteTipMetadata
		if originalTipIDsWereNil {
			commandTipIDsShown = nil
		} else {
			commandTipIDsShown = originalTipIDsShown
		}
		runPostRunAutoBackup = originalBackup
		runPostRunAutoExport = originalExport
		runPostRunAutoPush = originalPush
	})

	maintenanceCalls := 0
	runPostRunAutoBackup = func(context.Context) { maintenanceCalls++ }
	runPostRunAutoExport = func(context.Context, bool) error { maintenanceCalls++; return nil }
	runPostRunAutoPush = func(context.Context) { maintenanceCalls++ }

	fake := &strictReadonlyPostRunStore{}
	store = fake
	readonlyMode = true
	rootCtx = context.Background()
	rootCancel = nil
	commandSpan = nil
	profileFile = nil
	traceFile = nil
	commandDidWrite.Store(true)
	commandDidExplicitDoltCommit = false
	commandDidWriteTipMetadata = true
	commandTipIDsShown = map[string]struct{}{"strict-readonly": {}}
	doltAutoCommit = string(doltAutoCommitOn)

	if err := rootCmd.PersistentPostRunE(&cobra.Command{Use: "create"}, nil); err != nil {
		t.Fatalf("PersistentPostRunE: %v", err)
	}
	if maintenanceCalls != 0 {
		t.Fatalf("strict readonly ran %d automatic backup/export/push operation(s)", maintenanceCalls)
	}
	if fake.metadataWrites != 0 {
		t.Fatalf("strict readonly wrote %d tip metadata value(s)", fake.metadataWrites)
	}
	if fake.closeCalls != 1 {
		t.Fatalf("store close calls = %d, want 1", fake.closeCalls)
	}
}

func TestSweepsDefersOnRead(t *testing.T) {
	newCmd := func(name string, ready bool) *cobra.Command {
		cmd := &cobra.Command{Use: name}
		cmd.Flags().Bool("ready", false, "")
		if ready {
			_ = cmd.Flags().Set("ready", "true")
		}
		return cmd
	}
	tests := []struct {
		name    string
		cmd     *cobra.Command
		strict  bool
		preview bool
		want    bool
	}{
		{name: "bd ready", cmd: newCmd("ready", false), want: true},
		{name: "bd list --ready", cmd: newCmd("list", true), want: true},
		{name: "plain bd list stays commit-free", cmd: newCmd("list", false)},
		{name: "bd show stays commit-free", cmd: newCmd("show", false)},
		{name: "strict readonly never sweeps", cmd: newCmd("ready", false), strict: true},
		{name: "preview never sweeps", cmd: newCmd("ready", false), preview: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sweepsDefersOnRead(tc.cmd, tc.strict, tc.preview); got != tc.want {
				t.Fatalf("sweepsDefersOnRead = %v, want %v", got, tc.want)
			}
		})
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
		{name: "after does not exist fails", after: readonlyTreeSnapshot{}, wantErr: true},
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
