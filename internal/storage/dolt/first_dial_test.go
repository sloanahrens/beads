package dolt

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The fail-fast dial before the MySQL handshake is bounded by
// serverFirstDialTimeout, not a reachability probe's budget: the guest OS
// retransmits a dropped SYN after 1s, so a dial that gives up sooner can never
// observe it (the VM-to-host forwarder drops SYNs beyond roughly 12
// simultaneous handshakes). These tests drive newServerMode through a stubbed
// serverDial, so they touch no network and need no live Dolt server.

// Sentinel errors the stub returns, so each row can prove the returned error
// wraps the dial failure. The timeout one is a real net.Error.
var (
	errFirstDialRefused = errors.New("dial tcp: connect: connection refused")
	errFirstDialTimeout = &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
)

type firstDialCall struct {
	network string
	address string
	timeout time.Duration
}

// stubServerDial replaces the package dialer for one test and records every
// call it receives.
func stubServerDial(t *testing.T, dialErr error) *[]firstDialCall {
	t.Helper()
	orig := serverDial
	t.Cleanup(func() { serverDial = orig })
	var calls []firstDialCall
	serverDial = func(network, address string, timeout time.Duration) (net.Conn, error) {
		calls = append(calls, firstDialCall{network: network, address: address, timeout: timeout})
		return nil, dialErr
	}
	return &calls
}

// TestFirstDial_FailFast covers the fail-fast dial in newServerMode that runs
// before the MySQL protocol handshake. Every row must make two dials (the second
// with the same address and timeout), wrap the first dial's error, carry both
// dial notes on its first line, and record exactly one breaker failure.
func TestFirstDial_FailFast(t *testing.T) {
	// The suite's TestMain sets BEADS_TEST_MODE=1, which makes
	// initializeServerCircuitBreaker return nil. These rows assert the
	// breaker's failure accounting, so opt into real breaker behavior the way
	// circuit_test.go does; the circuit dir stays the suite-owned temp dir.
	t.Setenv("BEADS_TEST_MODE", "")

	const host = "127.0.0.1"
	const port = 1 // > 0 so the breaker exists; the stub means nothing is dialed
	addr := net.JoinHostPort(host, "1")

	cases := []struct {
		name    string
		dialErr error
	}{
		{name: "refused", dialErr: errFirstDialRefused},
		{name: "timed out", dialErr: errFirstDialTimeout},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database := "test_first_dial_" + strings.ReplaceAll(tc.name, " ", "_")
			// Reset so a repeated run (same suite process, same circuit dir)
			// still observes exactly one recorded failure.
			newCircuitBreaker(host, port, database).Reset()
			calls := stubServerDial(t, tc.dialErr)
			cfg := &Config{Database: database, ServerHost: host, ServerPort: port}

			_, err := newServerMode(context.Background(), cfg)
			if err == nil {
				t.Fatal("newServerMode returned nil error for an unreachable server")
			}
			if !errors.Is(err, tc.dialErr) {
				t.Fatalf("error does not wrap the dial error: %v", err)
			}
			if !strings.Contains(err.Error(), "Dolt server unreachable at "+addr) {
				t.Fatalf("error = %q, want the unreachable-server message for %s", err, addr)
			}

			wantCalls := []firstDialCall{
				{network: "tcp", address: addr, timeout: serverFirstDialTimeout},
				{network: "tcp", address: addr, timeout: serverFirstDialTimeout},
			}
			if !reflect.DeepEqual(*calls, wantCalls) {
				t.Errorf("dial calls = %+v, want the first dial and one second dial %+v", *calls, wantCalls)
			}
			if serverFirstDialTimeout <= time.Second {
				t.Errorf("serverFirstDialTimeout = %v, want more than 1s so a SYN retransmit is observable", serverFirstDialTimeout)
			}
			firstLine, _, _ := strings.Cut(err.Error(), "\n")
			if !strings.Contains(firstLine, "first dial ") || !strings.Contains(firstLine, "second dial ") {
				t.Errorf("error first line = %q, want both dial notes", firstLine)
			}

			state := newCircuitBreaker(host, port, database).readState()
			if state.Failures != 1 {
				t.Errorf("breaker failures = %d, want 1", state.Failures)
			}
		})
	}
}

// TestSecondDialNote drives secondDialNote with a stub dial that advances a
// fake clock by how long the second dial takes. The success row must close the
// connection the second dial got through.
func TestSecondDialNote(t *testing.T) {
	t.Parallel()
	const addr = "127.0.0.1:1"
	const firstTook = 2004 * time.Millisecond

	cases := []struct {
		name     string
		dialErr  error
		dialTook time.Duration
		want     string
	}{
		{name: "second dial ok", dialTook: 3 * time.Millisecond, want: " (first dial 2.004s; second dial ok in 3ms)"},
		{name: "second dial failed", dialErr: errFirstDialTimeout, dialTook: 2 * time.Second, want: " (first dial 2.004s; second dial failed after 2s: " + errFirstDialTimeout.Error() + ")"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var now time.Time
			conn := newCloseSpy()
			dial := func(network, address string, timeout time.Duration) (net.Conn, error) {
				now = now.Add(tc.dialTook)
				if tc.dialErr != nil {
					return nil, tc.dialErr
				}
				return conn, nil
			}

			if got := secondDialNote(dial, func() time.Time { return now }, addr, firstTook); got != tc.want {
				t.Errorf("note = %q, want %q", got, tc.want)
			}
			if wantClosed := tc.dialErr == nil; conn.closed != wantClosed {
				t.Errorf("connection closed = %v, want %v", conn.closed, wantClosed)
			}
		})
	}
}

// TestFirstDial_SecondDialOK: the first dial is refused and the second gets
// through. newServerMode still returns the unreachable error, its first line
// says the second dial was ok, and the connection the second dial got is closed.
func TestFirstDial_SecondDialOK(t *testing.T) {
	t.Setenv("BEADS_TEST_MODE", "")

	const host = "127.0.0.1"
	const port = 1
	database := "test_first_dial_second_ok"
	newCircuitBreaker(host, port, database).Reset()

	orig := serverDial
	t.Cleanup(func() { serverDial = orig })
	conn := newCloseSpy()
	calls := 0
	serverDial = func(network, address string, timeout time.Duration) (net.Conn, error) {
		calls++
		if calls == 1 {
			return nil, errFirstDialRefused
		}
		return conn, nil
	}

	_, err := newServerMode(context.Background(), &Config{Database: database, ServerHost: host, ServerPort: port})
	if !errors.Is(err, errFirstDialRefused) {
		t.Fatalf("error = %v, want the unreachable error wrapping the first dial's error", err)
	}
	if firstLine, _, _ := strings.Cut(err.Error(), "\n"); !strings.Contains(firstLine, "second dial ok in ") {
		t.Errorf("error first line = %q, want it to say the second dial was ok", firstLine)
	}
	if !conn.closed {
		t.Error("connection from the successful second dial was not closed")
	}
}

// TestFirstDial_UnixSocketOneDial: a unix-socket failure gets one dial and no
// second-dial note, since only TCP has a lost SYN to tell apart.
func TestFirstDial_UnixSocketOneDial(t *testing.T) {
	calls := stubServerDial(t, errFirstDialRefused)
	cfg := &Config{Database: "test_first_dial_unix", ServerSocket: filepath.Join(t.TempDir(), "dolt.sock")}

	_, err := newServerMode(context.Background(), cfg)
	if len(*calls) != 1 || (*calls)[0].network != "unix" {
		t.Errorf("dial calls = %+v, want one unix dial", *calls)
	}
	if strings.Contains(err.Error(), "second dial") {
		t.Errorf("error = %q, want no second-dial note for a unix socket", err)
	}
}

// closeSpy has a closed peer, so DrainAndCloseProbe's first read returns at once.
type closeSpy struct {
	net.Conn
	closed bool
}

func newCloseSpy() *closeSpy {
	client, server := net.Pipe()
	_ = server.Close()
	return &closeSpy{Conn: client}
}

func (c *closeSpy) Close() error {
	c.closed = true
	return c.Conn.Close()
}
