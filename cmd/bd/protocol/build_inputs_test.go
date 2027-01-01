package protocol

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestBuildInputsCoverTheBinary(t *testing.T) {
	t.Parallel()
	root := findModuleRoot(t)
	inputs, err := buildInputs(root)
	if err != nil {
		t.Fatalf("buildInputs(%s): %v", root, err)
	}
	for _, want := range []string{
		"go.mod",
		"go.sum",
		"cmd/bd/main.go",
		// An internal package's file, and an embedded non-Go file.
		"internal/config/config.go",
		"cmd/bd/help_supplements/create_graph_plan.md",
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
