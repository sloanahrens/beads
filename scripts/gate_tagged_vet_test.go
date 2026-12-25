package scripts_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// goVetTagged matches a `go vet -tags <list> ./...` step and captures the list.
var goVetTagged = regexp.MustCompile(`go vet -tags\s+(\S+)\s+\./\.\.\.`)

// TestGateVetsTaggedTests pins the gate-lint type-check of the integration-tagged
// test files. The unit tier compiles only untagged files, so a break in one of
// the 133 tagged files passes the gate (be-mo4e and be-oxdo left cmd/bd's
// integration tests uncompilable on main that way). go vet type-checks them
// without running them, so the integration tier stays out of the gate.
func TestGateVetsTaggedTests(t *testing.T) {
	t.Parallel()
	recipe := makeRecipe(t, readRepoFile(t, "../Makefile"), "gate-lint")

	m := goVetTagged.FindStringSubmatch(recipe)
	if m == nil {
		t.Fatalf("make gate-lint has no `go vet -tags <list> ./...` step:\n%s", recipe)
	}
	tags := strings.Split(m[1], ",")
	for _, want := range []string{"gms_pure_go", "integration"} {
		if !slices.Contains(tags, want) {
			t.Errorf("make gate-lint vets with tags %q, want %s included:\n%s", m[1], want, recipe)
		}
	}
}
