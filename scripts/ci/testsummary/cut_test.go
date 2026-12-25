package main

import (
	"strings"
	"testing"
)

func TestSummaryNamesRunningAndPaused(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"cut/cut_test.go": "package cut\nimport \"testing\"\nfunc TestRunning(t *testing.T) {}\nfunc TestPaused(t *testing.T) {}\nfunc TestResumed(t *testing.T) {}\n"})
	stream := strings.Join([]string{
		`{"Action":"run","Package":"example/cut","Test":"TestRunning"}`,
		`{"Action":"run","Package":"example/cut","Test":"TestPaused"}`,
		`{"Action":"pause","Package":"example/cut","Test":"TestPaused"}`,
		`{"Action":"run","Package":"example/cut","Test":"TestResumed"}`,
		`{"Action":"pause","Package":"example/cut","Test":"TestResumed"}`,
		`{"Action":"cont","Package":"example/cut","Test":"TestResumed"}`,
		`{"Action":"fail","Package":"example/cut"}`,
	}, "\n") + "\n"
	var out strings.Builder
	if err := summarize(strings.NewReader(stream), &out, config{root: root, module: "example"}); err != nil {
		t.Fatal(err)
	}
	want := "example/cut (failed): 0 finished top-level tests, 0.000s total, 0 never started\n" +
		"  running at cut: TestResumed, TestRunning\n" +
		"  paused and never resumed: 1\n"
	if got := out.String(); got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
}
