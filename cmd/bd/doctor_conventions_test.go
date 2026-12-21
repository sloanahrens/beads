package main

import (
	"strings"
	"testing"

	"github.com/steveyegge/beads/cmd/bd/doctor"
)

func TestConventionsLint_NoStore(t *testing.T) {
	// Save and restore global store
	origStore := store
	store = nil
	defer func() { store = origStore }()

	checks, err := runConventionsLint()
	if err != nil {
		t.Fatalf("runConventionsLint: unexpected error: %v", err)
	}
	if len(checks) != 1 {
		t.Fatalf("expected 1 check, got %d", len(checks))
	}
	if checks[0].Status != statusWarning {
		t.Errorf("expected warning status, got %s", checks[0].Status)
	}
	if checks[0].Name != "conventions.lint" {
		t.Errorf("expected name conventions.lint, got %s", checks[0].Name)
	}
}

func TestConventionsStale_NoStore(t *testing.T) {
	origStore := store
	store = nil
	defer func() { store = origStore }()

	checks := runConventionsStale()
	if len(checks) != 1 {
		t.Fatalf("expected 1 check, got %d", len(checks))
	}
	if checks[0].Status != statusWarning {
		t.Errorf("expected warning status, got %s", checks[0].Status)
	}
	if checks[0].Name != "conventions.stale" {
		t.Errorf("expected name conventions.stale, got %s", checks[0].Name)
	}
}

func TestConventionsOrphans_NoGit(t *testing.T) {
	// In a temp dir with no git history, orphan check should succeed gracefully
	checks := runConventionsOrphans(t.TempDir())
	if len(checks) != 1 {
		t.Fatalf("expected 1 check, got %d", len(checks))
	}
	// Should be OK (skipped) since there's no git repo
	if checks[0].Name != "conventions.orphans" {
		t.Errorf("expected name conventions.orphans, got %s", checks[0].Name)
	}
}

// TestConventionsAndDoctorFixOmitDeletedVerbs pins each fix hint this package
// prints to verbs bd still registers; prune, orphans, stale, lint, duplicates,
// conflicts and recompute-blocked were deleted.
func TestConventionsAndDoctorFixOmitDeletedVerbs(t *testing.T) {
	deleted := []string{"prune", "orphans", "stale", "lint", "duplicates", "conflicts", "recompute-blocked"}
	hints := map[string]string{
		"conventions lint fix":           conventionsLintFix,
		"conventions stale fix":          conventionsStaleFix,
		"conventions orphans fix":        conventionsOrphansFix,
		"closed issues remedy":           doctor.ClosedIssuesRemedy,
		"duplicates fix":                 doctor.DuplicatesFixHint,
		"server storage conflict remedy": serverStorageConflictRemedy,
	}
	for name, hint := range hints {
		for _, verb := range deleted {
			if strings.Contains(hint, "bd "+verb) {
				t.Errorf("%s names deleted verb 'bd %s': %q", name, verb, hint)
			}
		}
	}
}
