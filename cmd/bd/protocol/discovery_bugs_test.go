package protocol

import (
	"fmt"
	"os/exec"
	"sync"
	"testing"
)

// TestProtocol_ConcurrentLabelAddKeepsEveryLabel pins BUG-5, the concurrent
// label-add race: several bd processes add distinct labels to one issue at
// once. A command may fail with an error, but every command that exits 0 must
// leave its label on the issue afterwards.
func TestProtocol_ConcurrentLabelAddKeepsEveryLabel(t *testing.T) {
	t.Parallel()
	w := newWorkspace(t)
	id := w.create("--title", "Concurrent labels", "--type", "task")

	const writers = 5
	type result struct {
		label string
		out   []byte
		err   error
	}
	results := make([]result, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			label := fmt.Sprintf("parallel-%d", i)
			cmd := exec.Command(w.bd, "label", "add", id, label)
			cmd.Dir = w.dir
			cmd.Env = w.env()
			out, err := cmd.CombinedOutput()
			results[i] = result{label: label, out: out, err: err}
		}(i)
	}
	wg.Wait()

	succeeded := 0
	var failures []string
	for _, res := range results {
		if res.err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v\n%s", res.label, res.err, res.out))
			continue
		}
		succeeded++
	}
	if succeeded == 0 {
		t.Fatalf("no concurrent label add exited 0; failures:\n%s", failures)
	}

	have := getStringSlice(w.showJSON(id), "labels")
	haveSet := make(map[string]bool, len(have))
	for _, label := range have {
		haveSet[label] = true
	}
	for _, res := range results {
		if res.err == nil && !haveSet[res.label] {
			t.Errorf("bd label add %s exited 0 but the label is missing; issue labels = %v, failed commands:\n%s",
				res.label, have, failures)
		}
	}
}

// TestProtocol_UpdateStatusClosedRespectsBlockers pins BUG-21: bd update
// --status closed must enforce the open-blocker close guard, exit non-zero,
// and leave the blocked issue open.
func TestProtocol_UpdateStatusClosedRespectsBlockers(t *testing.T) {
	t.Parallel()
	w := newWorkspace(t)
	blocked := w.create("--title", "Blocked issue", "--type", "task")
	blocker := w.create("--title", "Open blocker", "--type", "task")
	w.run("dep", "add", blocked, blocker, "--type", "blocks")

	out, _ := w.runExpectError("update", blocked, "--status", "closed")
	status, _ := w.showJSON(blocked)["status"].(string)
	if status != "open" {
		t.Errorf("status = %q after refused update --status closed, want open\n%s", status, out)
	}
}

// TestProtocol_ReparentUnderOwnChildIsRefused pins BUG-34: reparenting a parent
// under its own child would create a parent-child cycle, so bd update must
// exit non-zero and leave both issues' parent links unchanged.
func TestProtocol_ReparentUnderOwnChildIsRefused(t *testing.T) {
	t.Parallel()
	w := newWorkspace(t)
	parent := w.create("--title", "Parent", "--type", "epic")
	child := w.create("--title", "Child", "--type", "task", "--parent", parent)

	out, _ := w.runExpectError("update", parent, "--parent", child)

	parentIssue := w.showJSON(parent)
	for _, dep := range getObjectSlice(parentIssue, "dependencies") {
		if depType, _ := dep["dependency_type"].(string); depType == "parent-child" {
			t.Errorf("parent %s gained a parent-child dependency after refused reparent: %v\n%s", parent, dep, out)
		}
	}
	requireDepEdgesEqual(t, getObjectSlice(w.showJSON(child), "dependencies"),
		[]depEdge{{issueID: child, dependsOnID: parent}},
		"child parent link after refused reparent")
	if !depHasType(t, w, child, parent, "parent-child") {
		t.Errorf("child %s lost its parent-child link to %s after refused reparent", child, parent)
	}
}
