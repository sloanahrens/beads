package testutil

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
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

// cancelOnSecondErr reports a live context to the loop head and a cancelled one to the re-check after a tick.
// Done is nil (from Background), so only the tick can be chosen.
type cancelOnSecondErr struct {
	context.Context
	errs int
}

func (c *cancelOnSecondErr) Err() error {
	c.errs++
	if c.errs == 1 {
		return nil
	}
	return context.Canceled
}

func TestDatabaseCountSamplerTickAfterCancelWritesNothing(t *testing.T) {
	t.Parallel()
	ticks := make(chan time.Time, 1)
	ticks <- time.Time{}
	close(ticks)
	calls := 0
	var buf bytes.Buffer
	err := DatabaseCountSampler(&cancelOnSecondErr{Context: context.Background()}, func(context.Context) (int, error) {
		calls++
		return 1, nil
	}, ticks, &buf)
	if err != nil {
		t.Fatalf("DatabaseCountSampler: %v", err)
	}
	if calls != 0 {
		t.Errorf("count called %d times, want 0 for a tick received after cancel", calls)
	}
	if buf.Len() != 0 {
		t.Errorf("wrote %q, want nothing", buf.String())
	}
}

// The tick never comes, so the sampler can return only by seeing ctx end. synctest.Wait settles the goroutine without a timer;
// a sampler that ignores ctx is still blocked on ticks when Wait returns, so done is empty and the test fails.
func TestDatabaseCountSamplerStopsWithContext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ticks := make(chan time.Time)
		done := make(chan error, 1)
		go func() {
			done <- DatabaseCountSampler(ctx, func(context.Context) (int, error) { return 1, nil }, ticks, io.Discard)
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("DatabaseCountSampler: %v", err)
			}
		default:
			t.Fatal("DatabaseCountSampler still running after its context ended")
		}
	})
}

// A cancelled context returns at the loop head, before any tick is read.
func TestDatabaseCountSamplerCanceledContextNotCounted(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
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
