// Package main provides the CommandContext struct that consolidates runtime state.
// This addresses the code smell of 20+ global variables in main.go by grouping
// related state into a single struct for better testability and clearer ownership.
package main

import (
	"context"
	"os"
	"time"

	"github.com/steveyegge/beads/internal/hooks"
	"github.com/steveyegge/beads/internal/storage"
)

// CommandContext holds all runtime state for command execution.
// This consolidates the previously scattered global variables for:
// - Better testability (can inject mock contexts)
// - Clearer state ownership (all state in one place)
// - Reduced global count (20+ globals → 1 context)
// - Thread safety (mutexes grouped with the data they protect)
type CommandContext struct {
	// Configuration (derived from flags and config)
	DBPath       string
	Actor        string
	JSONOutput   bool
	SandboxMode  bool
	ReadonlyMode bool
	LockTimeout  time.Duration
	Verbose      bool
	Quiet        bool

	ServerMode bool

	// Runtime state
	Store      storage.DoltStorage
	RootCtx    context.Context
	RootCancel context.CancelFunc
	HookRunner *hooks.Runner

	// Version tracking
	VersionUpgradeDetected bool
	PreviousVersion        string
	UpgradeAcknowledged    bool

	// Profiling
	ProfileFile *os.File
	TraceFile   *os.File
}

// cmdCtx is the global CommandContext instance.
// Commands access state through this single point instead of scattered globals.
var cmdCtx *CommandContext

// testModeUseGlobals when true forces accessor functions to use legacy globals.
// This ensures backward compatibility with tests that manipulate globals directly.
var testModeUseGlobals bool

// initCommandContext creates and initializes a new CommandContext.
// Called from PersistentPreRun to set up runtime state.
func initCommandContext() {
	cmdCtx = &CommandContext{}
}

// resetCommandContext clears the CommandContext for testing.
// This ensures tests that manipulate globals directly work correctly.
// Only call this in tests, never in production code.
func resetCommandContext() {
	cmdCtx = nil
}

// enableTestModeGlobals forces accessor functions to use legacy globals.
// This ensures backward compatibility with tests that manipulate globals directly.
func enableTestModeGlobals() {
	testModeUseGlobals = true
	cmdCtx = nil
}

// shouldUseGlobals returns true if accessor functions should use globals.
func shouldUseGlobals() bool {
	return testModeUseGlobals || cmdCtx == nil
}

// The following accessor functions provide backward-compatible access
// to the CommandContext fields. Commands can use these during the
// migration period, and they can be gradually replaced with direct
// cmdCtx access as files are updated.

// getStore returns the current storage backend.
// This is the primary way commands should access storage.
func getStore() storage.DoltStorage {
	if shouldUseGlobals() {
		return store // fallback to legacy global during transition
	}
	return cmdCtx.Store
}

// setStore updates the storage backend in the CommandContext.
func setStore(s storage.DoltStorage) {
	if cmdCtx != nil {
		cmdCtx.Store = s
	}
	store = s // keep legacy global in sync during transition
}

// getActor returns the current actor name for audit trail.
func getActor() string {
	if shouldUseGlobals() {
		return actor
	}
	return cmdCtx.Actor
}

// isJSONOutput returns true if JSON output mode is enabled.
func isJSONOutput() bool {
	if shouldUseGlobals() {
		return jsonOutput
	}
	return cmdCtx.JSONOutput
}

// setDBPath updates the database path.
func setDBPath(p string) {
	if cmdCtx != nil {
		cmdCtx.DBPath = p
	}
	dbPath = p
}

// getRootContext returns the signal-aware root context.
// Returns context.Background() if the root context is nil (e.g., before CLI initialization).
func getRootContext() context.Context {
	var ctx context.Context
	if shouldUseGlobals() {
		ctx = rootCtx
	} else {
		ctx = cmdCtx.RootCtx
	}
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// setRootContext updates the root context and cancel function.
func setRootContext(ctx context.Context, cancel context.CancelFunc) {
	if cmdCtx != nil {
		cmdCtx.RootCtx = ctx
		cmdCtx.RootCancel = cancel
	}
	rootCtx = ctx
	rootCancel = cancel
}

// lockStore acquires the store mutex for thread-safe access.
func lockStore() {
	storeMutex.Lock()
}

// unlockStore releases the store mutex.
func unlockStore() {
	storeMutex.Unlock()
}

// isStoreActive returns true if the store is currently available.
func isStoreActive() bool {
	return storeActive
}

// setStoreActive updates the store active flag.
func setStoreActive(active bool) {
	storeActive = active
}

// isQuiet returns true if quiet mode is enabled.
func isQuiet() bool {
	if shouldUseGlobals() {
		return quietFlag
	}
	return cmdCtx.Quiet
}

// isSandboxMode returns true if sandbox mode is enabled.
func isSandboxMode() bool {
	if shouldUseGlobals() {
		return sandboxMode
	}
	return cmdCtx.SandboxMode
}

// syncCommandContext copies all legacy global values to the CommandContext.
// This is called after initialization is complete to ensure cmdCtx has all values.
func syncCommandContext() {
	if shouldUseGlobals() {
		return
	}

	// Configuration
	cmdCtx.DBPath = dbPath
	cmdCtx.Actor = actor
	cmdCtx.JSONOutput = jsonOutput
	cmdCtx.SandboxMode = sandboxMode
	cmdCtx.ReadonlyMode = readonlyMode
	cmdCtx.LockTimeout = lockTimeout
	cmdCtx.Verbose = verboseFlag
	cmdCtx.Quiet = quietFlag

	// Storage mode
	cmdCtx.ServerMode = serverMode

	// Runtime state
	cmdCtx.Store = store
	cmdCtx.RootCtx = rootCtx
	cmdCtx.RootCancel = rootCancel
	cmdCtx.HookRunner = hookRunner

	// Version tracking
	cmdCtx.VersionUpgradeDetected = versionUpgradeDetected
	cmdCtx.PreviousVersion = previousVersion
	cmdCtx.UpgradeAcknowledged = upgradeAcknowledged

	// Profiling
	cmdCtx.ProfileFile = profileFile
	cmdCtx.TraceFile = traceFile
}
