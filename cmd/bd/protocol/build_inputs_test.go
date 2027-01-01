package protocol

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestBuildInputsCoverTheBinary(t *testing.T) {
	t.Parallel()
	root := findModuleRoot(t)
	inputs, err := buildInputs(root)
	if err != nil {
		t.Fatalf("buildInputs: %v", err)
	}
	// "." is the module root directory; the list must hold it and the cmd/bd directory.
	for _, want := range []string{
		"go.mod",
		"go.sum",
		"cmd/bd/main.go",
		"internal/config/config.go",
		"cmd/bd/help_supplements/create_graph_plan.md",
		".",
		"cmd/bd",
	} {
		if p := filepath.Join(root, filepath.FromSlash(want)); !slices.Contains(inputs, p) {
			t.Errorf("build inputs lack %s", want)
		}
	}
}

func TestBuildInputsRefusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		run  func(t *testing.T) error
	}{
		{"module root go list cannot load", func(t *testing.T) error {
			_, err := buildInputs(t.TempDir())
			return err
		}},
		{"malformed go list output", func(t *testing.T) error {
			_, err := parseBuildInputs(t.TempDir(), []byte("{"))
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
