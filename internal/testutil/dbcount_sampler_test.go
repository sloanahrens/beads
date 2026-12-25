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

func TestDatabaseCountSamplerStopsWithContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- DatabaseCountSampler(ctx, func(context.Context) (int, error) {
			t.Error("count called after context canceled")
			return 0, nil
		}, make(chan time.Time), &bytes.Buffer{})
	}()
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("DatabaseCountSampler: %v", err)
	}
}

func TestDatabaseCountSamplerWriterError(t *testing.T) {
	t.Parallel()
	ticks := make(chan time.Time, 1)
	ticks <- time.Time{}
	if err := DatabaseCountSampler(t.Context(), func(context.Context) (int, error) { return 1, nil }, ticks, errWriter{}); err == nil {
		t.Fatal("DatabaseCountSampler returned nil, want writer error")
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }
