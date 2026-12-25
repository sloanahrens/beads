package testutil

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

func TestDatabaseCountSampler(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		n    int
		err  error
		want string
	}{
		{"count line", 42, nil, "dbcount n=42\ndbcount n=42\n"},
		{"error line", 0, errors.New("boom"), "dbcount error=boom\ndbcount error=boom\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ticks := make(chan time.Time, 2)
			ticks <- time.Time{}
			ticks <- time.Time{}
			close(ticks)
			var buf bytes.Buffer
			err := DatabaseCountSampler(t.Context(), func(context.Context) (int, error) { return tc.n, tc.err }, ticks, &buf)
			if err != nil {
				t.Fatalf("DatabaseCountSampler: %v", err)
			}
			if got := buf.String(); got != tc.want {
				t.Errorf("wrote %q, want %q", got, tc.want)
			}
		})
	}
}

// Ticks are buffered and closed, so a sampler that ignores ctx drains them and returns: the test cannot hang.
func TestDatabaseCountSamplerStopsWithContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	ticks := make(chan time.Time, 3)
	for range 3 {
		ticks <- time.Time{}
	}
	close(ticks)
	calls := 0
	var buf bytes.Buffer
	err := DatabaseCountSampler(ctx, func(context.Context) (int, error) {
		calls++
		cancel()
		return 1, nil
	}, ticks, &buf)
	if err != nil {
		t.Fatalf("DatabaseCountSampler: %v", err)
	}
	if calls != 1 {
		t.Errorf("count called %d times, want 1 (the tick before cancel)", calls)
	}
	if got, want := buf.String(), "dbcount n=1\n"; got != want {
		t.Errorf("wrote %q, want %q", got, want)
	}
}

// select picks at random between a ready tick and a done ctx, so repeat: a count after cancel shows with near certainty.
func TestDatabaseCountSamplerCanceledTickNotCounted(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range 64 {
		ticks := make(chan time.Time, 1)
		ticks <- time.Time{}
		close(ticks)
		var buf bytes.Buffer
		err := DatabaseCountSampler(ctx, func(context.Context) (int, error) {
			t.Error("count called after context canceled")
			return 0, nil
		}, ticks, &buf)
		if err != nil || buf.Len() != 0 {
			t.Fatalf("DatabaseCountSampler returned %v and wrote %q, want nil and nothing", err, buf.String())
		}
	}
}

func TestDatabaseCountSamplerWriterError(t *testing.T) {
	t.Parallel()
	ticks := make(chan time.Time, 1)
	ticks <- time.Time{}
	close(ticks)
	count := func(context.Context) (int, error) { return 1, nil }
	if err := DatabaseCountSampler(t.Context(), count, ticks, errWriter{}); err == nil {
		t.Fatal("DatabaseCountSampler returned nil, want writer error")
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }
