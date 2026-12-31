package scripts_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// regressionCheckedFiles maps each file that carried a regression-tier reference to the strings now forbidden there.
var regressionCheckedFiles = map[string][]string{
	"Makefile":                        {"tests/regression", "test-regression", "REGRESSION_TIMEOUT"},
	".buildflags":                     {"tags=regression"},
	"engdocs/TESTING.md":              {"test-regression"},
	"cmd/bd/protocol/helpers_test.go": {"tests/regression"},
}

// checkRegressionTierGone reports every trace of the deleted regression tier in fsys; an unreadable file fails.
func checkRegressionTierGone(fsys fs.FS) error {
	var problems []string
	_, err := fs.Stat(fsys, "tests/regression")
	switch {
	case err == nil:
		problems = append(problems, "tests/regression still exists")
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("stat tests/regression: %w", err)
	}
	for path, tokens := range regressionCheckedFiles {
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		for _, token := range tokens {
			if strings.Contains(string(data), token) {
				problems = append(problems, path+" still names "+token)
			}
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func TestRegressionTierIsGone(t *testing.T) {
	t.Parallel()
	if err := checkRegressionTierGone(os.DirFS(sourceRepoRoot(t))); err != nil {
		t.Fatalf("regression tier is still present: %v", err)
	}
}

func TestCheckRegressionTierGone(t *testing.T) {
	t.Parallel()
	file := func(data string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(data)} }
	base := fstest.MapFS{"Makefile": file("all:\n"), ".buildflags": file("export BEADS_BUILD_TAGS=gms_pure_go\n"), "engdocs/TESTING.md": file("make test-migration\n"), "cmd/bd/protocol/helpers_test.go": file("package protocol\n")}
	set := func(path, data string) func(fstest.MapFS) fs.FS {
		return func(m fstest.MapFS) fs.FS { m[path] = file(data); return m }
	}
	for _, tc := range []struct {
		name    string
		mutate  func(fstest.MapFS) fs.FS
		wantErr string
	}{
		{"clean tree", func(m fstest.MapFS) fs.FS { return m }, ""},
		{"tests/regression exists", set("tests/regression/BASELINE_VERSION", "v0.49.6\n"), "tests/regression still exists"},
		{"Makefile names test-regression", set("Makefile", "test-regression:\n"), "Makefile still names test-regression"},
		{"Makefile names REGRESSION_TIMEOUT", set("Makefile", "REGRESSION_TIMEOUT ?= 20m\n"), "Makefile still names REGRESSION_TIMEOUT"},
		{"Makefile names tests/regression", set("Makefile", "go test ./tests/regression/...\n"), "Makefile still names tests/regression"},
		{".buildflags names tags=regression", set(".buildflags", "# tags=regression\n"), ".buildflags still names tags=regression"},
		{"TESTING.md names test-regression", set("engdocs/TESTING.md", "make test-regression\n"), "engdocs/TESTING.md still names test-regression"},
		{"protocol helper names tests/regression", set("cmd/bd/protocol/helpers_test.go", "// tests/regression/\n"), "cmd/bd/protocol/helpers_test.go still names tests/regression"},
		{"Makefile missing", func(m fstest.MapFS) fs.FS { delete(m, "Makefile"); return m }, "read Makefile:"},
		{"stat refused", func(fstest.MapFS) fs.FS { return statErrorFS{} }, "stat tests/regression: permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkRegressionTierGone(tc.mutate(maps.Clone(base)))
			if (tc.wantErr == "") != (err == nil) || (tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("checkRegressionTierGone() = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}
