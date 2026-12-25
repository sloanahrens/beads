package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const summaryReport = "example/cut (failed): 0 finished top-level tests, 0.000s total, 0 never started\n"

func TestStepSummaryWritesReport(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"cut/cut_test.go": "package cut\n"})
	failCut := `{"Action":"fail","Package":"example/cut"}` + "\n"
	for _, tc := range []struct{ name, prior string }{{"absent file", ""}, {"existing file", "existing\n"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "summary.md")
			if tc.prior != "" {
				if err := os.WriteFile(path, []byte(tc.prior), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var out strings.Builder
			if err := run([]string{"-root", root}, path, strings.NewReader(failCut), &out); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != tc.prior+summaryReport || out.String() != summaryReport {
				t.Fatalf("read err %v, summary %q, stdout %q; want %q", err, data, out.String(), tc.prior+summaryReport)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("stat err %v, mode %v; want 0600", err, info)
			}
		})
	}
	for _, tc := range []struct{ name, path, stream string }{
		{"without path", "", failCut},
		{"empty report", "summary.md", `{"Action":"pass","Package":"example/cut"}` + "\n"},
	} {
		t.Run(tc.name+" writes nothing", func(t *testing.T) {
			t.Parallel()
			opened := false
			cfg := config{root: root, module: "example", summary: tc.path, open: func(string) (io.WriteCloser, error) { opened = true; return nil, errors.New("unexpected open") }}
			if err := summarize(strings.NewReader(tc.stream), &strings.Builder{}, cfg); err != nil || opened {
				t.Errorf("err %v, opened %v; want no error and no open", err, opened)
			}
		})
	}
}

type summaryStub struct{ writeErr, closeErr error }

func (s summaryStub) Write(p []byte) (int, error) {
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	return len(p), nil
}

func (s summaryStub) Close() error { return s.closeErr }

func TestStepSummaryErrors(t *testing.T) {
	t.Parallel()
	root := fixtureModule(t, map[string]string{"cut/cut_test.go": "package cut\n"})
	failCut := `{"Action":"fail","Package":"example/cut"}` + "\n"
	writeErr, closeErr := errors.New("write failed"), errors.New("close failed")
	for _, tc := range []struct {
		name, summary string
		open          func(string) (io.WriteCloser, error)
		want          error
	}{
		{"open", filepath.Join(t.TempDir(), "missing", "summary.md"), nil, fs.ErrNotExist},
		{"write", "summary.md", func(string) (io.WriteCloser, error) { return summaryStub{writeErr: writeErr}, nil }, writeErr},
		{"close", "summary.md", func(string) (io.WriteCloser, error) { return summaryStub{closeErr: closeErr}, nil }, closeErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := config{root: root, module: "example", summary: tc.summary, open: tc.open}
			if err := summarize(strings.NewReader(failCut), io.Discard, cfg); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
