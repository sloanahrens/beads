package scripts_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
)

// regressionForbiddenStrings would reintroduce the deleted regression tier anywhere in the repo.
var regressionForbiddenStrings = []string{"tests/regression", "test-regression", "REGRESSION_TIMEOUT", "tags=regression"}

// regressionSkippedNames are never read: .git is a file in a worktree, and
// .beads and .runtime hold town state that can quote bead text.
var regressionSkippedNames = map[string]bool{".git": true, ".beads": true, ".runtime": true}

const regressionAbsenceTestFile = "scripts/regression_tier_gone_test.go"

// openErrorFS refuses to open one named path so the fail-closed branches can be exercised.
type openErrorFS struct {
	fs.FS
	path string
}

func (f openErrorFS) Open(name string) (fs.File, error) {
	if name == f.path {
		return nil, fs.ErrPermission
	}
	return f.FS.Open(name)
}

// checkRegressionTierGone walks fsys and reports every trace of the deleted
// regression tier: the directory or any forbidden string in a regular file.
// It fails closed: a walk or read error, or a tree with no Makefile, fails.
func checkRegressionTierGone(fsys fs.FS) error {
	var problems []string
	_, err := fs.Stat(fsys, "tests/regression")
	switch {
	case err == nil:
		problems = append(problems, "tests/regression still exists")
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("stat tests/regression: %w", err)
	}
	makefileSeen := false
	err = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walk %s: %w", path, err)
		}
		if d.IsDir() {
			if regressionSkippedNames[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if regressionSkippedNames[d.Name()] || path == regressionAbsenceTestFile {
			return nil
		}
		if path == "Makefile" {
			makefileSeen = true
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		for _, token := range regressionForbiddenStrings {
			if strings.Contains(string(data), token) {
				problems = append(problems, path+" still names "+token)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !makefileSeen {
		return errors.New("Makefile is missing")
	}
	if len(problems) > 0 {
		sort.Strings(problems)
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
	base := func() fstest.MapFS {
		return fstest.MapFS{
			"Makefile":                  {Data: []byte("all:\n")},
			".buildflags":               {Data: []byte("export BEADS_BUILD_TAGS=gms_pure_go\n")},
			".forgejo/workflows/ci.yml": {Data: []byte("on: push\n")},
		}
	}
	set := func(path, data string) func(fstest.MapFS) {
		return func(m fstest.MapFS) { m[path] = &fstest.MapFile{Data: []byte(data)} }
	}
	tree := func(muts ...func(fstest.MapFS)) fs.FS {
		m := base()
		for _, mut := range muts {
			mut(m)
		}
		return m
	}
	for _, tc := range []struct {
		name    string
		tree    fs.FS
		wantErr string
	}{
		{"clean tree", tree(), ""},
		{"tests/regression exists", tree(set("tests/regression/BASELINE_VERSION", "v0.49.6\n")), "tests/regression still exists"},
		{"new doc names tests/regression", tree(set("engdocs/NEW-DOC.md", "see tests/regression/\n")), "engdocs/NEW-DOC.md still names tests/regression"},
		{"new doc names test-regression", tree(set("engdocs/NEW-DOC.md", "make test-regression\n")), "engdocs/NEW-DOC.md still names test-regression"},
		{"workflow names REGRESSION_TIMEOUT", tree(set(".forgejo/workflows/extra.yml", "env: REGRESSION_TIMEOUT=20m\n")), ".forgejo/workflows/extra.yml still names REGRESSION_TIMEOUT"},
		{"workflow names tags=regression", tree(set(".forgejo/workflows/extra.yml", "run: go test -tags=regression ./...\n")), ".forgejo/workflows/extra.yml still names tags=regression"},
		{"two problems sorted", tree(set(".forgejo/workflows/extra.yml", "tags=regression\n"), set("engdocs/NEW-DOC.md", "test-regression\n")),
			".forgejo/workflows/extra.yml still names tags=regression; engdocs/NEW-DOC.md still names test-regression"},
		{"skipped .git file", tree(set(".git", "gitdir: /worktrees/tests/regression\n")), ""},
		{"skipped .beads dir", tree(set("nested/.beads/note.jsonl", "test-regression\n")), ""},
		{"skipped .runtime dir", tree(set(".runtime/session.txt", "tests/regression tags=regression\n")), ""},
		{"skipped own test file", tree(set(regressionAbsenceTestFile, strings.Join(regressionForbiddenStrings, " "))), ""},
		{"file cannot be read", openErrorFS{FS: tree(set("engdocs/NEW-DOC.md", "x\n")), path: "engdocs/NEW-DOC.md"},
			"read engdocs/NEW-DOC.md: permission denied"},
		{"directory cannot be read", openErrorFS{FS: tree(set("engdocs/NEW-DOC.md", "x\n")), path: "engdocs"},
			"walk engdocs: permission denied"},
		{"no Makefile", fstest.MapFS{}, "Makefile is missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkRegressionTierGone(tc.tree)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("checkRegressionTierGone() = %v, want nil", err)
			}
			if tc.wantErr != "" && (err == nil || err.Error() != tc.wantErr) {
				t.Fatalf("checkRegressionTierGone() = %v, want error %q", err, tc.wantErr)
			}
		})
	}
}
