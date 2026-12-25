// Command testsummary reads a go test -json stream on stdin and prints, per package
// that failed or did not finish, the count and total seconds of its finished
// top-level tests and the slowest. Packages that passed print nothing.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
)

const slowestCount = 40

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
	active   map[string]bool // tests with no result yet; value is true while paused
}

func main() {
	if err := summarize(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "testsummary:", err)
		os.Exit(1)
	}
}

func summarize(r io.Reader, w io.Writer) error {
	pkgs := map[string]*pkgSummary{}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 64<<20) // a longer line fails the read instead of being cut
	for sc.Scan() {
		record(pkgs, sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		return err
	}
	_, err := io.WriteString(w, report(pkgs))
	return err
}

func record(pkgs map[string]*pkgSummary, line []byte) {
	var ev event
	if json.Unmarshal(line, &ev) != nil || ev.Package == "" {
		return
	}
	s := pkgs[ev.Package]
	if s == nil {
		s = &pkgSummary{active: map[string]bool{}}
		pkgs[ev.Package] = s
	}
	if ev.Test != "" {
		switch ev.Action {
		case "run", "cont":
			s.active[ev.Test] = false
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
	}
}

func report(pkgs map[string]*pkgSummary) string {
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
		fmt.Fprintf(&b, "%s (%s): %d finished top-level tests, %.3fs total\n", name, state, len(s.finished), total)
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
	}
	return b.String()
}
