// Command testsummary reads a go test -json stream on stdin and prints, per package
// that failed or did not finish, its finished top-level tests, never-started count
// and slowest. Passed packages print no report; after that it prints, to stdout
// only and not the step summary, a landed-test: PASS line per accepted passed
// top-level test. With -schema-log it also prints, per package in that
// BD_SCHEMA_INIT_LOG file, the empty builds count and total seconds and the
// unreadable count.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
)

const slowestCount = 40

var testName = regexp.MustCompile(`^Test([^a-z].*)?$`)

type config struct {
	root, module, tags, summary, schemaLog string
	open                                   func(string) (io.WriteCloser, error) // nil opens summary with mode 0o600
}

type event struct {
	Action  string
	Package string
	Test    string
	Elapsed float64
}

type testResult struct {
	name    string
	seconds float64
}

type pkgSummary struct {
	outcome  string // package-level pass, fail or skip; empty if the package never finished
	finished []testResult
	failed   map[string]struct{} // top-level tests with a fail event
	passed   map[string]struct{} // top-level tests with a pass event and no later fail or skip
	active   map[string]bool     // tests with no result yet; value is true while paused
	started  map[string]struct{}
}

func main() {
	if err := run(os.Args[1:], os.Getenv("GITHUB_STEP_SUMMARY"), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "testsummary:", err)
		os.Exit(1)
	}
}

func run(args []string, summary string, r io.Reader, w io.Writer) error {
	fs := flag.NewFlagSet("testsummary", flag.ContinueOnError)
	root := fs.String("root", ".", "module root holding go.mod")
	tags := fs.String("tags", "", "comma- or space-separated build tags for test files")
	schemaLog := fs.String("schema-log", "", "BD_SCHEMA_INIT_LOG file to summarize")
	if err := fs.Parse(args); err != nil {
		return err
	}
	module, err := modulePath(*root)
	if err != nil {
		return err
	}
	return summarize(r, w, config{root: *root, module: module, tags: *tags, summary: summary, schemaLog: *schemaLog})
}

func modulePath(root string) (string, error) {
	path := filepath.Join(root, "go.mod")
	data, err := os.ReadFile(path) // #nosec G304 -- go.mod under the -root flag, which scripts/test.sh sets to the repository root
	if err != nil {
		return "", err
	}
	if p := modfile.ModulePath(data); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("%s: no module directive", path)
}

func summarize(r io.Reader, w io.Writer, cfg config) error {
	pkgs := map[string]*pkgSummary{}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 64<<20) // a longer line fails the read instead of being cut
	for sc.Scan() {
		record(pkgs, sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		return err
	}
	text := report(pkgs, cfg)
	if cfg.schemaLog != "" {
		schema, err := schemaSummary(cfg.schemaLog)
		if err != nil {
			return err
		}
		text += schema
	}
	if _, err := io.WriteString(w, text+passedReport(pkgs, cfg)); err != nil {
		return err
	}
	if cfg.summary == "" || text == "" {
		return nil
	}
	if cfg.open == nil {
		cfg.open = func(path string) (io.WriteCloser, error) {
			return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // #nosec G304 -- the runner's GITHUB_STEP_SUMMARY path
		}
	}
	f, err := cfg.open(cfg.summary)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, text)
	return errors.Join(err, f.Close())
}

func record(pkgs map[string]*pkgSummary, line []byte) {
	var ev event
	if json.Unmarshal(line, &ev) != nil || ev.Package == "" {
		return
	}
	s := pkgs[ev.Package]
	if s == nil {
		s = &pkgSummary{active: map[string]bool{}, started: map[string]struct{}{}, failed: map[string]struct{}{}, passed: map[string]struct{}{}}
		pkgs[ev.Package] = s
	}
	if ev.Test != "" {
		switch ev.Action {
		case "run", "cont":
			s.active[ev.Test] = false
			if ev.Action == "run" && !strings.Contains(ev.Test, "/") {
				s.started[ev.Test] = struct{}{}
			}
			return
		case "pause":
			s.active[ev.Test] = true
			return
		}
	}
	if ev.Action != "pass" && ev.Action != "fail" && ev.Action != "skip" {
		return
	}
	if ev.Test == "" {
		s.outcome = ev.Action
		return
	}
	delete(s.active, ev.Test)
	if !strings.Contains(ev.Test, "/") {
		s.finished = append(s.finished, testResult{ev.Test, ev.Elapsed})
		switch ev.Action {
		case "pass":
			s.passed[ev.Test] = struct{}{}
		case "fail":
			s.failed[ev.Test] = struct{}{}
			delete(s.passed, ev.Test)
		default:
			delete(s.passed, ev.Test)
		}
	}
}

// packageDir is the repository-relative directory of pkg: the module's root
// package is ".", and any other package has the module path and slash removed.
func packageDir(pkg, module string) string {
	if pkg == module {
		return "."
	}
	if rel, ok := strings.CutPrefix(pkg, module+"/"); ok {
		return rel
	}
	return pkg
}

func report(pkgs map[string]*pkgSummary, cfg config) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(pkgs)) {
		s := pkgs[name]
		if s.outcome == "pass" || s.outcome == "skip" {
			continue
		}
		state := "did not finish"
		if s.outcome == "fail" {
			state = "failed"
		}
		total := 0.0
		for _, t := range s.finished {
			total += t.seconds
		}
		fmt.Fprintf(&b, "%s (%s): %d finished top-level tests, %.3fs total, ", name, state, len(s.finished), total)
		if never, err := neverStarted(name, cfg, s.started); err != nil {
			fmt.Fprintf(&b, "never started: %v\n", err)
		} else {
			fmt.Fprintf(&b, "%d never started\n", never)
		}
		var running []string
		paused := 0
		for test, isPaused := range s.active {
			if isPaused {
				paused++
			} else {
				running = append(running, test)
			}
		}
		sort.Strings(running)
		if len(running) > 0 {
			fmt.Fprintf(&b, "  running at cut: %s\n", strings.Join(running, ", "))
		}
		if paused > 0 {
			fmt.Fprintf(&b, "  paused and never resumed: %d\n", paused)
		}
		slowest := append([]testResult(nil), s.finished...)
		sort.SliceStable(slowest, func(i, j int) bool { return slowest[i].seconds > slowest[j].seconds })
		for _, t := range slowest[:min(len(slowest), slowestCount)] {
			fmt.Fprintf(&b, "  %8.3fs %s\n", t.seconds, t.name)
		}
		for _, test := range slices.Sorted(maps.Keys(s.failed)) {
			if testName.MatchString(test) {
				fmt.Fprintf(&b, "landed-test: FAIL %s %s\n", packageDir(name, cfg.module), test)
			}
		}
	}
	return b.String()
}

// passedReport prints one landed-test PASS line per top-level test that passed
// and did not fail, in every package, sorted by package then test name.
func passedReport(pkgs map[string]*pkgSummary, cfg config) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(pkgs)) {
		for _, test := range slices.Sorted(maps.Keys(pkgs[name].passed)) {
			if _, failed := pkgs[name].failed[test]; !failed && testName.MatchString(test) {
				fmt.Fprintf(&b, "landed-test: PASS %s %s\n", packageDir(name, cfg.module), test)
			}
		}
	}
	return b.String()
}

// schemaSummary reads a BD_SCHEMA_INIT_LOG file of tab-separated package,
// milliseconds, failed and entry lines and prints, per package, the count and
// total seconds of its empty entries and its unreadable count. migrated lines
// count nothing; any other shape, or an unreadable file, is an error.
func schemaSummary(path string) (string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path comes from the -schema-log flag, which scripts/test.sh sets to the BD_SCHEMA_INIT_LOG file
	if err != nil {
		return "", err
	}
	type totals struct{ empty, emptyMS, unreadable int64 }
	pkgs := map[string]*totals{}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(nil, 64<<20) // a longer line fails the read instead of being cut
	for n := 1; sc.Scan(); n++ {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 4 || f[0] == "" {
			return "", fmt.Errorf("%s:%d: want 4 tab-separated fields, got %d", path, n, len(f))
		}
		ms, msErr := strconv.ParseInt(f[1], 10, 64)
		if msErr != nil || ms < 0 {
			return "", fmt.Errorf("%s:%d: bad milliseconds %q", path, n, f[1])
		}
		if f[2] != "true" && f[2] != "false" {
			return "", fmt.Errorf("%s:%d: bad failed flag %q", path, n, f[2])
		}
		if f[3] != "empty" && f[3] != "migrated" && f[3] != "unreadable" {
			return "", fmt.Errorf("%s:%d: bad entry %q", path, n, f[3])
		}
		t := pkgs[f[0]]
		if t == nil {
			t = &totals{}
			pkgs[f[0]] = t
		}
		if f[3] == "empty" {
			t.empty++
			t.emptyMS += ms
		} else if f[3] == "unreadable" {
			t.unreadable++
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if len(pkgs) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("schema init:\n")
	for _, name := range slices.Sorted(maps.Keys(pkgs)) {
		t := pkgs[name]
		fmt.Fprintf(&b, "  %s: %d empty, %.3fs, %d unreadable\n", name, t.empty, float64(t.emptyMS)/1000, t.unreadable)
	}
	return b.String(), nil
}

func neverStarted(pkg string, cfg config, started map[string]struct{}) (int, error) {
	dir := cfg.root
	if pkg != cfg.module {
		rel, ok := strings.CutPrefix(pkg, cfg.module+"/")
		if !ok || !filepath.IsLocal(filepath.FromSlash(rel)) {
			return 0, fmt.Errorf("package %s is outside module %s", pkg, cfg.module)
		}
		dir = filepath.Join(cfg.root, filepath.FromSlash(rel))
	}
	names, err := countTests(dir, cfg.tags)
	if err != nil {
		return 0, err
	}
	never := len(names)
	for name := range started {
		if _, ok := names[name]; ok {
			never--
		}
	}
	return never, nil
}

// countTests collects Test functions in dir's *_test.go files that build under tags.
func countTests(dir, tags string) (map[string]struct{}, error) {
	ctx := build.Default
	ctx.BuildTags = strings.FieldsFunc(tags, func(r rune) bool { return r == ',' || r == ' ' })
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	found := map[string]struct{}{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, "_test.go") {
			continue
		}
		ok, err := ctx.MatchFile(dir, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, err
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name != "TestMain" && testName.MatchString(fn.Name.Name) {
				found[fn.Name.Name] = struct{}{}
			}
		}
	}
	return found, nil
}
