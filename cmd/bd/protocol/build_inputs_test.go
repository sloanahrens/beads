package protocol

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuildInputsCoverTheBinary(t *testing.T) {
	t.Parallel()
	root := findModuleRoot(t)
	inputs, err := buildInputs(root)
	if err != nil {
		t.Fatalf("buildInputs: %v", err)
	}
	if err := openBuildInputs(inputs); err != nil {
		t.Fatalf("openBuildInputs: %v", err)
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
		want string
	}{
		{"unparsable go.mod", func(t *testing.T) error {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := buildInputs(root)
			return err
		}, "go.mod"},
		{"malformed go list output", func(t *testing.T) error {
			_, err := parseBuildInputs(t.TempDir(), []byte("{"))
			return err
		}, "go list"},
		{"listed path that does not exist", func(t *testing.T) error {
			return openBuildInputs([]string{filepath.Join(t.TempDir(), "missing.go")})
		}, "missing.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.run(t)
			if err == nil {
				t.Fatalf("got nil error, want one")
			}
			if tt.want != "" && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to name %q", err, tt.want)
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
