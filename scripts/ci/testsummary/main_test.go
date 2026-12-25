package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func fixtureModule(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module example\n"
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSummaryOfCutPackage(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{
		"cut/cut_test.go": "package cut\nimport \"testing\"\nfunc TestQuick(t *testing.T) {}\nfunc TestSlow(t *testing.T) {}\n",
	})
	stream := strings.Join([]string{
		`{"Action":"pass","Package":"example/passed","Elapsed":9.5}`,
		`{"Action":"run","Package":"example/cut","Test":"TestQuick"}`,
		`{"Action":"run","Package":"example/cut","Test":"TestQuick"}`,
		`{"Action":"pass","Package":"example/cut","Test":"TestQuick","Elapsed":0.25}`,
		`{"Action":"run","Package":"example/cut","Test":"TestSlow"}`,
		`{"Action":"pass","Package":"example/cut","Test":"TestSlow/sub","Elapsed":30}`,
		`this line is not JSON`,
		`{"Action":"pass","Package":"example/cut","Test":"TestSlow","Elapsed":12.5}`,
		`{"Action":"output","Package":"example/cut","Output":"panic: test timed out after 20m0s\n"}`,
	}, "\n") + "\n"
	var out strings.Builder
	if err := summarize(strings.NewReader(stream), &out, config{root: root, module: "example"}); err != nil {
		t.Fatal(err)
	}
	want := "example/cut (did not finish): 2 finished top-level tests, 12.750s total, 0 never started\n" +
		"    12.500s TestSlow\n" +
		"     0.250s TestQuick\n"
	if got := out.String(); got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
}

func TestSummaryKeepsFortySlowest(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"many/many_test.go": "package many\nimport \"testing\"\n" + strings.Repeat("func TestX(t *testing.T) {}\n", 45)})
	var stream strings.Builder
	for i := 1; i <= 45; i++ {
		fmt.Fprintf(&stream, `{"Action":"pass","Package":"example/many","Test":"Test%d","Elapsed":%d}`+"\n", i, i)
	}
	stream.WriteString(`{"Action":"fail","Package":"example/many"}` + "\n")
	var out strings.Builder
	if err := summarize(strings.NewReader(stream.String()), &out, config{root: root, module: "example"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(got) != 1+slowestCount {
		t.Fatalf("got %d lines, want header plus %d", len(got), slowestCount)
	}
	if want := fmt.Sprintf("  %8.3fs %s", 45.0, "Test45"); got[1] != want {
		t.Errorf("first row = %q, want %q", got[1], want)
	}
	if want := fmt.Sprintf("  %8.3fs %s", 6.0, "Test6"); got[len(got)-1] != want {
		t.Errorf("last row = %q, want %q", got[len(got)-1], want)
	}
}

func TestSummaryReadErrorIsReturned(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if err := summarize(iotest.ErrReader(errors.New("pipe broke")), &out, config{}); err == nil {
		t.Error("summarize returned nil error for a failing reader")
	}
}

func TestSummaryNeverStarted(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{
		"cut/a_test.go":       "package cut\nimport \"testing\"\nfunc TestStarted(t *testing.T) {}\nfunc TestNeverRan(t *testing.T) {}\nfunc TestAlsoNeverRan(t *testing.T) {}\n",
		"cut/example_test.go": "package cut\nfunc ExampleStarted() {}\n",
		"cut/tagged_test.go":  "//go:build integration\n\npackage cut\nimport \"testing\"\nfunc TestIntegrationOnly(t *testing.T) {}\n",
		"badbuild/x_test.go":  "//go:build (\n\npackage badbuild\n",
		"badsyntax/x_test.go": "package badsyntax\n\nfunc TestBroken(\n",
	})
	_, missingErr := os.ReadDir(filepath.Join(root, "missing"))
	fail := func(pkg string) string { return `{"Action":"fail","Package":"` + pkg + `"}` + "\n" }
	started := `{"Action":"run","Package":"example/cut","Test":"TestStarted"}` + "\n" + `{"Action":"run","Package":"example/cut","Test":"ExampleStarted"}` + "\n" + `{"Action":"pass","Package":"example/cut","Test":"ExampleStarted"}` + "\n" + fail("example/cut")
	for _, tc := range []struct{ name, tags, events, want string }{
		{"without tag", "", started, "2 never started\n  running at cut: TestStarted\n"},
		{"with tag", "integration", started, "3 never started\n  running at cut: TestStarted\n"},
		{"unlistable dir", "", fail("example/missing"), "never started: " + fmt.Sprint(missingErr) + "\n"},
		{"outside module", "", fail("other/cut"), "never started: package other/cut is outside module example\n"},
		{"path traversal", "", fail("example/../cut"), "never started: package example/../cut is outside module example\n"},
		{"bad build constraint", "", fail("example/badbuild"), "never started: "},
		{"bad syntax", "", fail("example/badsyntax"), "never started: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			if err := summarize(strings.NewReader(tc.events), &out, config{root: root, module: "example", tags: tc.tags}); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if !strings.Contains(got, tc.want) || (strings.HasSuffix(tc.want, "never started: ") && strings.HasSuffix(got, "never started: \n")) {
				t.Errorf("summary = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRun(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"cut/cut_test.go": "package cut\nimport \"testing\"\nfunc TestNeverStarts(t *testing.T) {}\n"})
	failCut := `{"Action":"fail","Package":"example/cut"}` + "\n"
	summaryPath := filepath.Join(t.TempDir(), "summary.md")
	var out strings.Builder
	if err := run([]string{"-root", root}, summaryPath, strings.NewReader(failCut), &out); err != nil {
		t.Fatal(err)
	}
	summary, err := os.ReadFile(summaryPath)
	if err != nil || string(summary) != out.String() || !strings.Contains(out.String(), "1 never started") {
		t.Fatalf("stdout = %q, summary = %q, err %v; want one never-started test in both", out.String(), summary, err)
	}
	noModule := t.TempDir()
	if err := os.WriteFile(filepath.Join(noModule, "go.mod"), []byte("go 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, root, summary string }{
		{"missing go.mod", t.TempDir(), ""},
		{"no module directive", noModule, ""},
		{"unwritable summary", root, filepath.Join(t.TempDir(), "missing", "summary.md")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var b strings.Builder
			if err := run([]string{"-root", tc.root}, tc.summary, strings.NewReader(failCut), &b); err == nil {
				t.Error("run returned nil error")
			}
		})
	}
}
