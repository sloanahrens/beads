package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

// fakeGoList returns a go list -json stream for cmd/bd, an internal package,
// and a package from another module that must be left out.
func fakeGoList(t *testing.T, root string) []byte {
	t.Helper()
	quoted := func(p string) string {
		b, err := json.Marshal(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			t.Fatalf("marshal %q: %v", p, err)
		}
		return string(b)
	}
	return []byte(fmt.Sprintf(`{"Dir":%s,"GoFiles":["main.go"],"EmbedFiles":["help_supplements/create_graph_plan.md"],"Module":{"Main":true}}
{"Dir":%s,"GoFiles":["config.go"],"CgoFiles":["cgo.go"],"Module":{"Main":true}}
{"Dir":%s,"GoFiles":["other.go"],"Module":{"Main":false}}
`, quoted("cmd/bd"), quoted("internal/config"), quoted("deps/other")))
}

func TestBuildInputsCoverTheBinary(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	out := fakeGoList(t, root)
	inputs, err := buildInputsWith(root, func(string) ([]byte, error) { return out, nil })
	if err != nil {
		t.Fatalf("buildInputsWith: %v", err)
	}
	for _, want := range []string{
		"go.mod",
		"go.sum",
		"cmd/bd/main.go",
		"internal/config/config.go",
		"internal/config/cgo.go",
		"cmd/bd/help_supplements/create_graph_plan.md",
	} {
		if p := filepath.Join(root, filepath.FromSlash(want)); !slices.Contains(inputs, p) {
			t.Errorf("build inputs lack %s", want)
		}
	}
	if p := filepath.Join(root, filepath.FromSlash("deps/other/other.go")); slices.Contains(inputs, p) {
		t.Errorf("build inputs include %s from another module", p)
	}
}

func TestBuildInputsRefusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		run  func(t *testing.T) error
	}{
		{"module root go list cannot load", func(t *testing.T) error {
			_, err := buildInputsWith(t.TempDir(), func(string) ([]byte, error) {
				return nil, errors.New("go: cannot find main module")
			})
			return err
		}},
		{"malformed go list output", func(t *testing.T) error {
			_, err := buildInputsWith(t.TempDir(), func(string) ([]byte, error) {
				return []byte("{"), nil
			})
			return err
		}},
		{"listed path that does not exist", func(t *testing.T) error {
			return openBuildInputs([]string{filepath.Join(t.TempDir(), "missing.go")})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.run(t); err == nil {
				t.Error("got nil error, want one")
			}
		})
	}
}

func TestBuildBDFailsOnUnusableInputs(t *testing.T) {
	t.Parallel()
	root, missing := t.TempDir(), filepath.Join(t.TempDir(), "missing.go")
	tests := []struct {
		name string
		list func(string) ([]string, error)
	}{
		{"list fails", func(string) ([]string, error) { return nil, errors.New("go list failed") }},
		{"open fails", func(string) ([]string, error) { return []string{missing}, nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := buildBDBinary(root, tt.list, openBuildInputs)
			if !errors.Is(err, errBuildInputs) {
				t.Fatalf("error = %v, want errBuildInputs", err)
			}
		})
	}
}
