//go:build cgo

package main

import (
	"fmt"
	"strings"
	"testing"
)

// recordingTB records Skipf and Fatalf instead of acting on them; the rest is the real test's.
type recordingTB struct {
	testing.TB
	skipped, fataled []string
}

func (r *recordingTB) Skipf(f string, a ...any)  { r.skipped = append(r.skipped, fmt.Sprintf(f, a...)) }
func (r *recordingTB) Fatalf(f string, a ...any) { r.fataled = append(r.fataled, fmt.Sprintf(f, a...)) }

func TestServerPortGate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name               string
		port               int
		integration        bool
		wantFail, wantSkip bool
	}{
		{"no port in integration tier fails", 0, true, true, false},
		{"no port outside integration tier skips", 0, false, false, true},
		{"port in integration tier does neither", 5432, true, false, false},
		{"port outside integration tier does neither", 5432, false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recordingTB{TB: t}
			requireServerPort(rec, tt.port, tt.integration)
			if got := len(rec.fataled) > 0; got != tt.wantFail {
				t.Errorf("Fatalf called = %v (%q), want %v", got, rec.fataled, tt.wantFail)
			}
			if got := len(rec.skipped) > 0; got != tt.wantSkip {
				t.Errorf("Skipf called = %v (%q), want %v", got, rec.skipped, tt.wantSkip)
			}
			if tt.wantFail && !strings.Contains(strings.Join(rec.fataled, "\n"), "no shared Dolt test server") {
				t.Errorf("failure does not name the cause: %q", rec.fataled)
			}
		})
	}
}
