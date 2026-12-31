package scripts_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// goVetNoCgo matches the linux `@CGO_ENABLED=0 go vet -tags <list> ./...`
// step. It is anchored to the start of a recipe line so the darwin cross-vet
// line, which also carries `CGO_ENABLED=0 ... go vet`, cannot satisfy it.
var goVetNoCgo = regexp.MustCompile(`(?m)^\t@CGO_ENABLED=0\s+go vet -tags\s+"?\$\(BUILD_TAGS\)"?\s+\./\.\.\.`)

// gateNoCgoProblem returns why a gate-lint recipe lacks the no-cgo vet, or "".
func gateNoCgoProblem(recipe string) string {
	if goVetNoCgo.MatchString(recipe) {
		return ""
	}
	return "make gate-lint has no `CGO_ENABLED=0 go vet -tags \"$(BUILD_TAGS)\" ./...` step:\n" + recipe
}

// goVetDarwin matches the darwin cross-vet step. It is anchored to the start
// of a recipe line so a `-` (ignore errors) or `echo` prefix cannot satisfy
// it, and requires CGO_ENABLED=0 so a cgo-on darwin vet cannot.
var goVetDarwin = regexp.MustCompile(`(?m)^\t@GOOS=darwin\s+GOARCH=arm64\s+CGO_ENABLED=0\s+go vet -tags\s+"?\$\(BUILD_TAGS\)"?\s+\./\.\.\.`)

// gateDarwinVetProblem returns why a gate-lint recipe lacks the darwin
// cross-vet, or "".
func gateDarwinVetProblem(recipe string) string {
	if goVetDarwin.MatchString(recipe) {
		return ""
	}
	return "make gate-lint has no `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go vet -tags \"$(BUILD_TAGS)\" ./...` step:\n" + recipe
}

// noCgoTestLine matches the package list of a `CGO_ENABLED=0 ./scripts/test.sh` step.
var noCgoTestLine = regexp.MustCompile(`CGO_ENABLED=0\s+\./scripts/test\.sh((?:\s+\./\S+)+)`)

// noCgoTestProblem returns why recipe has no `CGO_ENABLED=0 ./scripts/test.sh`
// run of every package in want, or "".
func noCgoTestProblem(recipe string, want ...string) string {
	for _, m := range noCgoTestLine.FindAllStringSubmatch(recipe, -1) {
		got := strings.Fields(m[1])
		ok := true
		for _, pkg := range want {
			if !slices.Contains(got, pkg) {
				ok = false
				break
			}
		}
		if ok {
			return ""
		}
	}
	return "make gate-test has no `CGO_ENABLED=0 ./scripts/test.sh " + strings.Join(want, " ") + "` step:\n" + recipe
}

// TestGateRunsNoCgo pins the no-cgo vet of ./... in gate-lint and the no-cgo
// test run of ./cmd/bd and both doctor packages in gate-test. The shipped bd is
// built with CGO_ENABLED=0, which the cgo-on gate never type-checks or tests.
func TestGateRunsNoCgo(t *testing.T) {
	t.Parallel()
	makefile := readRepoFile(t, "../Makefile")
	recipe := makeRecipe(t, makefile, "gate-lint")
	if problem := gateNoCgoProblem(recipe); problem != "" {
		t.Error(problem)
	}
	if problem := gateDarwinVetProblem(recipe); problem != "" {
		t.Error(problem)
	}
	noCgoPackages := []string{"./cmd/bd", "./cmd/bd/doctor", "./cmd/bd/doctor/fix"}
	if problem := noCgoTestProblem(makeRecipe(t, makefile, "gate-test"), noCgoPackages...); problem != "" {
		t.Error(problem)
	}
	for _, tc := range []struct{ name, recipe string }{
		{"no test step", "\t@$(MAKE) test"},
		{"cgo on", "\t@./scripts/test.sh ./cmd/bd ./cmd/bd/doctor ./cmd/bd/doctor/fix"},
		{"no cmd/bd", "\t@CGO_ENABLED=0 ./scripts/test.sh ./cmd/bd/doctor ./cmd/bd/doctor/fix"},
		{"cmd/bd prefix lookalike", "\t@CGO_ENABLED=0 ./scripts/test.sh ./cmd/bd2 ./cmd/bd/doctor ./cmd/bd/doctor/fix"},
		{"no doctor/fix", "\t@CGO_ENABLED=0 ./scripts/test.sh ./cmd/bd ./cmd/bd/doctor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if noCgoTestProblem(tc.recipe, noCgoPackages...) == "" {
				t.Error("noCgoTestProblem accepted a recipe without the no-cgo run of every wanted package")
			}
		})
	}

	for _, tc := range []struct{ name, recipe string }{
		{"no vet step", "\t@$(MAKE) ci-pr-lint"},
		{"vet with cgo on", "\t@go vet -tags \"$(BUILD_TAGS)\" ./..."},
		{"no-cgo vet without BUILD_TAGS", "\t@CGO_ENABLED=0 go vet ./..."},
		{"darwin vet is not the linux no-cgo vet", "\t@GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go vet -tags \"$(BUILD_TAGS)\" ./..."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if gateNoCgoProblem(tc.recipe) == "" {
				t.Error("gateNoCgoProblem accepted a recipe without the no-cgo vet")
			}
		})
	}

	for _, tc := range []struct{ name, recipe string }{
		{"no darwin step", "\t@$(MAKE) ci-pr-lint\n\t@CGO_ENABLED=0 go vet -tags \"$(BUILD_TAGS)\" ./..."},
		{"darwin vet with cgo on", "\t@GOOS=darwin GOARCH=arm64 go vet -tags \"$(BUILD_TAGS)\" ./..."},
		{"darwin vet with CGO_ENABLED=1", "\t@GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 go vet -tags \"$(BUILD_TAGS)\" ./..."},
		{"darwin vet behind -", "\t-@GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go vet -tags \"$(BUILD_TAGS)\" ./..."},
		{"darwin vet behind echo", "\t@echo GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go vet -tags \"$(BUILD_TAGS)\" ./..."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if gateDarwinVetProblem(tc.recipe) == "" {
				t.Error("gateDarwinVetProblem accepted a recipe without the darwin vet")
			}
		})
	}
}
