package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func fixtureModule(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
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
		"     0.250s TestQuick\n" +
		"landed-test: PASS cut TestQuick\n" +
		"landed-test: PASS cut TestSlow\n"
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
	if len(got) != 1+slowestCount+45 {
		t.Fatalf("got %d lines, want header, %d slowest and 45 PASS", len(got), slowestCount)
	}
	if want := fmt.Sprintf("  %8.3fs %s", 45.0, "Test45"); got[1] != want {
		t.Errorf("first row = %q, want %q", got[1], want)
	}
	if want := fmt.Sprintf("  %8.3fs %s", 6.0, "Test6"); got[slowestCount] != want {
		t.Errorf("last row = %q, want %q", got[slowestCount], want)
	}
	if pass := got[1+slowestCount:]; !slices.IsSorted(pass) || pass[0] != "landed-test: PASS many Test1" || pass[44] != "landed-test: PASS many Test9" {
		t.Errorf("PASS lines = %q, want sorted lines from Test1 to Test9", pass)
	}
}

func TestSummaryReadErrorIsReturned(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if err := summarize(iotest.ErrReader(errors.New("pipe broke")), &out, config{}); err == nil {
		t.Error("summarize returned nil error for a failing reader")
	}
}

func TestSchemaInitSummary(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"cut/cut_test.go": "package cut\n"})
	log := filepath.Join(t.TempDir(), "init.log")
	content := "example/cut\t1500\tfalse\tempty\n" +
		"example/cut\t2500\tfalse\tmigrated\n" +
		"example/cut\t500\ttrue\tunreadable\n" +
		"example/migrated\t9000\tfalse\tmigrated\n" +
		"example/passed\t400\tfalse\tempty\n" +
		"example/passed\t600\ttrue\tempty\n"
	if err := os.WriteFile(log, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	stream := `{"Action":"pass","Package":"example/passed"}` + "\n" + `{"Action":"fail","Package":"example/cut"}` + "\n"
	var out strings.Builder
	if err := run([]string{"-root", root, "-schema-log", log}, "", strings.NewReader(stream), &out); err != nil {
		t.Fatal(err)
	}
	want := "example/cut (failed): 0 finished top-level tests, 0.000s total, 0 never started\n" +
		"schema init:\n" +
		"  example/cut: 1 empty, 1.500s, 1 unreadable\n" +
		"  example/migrated: 0 empty, 0.000s, 0 unreadable\n" +
		"  example/passed: 2 empty, 1.000s, 0 unreadable\n"
	if got := out.String(); got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
}

func TestSchemaInitSummaryErrors(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"cut/cut_test.go": "package cut\n"})
	failCut := `{"Action":"fail","Package":"example/cut"}` + "\n"
	notDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, content, want string }{
		{"too few fields", "example/cut\t10\tfalse\n", "want 4 tab-separated fields"},
		{"empty package", "\t10\tfalse\tempty\n", "want 4 tab-separated fields"},
		{"bad milliseconds", "example/cut\tx\tfalse\tempty\n", "bad milliseconds"},
		{"negative milliseconds", "example/cut\t-1\tfalse\tempty\n", "bad milliseconds"},
		{"bad failed flag", "example/cut\t10\tyes\tempty\n", "bad failed flag"},
		{"unknown entry", "example/cut\t10\tfalse\tother\n", "bad entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			log := filepath.Join(t.TempDir(), "init.log")
			if err := os.WriteFile(log, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			err := run([]string{"-root", root, "-schema-log", log}, "", strings.NewReader(failCut), &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
				t.Errorf("err = %v, out = %q; want error containing %q and no output", err, out.String(), tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name, path string
		want       error
	}{
		{"missing file", filepath.Join(t.TempDir(), "missing.log"), os.ErrNotExist},
		{"unreadable file", filepath.Join(notDir, "init.log"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			err := run([]string{"-root", root, "-schema-log", tc.path}, "", strings.NewReader(failCut), &out)
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) || out.Len() != 0 {
				t.Errorf("err = %v, out = %q; want %v and no output", err, out.String(), tc.want)
			}
		})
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
		{"bad build constraint", "", fail("example/badbuild"), "example/badbuild (failed): 0 finished top-level tests, 0.000s total, never started: x_test.go: parsing //go:build line: missing close paren\n"},
		{"bad syntax", "", fail("example/badsyntax"), "example/badsyntax (failed): 0 finished top-level tests, 0.000s total, never started: " + filepath.Join(root, "badsyntax/x_test.go") + ":3:18: expected ')', found 'EOF'\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			if err := summarize(strings.NewReader(tc.events), &out, config{root: root, module: "example", tags: tc.tags}); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if !strings.Contains(got, tc.want) {
				t.Errorf("summary = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRun(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"cut/cut_test.go": "package cut\nimport \"testing\"\nfunc TestNeverStarts(t *testing.T) {}\n"})
	failCut := `{"Action":"fail","Package":"example/cut"}` + "\n"
	var out strings.Builder
	if err := run([]string{"-root", root}, "", strings.NewReader(failCut), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 never started") {
		t.Fatalf("stdout = %q, want one never-started test", out.String())
	}
	noModule := t.TempDir()
	if err := os.WriteFile(filepath.Join(noModule, "go.mod"), []byte("go 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, root string }{
		{"missing go.mod", t.TempDir()},
		{"no module directive", noModule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var b strings.Builder
			if err := run([]string{"-root", tc.root}, "", strings.NewReader(failCut), &b); err == nil {
				t.Error("run returned nil error")
			}
		})
	}
}

func TestRunReadsModulePathForms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, gomod string }{
		{"double-quoted module path", "module \"example\"\n"},
		{"backtick-quoted module path", "module `example`\n"},
		{"comment after module path", "module example // trailing comment\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(tc.gomod), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "cut_test.go"), []byte("package example\nimport \"testing\"\nfunc TestNever(t *testing.T) {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			fail := `{"Action":"fail","Package":"example"}` + "\n"
			if err := run([]string{"-root", root}, "", strings.NewReader(fail), &out); err != nil {
				t.Fatal(err)
			}
			want := "example (failed): 0 finished top-level tests, 0.000s total, 1 never started\n"
			if got := out.String(); got != want {
				t.Errorf("summary = %q, want %q", got, want)
			}
		})
	}
}

func TestFixtureModuleLeavesMapUnchanged(t *testing.T) {
	t.Parallel()
	files := map[string]string{"cut/cut_test.go": "package cut\n"}
	fixtureModule(t, files)
	if _, ok := files["go.mod"]; ok || len(files) != 1 {
		t.Errorf("fixtureModule changed the map it was given: %v", files)
	}
}
