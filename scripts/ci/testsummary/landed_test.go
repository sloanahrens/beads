package main

import (
	"fmt"
	"os"
	"path/filepath"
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
		{"passed prints PASS, skipped prints nothing", "landed-test: PASS passskip TestPassed\n", []string{eventLine("pass", "example/passskip", "TestPassed"), eventLine("skip", "example/passskip", "TestSkipped"), eventLine("fail", "example/passskip", "")}},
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
				if strings.HasPrefix(line, "landed-test: ") {
					got.WriteString(line + "\n")
				}
			}
			if got.String() != tc.want {
				t.Errorf("landed-test lines = %q, want %q\nsummary =\n%s", got.String(), tc.want, out.String())
			}
		})
	}
}

func TestLandedPassLinesAcrossPackages(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"fail/f_test.go": "package fail\nimport \"testing\"\nfunc TestFailed(t *testing.T) {}\nfunc TestPassed(t *testing.T) {}\n"})
	summary := filepath.Join(t.TempDir(), "summary.md")
	stream := strings.Join([]string{
		eventLine("run", "example/fail", "TestFailed"), eventLine("fail", "example/fail", "TestFailed"),
		eventLine("run", "example/fail", "TestPassed"), eventLine("pass", "example/fail", "TestPassed"),
		eventLine("fail", "example/fail", ""),
		eventLine("pass", "example/pass", "TestAlpha"), eventLine("pass", "example/pass", "Testlower"), eventLine("skip", "example/pass", "TestSkipped"),
		eventLine("pass", "example/pass", "TestParent/child"), eventLine("pass", "example/pass", "TestParent"),
		eventLine("pass", "example/pass", ""),
	}, "\n") + "\n"
	var out strings.Builder
	if err := run([]string{"-root", root}, summary, strings.NewReader(stream), &out); err != nil {
		t.Fatal(err)
	}
	want := "example/fail (failed): 2 finished top-level tests, 0.000s total, 0 never started\n" +
		"     0.000s TestFailed\n     0.000s TestPassed\nlanded-test: FAIL fail TestFailed\n" +
		"landed-test: PASS fail TestPassed\nlanded-test: PASS pass TestAlpha\nlanded-test: PASS pass TestParent\n"
	if got := out.String(); got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
	if data, err := os.ReadFile(summary); err != nil || strings.Contains(string(data), "landed-test: PASS") {
		t.Errorf("step summary read err %v, file = %q; want no PASS line", err, data)
	}
}

func TestLandedPassAndFailSameName(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"p/p_test.go": "package p\nimport \"testing\"\nfunc TestBoth(t *testing.T) {}\n"})
	for _, events := range []string{
		eventLine("pass", "example/p", "TestBoth") + "\n" + eventLine("fail", "example/p", "TestBoth"),
		eventLine("fail", "example/p", "TestBoth") + "\n" + eventLine("pass", "example/p", "TestBoth"),
	} {
		var out strings.Builder
		if err := summarize(strings.NewReader(events+"\n"+eventLine("fail", "example/p", "")+"\n"), &out, config{root: root, module: "example"}); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); !strings.Contains(got, "landed-test: FAIL p TestBoth\n") || strings.Contains(got, "landed-test: PASS") {
			t.Errorf("summary = %q, want FAIL line and no PASS line", got)
		}
	}
}
