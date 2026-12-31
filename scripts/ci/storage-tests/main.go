// Command storage-tests runs the Dolt store tests a landing's diff requires.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type command string

const (
	conformance    command = "./scripts/conformance.sh"
	schemaTests    command = "go test -tags gms_pure_go,integration ./internal/storage/schema"
	doltMigrations command = "go test -tags gms_pure_go,integration -run Migrat ./internal/storage/dolt"
)

var allCommands = []command{conformance, schemaTests, doltMigrations}

// plan picks commands from changed paths: conformance for internal/storage/, plus migrations for internal/storage/schema/.
func plan(paths []string) []command {
	storage, schema := false, false
	for _, p := range paths {
		schema = schema || strings.HasPrefix(p, "internal/storage/schema/")
		storage = storage || schema || strings.HasPrefix(p, "internal/storage/")
	}
	if schema {
		return allCommands
	} else if storage {
		return []command{conformance}
	}
	return nil
}

type gitOp int

const (
	gitParent gitOp = iota
	gitSecondParent
	gitDeepen
	gitDiffParent
	gitDiffMergeBase
)

// changedPaths diffs HEAD^1 for a merge, else origin/main's merge base; a shallow checkout deepens once if HEAD^1 is absent.
func changedPaths(git func(gitOp) (string, error)) ([]string, error) {
	if _, err := git(gitParent); err != nil {
		if _, err = git(gitDeepen); err == nil {
			_, err = git(gitParent)
		}
		if err != nil {
			return nil, err
		}
	}
	op := gitDiffMergeBase
	if _, err := git(gitSecondParent); err == nil {
		op = gitDiffParent
	}
	out, err := git(op)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n"), nil
}

// run returns the exit code; unreadable changed paths run every command.
func run(git func(gitOp) (string, error), execCmd func(command) error, out io.Writer) int {
	paths, err := changedPaths(git)
	cmds := allCommands
	if err != nil {
		fmt.Fprintf(out, "storage-tests: cannot read changed paths (%v); running every storage test\n", err)
	} else if cmds = plan(paths); len(cmds) == 0 {
		fmt.Fprintln(out, "storage-tests: changed paths need no storage tests")
		return 0
	}
	for _, c := range cmds {
		fmt.Fprintf(out, "storage-tests: run BEADS_TEST_ENV_RUN_DOLT=1 %s\n", c)
		if err := execCmd(c); err != nil {
			fmt.Fprintf(out, "storage-tests: %s failed: %v\n", c, err)
			return 1
		}
	}
	return 0
}
func main() { os.Exit(run(realGit, realCmd, os.Stdout)) }

// realGit runs fixed git commands with literal arguments (gosec G204).
func realGit(op gitOp) (string, error) {
	var cmd *exec.Cmd
	switch op {
	case gitParent:
		cmd = exec.Command("git", "rev-parse", "--verify", "--quiet", "HEAD^1")
	case gitSecondParent:
		cmd = exec.Command("git", "rev-parse", "--verify", "--quiet", "HEAD^2")
	case gitDeepen:
		cmd = exec.Command("git", "fetch", "--deepen=1", "origin")
	case gitDiffParent:
		cmd = exec.Command("git", "diff", "--name-only", "HEAD^1", "HEAD")
	case gitDiffMergeBase:
		cmd = exec.Command("git", "diff", "--name-only", "origin/main...HEAD")
	default:
		return "", fmt.Errorf("unknown git operation %d", int(op))
	}
	out, err := cmd.Output()
	return string(out), err
}

// realCmd runs each test with BEADS_TEST_ENV_RUN_DOLT=1 so a missing Dolt fails.
func realCmd(c command) error {
	switch c {
	case conformance:
		return runCmd(exec.Command("./scripts/conformance.sh"))
	case schemaTests:
		return runCmd(exec.Command("go", "test", "-tags", "gms_pure_go,integration", "./internal/storage/schema"))
	case doltMigrations:
		return runCmd(exec.Command("go", "test", "-tags", "gms_pure_go,integration", "-run", "Migrat", "./internal/storage/dolt"))
	}
	return fmt.Errorf("unknown command %q", c)
}
func runCmd(cmd *exec.Cmd) error {
	cmd.Env = append(os.Environ(), "BEADS_TEST_ENV_RUN_DOLT=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
