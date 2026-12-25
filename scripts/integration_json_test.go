package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const integrationJSONFakeGo = `#!/usr/bin/env bash
case "${1:-}" in
	env) echo ;; build) ;;
	test) printf '%s\n' "$*" >>"$INTEGRATION_JSON_LOG" ;;
	*) echo "fake go: unsupported command: $*" >&2; exit 90 ;;
esac
`

// TestIntegrationTierEmitsJSON pins make test-integration's go test -json (be-1k6r).
func TestIntegrationTierEmitsJSON(t *testing.T) {
	t.Parallel()
	if readRepoFile(t, "../Makefile") == "" || readRepoFile(t, "test.sh") == "" {
		t.Fatal("Makefile and scripts/test.sh must not be empty")
	}
	repo := sourceRepoRoot(t)
	for _, tc := range []struct {
		name     string
		args     []string
		wantJSON bool
	}{
		{"integration tier", []string{"make", "--no-print-directory", "test-integration"}, true},
		{"unit tier", []string{"bash", "scripts/test.sh", "./cmd/bd"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "go"), []byte(integrationJSONFakeGo), 0o755); err != nil {
				t.Fatalf("write fake go: %v", err)
			}
			logPath := filepath.Join(root, "go-test-args")
			cmd := exec.Command(tc.args[0], tc.args[1:]...)
			cmd.Dir = repo
			cmd.Env = []string{
				"PATH=" + root + ":/usr/bin:/bin", "HOME=" + root, "LC_ALL=C", "BASH_ENV=", "ENV=",
				"BEADS_TEST_ENV_ACTIVE=1", "BEADS_TEST_ENV_ROOT=" + filepath.Join(root, "env"), "INTEGRATION_JSON_LOG=" + logPath,
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %v\n%s", tc.args, err, out)
			}
			args, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatalf("read fake go test args: %v", err)
			}
			got := strings.Contains(" "+strings.Join(strings.Fields(string(args)), " ")+" ", " -json ")
			if got != tc.wantJSON {
				t.Fatalf("%v go test args %q: -json = %v, want %v", tc.args, args, got, tc.wantJSON)
			}
		})
	}
}
