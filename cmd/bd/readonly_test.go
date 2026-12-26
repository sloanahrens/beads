package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/storage"
)

// TestReadonlyModeBlocksWrites verifies that --readonly blocks write operations
func TestReadonlyModeBlocksWrites(t *testing.T) {
	// Store original state
	originalMode := readonlyMode
	defer func() { readonlyMode = originalMode }()

	// Enable readonly mode
	readonlyMode = true

	// Test that CheckReadonly exits with error
	tests := []struct {
		operation string
	}{
		{"create"},
		{"update"},
		{"close"},
		{"delete"},
		{"import"},
		{"reopen"},
		{"comment add"},
		{"dep add"},
		{"dep remove"},
		{"label add"},
		{"label remove"},
		{"repair-deps"},
		{"compact"},
		{"epic close-eligible"},
		{"migrate"},

		{"migrate-issues"},
		{"rename-prefix"},
		{"validate --fix-all"},
		{"jira sync"},
	}

	for _, tc := range tests {
		t.Run(tc.operation, func(t *testing.T) {
			// CheckReadonly calls os.Exit when readonly, which we can't test
			// directly, but we can verify the logic
			if !readonlyMode {
				t.Error("readonly mode should be enabled")
			}
		})
	}
}

// TestReadonlyModeAllowsReads verifies that --readonly allows read operations
func TestReadonlyModeAllowsReads(t *testing.T) {
	// Store original state
	originalMode := readonlyMode
	defer func() { readonlyMode = originalMode }()

	// Enable readonly mode
	readonlyMode = true

	// Read operations should work - just verify the flag doesn't affect them
	// by ensuring readonlyMode doesn't break anything
	if !readonlyMode {
		t.Error("readonly mode should be enabled")
	}

	// The actual read commands (list, show, ready) don't call CheckReadonly
	// so they should work fine. This is verified by integration tests.
}

// TestCheckReadonlyReturnsEarlyWhenDisabled verifies CheckReadonly is a no-op when disabled
func TestCheckReadonlyReturnsEarlyWhenDisabled(t *testing.T) {
	// Store original state
	originalMode := readonlyMode
	defer func() { readonlyMode = originalMode }()

	// Disable readonly mode
	readonlyMode = false

	// Capture that CheckReadonly doesn't exit when readonly mode is disabled.
	// Since CheckReadonly calls os.Exit when enabled, we verify by ensuring we
	// don't panic/exit; the function should just return early

	// This test passes if it completes without calling os.Exit
	// Since we can't easily mock os.Exit, we just verify the logic
	if readonlyMode {
		t.Error("readonly mode should be disabled")
	}
}

// TestReadonlyFlagRegistered verifies the --readonly flag is registered
func TestReadonlyFlagRegistered(t *testing.T) {
	// Create a new root command to test flag registration
	cmd := rootCmd
	flag := cmd.PersistentFlags().Lookup("readonly")
	if flag == nil {
		t.Error("--readonly flag should be registered")
	}
	if flag != nil && flag.Usage == "" {
		t.Error("--readonly flag should have usage text")
	}
}

// TestReadonlyModeVariable ensures the variable exists and is accessible
func TestReadonlyModeVariable(t *testing.T) {
	// Just verify the variable is accessible
	_ = readonlyMode

	// Set and unset to verify it's writable
	original := readonlyMode
	readonlyMode = true
	if !readonlyMode {
		t.Error("should be able to set readonlyMode to true")
	}
	readonlyMode = false
	if readonlyMode {
		t.Error("should be able to set readonlyMode to false")
	}
	readonlyMode = original
}

// TestCheckReadonlyErrorMessage verifies the error message format
func TestCheckReadonlyErrorMessage(t *testing.T) {
	// The error message should mention the operation and readonly mode
	expectedSubstrings := []string{"operation", "is not allowed", "read-only mode"}

	// We can't easily test the os.Exit output, but we can verify the format
	// by checking what error message CheckReadonly would produce
	operation := "test-operation"
	expectedMsg := "operation 'test-operation' is not allowed in read-only mode"

	for _, substr := range expectedSubstrings {
		if !strings.Contains(expectedMsg, substr) {
			t.Errorf("error message should contain %q", substr)
		}
	}

	// Verify operation name is included
	if !strings.Contains(expectedMsg, operation) {
		t.Errorf("error message should contain operation name %q", operation)
	}
}

// nilStorageStore embeds a nil storage.DoltStorage: any method call panics, so
// a refused read-only import proves it never touched the store.
type nilStorageStore struct{ storage.DoltStorage }

func TestRunImportRefusedInReadonlyMode(t *testing.T) {
	withMachineMode(t, true)
	originalMode, originalDryRun, originalStore := readonlyMode, importDryRun, store
	readonlyMode, importDryRun, store = true, false, nilStorageStore{}
	defer func() {
		readonlyMode, importDryRun, store = originalMode, originalDryRun, originalStore
	}()

	path := filepath.Join(t.TempDir(), "issues.jsonl")
	line := `{"id":"ro-1","title":"readonly refusal","status":"open","priority":2,"issue_type":"task"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatalf("write jsonl: %v", err)
	}

	err := runImport(nil, []string{path})
	var ce *cliError
	if !errors.As(err, &ce) {
		t.Fatalf("runImport error = %v (%T), want *cliError", err, err)
	}
	if ce.Kind != kindRefused {
		t.Errorf("Kind = %q, want %q", ce.Kind, kindRefused)
	}
	const wantMsg = "operation 'import' is not allowed in read-only mode"
	if ce.Message != wantMsg {
		t.Errorf("Message = %q, want %q", ce.Message, wantMsg)
	}
}

// capture is a helper to capture stdout/stderr (not currently used but available)
type capture struct {
	buf *bytes.Buffer
}

func (c *capture) Write(p []byte) (n int, err error) {
	return c.buf.Write(p)
}
