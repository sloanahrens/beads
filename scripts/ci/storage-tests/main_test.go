package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

type gitStub struct {
	parentErr, secondErr, diffErr, deepenErr error
	out                                      string
	deepened, parentAfter                    bool
	ops                                      []gitOp
}

func (g *gitStub) run(op gitOp) (string, error) {
	g.ops = append(g.ops, op)
	switch {
	case op == gitParent && g.parentErr != nil && (!g.deepened || !g.parentAfter):
		return "", g.parentErr
	case op == gitParent:
		return "", nil
	case op == gitDeepen:
		g.deepened = true
		return "", g.deepenErr
	case op == gitSecondParent:
		return g.out, g.secondErr
	}
	return g.out, g.diffErr
}
func TestStorageTestPlan(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		paths []string
		want  []command
	}{
		{"no paths", nil, allCommands},
		{"unrelated", []string{"cmd/bd/main.go", "internal/other/x.go"}, nil},
		{"prefix lookalikes", []string{"internal/storagex/a.go", "x/internal/storage/a.go"}, nil},
		{"storage", []string{"cmd/bd/main.go", "internal/storage/dolt/store.go"}, []command{conformance}},
		{"schema", []string{"internal/storage/schema/x.go"}, allCommands},
		{"schema and storage", []string{"internal/storage/dolt/store.go", "internal/storage/schema/x.go"}, allCommands},
		{"backend conformance", []string{"backend/conformance/suite.go"}, []command{conformance}},
		{"backend conformance lookalikes", []string{"x/backend/conformance/suite.go", "backend/conformancex/suite.go"}, nil},
		{"issueops", []string{"issueops/issue.go"}, []command{conformance}},
		{"issueops lookalikes", []string{"x/issueops/issue.go", "issueopsx/issue.go"}, nil},
		{"internal types", []string{"internal/types/issue.go"}, []command{conformance}},
		{"internal types lookalikes", []string{"x/internal/types/issue.go", "internal/typesx/issue.go"}, nil},
		{"testutil", []string{"internal/testutil/helpers.go"}, []command{conformance}},
		{"testutil lookalikes", []string{"x/internal/testutil/helpers.go", "internal/testutilx/helpers.go"}, nil},
		{"doltserver", []string{"internal/doltserver/server.go"}, []command{conformance}},
		{"doltserver lookalikes", []string{"x/internal/doltserver/server.go", "internal/doltserverx/server.go"}, nil},
		{"conformance script", []string{"scripts/conformance.sh"}, []command{conformance}},
		{"conformance script lookalikes", []string{"scripts/conformance.sh.bak", "x/scripts/conformance.sh"}, nil},
		{"go.mod", []string{"go.mod"}, allCommands},
		{"go.sum", []string{"go.sum"}, allCommands},
		{"go.mod lookalikes", []string{"cmd/bd/go.mod", "go.mod.bak"}, nil},
		{"go.sum lookalikes", []string{"cmd/bd/go.sum", "go.sum.bak"}, nil},
	} {
		if got := plan(tc.paths); !slices.Equal(got, tc.want) {
			t.Errorf("%s: plan(%q) = %v, want %v", tc.name, tc.paths, got, tc.want)
		}
	}
}
func TestStorageTestRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		git      *gitStub
		failAt   int
		wantOps  []gitOp
		wantCmds []command
		wantExit int
		wantOut  string
	}{
		{"failing command", &gitStub{secondErr: errors.New("no second parent"), out: "internal/storage/dolt/store.go\x00"}, 0, []gitOp{gitParent, gitSecondParent, gitDiffMergeBase}, []command{conformance}, 1, "run BEADS_TEST_ENV_RUN_DOLT=1 " + string(conformance)},
		{"unreadable diff", &gitStub{secondErr: errors.New("no second parent"), diffErr: errors.New("diff failed")}, -1, []gitOp{gitParent, gitSecondParent, gitDiffMergeBase}, allCommands, 0, "cannot read changed paths"},
		{"deepen fails", &gitStub{parentErr: errors.New("parent absent"), deepenErr: errors.New("diff failed")}, -1, []gitOp{gitParent, gitDeepen}, allCommands, 0, "cannot read changed paths"},
		{"parent still absent", &gitStub{parentErr: errors.New("parent absent")}, -1, []gitOp{gitParent, gitDeepen, gitParent}, allCommands, 0, "cannot read changed paths"},
		{"shallow checkout", &gitStub{parentErr: errors.New("parent absent"), parentAfter: true, out: "internal/storage/schema/x.go\x00"}, -1, []gitOp{gitParent, gitDeepen, gitParent, gitSecondParent, gitDiffParent}, allCommands, 0, "run BEADS_TEST_ENV_RUN_DOLT=1 " + string(schemaTests)},
		{"no storage paths", &gitStub{secondErr: errors.New("no second parent"), out: "README.md\x00"}, -1, []gitOp{gitParent, gitSecondParent, gitDiffMergeBase}, nil, 0, "changed paths need no storage tests"},
		{"moved out of storage", &gitStub{secondErr: errors.New("no second parent"), out: "internal/storage/dolt/store.go\x00cmd/bd/store.go\x00"}, -1, []gitOp{gitParent, gitSecondParent, gitDiffMergeBase}, []command{conformance}, 0, "run BEADS_TEST_ENV_RUN_DOLT=1 " + string(conformance)},
		{"non-ASCII path", &gitStub{secondErr: errors.New("no second parent"), out: "internal/storage/dolt/café.go\x00"}, -1, []gitOp{gitParent, gitSecondParent, gitDiffMergeBase}, []command{conformance}, 0, "run BEADS_TEST_ENV_RUN_DOLT=1 " + string(conformance)},
		{"empty diff", &gitStub{secondErr: errors.New("no second parent"), out: ""}, -1, []gitOp{gitParent, gitSecondParent, gitDiffMergeBase}, allCommands, 0, "no changed paths; running every storage test"},
	} {
		var ran []command
		execCmd := func(c command) error {
			ran = append(ran, c)
			if tc.failAt >= 0 && len(ran)-1 == tc.failAt {
				return errors.New("exit status 1")
			}
			return nil
		}
		var out strings.Builder
		exit := run(tc.git.run, execCmd, &out)
		if exit != tc.wantExit || !slices.Equal(tc.git.ops, tc.wantOps) || !slices.Equal(ran, tc.wantCmds) || !strings.Contains(out.String(), tc.wantOut) {
			t.Errorf("%s: exit=%d ops=%v cmds=%v out=%q; want exit=%d ops=%v cmds=%v out containing %q",
				tc.name, exit, tc.git.ops, ran, out.String(), tc.wantExit, tc.wantOps, tc.wantCmds, tc.wantOut)
		}
	}
}
func TestStorageTestsDiffArgs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		op   gitOp
		want []string
	}{
		{"parent", gitParent, []string{"git", "rev-parse", "--verify", "--quiet", "HEAD^1"}},
		{"second parent", gitSecondParent, []string{"git", "rev-parse", "--verify", "--quiet", "HEAD^2"}},
		{"deepen", gitDeepen, []string{"git", "fetch", "--deepen=1", "origin"}},
		{"diff parent", gitDiffParent, []string{"git", "diff", "--name-only", "--no-renames", "-z", "HEAD^1", "HEAD"}},
		{"diff merge base", gitDiffMergeBase, []string{"git", "diff", "--name-only", "--no-renames", "-z", "origin/main...HEAD"}},
	} {
		cmd, err := gitCmd(tc.op)
		if err != nil {
			t.Errorf("%s: gitCmd: %v", tc.name, err)
			continue
		}
		if !slices.Equal(cmd.Args, tc.want) {
			t.Errorf("%s: argv = %q, want %q", tc.name, cmd.Args, tc.want)
		}
	}
}
func TestStorageTestUnknown(t *testing.T) {
	t.Parallel()
	if _, err := realGit(gitOp(99)); err == nil {
		t.Error("realGit accepted an unknown operation")
	}
	if err := realCmd(command("nope")); err == nil {
		t.Error("realCmd accepted an unknown command")
	}
}
