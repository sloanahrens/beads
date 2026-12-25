package main

import (
	"os"
	"testing"
)

// workspaceEnvVars are the variables that point bd at a workspace or database
// other than the one in the working directory.
var workspaceEnvVars = []string{"BEADS_DIR", "BEADS_DB", "BD_DB"}

// isolateInitCommand unsets the workspace variables for the current test and
// restores them at cleanup. rootCmd's pre-run sets BEADS_DIR and never
// restores it, so an in-process init test must call this first: otherwise it
// inherits the value an earlier test left in the process. A test that sets
// BEADS_DIR on purpose sets it after this call.
//
// Cobra keeps flag values across rootCmd.Execute calls, so cleanup also puts
// every flag in the command tree back to its default. Without that, a test
// that sets --contributor leaves it set for the init tests that run after it.
func isolateInitCommand(t *testing.T) {
	t.Helper()
	for _, key := range workspaceEnvVars {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	t.Cleanup(func() {
		if err := resetCommandTreeFlags(rootCmd); err != nil {
			t.Errorf("reset command flags: %v", err)
		}
	})
}

// TestIsolateInitCommandRestoresWorkspaceEnv checks that a subtest that
// changes the workspace variables leaves them as they were before it. It goes
// red if isolateInitCommand stops restoring them.
func TestIsolateInitCommandRestoresWorkspaceEnv(t *testing.T) {
	t.Setenv("BEADS_DIR", "/before/.beads")
	t.Setenv("BEADS_DB", "/before/db")
	os.Unsetenv("BD_DB")

	t.Run("subtest changes the workspace variables", func(t *testing.T) {
		isolateInitCommand(t)
		for _, key := range workspaceEnvVars {
			if v, ok := os.LookupEnv(key); ok {
				t.Fatalf("%s = %q after isolateInitCommand, want unset", key, v)
			}
		}
		os.Setenv("BEADS_DIR", "x")
		os.Setenv("BEADS_DB", "x")
		os.Setenv("BD_DB", "x")
	})

	if got := os.Getenv("BEADS_DIR"); got != "/before/.beads" {
		t.Errorf("BEADS_DIR after the subtest = %q, want %q", got, "/before/.beads")
	}
	if got := os.Getenv("BEADS_DB"); got != "/before/db" {
		t.Errorf("BEADS_DB after the subtest = %q, want %q", got, "/before/db")
	}
	if v, ok := os.LookupEnv("BD_DB"); ok {
		t.Errorf("BD_DB after the subtest = %q, want it still unset", v)
	}
}

// TestIsolateInitCommandResetsInitFlags checks that a subtest which sets an
// initCmd flag leaves it at its default and not Changed, so the next in-process
// init run does not inherit the value. It goes red if isolateInitCommand stops
// resetting the command tree's flags at cleanup.
func TestIsolateInitCommandResetsInitFlags(t *testing.T) {
	t.Run("subtest sets the contributor flag", func(t *testing.T) {
		isolateInitCommand(t)
		if err := initCmd.Flags().Set("contributor", "true"); err != nil {
			t.Fatalf("set --contributor: %v", err)
		}
	})

	flag := initCmd.Flags().Lookup("contributor")
	if flag == nil {
		t.Fatal("initCmd has no --contributor flag")
	}
	if got := flag.Value.String(); got != flag.DefValue {
		t.Errorf("--contributor after the subtest = %q, want default %q", got, flag.DefValue)
	}
	if flag.Changed {
		t.Error("--contributor still marked Changed after the subtest")
	}
}
