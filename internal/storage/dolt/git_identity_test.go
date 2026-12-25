package dolt

import (
	"os"
	"os/exec"
	"testing"
)

// setTestGitIdentity configures a repo-local identity in dir so commits in a
// seed repo never depend on the runner's global git config.
func setTestGitIdentity(t *testing.T, dir string) {
	t.Helper()
	for _, kv := range [][2]string{
		{"user.email", "test@example.com"},
		{"user.name", "test"},
	} {
		cmd := exec.Command("git", "-C", dir, "config", "--local", kv[0], kv[1])
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git config --local %s failed in %s: %v\nOutput: %s", kv[0], dir, err, out)
		}
	}
}

// TestGitIdentity proves setTestGitIdentity alone lets a commit succeed with
// no global or system git config and no author/committer env.
func TestGitIdentity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
	}
	gitRun := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\nOutput: %s", args, err, out)
		}
	}
	gitRun("init", "-b", "main")
	setTestGitIdentity(t, dir)
	gitRun("commit", "--allow-empty", "-m", "init")
}
