package protocol

import (
	"strings"
	"testing"
)

// TestProtocol_InputErrorMessages pins the input-validation error messages
// that the cmd/bd/testdata scripts checked: each command must exit nonzero
// and name the rejected input.
func TestProtocol_InputErrorMessages(t *testing.T) {
	t.Parallel()
	w := newWorkspace(t)
	id := w.create("Test issue")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"create without title", []string{"create"}, "title required"},
		{"delete without id", []string{"delete"}, "no issue IDs provided"},
		{"update negative estimate", []string{"update", id, "--estimate", "-5"}, "estimate must be a non-negative"},
		{"update invalid due", []string{"update", id, "--due", "not-a-date"}, "invalid --due format"},
	}
	for _, tc := range cases {
		out, code := w.runExpectError(tc.args...)
		if code == 0 {
			t.Errorf("%s: expected nonzero exit, got 0", tc.name)
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s: expected %q in output, got: %s", tc.name, tc.want, out)
		}
	}
}
