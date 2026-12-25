//go:build cgo && integration
// +build cgo,integration

package fixtures

import (
	"context"
	"testing"

	"github.com/steveyegge/beads/internal/storage/dolt"
	"github.com/steveyegge/beads/internal/testutil"
	"github.com/steveyegge/beads/internal/types"
)

func TestLargeDolt(t *testing.T) {
	testutil.RequireDoltContainer(t)
	store, err := dolt.New(context.Background(), &dolt.Config{Path: t.TempDir(), CreateIfMissing: true})
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}
	defer store.Close()

	ctx := context.Background()

	// Initialize database with prefix
	if err := store.SetConfig(ctx, "issue_prefix", "bd-"); err != nil {
		t.Fatalf("Failed to set issue_prefix: %v", err)
	}

	cfg := smallConfig(DefaultLargeConfig())
	if err := generateIssuesWithConfig(ctx, store, cfg); err != nil {
		t.Fatalf("generateIssuesWithConfig failed: %v", err)
	}

	// Verify issue count
	allIssues, err := store.SearchIssues(ctx, "", types.IssueFilter{})
	if err != nil {
		t.Fatalf("Failed to search issues: %v", err)
	}

	if len(allIssues) != cfg.TotalIssues {
		t.Errorf("Expected %d issues, got %d", cfg.TotalIssues, len(allIssues))
	}

	// Verify we have epics, features, and tasks
	var epics, features, tasks int
	for _, issue := range allIssues {
		switch issue.IssueType {
		case types.TypeEpic:
			epics++
		case types.TypeFeature:
			features++
		case types.TypeTask:
			tasks++
		}
	}

	if epics == 0 || features == 0 || tasks == 0 {
		t.Errorf("Missing issue types: epics=%d, features=%d, tasks=%d", epics, features, tasks)
	}

	t.Logf("Created %d epics, %d features, %d tasks", epics, features, tasks)
}

func TestXLargeDolt(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping XLarge test in short mode")
	}
	testutil.RequireDoltContainer(t)

	store, err := dolt.New(context.Background(), &dolt.Config{Path: t.TempDir(), CreateIfMissing: true})
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}
	defer store.Close()

	ctx := context.Background()

	// Initialize database with prefix
	if err := store.SetConfig(ctx, "issue_prefix", "bd-"); err != nil {
		t.Fatalf("Failed to set issue_prefix: %v", err)
	}

	cfg := smallConfig(DefaultXLargeConfig())
	if err := generateIssuesWithConfig(ctx, store, cfg); err != nil {
		t.Fatalf("generateIssuesWithConfig failed: %v", err)
	}

	// Verify issue count
	allIssues, err := store.SearchIssues(ctx, "", types.IssueFilter{})
	if err != nil {
		t.Fatalf("Failed to search issues: %v", err)
	}

	if len(allIssues) != cfg.TotalIssues {
		t.Errorf("Expected %d issues, got %d", cfg.TotalIssues, len(allIssues))
	}
}

func TestLargeFromJSONL(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping JSONL test in short mode")
	}
	testutil.RequireDoltContainer(t)

	store, err := dolt.New(context.Background(), &dolt.Config{Path: t.TempDir(), CreateIfMissing: true})
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}
	defer store.Close()

	ctx := context.Background()

	// Initialize database with prefix
	if err := store.SetConfig(ctx, "issue_prefix", "bd-"); err != nil {
		t.Fatalf("Failed to set issue_prefix: %v", err)
	}

	tempDir := t.TempDir()

	cfg := smallConfig(DefaultLargeConfig())
	cfg.RandSeed = 44 // different seed for JSONL path, as in LargeFromJSONL
	if err := generateFromJSONL(ctx, store, tempDir, cfg); err != nil {
		t.Fatalf("generateFromJSONL failed: %v", err)
	}

	// Verify issue count
	allIssues, err := store.SearchIssues(ctx, "", types.IssueFilter{})
	if err != nil {
		t.Fatalf("Failed to search issues: %v", err)
	}

	if len(allIssues) != cfg.TotalIssues {
		t.Errorf("Expected %d issues, got %d", cfg.TotalIssues, len(allIssues))
	}
}

// fixtureTestIssues spans two chunks (fixtureChunkSize is 500).
const fixtureTestIssues = 600

// smallConfig returns cfg cut to fixtureTestIssues issues, keeping its seed.
func smallConfig(cfg DataConfig) DataConfig {
	cfg.TotalIssues = fixtureTestIssues
	return cfg
}

// TestDefaultFixtureSizes pins the default sizes the generator tests no longer write.
func TestDefaultFixtureSizes(t *testing.T) {
	t.Parallel()
	if got := DefaultLargeConfig().TotalIssues; got != 10000 {
		t.Errorf("DefaultLargeConfig TotalIssues = %d, want 10000", got)
	}
	if got := DefaultXLargeConfig().TotalIssues; got != 20000 {
		t.Errorf("DefaultXLargeConfig TotalIssues = %d, want 20000", got)
	}
}

// TestFixtureTestSpansChunks fails if the generator tests stop spanning more than one chunk.
func TestFixtureTestSpansChunks(t *testing.T) {
	t.Parallel()
	ranges, err := planChunks(fixtureTestIssues, fixtureChunkSize)
	if err != nil {
		t.Fatalf("planChunks failed: %v", err)
	}
	if len(ranges) < 2 {
		t.Errorf("%d issues fit in %d chunk(s), want more than one", fixtureTestIssues, len(ranges))
	}
}
