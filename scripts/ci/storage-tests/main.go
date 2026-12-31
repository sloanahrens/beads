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

// plan picks commands from changed paths: conformance for internal/storage/ and for the packages and files the store is built on or tested through (backend/conformance/, issueops/, internal/types/, internal/testutil/, internal/doltserver/, scripts/conformance.sh), every command for internal/storage/schema/, go.mod and go.sum. An empty list runs every command.
func plan(paths []string) []command {
	if len(paths) == 0 {
		return allCommands
	}
	storage, schema := false, false
	for _, p := range paths {
		schema = schema || strings.HasPrefix(p, "internal/storage/schema/") ||
			p == "go.mod" || p == "go.sum"
		storage = storage || schema || strings.HasPrefix(p, "internal/storage/") ||
			strings.HasPrefix(p, "backend/conformance/") ||
			strings.HasPrefix(p, "issueops/") ||
			strings.HasPrefix(p, "internal/types/") ||
			strings.HasPrefix(p, "internal/testutil/") ||
			strings.HasPrefix(p, "internal/doltserver/") ||
			p == "scripts/conformance.sh"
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
	// -z NUL-terminates each path and never quotes non-ASCII bytes.
	out = strings.TrimSuffix(out, "\x00")
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\x00"), nil
}

// run returns the exit code; unreadable or empty changed paths run every command.
func run(git func(gitOp) (string, error), execCmd func(command) error, out io.Writer) int {
	paths, err := changedPaths(git)
	cmds := allCommands
	switch {
	case err != nil:
		fmt.Fprintf(out, "storage-tests: cannot read changed paths (%v); running every storage test\n", err)
	case len(paths) == 0:
		fmt.Fprintln(out, "storage-tests: no changed paths; running every storage test")
	default:
		if cmds = plan(paths); len(cmds) == 0 {
			fmt.Fprintln(out, "storage-tests: changed paths need no storage tests")
			return 0
		}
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

// gitCmd builds each git command with literal arguments (gosec G204) without running it.
func gitCmd(op gitOp) (*exec.Cmd, error) {
	switch op {
	case gitParent:
		return exec.Command("git", "rev-parse", "--verify", "--quiet", "HEAD^1"), nil
	case gitSecondParent:
		return exec.Command("git", "rev-parse", "--verify", "--quiet", "HEAD^2"), nil
	case gitDeepen:
		return exec.Command("git", "fetch", "--deepen=1", "origin"), nil
	case gitDiffParent:
		return exec.Command("git", "diff", "--name-only", "--no-renames", "-z", "HEAD^1", "HEAD"), nil
	case gitDiffMergeBase:
		return exec.Command("git", "diff", "--name-only", "--no-renames", "-z", "origin/main...HEAD"), nil
	default:
		return nil, fmt.Errorf("unknown git operation %d", int(op))
	}
}

// realGit runs the command gitCmd builds for op and returns its output.
func realGit(op gitOp) (string, error) {
	cmd, err := gitCmd(op)
	if err != nil {
		return "", err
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
