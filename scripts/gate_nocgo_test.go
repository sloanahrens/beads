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

// TestGateRunsNoCgo pins the no-cgo vet of ./... in gate-lint. The shipped bd is
// built with CGO_ENABLED=0, which the cgo-on gate never type-checks.
func TestGateRunsNoCgo(t *testing.T) {
	t.Parallel()
	recipe := makeRecipe(t, readRepoFile(t, "../Makefile"), "gate-lint")
	if problem := gateNoCgoProblem(recipe); problem != "" {
		t.Error(problem)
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
