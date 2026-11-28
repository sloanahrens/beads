package dolt

import (
	"net"
	"strconv"
	"testing"
	"time"
)

// The recovery probe dials like the first dial: the guest OS retransmits a
// dropped SYN after 1s, so a shorter budget could never observe it. These rows
// swap the package dialer, so they are not parallel.

// stubProbeDial swaps the package dialer for one probe, returning conn/dialErr
// and recording every call it receives.
func stubProbeDial(t *testing.T, conn net.Conn, dialErr error) *[]firstDialCall {
	t.Helper()
	orig := serverDial
	t.Cleanup(func() { serverDial = orig })
	var calls []firstDialCall
	serverDial = func(network, address string, timeout time.Duration) (net.Conn, error) {
		calls = append(calls, firstDialCall{network: network, address: address, timeout: timeout})
		return conn, dialErr
	}
	return &calls
}

// assertProbeDial checks the one tcp dial to addr used the first dial's timeout.
func assertProbeDial(t *testing.T, calls []firstDialCall, addr string) {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("dial calls = %d, want 1: %+v", len(calls), calls)
	}
	call := calls[0]
	if call.network != "tcp" || call.address != addr {
		t.Errorf("dial = %s %s, want tcp %s", call.network, call.address, addr)
	}
	if call.timeout != serverFirstDialTimeout {
		t.Errorf("dial timeout = %v, want serverFirstDialTimeout (%v)", call.timeout, serverFirstDialTimeout)
	}
}

// closeRecorder records whether the probe closed the connection it dialed.
type closeRecorder struct {
	net.Conn
	closed bool
}

func (c *closeRecorder) Close() error {
	c.closed = true
	return c.Conn.Close()
}

func TestBreakerProbeDial(t *testing.T) {
	const port = 3307
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	t.Run("dial fails", func(t *testing.T) {
		cb := newTestCircuitBreakerOnPort(t, port)
		calls := stubProbeDial(t, nil, errFirstDialRefused)

		if cb.probe() {
			t.Fatal("probe returned true for a failed dial")
		}
		assertProbeDial(t, *calls, addr)
	})

	t.Run("dial succeeds", func(t *testing.T) {
		cb := newTestCircuitBreakerOnPort(t, port)
		peer, inner := net.Pipe()
		defer peer.Close() //nolint:errcheck // test cleanup
		conn := &closeRecorder{Conn: inner}
		calls := stubProbeDial(t, conn, nil)

		if !cb.probe() {
			t.Fatal("probe returned false for a successful dial")
		}
		assertProbeDial(t, *calls, addr)
		if !conn.closed {
			t.Fatal("probe did not close the connection it dialed")
		}
	})
}
