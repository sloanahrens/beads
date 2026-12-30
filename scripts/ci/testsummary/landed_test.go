package main

import (
	"fmt"
	"strings"
	"testing"
)

func eventLine(action, pkg, test string) string {
	return fmt.Sprintf(`{"Action":%q,"Package":%q,"Test":%q}`, action, pkg, test)
}

func TestLandedFailureLinesAcrossPackages(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{
		"alpha/alpha_test.go": "package alpha\nimport \"testing\"\nfunc TestZeta(t *testing.T) {}\n", "beta/beta_test.go": "package beta\nimport \"testing\"\nfunc TestAlpha(t *testing.T) {}\n",
	})
	stream := strings.Join([]string{
		eventLine("run", "example/beta", "TestAlpha"), eventLine("fail", "example/beta", "TestAlpha"), eventLine("fail", "example/beta", ""),
		eventLine("run", "example/alpha", "TestZeta"), eventLine("fail", "example/alpha", "TestZeta"), eventLine("fail", "example/alpha", ""),
	}, "\n") + "\n"
	var out strings.Builder
	if err := summarize(strings.NewReader(stream), &out, config{root: root, module: "example"}); err != nil {
		t.Fatal(err)
	}
	want := "example/alpha (failed): 1 finished top-level tests, 0.000s total, 0 never started\n     0.000s TestZeta\nlanded-test: FAIL alpha TestZeta\n" +
		"example/beta (failed): 1 finished top-level tests, 0.000s total, 0 never started\n     0.000s TestAlpha\nlanded-test: FAIL beta TestAlpha\n"
	if got := out.String(); got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
}

func TestLandedFailureLines(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{
		"sub/sub_test.go": "package sub\nimport \"testing\"\nfunc TestParent(t *testing.T) {}\n", "passskip/x_test.go": "package passskip\nimport \"testing\"\nfunc TestPassed(t *testing.T) {}\nfunc TestSkipped(t *testing.T) {}\n",
		"buildfail/x_test.go": "package buildfail\nimport \"testing\"\nfunc TestNeverRan(t *testing.T) {}\n", "root_test.go": "package example\nimport \"testing\"\nfunc TestRoot(t *testing.T) {}\n",
		"odd/x_test.go": "package odd\nimport \"testing\"\nfunc TestUnfinished(t *testing.T) {}\nfunc Testlower() {}\n",
	})
	for _, tc := range []struct {
		name, want string
		events     []string
	}{
		{"failed subtest prints parent only", "landed-test: FAIL sub TestParent\n", []string{eventLine("run", "example/sub", "TestParent"), eventLine("run", "example/sub", "TestParent/child"), eventLine("fail", "example/sub", "TestParent/child"), eventLine("fail", "example/sub", "TestParent"), eventLine("fail", "example/sub", "")}},
		{"passed and skipped print nothing", "", []string{eventLine("pass", "example/passskip", "TestPassed"), eventLine("skip", "example/passskip", "TestSkipped"), eventLine("fail", "example/passskip", "")}},
		{"failed package with no failed test prints nothing", "", []string{eventLine("fail", "example/buildfail", "")}},
		{"root package dir is dot", "landed-test: FAIL . TestRoot\n", []string{eventLine("run", "example", "TestRoot"), eventLine("fail", "example", "TestRoot"), eventLine("fail", "example", "")}},
		{"unfinished and rejected names print nothing", "", []string{eventLine("run", "example/odd", "TestUnfinished"), eventLine("run", "example/odd", "Testlower"), eventLine("fail", "example/odd", "Testlower"), eventLine("fail", "example/odd", "")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			if err := summarize(strings.NewReader(strings.Join(tc.events, "\n")+"\n"), &out, config{root: root, module: "example"}); err != nil {
				t.Fatal(err)
			}
			var got strings.Builder
			for _, line := range strings.Split(out.String(), "\n") {
				if strings.HasPrefix(line, "landed-test: FAIL ") {
					got.WriteString(line + "\n")
				}
			}
			if got.String() != tc.want {
				t.Errorf("landed-test lines = %q, want %q\nsummary =\n%s", got.String(), tc.want, out.String())
			}
		})
	}
}
