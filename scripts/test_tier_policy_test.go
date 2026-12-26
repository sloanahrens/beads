package scripts_test

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestUnitTierPolicy pins the wiring the be-b23 unit tier depends on. The
// tripwire itself (internal/testtier, called from schema.MigrateUp and
// doltserver.Start) is what fails a new unit-tier test that opens a fresh
// migrated store; this test keeps the wiring that arms it from drifting:
//
//   - make test runs scripts/test.sh and does not opt into Dolt, so the
//     hermetic env exports BD_TEST_TIER=unit (TestHermeticEnvExportsTestTier);
//   - scripts/test.sh links the tier into the bd it prebuilds, because some
//     cmd/bd helpers strip every BEADS_* and BD_* variable before spawning it
//     (a -X flag naming a symbol that does not exist is silently ignored, so
//     the symbol's existence is checked too);
//   - make test-integration opts into Dolt and the integration build tag, and
//     leaves BEADS_TEST_EMBEDDED_DOLT unset so the shared test Dolt container
//     starts (be-613).
func TestUnitTierPolicy(t *testing.T) {
	makefile := readRepoFile(t, "../Makefile")
	testRecipe := makeRecipe(t, makefile, "test")
	if !strings.Contains(testRecipe, "./scripts/test.sh") {
		t.Errorf("make test recipe does not run scripts/test.sh:\n%s", testRecipe)
	}
	for _, forbidden := range []string{"BEADS_TEST_ENV_RUN_DOLT", "BD_TEST_TIER", "TEST_TAGS"} {
		if strings.Contains(testRecipe, forbidden) {
			t.Errorf("make test recipe sets %s; the unit tier must not opt into Dolt:\n%s", forbidden, testRecipe)
		}
	}

	integRecipe := makeRecipe(t, makefile, "test-integration")
	for _, want := range []string{"BEADS_TEST_ENV_RUN_DOLT=1", "TEST_TAGS=integration", "./scripts/test.sh"} {
		if !strings.Contains(integRecipe, want) {
			t.Errorf("make test-integration recipe lacks %q:\n%s", want, integRecipe)
		}
	}
	// be-613: embedded Dolt was removed (be-xu2.2), so the shared test Dolt
	// container is the only store the integration tier can open. Setting this
	// variable made cmd/bd's startTestDoltServer skip that container and fail
	// every store-opening test in require-mode.
	if strings.Contains(integRecipe, "BEADS_TEST_EMBEDDED_DOLT") {
		t.Errorf("make test-integration recipe sets BEADS_TEST_EMBEDDED_DOLT; the tier must let the Dolt container start:\n%s", integRecipe)
	}

	runner := readRepoFile(t, "test.sh")
	for _, want := range []string{
		"beads_test_env_enter",
		"-X github.com/steveyegge/beads/internal/testtier.buildTier=${BD_TEST_TIER}",
	} {
		if !strings.Contains(runner, want) {
			t.Errorf("scripts/test.sh lacks %q", want)
		}
	}

	tier := readRepoFile(t, "../internal/testtier/testtier.go")
	if !regexp.MustCompile(`(?m)^var buildTier string$`).MatchString(tier) {
		t.Error("internal/testtier no longer declares `var buildTier string`; scripts/test.sh's -X link would silently do nothing")
	}
}

func readRepoFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// makeRecipe returns the recipe lines of a Makefile target.
func makeRecipe(t *testing.T, makefile, target string) string {
	t.Helper()
	lines := strings.Split(makefile, "\n")
	for i, line := range lines {
		if line != target+":" {
			continue
		}
		var recipe []string
		for _, l := range lines[i+1:] {
			if !strings.HasPrefix(l, "\t") {
				break
			}
			recipe = append(recipe, l)
		}
		return strings.Join(recipe, "\n")
	}
	t.Fatalf("Makefile has no %q target", target)
	return ""
}

var integTimeoutRE, integVerboseRE = regexp.MustCompile(`TEST_TIMEOUT=\$\$\{TEST_TIMEOUT:-([^}]*)\}`), regexp.MustCompile(`TEST_VERBOSE=\$\$\{TEST_VERBOSE:-([^}]*)\}`)

// TestIntegrationTierPolicy pins the integration recipe's timeout bound and verbosity.
func TestIntegrationTierPolicy(t *testing.T) {
	t.Parallel()
	recipe := makeRecipe(t, readRepoFile(t, "../Makefile"), "test-integration")
	workflow := readWorkflowFile(t, postLandIntegrationPath)
	jobTimeout := postLandScalar(postLandField(postLandField(postLandField(workflow.root, "jobs"), postLandIntegrationJobKey), "timeout-minutes"))
	if faults := integrationTierPolicyFaults(recipe, jobTimeout); len(faults) != 0 {
		t.Errorf("integration tier policy: %v", faults)
	}
	for _, tc := range []struct{ name, recipe, jobTimeout, want string }{
		{"timeout at bound", integTimeoutRE.ReplaceAllLiteralString(recipe, "TEST_TIMEOUT=$${TEST_TIMEOUT:-30m}"), jobTimeout, "not shorter"},
		{"no timeout default", integTimeoutRE.ReplaceAllLiteralString(recipe, ""), jobTimeout, "no default TEST_TIMEOUT"},
		{"bad timeout value", integTimeoutRE.ReplaceAllLiteralString(recipe, "TEST_TIMEOUT=$${TEST_TIMEOUT:-soon}"), jobTimeout, "soon"},
		{"verbose off", integVerboseRE.ReplaceAllLiteralString(recipe, "TEST_VERBOSE=$${TEST_VERBOSE:-0}"), jobTimeout, "TEST_VERBOSE"},
		{"no verbose default", integVerboseRE.ReplaceAllLiteralString(recipe, ""), jobTimeout, "TEST_VERBOSE"},
		{"bad job bound", recipe, "half", "timeout-minutes"},
	} {
		faults := integrationTierPolicyFaults(tc.recipe, tc.jobTimeout)
		if len(faults) != 1 || !strings.Contains(faults[0], tc.want) {
			t.Errorf("%s: faults = %v, want one naming %q", tc.name, faults, tc.want)
		}
	}
}

func integrationTierPolicyFaults(recipe, jobTimeout string) []string {
	jobMinutes, err := strconv.Atoi(jobTimeout)
	if err != nil || jobMinutes <= 0 {
		return []string{fmt.Sprintf("integration job timeout-minutes %q is not a positive number of minutes", jobTimeout)}
	}
	var faults []string
	if m := integTimeoutRE.FindStringSubmatch(recipe); m == nil {
		faults = append(faults, "integration recipe sets no default TEST_TIMEOUT")
	} else if d, err := time.ParseDuration(m[1]); err != nil {
		faults = append(faults, fmt.Sprintf("integration default TEST_TIMEOUT %q: %v", m[1], err))
	} else if d >= time.Duration(jobMinutes)*time.Minute {
		faults = append(faults, fmt.Sprintf("integration default TEST_TIMEOUT %s is not shorter than the job's %dm bound", d, jobMinutes))
	}
	if v := integVerboseRE.FindStringSubmatch(recipe); v == nil || v[1] != "1" {
		faults = append(faults, "integration recipe does not default TEST_VERBOSE to 1")
	}
	return faults
}
