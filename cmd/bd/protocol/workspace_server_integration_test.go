//go:build integration

package protocol

import (
	"strconv"
	"testing"
)

// TestWorkspaceServerIsOwn pins that newWorkspace and initWorkspacePort each
// start a Dolt server of their own, distinct from the package's testDoltPort
// and from one another.
func TestWorkspaceServerIsOwn(t *testing.T) {
	t.Parallel()
	a, b := newWorkspace(t), newWorkspace(t)
	pkg := strconv.Itoa(testDoltPort)
	ports := []string{a.doltPort, b.doltPort, initWorkspacePort(t)}
	if ports[0] == "" || ports[1] == "" || ports[2] == "" ||
		ports[0] == pkg || ports[1] == pkg || ports[2] == pkg ||
		ports[0] == ports[1] || ports[0] == ports[2] || ports[1] == ports[2] {
		t.Fatalf("workspace ports = %v (package %s): want distinct non-empty ports, none the package's", ports, pkg)
	}
	for _, w := range []*workspace{a, b} {
		if got := doltPortsInEnv(w.env()); len(got) != 1 || got[0] != w.doltPort {
			t.Fatalf("env BEADS_DOLT_PORT = %v, want [%q]", got, w.doltPort)
		}
	}
}
