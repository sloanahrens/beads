// Package protocol contains invariant tests that pin down expected CLI behavior.
//
// Each test asserts a specific rule that the bd CLI must satisfy. When a test
// is skipped, the skip message references the issue tracking the violation.
// Un-skip when the underlying bug is fixed — the test becomes a permanent
// guardrail against re-regression.
package protocol

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/steveyegge/beads/internal/testshard"
	"github.com/steveyegge/beads/internal/testutil"
)

// ---------------------------------------------------------------------------
// Binary build (once per test run)
// ---------------------------------------------------------------------------

var (
	bdPath string
	bdDir  string
	bdOnce sync.Once
	bdErr  error
)

// testDoltPort is set by TestMain when the shared test Dolt server is
// available; workspaces pass their own isolated server's port instead.
var testDoltPort int

func TestMain(m *testing.M) {
	os.Exit(testMainInner(m))
}

func testMainInner(m *testing.M) int {
	os.Setenv("BEADS_TEST_MODE", "1")
	// AD-01: allow protocol tests to connect to the spawned test server.
	os.Setenv("BEADS_TEST_SERVER", "1")
	// be-wr0k: narrow this run to one shard of the package's top-level tests
	// before the container starts, so a bad spec never pays for Docker.
	if err := applyTestShard(); err != nil {
		fmt.Fprintln(os.Stderr, "protocol: "+err.Error())
		return 2
	}
	if err := testutil.EnsureDoltContainerForTestMain(); err != nil {
		fmt.Fprintf(os.Stderr, "WARN: %v, skipping Dolt tests\n", err)
	} else {
		defer testutil.TerminateDoltContainer()
		testDoltPort = testutil.DoltContainerPortInt()
	}

	code := m.Run()

	os.Unsetenv("BEADS_DOLT_PORT")
	os.Unsetenv("BEADS_TEST_MODE")

	if bdDir != "" {
		os.RemoveAll(bdDir)
	}
	return code
}

// shardEnv names the shard of this package's top-level tests to run
// ("i/n", see internal/testshard). Unset runs every test.
const shardEnv = "BD_TEST_SHARD"

// applyTestShard turns BD_TEST_SHARD into a -test.run restriction on the
// top-level tests, so that this package can be split across CI jobs that each
// finish under the integration tier's alarm. Selection is by name
// hash, with no manifest to update as tests are added.
//
// An unset BD_TEST_SHARD changes nothing. A malformed one, or one combined with
// an explicit -test.run, is an error: reinterpreting either would run a
// different set of tests than the caller asked for, and a shard that quietly
// ran everything or nothing would hide the tests it was meant to cover.
func applyTestShard() error {
	spec, ok := os.LookupEnv(shardEnv)
	if !ok {
		return nil
	}
	flag.Parse()
	runGiven := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "test.run" {
			runGiven = true
		}
	})
	if runGiven {
		return fmt.Errorf("%s=%q cannot be combined with -test.run=%q", shardEnv, spec, flag.Lookup("test.run").Value.String())
	}
	index, count, err := testshard.ParseSpec(spec)
	if err != nil {
		return fmt.Errorf("%s: %w", shardEnv, err)
	}
	names, err := testshard.TestNames(".")
	if err != nil {
		return fmt.Errorf("%s=%q: %w", shardEnv, spec, err)
	}
	if err := flag.Set("test.run", testshard.Pattern(names, index, count)); err != nil {
		return fmt.Errorf("%s=%q: setting -test.run: %w", shardEnv, spec, err)
	}
	return nil
}

// requireDoltStore enforces the Dolt-backed store precondition for a test.
// Locally (and in any job where Dolt is best-effort) a missing container skips
// the test, so contributors without Docker stay green. Two cases turn a missing
// store into a hard failure instead of a silent skip:
//
//   - The required contract-corpus CI job sets BEADS_PROTOCOL_REQUIRE_DOLT=1, so
//     it can never report success without exercising the golden or double-run
//     checks when the Dolt container fails to start.
//   - -corpus.update (i.e. `make corpus-regen`) means the caller intends to
//     regenerate the committed corpus. Skipping then would exit 0 while writing
//     nothing, letting a deliberate wire-shape change leave stale committed blobs
//     on disk — the exact footgun the corpus gate exists to prevent. Guarding the
//     intent here (not just in the Makefile) also covers a direct
//     `go test -corpus.update` invocation.
func requireDoltStore(t *testing.T, what string) {
	t.Helper()
	if testDoltPort != 0 {
		return
	}
	if os.Getenv("BEADS_PROTOCOL_REQUIRE_DOLT") == "1" {
		t.Fatalf("%s requires a live Dolt store, but the test container is unavailable and BEADS_PROTOCOL_REQUIRE_DOLT=1; the required contract-corpus job must not skip these checks", what)
	}
	if *updateCorpus {
		t.Fatalf("%s: -corpus.update needs a live Dolt store, but the test container is unavailable; regenerating without it would silently write nothing and leave the committed corpus stale. Start Docker/Dolt, then rerun `make corpus-regen`.", what)
	}
	testutil.SkipOrFailUnavailable(t, "%s: test Dolt server not available", what)
}

// errBuildInputs is a failure to list or open the files ./cmd/bd is built from.
var errBuildInputs = errors.New("build inputs")

// buildBD fails the calling test on any build failure. A skip here would let a
// broken bd build read as a passing package.
func buildBD(t *testing.T) string {
	t.Helper()
	bdOnce.Do(func() {
		bdErr = buildBDBinary(findModuleRoot(t), buildInputs, openBuildInputs)
	})
	if bdErr != nil {
		t.Fatalf("build bd: %v", bdErr)
	}
	return bdPath
}

// buildBDBinary builds bd into bdPath; list and open are parameters so a test
// can drive the build-inputs failure path without running go build.
func buildBDBinary(modRoot string, list func(string) ([]string, error), open func([]string) error) error {
	// Open the build's inputs inside the test run; see openBuildInputs.
	inputs, err := list(modRoot)
	if err == nil {
		err = open(inputs)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errBuildInputs, err)
	}
	bin := "bd-protocol"
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	dir, err := os.MkdirTemp("", "bd-protocol-*")
	if err != nil {
		return err
	}
	bdDir = dir
	bdPath = filepath.Join(dir, bin)
	cmd := exec.Command("go", "build", "-tags", "gms_pure_go", "-o", bdPath, "./cmd/bd")
	cmd.Dir = modRoot
	cmd.Env = buildEnv()

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("go build: %w\n%s", err, out)
	}
	return nil
}

func findModuleRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not determine test file location")
	}
	dir := filepath.Dir(filename)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find go.mod")
		}
		dir = parent
	}
}

// runGoList runs go list with the build's tags and environment, bounded to two
// minutes.
func runGoList(modRoot string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-tags", "gms_pure_go", "-json", "./cmd/bd")
	cmd.Dir = modRoot
	cmd.WaitDelay = time.Second
	// go list reports package directories through $PWD, which can name a symlink
	// of modRoot; pointing it at modRoot keeps every listed path under modRoot.
	// GOWORK=off and an empty GOFLAGS keep the list to this module and the tags
	// already on the command line.
	cmd.Env = append(buildEnv(), "PWD="+modRoot, "GOWORK=off", "GOFLAGS=")
	return cmd.Output()
}

// buildInputs returns the paths the build of ./cmd/bd under modRoot reads: the
// main module's Go, cgo and embedded files, the directory of each, the module
// root, and go.mod and go.sum. It leaves out testdata, _test.go files, packages
// outside the main module, and files the gms_pure_go build tags exclude.
func buildInputs(modRoot string) ([]string, error) {
	out, err := runGoList(modRoot)
	if err != nil {
		// Carry the tail of go list's stderr so a kill under load still says
		// what failed.
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("go list -deps ./cmd/bd: %w\n%s", err, ee.Stderr[max(0, len(ee.Stderr)-2000):])
		}
		return nil, fmt.Errorf("go list -deps ./cmd/bd: %w", err)
	}
	return parseBuildInputs(modRoot, out)
}

// parseBuildInputs reads the go list -json stream out and returns the build
// inputs buildInputs documents. It does no I/O, so a test can pass it malformed
// output.
func parseBuildInputs(modRoot string, out []byte) ([]string, error) {
	type listedPackage struct {
		Dir        string
		GoFiles    []string
		CgoFiles   []string
		EmbedFiles []string
		Module     *struct{ Main bool }
	}
	var inputs []string
	seen := make(map[string]bool)
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			inputs = append(inputs, p)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var pkg listedPackage
		err := dec.Decode(&pkg)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("go list -deps ./cmd/bd: %w", err)
		}
		if pkg.Module == nil || !pkg.Module.Main {
			continue
		}
		for _, files := range [][]string{pkg.GoFiles, pkg.CgoFiles, pkg.EmbedFiles} {
			for _, f := range files {
				p := filepath.Join(pkg.Dir, f)
				add(p)
				add(filepath.Dir(p))
			}
		}
	}
	// go.mod and go.sum sit in the module root, so their directory is the root.
	for _, p := range []string{filepath.Join(modRoot, "go.mod"), filepath.Join(modRoot, "go.sum")} {
		add(p)
		add(filepath.Dir(p))
	}
	return inputs, nil
}

// openBuildInputs opens and closes each listed path, a file or a directory, and
// returns the first error. The go tool keys an opened directory on its listing,
// so added or removed files change the test cache key. It records an open only
// once the test run has started, so buildBD calls this inside a test: an open in
// TestMain before m.Run is lost.
func openBuildInputs(paths []string) error {
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

func buildEnv() []string {
	env := os.Environ()
	if prefix := icuPrefix(); prefix != "" {
		env = append(env,
			"CGO_CFLAGS=-I"+prefix+"/include",
			"CGO_CPPFLAGS=-I"+prefix+"/include",
			"CGO_LDFLAGS=-L"+prefix+"/lib",
		)
	}
	return env
}

func icuPrefix() string {
	out, err := exec.Command("brew", "--prefix", "icu4c").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ---------------------------------------------------------------------------
// Workspace: isolated temp dir with git repo + bd init
// ---------------------------------------------------------------------------

type workspace struct {
	dir string
	bd  string
	t   *testing.T
	// prefix is the id prefix this workspace was initialized with — the
	// interchange tests need it to mint well-formed ids in hand-written
	// JSONL fixtures.
	prefix string
	// doltPort is the host port of this workspace's own Dolt server; empty
	// means no server was started.
	doltPort string
}

// testPrefix returns a unique prefix with a random suffix to ensure each test
// invocation gets its own Dolt database (<prefix>), avoiding cross-test
// pollution and stale data from prior runs.
func testPrefix(t *testing.T) string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return "t" + hex.EncodeToString(b[:]) // e.g. "t1a2b3c4d" — 9 chars, valid SQL identifier
}

// newWorkspaceOnServer returns an empty workspace whose env pins the port
// start returns as its own Dolt server, never testDoltPort.
func newWorkspaceOnServer(t *testing.T, start func(*testing.T) string) *workspace {
	t.Helper()
	return &workspace{t: t, dir: t.TempDir(), doltPort: start(t)}
}

func newWorkspace(t *testing.T) *workspace {
	t.Helper()
	testutil.RequireDoltBinary(t)
	requireDoltStore(t, "protocol workspace")
	// requireDoltStore above fails the test in the integration tier and skips
	// it only in the unit tier; TestMain exits in the integration tier when no
	// container starts, so the isolated helper cannot skip there.
	w := newWorkspaceOnServer(t, func(t *testing.T) string {
		return testutil.StartIsolatedDoltContainerHandle(t).Port
	})
	w.bd = buildBD(t)

	w.git("init")
	w.git("config", "user.name", "protocol-test")
	w.git("config", "user.email", "test@protocol.test")

	if err := os.WriteFile(filepath.Join(w.dir, ".gitkeep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	w.git("add", ".")
	w.git("commit", "-m", "initial")

	prefix := testPrefix(t)
	w.run("init", "--prefix", prefix, "--quiet")
	w.prefix = prefix
	return w
}

func (w *workspace) env() []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + w.dir,
		"GIT_CONFIG_NOSYSTEM=1",
		"BEADS_TEST_MODE=1",
		// This env is a whitelist, so the process-level opt-in does not reach
		// the child. A workspace's own test server already serves beads_test,
		// so creating its database still needs the opt-in.
		"BD_ALLOW_NEW_DATABASE=1",
	}
	if w.doltPort != "" {
		env = append(env, "BEADS_DOLT_PORT="+w.doltPort)
	}
	if v := os.Getenv("TMPDIR"); v != "" {
		env = append(env, "TMPDIR="+v)
	}
	// TZ must reach the child. This env is a whitelist, so without this the bd
	// subprocess inherits no TZ and its time.Local falls back to
	// /etc/localtime, while the TEST process uses its own TZ. Assertions that
	// compute an expectation from the parent's time.Local and compare it to a
	// value the child produced then disagree whenever the two zones differ —
	// see TestProtocol_FieldsRoundTrip, which parses a date-only due_at in
	// time.Local and asserts the stored UTC day. CI passes only because its
	// runners have TZ unset AND a UTC system zone, so both sides agree by
	// accident.
	if v := os.Getenv("TZ"); v != "" {
		env = append(env, "TZ="+v)
	}
	return env
}

func (w *workspace) git(args ...string) {
	w.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = w.dir
	cmd.Env = w.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func (w *workspace) run(args ...string) string {
	w.t.Helper()
	cmd := exec.Command(w.bd, args...)
	cmd.Dir = w.dir
	cmd.Env = w.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("bd %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// tryRun runs a bd command and returns output + error (does not fatal on failure).
func (w *workspace) tryRun(args ...string) (string, error) {
	w.t.Helper()
	cmd := exec.Command(w.bd, args...)
	cmd.Dir = w.dir
	cmd.Env = w.env()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// runExpectError runs bd and expects a non-zero exit code.
// Returns the combined output and exit code.
func (w *workspace) runExpectError(args ...string) (string, int) {
	w.t.Helper()
	cmd := exec.Command(w.bd, args...)
	cmd.Dir = w.dir
	cmd.Env = w.env()
	out, err := cmd.CombinedOutput()
	if err == nil {
		w.t.Fatalf("bd %s: expected non-zero exit, got success\nOutput: %s",
			strings.Join(args, " "), out)
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		w.t.Fatalf("bd %s: unexpected error type: %v", strings.Join(args, " "), err)
	}
	return string(out), exitErr.ExitCode()
}

// create runs bd create --silent and returns the issue ID.
func (w *workspace) create(args ...string) string {
	w.t.Helper()
	allArgs := append([]string{"create", "--silent"}, args...)
	cmd := exec.Command(w.bd, allArgs...)
	cmd.Dir = w.dir
	cmd.Env = w.env()
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = string(ee.Stderr)
		}
		w.t.Fatalf("bd create %s: %v\n%s", strings.Join(args, " "), err, stderr)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		w.t.Fatal("bd create returned empty ID")
	}
	return id
}

// showJSON runs bd show <id> --json and returns the first issue object.
//
// The payload is count-only: labels and dependencies are inline, but comments
// and dependents are reported as comment_count / dependent_count and their
// bodies are omitted. Use showJSONFull to assert on comment or dependent
// content.
func (w *workspace) showJSON(id string) map[string]any {
	w.t.Helper()
	out := w.run("show", id, "--json")
	items := parseJSONOutput(w.t, out)
	if len(items) == 0 {
		w.t.Fatalf("bd show %s --json returned no items", id)
	}
	return items[0]
}

// showJSONFull runs bd show <id> --json with the opt-in relational payloads and
// returns the first issue object — the shape to assert against when a test
// cares about comment or dependent CONTENT rather than counts.
//
// bd show --json has been count-only by default since cfcc95799 ("count-only
// JSON details with opt-in streamed payloads"): materializing every
// comment and dependent made show pathologically slow on hub beads, so the full
// lists moved behind --include-comments / --include-dependents. The data is
// still there — these flags are how you ask for it.
func (w *workspace) showJSONFull(id string) map[string]any {
	w.t.Helper()
	out := w.run("show", id, "--json", "--include-comments", "--include-dependents")
	items := parseJSONOutput(w.t, out)
	if len(items) == 0 {
		w.t.Fatalf("bd show %s --json --include-comments --include-dependents returned no items", id)
	}
	return items[0]
}

// ---------------------------------------------------------------------------
// Assertion and comparison helpers
// ---------------------------------------------------------------------------

// findByID finds an issue in a JSON array by its ID.
func findByID(items []map[string]any, id string) map[string]any {
	for _, item := range items {
		if item["id"] == id {
			return item
		}
	}
	return nil
}

// parseReadyIDs runs bd ready --json and returns the set of issue IDs.
func parseReadyIDs(t *testing.T, w *workspace) map[string]bool {
	t.Helper()
	out := w.run("ready", "--json")
	ids := make(map[string]bool)

	items := parseJSONOutput(t, out)
	for _, m := range items {
		if id, ok := m["id"].(string); ok {
			ids[id] = true
		}
	}
	return ids
}

// requireStringSetEqual asserts that got and want contain exactly the same
// strings (order-independent). On failure it prints missing and unexpected items.
func requireStringSetEqual(t *testing.T, got, want []string, context string) {
	t.Helper()
	sortedGot := append([]string(nil), got...)
	sortedWant := append([]string(nil), want...)
	sort.Strings(sortedGot)
	sort.Strings(sortedWant)

	if slices.Equal(sortedGot, sortedWant) {
		return
	}

	missing, unexpected := setDiff(sortedWant, sortedGot)
	t.Errorf("%s: string set mismatch (got %d, want %d)\n  missing:    %v\n  unexpected: %v",
		context, len(got), len(want), missing, unexpected)
}

// depEdge represents a dependency edge for set comparison.
type depEdge struct {
	issueID     string
	dependsOnID string
}

// requireDepEdgesEqual asserts that the dependency objects contain exactly
// the expected depends-on targets (order-independent).
//
// Handles two JSON formats:
//   - list --json:  objects with "issue_id" and "depends_on_id" fields
//   - show --json:  embedded Issue objects where "id" = the depends-on target
//
// NOTE: This compares targets only, not dependency type (blocks vs
// parent-child etc.). Current protocol tests create one dep type per
// scenario so this is sufficient. If a test needs to distinguish types,
// extend depEdge to include type and compare (target, type) tuples.
func requireDepEdgesEqual(t *testing.T, gotObjs []map[string]any, want []depEdge, context string) {
	t.Helper()

	got := make([]depEdge, 0, len(gotObjs))
	for _, obj := range gotObjs {
		issueID, _ := obj["issue_id"].(string)
		dependsOn, _ := obj["depends_on_id"].(string)
		// show --json embeds the depended-on issue directly; its "id" is the target.
		if dependsOn == "" {
			dependsOn, _ = obj["id"].(string)
		}
		got = append(got, depEdge{issueID: issueID, dependsOnID: dependsOn})
	}

	// Compare only the depends_on_id targets. The issue_id may be empty in
	// the show --json format (it's implicit from the parent), so we compare
	// just the target set to stay format-agnostic.
	gotTargets := make([]string, len(got))
	for i, e := range got {
		gotTargets[i] = e.dependsOnID
	}
	wantTargets := make([]string, len(want))
	for i, e := range want {
		wantTargets[i] = e.dependsOnID
	}
	sort.Strings(gotTargets)
	sort.Strings(wantTargets)

	if slices.Equal(gotTargets, wantTargets) {
		return
	}

	missing, unexpected := setDiff(wantTargets, gotTargets)
	t.Errorf("%s: dep target set mismatch (got %d, want %d)\n  missing:    %v\n  unexpected: %v",
		context, len(got), len(want), missing, unexpected)
}

// requireCommentTextsEqual asserts that the comment objects contain exactly
// the expected text values (order-independent).
//
// NOTE: Uses text as identity, which works when all comment texts in a
// scenario are distinct. If a test creates duplicate-text comments, this
// will undercount — switch to multiset (count occurrences) or compare
// author+text pairs instead.
func requireCommentTextsEqual(t *testing.T, gotObjs []map[string]any, want []string, context string) {
	t.Helper()

	got := make([]string, 0, len(gotObjs))
	for _, obj := range gotObjs {
		if text, ok := obj["text"].(string); ok {
			got = append(got, text)
		}
	}

	sortedGot := append([]string(nil), got...)
	sortedWant := append([]string(nil), want...)
	sort.Strings(sortedGot)
	sort.Strings(sortedWant)

	if slices.Equal(sortedGot, sortedWant) {
		return
	}

	missing, unexpected := setDiff(sortedWant, sortedGot)
	t.Errorf("%s: comment text set mismatch (got %d, want %d)\n  missing:    %v\n  unexpected: %v",
		context, len(got), len(want), missing, unexpected)
}

// setDiff returns items in want but not got (missing) and items in got but
// not want (unexpected). Both inputs must be sorted.
func setDiff(want, got []string) (missing, unexpected []string) {
	wantSet := make(map[string]bool, len(want))
	for _, s := range want {
		wantSet[s] = true
	}
	gotSet := make(map[string]bool, len(got))
	for _, s := range got {
		gotSet[s] = true
	}
	for _, s := range want {
		if !gotSet[s] {
			missing = append(missing, s)
		}
	}
	for _, s := range got {
		if !wantSet[s] {
			unexpected = append(unexpected, s)
		}
	}
	return missing, unexpected
}

func getStringSlice(m map[string]any, key string) []string {
	arr, ok := m[key].([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func getObjectSlice(m map[string]any, key string) []map[string]any {
	arr, ok := m[key].([]any)
	if !ok {
		return nil
	}
	var out []map[string]any
	for _, v := range arr {
		if obj, ok := v.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

func assertField(t *testing.T, issue map[string]any, key, want string) {
	t.Helper()
	got, ok := issue[key].(string)
	if !ok || got == "" {
		t.Errorf("field %q missing or empty in show --json, want %q", key, want)
		return
	}
	if got != want {
		t.Errorf("field %q = %q, want %q", key, got, want)
	}
}

func assertFieldFloat(t *testing.T, issue map[string]any, key string, want float64) {
	t.Helper()
	got, ok := issue[key].(float64)
	if !ok {
		t.Errorf("field %q missing or not a number in show --json, want %v", key, want)
		return
	}
	if got != want {
		t.Errorf("field %q = %v, want %v", key, got, want)
	}
}

func assertFieldPrefix(t *testing.T, issue map[string]any, key, prefix string) {
	t.Helper()
	got, ok := issue[key].(string)
	if !ok || got == "" {
		t.Errorf("field %q missing or empty in show --json, want prefix %q", key, prefix)
		return
	}
	if !strings.HasPrefix(got, prefix) {
		t.Errorf("field %q = %q, want prefix %q", key, got, prefix)
	}
}

// parseEnvelope decodes bd --json stdout, which is always
// {"schema_version": N, "data": ...}, and returns the whole envelope (for the
// tests that check schema_version) and data as a list: an array stays an array,
// an object becomes one element. It fails the test when output is not an
// envelope.
func parseEnvelope(t *testing.T, output string) (map[string]any, []map[string]any) {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		t.Fatalf("bd --json output is not a JSON object: %v\nOutput:\n%s", err, output)
	}
	data, ok := envelope["data"]
	if !ok {
		t.Fatalf("bd --json output has no \"data\" field:\n%s", output)
	}
	items, err := envelopeElements(data)
	if err != nil {
		t.Fatalf("bd --json output: %v\nOutput:\n%s", err, output)
	}
	return envelope, items
}

// envelopeElements returns data as a list of objects: an array of objects
// yields its elements, an object yields itself, and null yields nothing. Any
// other shape is an error, so a reader never mistakes a new shape for "no
// results".
func envelopeElements(data any) ([]map[string]any, error) {
	switch v := data.(type) {
	case nil:
		return nil, nil
	case []any:
		result := make([]map[string]any, 0, len(v))
		for i, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("data[%d] is %T, want an object", i, item)
			}
			result = append(result, m)
		}
		return result, nil
	case map[string]any:
		return []map[string]any{v}, nil
	}
	return nil, fmt.Errorf("data is %T, want an array of objects or an object", data)
}

// parseJSONOutput returns the objects in bd --json stdout. It unwraps the
// {"schema_version": N, "data": ...} envelope; bare arrays and JSONL (bd export)
// are still read for the tests that parse them.
func parseJSONOutput(t *testing.T, output string) []map[string]any {
	t.Helper()

	var envelope map[string]any
	if err := json.Unmarshal([]byte(output), &envelope); err == nil {
		if data, ok := envelope["data"]; ok {
			items, err := envelopeElements(data)
			if err != nil {
				t.Fatalf("bd --json output: %v\nOutput:\n%s", err, output)
			}
			return items
		}
		// Single object without an envelope.
		return []map[string]any{envelope}
	}

	// Try a bare JSON array
	var arr []map[string]any
	if err := json.Unmarshal([]byte(output), &arr); err == nil {
		return arr
	}

	// Fall back to JSONL
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			continue
		}
		arr = append(arr, m)
	}
	return arr
}

// assertSchemaVersion verifies that the output object contains schema_version.
func assertSchemaVersion(t *testing.T, obj map[string]any, context string) {
	t.Helper()
	sv, ok := obj["schema_version"]
	if !ok {
		t.Errorf("%s: missing schema_version field", context)
		return
	}
	if v, ok := sv.(float64); !ok || v < 1 {
		t.Errorf("%s: schema_version = %v, want >= 1", context, sv)
	}
}
