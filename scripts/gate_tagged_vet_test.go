package scripts_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// goVetTagged matches a `go vet -tags <list> ./...` step and captures the list.
var goVetTagged = regexp.MustCompile(`go vet -tags\s+"?([^"\s]+)"?\s+\./\.\.\.`)

// gateVetProblem returns why a gate-lint recipe does not type-check the
// integration-tagged test files with the unit tier's build tags, or "" when it
// does. The tag list must name $(BUILD_TAGS) and integration.
func gateVetProblem(recipe string) string {
	m := goVetTagged.FindStringSubmatch(recipe)
	if m == nil {
		return "make gate-lint has no `go vet -tags <list> ./...` step:\n" + recipe
	}
	tags := strings.Split(m[1], ",")
	if !slices.Contains(tags, "$(BUILD_TAGS)") {
		return fmt.Sprintf("make gate-lint vets with tags %q, want $(BUILD_TAGS) included:\n%s", m[1], recipe)
	}
	if !slices.Contains(tags, "integration") {
		return fmt.Sprintf("make gate-lint vets with tags %q, want integration included:\n%s", m[1], recipe)
	}
	return ""
}

// TestGateVetsTaggedTests pins the gate-lint type-check of the integration-tagged
// test files. The unit tier compiles only untagged files, so a break in one of
// the 133 tagged files passes the gate (be-mo4e and be-oxdo left cmd/bd's
// integration tests uncompilable on main that way). go vet type-checks them
// without running them, so the integration tier stays out of the gate.
func TestGateVetsTaggedTests(t *testing.T) {
	t.Parallel()
	recipe := makeRecipe(t, readRepoFile(t, "../Makefile"), "gate-lint")
	if problem := gateVetProblem(recipe); problem != "" {
		t.Error(problem)
	}

	for _, tc := range []struct{ name, recipe, want string }{
		{"no vet step", "\t@$(MAKE) ci-pr-lint", "has no `go vet -tags <list> ./...` step"},
		{"integration without BUILD_TAGS", "\t@go vet -tags integration ./...", "want $(BUILD_TAGS) included"},
		{"BUILD_TAGS without integration", "\t@go vet -tags \"$(BUILD_TAGS)\" ./...", "want integration included"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := gateVetProblem(tc.recipe); !strings.Contains(got, tc.want) {
				t.Errorf("gateVetProblem = %q, want it to name %q", got, tc.want)
			}
		})
	}
}
