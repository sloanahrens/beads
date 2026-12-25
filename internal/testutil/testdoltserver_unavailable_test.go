//go:build !windows

package testutil

import (
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/testtier"
)

// TestIsolatedDoltUnavailableIsRequireMode pins be-6o2b: a not-ready isolated
// server fails in the integration tier and skips elsewhere. The tier is read
// from the environment, so this uses t.Setenv and cannot run in parallel.
func TestIsolatedDoltUnavailableIsRequireMode(t *testing.T) {
	for _, tier := range []string{"unit", "integration"} {
		t.Run("tier="+tier, func(t *testing.T) {
			t.Setenv(testtier.EnvVar, tier)
			rec := &recordingTB{TB: t}
			requireIsolatedDolt(rec, doltNoDocker)
			const reason = "Docker not available"
			if tier == "integration" {
				if rec.skipped != "" || !strings.Contains(rec.failed, "require-mode") || !strings.Contains(rec.failed, reason) {
					t.Fatalf("integration tier: skipped %q, failed %q; want a require-mode failure naming %q", rec.skipped, rec.failed, reason)
				}
			} else if rec.failed != "" || !strings.Contains(rec.skipped, reason) {
				t.Fatalf("unit tier: failed %q, skipped %q; want a skip naming %q", rec.failed, rec.skipped, reason)
			}
		})
	}
}
