//go:build integration

package scripts_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestPostLandHeadScript runs the head job's script as the runner does, with
// git replaced by a shell function, and reads what it wrote to the job output.
func TestPostLandHeadScript(t *testing.T) {
	const own = "1111111111111111111111111111111111111111"
	const newer = "2222222222222222222222222222222222222222"
	script := postLandHeadStepScript(postLandField(postLandField(
		readWorkflowFile(t, postLandIntegrationPath).root, "jobs"), postLandHeadJobKey))

	for _, tc := range []struct {
		name string
		git  string
		want string
	}{
		{"main is this commit", `printf '%s\trefs/heads/main\n' ` + own, ""},
		{"main moved on", `printf '%s\trefs/heads/main\n' ` + newer, "superseded=true\n"},
		{"lookup fails", `printf '%s\trefs/heads/main\n' ` + newer + `; return 1`, ""},
		{"lookup finds nothing", `return 0`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			output := filepath.Join(t.TempDir(), "output")
			cmd := exec.CommandContext(t.Context(), "bash", "--noprofile", "--norc", "-e", "-o", "pipefail",
				"-c", "git() { "+tc.git+"; }\n"+script)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GITHUB_SHA=" + own, "GITHUB_OUTPUT=" + output}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("head script: %v\n%s", err, out)
			}
			got, err := os.ReadFile(output)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("read job output: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("job output = %q, want %q", got, tc.want)
			}
		})
	}
}
