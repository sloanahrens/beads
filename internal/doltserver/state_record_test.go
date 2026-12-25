package doltserver

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestServerState_RecordWritesPortBeforePID pins the port-first write order.
func TestServerState_RecordWritesPortBeforePID(t *testing.T) {
	t.Parallel()
	beadsDir := t.TempDir()
	var order []string
	write := func(path string, _ []byte) error {
		order = append(order, path)
		return nil
	}
	if err := recordServer(beadsDir, 4242, 3307, write); err != nil {
		t.Fatalf("recordServer: %v", err)
	}
	if len(order) != 2 || order[0] != portPath(beadsDir) || order[1] != pidPath(beadsDir) {
		t.Fatalf("write order = %q, want [port, pid]", order)
	}
}

// TestServerState_RecordStopsOnWriteError checks a failed write is returned and stops the sequence.
func TestServerState_RecordStopsOnWriteError(t *testing.T) {
	t.Parallel()
	errDisk := errors.New("disk full")
	tests := []struct {
		name       string
		failPath   func(string) string
		wantWrites int
	}{
		{"port write fails", portPath, 1},
		{"PID write fails", pidPath, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			beadsDir := t.TempDir()
			writes := 0
			write := func(path string, _ []byte) error {
				writes++
				if path == tc.failPath(beadsDir) {
					return errDisk
				}
				return nil
			}
			if err := recordServer(beadsDir, 4242, 3307, write); !errors.Is(err, errDisk) {
				t.Fatalf("recordServer error = %v, want %v", err, errDisk)
			}
			if writes != tc.wantWrites {
				t.Fatalf("writes attempted = %d, want %d", writes, tc.wantWrites)
			}
		})
	}
}

// TestServerState_AdoptedRecordFailureKeepsServerRunning checks that when recording an
// adopted server fails after its port file is written, both state files are removed,
// the error says the server is still running, and the server is not killed (the adopted
// server is externally managed or shared, so it has no abandon path).
func TestServerState_AdoptedRecordFailureKeepsServerRunning(t *testing.T) {
	t.Parallel()
	beadsDir := t.TempDir()
	errDisk := errors.New("disk full")
	write := func(path string, data []byte) error {
		if path == pidPath(beadsDir) {
			return errDisk
		}
		return os.WriteFile(path, data, 0600)
	}
	err := recordAdoptedServer(beadsDir, 4242, 3307, write)
	if !errors.Is(err, errDisk) {
		t.Fatalf("recordAdoptedServer error = %v, want %v", err, errDisk)
	}
	if !strings.Contains(err.Error(), "still running") {
		t.Fatalf("recordAdoptedServer error = %q, want it to say the server is still running", err)
	}
	for _, p := range []string{portPath(beadsDir), pidPath(beadsDir)} {
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Fatalf("state file %s remains after failed adopted record (stat error %v)", p, statErr)
		}
	}
}

// TestServerState_WriteStateFileMode0600 checks state files are owner-only.
func TestServerState_WriteStateFileMode0600(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), PIDFileName)
	if err := writeStateFile(path, []byte("4242")); err != nil {
		t.Fatalf("writeStateFile: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("state file mode = %o, want 0600", info.Mode().Perm())
	}
}

// TestServerState_WriteStateFileReplacesContent checks no stale tail survives a rewrite.
func TestServerState_WriteStateFileReplacesContent(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), PIDFileName)
	for _, v := range []string{"123456", "7"} {
		if err := writeStateFile(path, []byte(v)); err != nil {
			t.Fatalf("writeStateFile(%q): %v", v, err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "7" {
		t.Fatalf("state file = %q, want %q", got, "7")
	}
}
