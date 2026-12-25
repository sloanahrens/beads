package doltserver

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestServerState_RecordWritesPortBeforePID pins the write order: the port
// file first, so IsRunning never sees a live PID without its port.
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

// TestServerState_RecordStopsOnWriteError checks each failed write is returned
// under its label and stops the sequence.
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

// TestServerState_WriteStateFileReplacesContent checks the production writer
// replaces a state file whole, leaving no stale tail from a longer value.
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
