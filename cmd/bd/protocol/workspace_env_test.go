package protocol

import (
	"strconv"
	"strings"
	"testing"
)

// TestWorkspaceEnvOwnDoltPort pins that a workspace's env carries the port of
// its own Dolt server, never the package's, and stays unpinned with no server.
func TestWorkspaceEnvOwnDoltPort(t *testing.T) {
	t.Parallel()
	t.Run("own port", func(t *testing.T) {
		t.Parallel()
		// 70001 is above the TCP port range, so it can never equal testDoltPort.
		w := newWorkspaceOnServer(t, func(*testing.T) string { return "70001" })
		ports := doltPortsInEnv(w.env())
		if len(ports) != 1 || ports[0] != "70001" || ports[0] == strconv.Itoa(testDoltPort) {
			t.Fatalf("BEADS_DOLT_PORT entries = %v, want [70001], not package port %d", ports, testDoltPort)
		}
	})
	t.Run("no server", func(t *testing.T) {
		t.Parallel()
		w := newWorkspaceOnServer(t, func(*testing.T) string { return "" })
		if ports := doltPortsInEnv(w.env()); len(ports) != 0 {
			t.Fatalf("BEADS_DOLT_PORT entries = %v, want none", ports)
		}
	})
}

func doltPortsInEnv(env []string) []string {
	var ports []string
	for _, kv := range env {
		if p, ok := strings.CutPrefix(kv, "BEADS_DOLT_PORT="); ok {
			ports = append(ports, p)
		}
	}
	return ports
}
