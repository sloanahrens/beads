package scripts_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

var gonePaths = []string{"scripts/upgrade-smoke-test.sh", "scripts/cross-version-smoke-test.sh", "engdocs/RELEASE-STABILITY-GATE.md"}
var goneTargets = []string{"test-upgrade", "test-cross-version"}

// statErrorFS refuses stats so the fail-closed path can be exercised.
type statErrorFS struct{ fs.FS }

func (statErrorFS) Stat(string) (fs.FileInfo, error) { return nil, fs.ErrPermission }

// checkUpgradeSmokeGone reports every trace of the deleted old-upstream
// upgrade smoke tests in fsys. A missing or unreadable Makefile fails the
// check: it cannot vouch for targets it could not read.
func checkUpgradeSmokeGone(fsys fs.FS) error {
	var problems []string
	for _, path := range gonePaths {
		_, err := fs.Stat(fsys, path)
		switch {
		case err == nil:
			problems = append(problems, path+" still exists")
		case errors.Is(err, fs.ErrNotExist):
		default:
			return fmt.Errorf("stat %s: %w", path, err)
		}
	}
	makefile, err := fs.ReadFile(fsys, "Makefile")
	if err != nil {
		return fmt.Errorf("read Makefile: %w", err)
	}
	for _, target := range goneTargets {
		if strings.Contains(string(makefile), target) {
			problems = append(problems, "Makefile still names "+target)
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func TestUpgradeSmokeTestsAreGone(t *testing.T) {
	t.Parallel()
	if err := checkUpgradeSmokeGone(os.DirFS(sourceRepoRoot(t))); err != nil {
		t.Fatalf("old-upstream upgrade smoke tests are still present: %v", err)
	}
}

func TestCheckUpgradeSmokeGone(t *testing.T) {
	t.Parallel()
	clean := &fstest.MapFile{Data: []byte("test-migration:\n")}
	for _, tc := range []struct {
		name    string
		tree    fs.FS
		wantErr string
	}{
		{"clean tree", fstest.MapFS{"Makefile": clean}, ""},
		{"upgrade script exists", fstest.MapFS{"Makefile": clean, "scripts/upgrade-smoke-test.sh": {Data: []byte("#!/bin/sh\n")}}, "scripts/upgrade-smoke-test.sh still exists"},
		{"cross-version script exists", fstest.MapFS{"Makefile": clean, "scripts/cross-version-smoke-test.sh": {Data: []byte("#!/bin/sh\n")}}, "scripts/cross-version-smoke-test.sh still exists"},
		{"release gate doc exists", fstest.MapFS{"Makefile": clean, "engdocs/RELEASE-STABILITY-GATE.md": {Data: []byte("# gate\n")}}, "engdocs/RELEASE-STABILITY-GATE.md still exists"},
		{"Makefile names test-upgrade", fstest.MapFS{"Makefile": {Data: []byte("test-upgrade:\n")}}, "Makefile still names test-upgrade"},
		{"Makefile names test-cross-version", fstest.MapFS{"Makefile": {Data: []byte("test-cross-version:\n")}}, "Makefile still names test-cross-version"},
		{"Makefile missing", fstest.MapFS{}, "read Makefile:"},
		{"stat refused", statErrorFS{}, "stat scripts/upgrade-smoke-test.sh: permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkUpgradeSmokeGone(tc.tree)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("checkUpgradeSmokeGone() = %v, want nil", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("checkUpgradeSmokeGone() = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}
