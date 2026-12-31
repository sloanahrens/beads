package scripts_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/mod/modfile"
)

// checkScripttestsGone reports what scripttests leftovers or unreadable inputs remain in tree.
func checkScripttestsGone(tree fs.FS) error {
	cmdEntries, err := fs.ReadDir(tree, "cmd/bd")
	if err != nil {
		return fmt.Errorf("read cmd/bd: %w", err)
	}
	for _, entry := range cmdEntries {
		if entry.Name() == "scripttest_test.go" {
			return errors.New("cmd/bd/scripttest_test.go still exists")
		}
	}
	entries, err := fs.ReadDir(tree, "cmd/bd/testdata")
	if err != nil {
		return fmt.Errorf("read cmd/bd/testdata: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".txt") {
			return fmt.Errorf("cmd/bd/testdata/%s still exists", entry.Name())
		}
	}
	data, err := fs.ReadFile(tree, "go.mod")
	if err != nil {
		return fmt.Errorf("read go.mod: %w", err)
	}
	mf, err := modfile.Parse("go.mod", data, nil)
	if err != nil {
		return fmt.Errorf("parse go.mod: %w", err)
	}
	for _, req := range mf.Require {
		if req.Mod.Path == "rsc.io/script" {
			return errors.New("go.mod still requires rsc.io/script")
		}
	}
	return nil
}

func TestScripttestsAreGone(t *testing.T) {
	t.Parallel()
	if err := checkScripttestsGone(os.DirFS(sourceRepoRoot(t))); err != nil {
		t.Fatalf("scripttests tag must stay deleted: %v", err)
	}
}

func cleanScripttestsTree() fstest.MapFS {
	return fstest.MapFS{
		"go.mod":                                {Data: []byte("module example.com/m\n\ngo 1.26\n\nrequire (\n\tcharm.land/huh/v2 v2.0.3\n)\n")},
		"cmd/bd/main.go":                        {Data: []byte("package main\n")},
		"cmd/bd/testdata/cook/tree.golden.json": {Data: []byte("{}\n")},
	}
}

func TestCheckScripttestsGone(t *testing.T) {
	t.Parallel()
	const requiresBlock = "module example.com/m\n\nrequire (\n\trsc.io/script v0.0.2\n)\n"
	tests := []struct {
		name    string
		set     map[string]string
		del     []string
		wantErr string
	}{
		{name: "all gone"},
		{name: "scripttest_test.go present", set: map[string]string{"cmd/bd/scripttest_test.go": "package main\n"}, wantErr: "cmd/bd/scripttest_test.go still exists"},
		{name: "testdata text file present", set: map[string]string{"cmd/bd/testdata/show.txt": "$ bd show\n"}, wantErr: "cmd/bd/testdata/show.txt still exists"},
		{name: "go.mod requires rsc.io/script", set: map[string]string{"go.mod": requiresBlock}, wantErr: "go.mod still requires rsc.io/script"},
		{name: "go.mod malformed", set: map[string]string{"go.mod": "not a go.mod\n"}, wantErr: "parse go.mod"},
		{name: "go.mod missing", del: []string{"go.mod"}, wantErr: "read go.mod"},
		{name: "cmd/bd missing", del: []string{"cmd/bd/main.go", "cmd/bd/testdata/cook/tree.golden.json"}, wantErr: "read cmd/bd"},
		{name: "testdata directory missing", del: []string{"cmd/bd/testdata/cook/tree.golden.json"}, wantErr: "read cmd/bd/testdata"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			tree := cleanScripttestsTree()
			for path, content := range test.set {
				tree[path] = &fstest.MapFile{Data: []byte(content)}
			}
			for _, path := range test.del {
				delete(tree, path)
			}
			err := checkScripttestsGone(tree)
			if err == nil && test.wantErr != "" || err != nil && (test.wantErr == "" || !strings.Contains(err.Error(), test.wantErr)) {
				t.Fatalf("checkScripttestsGone() = %v, wantErr %q", err, test.wantErr)
			}
		})
	}
}
