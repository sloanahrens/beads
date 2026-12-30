package scripts_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sourceRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Dir(filepath.Dir(file))
}

func msysPath(path string) string {
	path = filepath.Clean(path)
	path = filepath.ToSlash(path)
	if len(path) >= 3 && path[1] == ':' && path[2] == '/' {
		return "/" + strings.ToLower(path[:1]) + path[2:]
	}
	return path
}

func shellPath(t *testing.T, path string) string {
	t.Helper()
	clean := filepath.Clean(path)
	dir := clean
	base := ""
	if info, err := os.Stat(clean); err == nil && !info.IsDir() {
		dir = filepath.Dir(clean)
		base = filepath.Base(clean)
	}
	cmd := exec.Command("bash", "-lc", "pwd")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		converted := strings.TrimSpace(string(out))
		if converted != "" {
			if base != "" {
				return converted + "/" + filepath.ToSlash(base)
			}
			return converted
		}
	}
	for _, tool := range []string{"wslpath", "cygpath"} {
		out, err := exec.Command(tool, "-u", path).Output()
		if err == nil {
			converted := strings.TrimSpace(string(out))
			if converted != "" {
				return converted
			}
		}
	}
	return msysPath(path)
}

func shellPathUnderEnv(t *testing.T, bash, path string, env []string) string {
	t.Helper()
	clean := filepath.Clean(path)
	dir := clean
	base := ""
	if info, err := os.Stat(clean); err == nil && !info.IsDir() {
		dir = filepath.Dir(clean)
		base = filepath.Base(clean)
	}
	cmd := exec.Command(bash, "--noprofile", "--norc", "-c", "pwd")
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("resolve shell path for %s under script environment: %v\n%s", path, err, out)
	}
	converted := strings.TrimSpace(string(out))
	if converted == "" {
		t.Fatalf("resolve shell path for %s under script environment: empty output", path)
	}
	if base != "" {
		return converted + "/" + filepath.ToSlash(base)
	}
	return converted
}

// shellPathEnv keeps minimal-environment path conversion independent of
// inherited temporary-path mounts. Git for Windows can map /tmp differently
// when TEMP/TMP are omitted, so helpers that replace the child environment
// must resolve paths under that same authority.
func shellPathEnv() []string {
	path := os.Getenv("PATH")
	if runtime.GOOS == "windows" {
		path = "/usr/bin:/bin"
	}
	return []string{
		"PATH=" + path,
		"LC_ALL=C",
		"LANG=C",
		"BASH_ENV=",
		"ENV=",
	}
}

func requireShellCommandPath(t *testing.T, bash, dir string, env []string, name, want string) {
	t.Helper()
	cmd := exec.Command(bash, "--noprofile", "--norc", "-c", `PATH="$BEADS_TEST_COMMAND_PATH"; export PATH; printf '%s\n' "$PATH"; command -v -- "$1"`, "shim-path-check", name)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("resolve injected %s under script environment: %v\n%s", name, err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	got := lines[len(lines)-1]
	if got != want {
		t.Fatalf("injected %s resolved to %q, want %q; PATH=%q", name, got, want, lines[0])
	}
}

func bashScriptCommand(bash, script string) *exec.Cmd {
	return exec.Command(bash, "--noprofile", "--norc", "-c", `PATH="$BEADS_TEST_COMMAND_PATH"; export PATH; exec "$BASH" --noprofile --norc "$1"`, "script-test", script)
}

// bashPathList converts a host-style PATH value (entries separated by
// os.PathListSeparator) into a Bash-visible, colon-separated PATH so the
// caller's PATH is preserved (not just /usr/bin:/bin) when it is prepended
// with the fake bd directory. This matters on systems such as Nix/Guix
// where bash and core utilities live outside /usr/bin and /bin.
func bashPathList(t *testing.T, hostPath string) string {
	t.Helper()
	entries := filepath.SplitList(hostPath)
	converted := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		converted = append(converted, shellPath(t, entry))
	}
	return strings.Join(converted, ":")
}

func shSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func writeFakeBD(t *testing.T, bin, repo string) {
	t.Helper()
	// Let bash itself canonicalize the formula path. release.sh derives
	// FORMULA_PATH from `pwd`, which on Windows under Git Bash/MSYS produces
	// mount-aware forms. Keep the fake bd path repo-relative so bash can
	// `cd` there portably, then let `pwd` resolve it to the exact form that
	// release.sh will compare against.
	formulaDir := ".beads/formulas"
	body := fmt.Sprintf(`#!/bin/sh
if [ -n "${BD_FAKE_FORMULA_SOURCE:-}" ]; then
  SOURCE="$BD_FAKE_FORMULA_SOURCE"
else
  SOURCE="$(cd %q && pwd)/beads-release.formula.toml"
fi
if [ "$1 $2 $3 $4" = "formula show beads-release --json" ]; then
  printf '%%s\n' "{\"source\":\"$SOURCE\"}"
  exit 0
fi
if [ "$1 $2 $3" = "formula show beads-release" ]; then
  printf '   ├── preflight\n'
  printf '   └── release-complete\n'
  exit 0
fi
echo "unexpected fake bd invocation: $*" >&2
exit 64
`, formulaDir)
	writeExecutable(t, filepath.Join(bin, "bd"), body)
}

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		chmodPath := shellPath(t, path)
		if wd, err := os.Getwd(); err == nil {
			if rel, relErr := filepath.Rel(wd, path); relErr == nil {
				chmodPath = filepath.ToSlash(rel)
			}
		}
		cmd := exec.Command("bash", "-lc", "chmod +x "+shSingleQuote(chmodPath))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("chmod +x %s failed: %v\n%s", path, err, out)
		}
	}
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
