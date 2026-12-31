package scripts_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// checkNoDeadE2ETier reports whether the dead e2e conformance tier is gone from
// the tree rooted at tree. It returns an error naming what remains: the
// test/conformance directory, a scripts/conformance.sh mention of the tier, or a
// missing scripts/conformance.sh whose contents cannot be checked.
func checkNoDeadE2ETier(tree fs.FS) error {
	if _, err := fs.Stat(tree, "test/conformance"); err == nil {
		return fmt.Errorf("test/conformance directory still exists")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("stat test/conformance: %w", err)
	}
	data, err := fs.ReadFile(tree, "scripts/conformance.sh")
	if err != nil {
		return fmt.Errorf("read scripts/conformance.sh: %w", err)
	}
	for _, needle := range []string{"Tier 2", "test/conformance"} {
		if strings.Contains(string(data), needle) {
			return fmt.Errorf("scripts/conformance.sh still mentions %q", needle)
		}
	}
	return nil
}

func TestConformanceHasNoDeadE2ETier(t *testing.T) {
	t.Parallel()
	if err := checkNoDeadE2ETier(os.DirFS(sourceRepoRoot(t))); err != nil {
		t.Fatalf("dead e2e conformance tier must stay deleted: %v", err)
	}
}

func TestCheckNoDeadE2ETier(t *testing.T) {
	t.Parallel()
	const cleanScript = "#!/usr/bin/env bash\necho tier 1\n"
	tests := []struct {
		name    string
		tree    fstest.MapFS
		wantErr string
	}{
		{
			name: "tier gone",
			tree: fstest.MapFS{"scripts/conformance.sh": {Data: []byte(cleanScript)}},
		},
		{
			name: "test/conformance directory present",
			tree: fstest.MapFS{
				"scripts/conformance.sh":       {Data: []byte(cleanScript)},
				"test/conformance/e2e_test.go": {Data: []byte("package conformance\n")},
			},
			wantErr: "test/conformance directory still exists",
		},
		{
			name:    "conformance.sh mentions Tier 2",
			tree:    fstest.MapFS{"scripts/conformance.sh": {Data: []byte(cleanScript + "echo Tier 2\n")}},
			wantErr: `scripts/conformance.sh still mentions "Tier 2"`,
		},
		{
			name:    "conformance.sh mentions test/conformance",
			tree:    fstest.MapFS{"scripts/conformance.sh": {Data: []byte(cleanScript + "# test/conformance\n")}},
			wantErr: `scripts/conformance.sh still mentions "test/conformance"`,
		},
		{
			name:    "conformance.sh missing",
			tree:    fstest.MapFS{},
			wantErr: "read scripts/conformance.sh",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := checkNoDeadE2ETier(test.tree)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("checkNoDeadE2ETier() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("checkNoDeadE2ETier() = nil, want error containing %q", test.wantErr)
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("checkNoDeadE2ETier() = %q, want error containing %q", err, test.wantErr)
			}
		})
	}
}

func TestConformanceScriptUsesExplicitTimeoutBudgets(t *testing.T) {
	run := runConformanceScript(t, 0, 0)
	if run.err != nil {
		t.Fatalf("conformance.sh failed: %v\n%s", run.err, run.output)
	}

	want := [][]string{
		{"test", "-tags", "gms_pure_go", "-v", "-timeout", "30m", "./internal/storage/dolt/", "-run", "^TestConformance$"},
	}
	if !reflect.DeepEqual(run.calls, want) {
		t.Fatalf("go calls = %#v, want %#v", run.calls, want)
	}
}

func TestConformanceScriptPropagatesGoTestFailures(t *testing.T) {
	tests := []struct {
		name      string
		failCall  int
		exitCode  int
		wantCalls int
	}{
		{name: "tier 1", failCall: 1, exitCode: 41, wantCalls: 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			run := runConformanceScript(t, test.failCall, test.exitCode)
			if got := conformanceExitCode(run.err); got != test.exitCode {
				t.Fatalf("exit = %d, want %d; error=%v\n%s", got, test.exitCode, run.err, run.output)
			}
			if len(run.calls) != test.wantCalls {
				t.Fatalf("go call count = %d, want %d; calls=%#v", len(run.calls), test.wantCalls, run.calls)
			}
		})
	}
}

func conformanceExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

type conformanceRun struct {
	output string
	calls  [][]string
	err    error
}

func runConformanceScript(t *testing.T, failCall, failExit int) conformanceRun {
	t.Helper()

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("bash is required to test conformance.sh: %v", err)
	}

	bin := t.TempDir()
	stateDir := t.TempDir()
	callLog := filepath.Join(stateDir, "go-calls")
	if err := os.WriteFile(callLog, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(bin, "go"), `#!/bin/sh
set -eu
count=0
if [ -s "$GO_CALL_COUNT" ]; then
  count="$(cat "$GO_CALL_COUNT")"
fi
count=$((count + 1))
printf '%s\n' "$count" >"$GO_CALL_COUNT"
printf '%s\0' "$#" >>"$GO_CALL_LOG"
printf '%s\0' "$@" >>"$GO_CALL_LOG"
if [ "$count" = "$GO_FAIL_CALL" ]; then
  exit "$GO_FAIL_EXIT"
fi
if [ "$count" = 1 ]; then
  printf '%s\n' '--- PASS: TestConformance (0.01s)'
fi
`)

	root := sourceRepoRoot(t)
	pathEnv := shellPathEnv()
	binPath := shellPathUnderEnv(t, bash, bin, pathEnv)
	statePath := shellPathUnderEnv(t, bash, stateDir, pathEnv)
	commandPath := binPath + ":" + os.Getenv("PATH") + ":/usr/bin:/bin"
	if runtime.GOOS == "windows" {
		commandPath = binPath + ":/usr/bin:/bin"
	}
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"BEADS_TEST_COMMAND_PATH=" + commandPath,
		"HOME=" + statePath,
		"LC_ALL=C",
		"LANG=C",
		"BASH_ENV=",
		"ENV=",
		"GO_CALL_LOG=" + statePath + "/go-calls",
		"GO_CALL_COUNT=" + statePath + "/go-call-count",
		"GO_FAIL_CALL=" + strconv.Itoa(failCall),
		"GO_FAIL_EXIT=" + strconv.Itoa(failExit),
	}
	requireShellCommandPath(t, bash, root, env, "go", binPath+"/go")

	cmd := bashScriptCommand(bash, "scripts/conformance.sh")
	cmd.Dir = root
	cmd.Env = env
	output, runErr := cmd.CombinedOutput()
	log, readErr := os.ReadFile(callLog)
	if readErr != nil {
		t.Fatal(readErr)
	}
	return conformanceRun{output: string(output), calls: parseArgvCalls(t, log), err: runErr}
}

func parseArgvCalls(t *testing.T, log []byte) [][]string {
	t.Helper()
	tokens := strings.Split(string(log), "\x00")
	if len(tokens) == 0 || tokens[len(tokens)-1] != "" {
		t.Fatalf("invalid NUL-delimited argv log: %q", log)
	}
	tokens = tokens[:len(tokens)-1]

	var calls [][]string
	for len(tokens) > 0 {
		count, err := strconv.Atoi(tokens[0])
		if err != nil || count < 0 || len(tokens) < count+1 {
			t.Fatalf("invalid NUL-delimited argv log: %q", log)
		}
		calls = append(calls, append([]string(nil), tokens[1:count+1]...))
		tokens = tokens[count+1:]
	}
	return calls
}
