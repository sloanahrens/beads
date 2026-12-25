package scripts_test

import (
	"regexp"
	"testing"
)

// goVetNoCgo matches a `CGO_ENABLED=0 go vet -tags <list> ./...` step.
var goVetNoCgo = regexp.MustCompile(`CGO_ENABLED=0\s+go vet -tags\s+"?\$\(BUILD_TAGS\)"?\s+\./\.\.\.`)

// gateNoCgoProblem returns why a gate-lint recipe lacks the no-cgo vet, or "".
func gateNoCgoProblem(recipe string) string {
	if goVetNoCgo.MatchString(recipe) {
		return ""
	}
	return "make gate-lint has no `CGO_ENABLED=0 go vet -tags \"$(BUILD_TAGS)\" ./...` step:\n" + recipe
}

// doctorNoCgoStep matches a `CGO_ENABLED=0 ./scripts/test.sh` run of both doctor packages.
var doctorNoCgoStep = regexp.MustCompile(`CGO_ENABLED=0\s+\./scripts/test\.sh\s+\./cmd/bd/doctor\s+\./cmd/bd/doctor/fix\b`)

// TestGateRunsNoCgo pins the no-cgo vet of ./... in gate-lint and the no-cgo
// doctor test run in gate-test. The shipped bd is built with CGO_ENABLED=0,
// which the cgo-on gate never type-checks or tests.
func TestGateRunsNoCgo(t *testing.T) {
	t.Parallel()
	makefile := readRepoFile(t, "../Makefile")
	recipe := makeRecipe(t, makefile, "gate-lint")
	if problem := gateNoCgoProblem(recipe); problem != "" {
		t.Error(problem)
	}
	if testRecipe := makeRecipe(t, makefile, "gate-test"); !doctorNoCgoStep.MatchString(testRecipe) {
		t.Error("make gate-test has no `CGO_ENABLED=0 ./scripts/test.sh ./cmd/bd/doctor ./cmd/bd/doctor/fix` step:\n" + testRecipe)
	}
	for _, bad := range []string{"\t@$(MAKE) test", "\t@./scripts/test.sh ./cmd/bd/doctor ./cmd/bd/doctor/fix", "\t@CGO_ENABLED=0 ./scripts/test.sh ./cmd/bd/doctor"} {
		if doctorNoCgoStep.MatchString(bad) {
			t.Errorf("doctor step accepted a recipe without the no-cgo run of both packages:\n%s", bad)
		}
	}

	for _, tc := range []struct{ name, recipe string }{
		{"no vet step", "\t@$(MAKE) ci-pr-lint"},
		{"vet with cgo on", "\t@go vet -tags \"$(BUILD_TAGS)\" ./..."},
		{"no-cgo vet without BUILD_TAGS", "\t@CGO_ENABLED=0 go vet ./..."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if gateNoCgoProblem(tc.recipe) == "" {
				t.Error("gateNoCgoProblem accepted a recipe without the no-cgo vet")
			}
		})
	}
}
