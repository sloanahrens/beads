package scripts_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

const historicalHarnessKept = "legacy-bridge-test.sh"

// checkHistoricalUpgradeHarnessGone reports every leftover of the deleted
// historical upgrade harness in fsys, failing closed on unreadable inputs.
func checkHistoricalUpgradeHarnessGone(fsys fs.FS) error {
	entries, err := fs.ReadDir(fsys, "scripts/migration-test")
	if err != nil {
		return fmt.Errorf("read scripts/migration-test: %w", err)
	}
	var problems []string
	kept := false
	for _, entry := range entries {
		if entry.Name() == historicalHarnessKept {
			kept = true
			continue
		}
		problems = append(problems, "scripts/migration-test/"+entry.Name()+" still exists")
	}
	if !kept {
		problems = append(problems, "scripts/migration-test/"+historicalHarnessKept+" is missing")
	}
	makefile, err := fs.ReadFile(fsys, "Makefile")
	if err != nil {
		return fmt.Errorf("read Makefile: %w", err)
	}
	if strings.Contains(string(makefile), "test-migration") {
		problems = append(problems, "Makefile still names test-migration")
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func TestHistoricalUpgradeHarnessIsGone(t *testing.T) {
	t.Parallel()
	if err := checkHistoricalUpgradeHarnessGone(os.DirFS(sourceRepoRoot(t))); err != nil {
		t.Fatalf("historical upgrade harness is still present: %v", err)
	}
}

func TestCheckHistoricalHarnessGone(t *testing.T) {
	t.Parallel()
	base := func() fstest.MapFS {
		return fstest.MapFS{"Makefile": {Data: []byte("all:\n")}, "scripts/migration-test/legacy-bridge-test.sh": {Data: []byte("#!/usr/bin/env bash\n")}}
	}
	for _, tc := range []struct {
		name    string
		set     map[string]string
		del     []string
		wantErr string
	}{
		{name: "clean tree"},
		{name: "catalog README", set: map[string]string{"scripts/migration-test/catalog/README.md": "# catalog\n"}, wantErr: "scripts/migration-test/catalog still exists"},
		{name: "catalog main", set: map[string]string{"scripts/migration-test/catalog/main.go": "package main\n"}, wantErr: "scripts/migration-test/catalog still exists"},
		{name: "catalog main test", set: map[string]string{"scripts/migration-test/catalog/main_test.go": "package main\n"}, wantErr: "scripts/migration-test/catalog still exists"},
		{name: "historical upgrade script", set: map[string]string{"scripts/migration-test/historical-dolt-upgrade-test.sh": "#!/bin/sh\n"}, wantErr: "scripts/migration-test/historical-dolt-upgrade-test.sh still exists"},
		{name: "binary lib", set: map[string]string{"scripts/migration-test/lib/binary.sh": "#!/bin/bash\n"}, wantErr: "scripts/migration-test/lib still exists"},
		{name: "versions lib", set: map[string]string{"scripts/migration-test/lib/versions.sh": "#!/bin/bash\n"}, wantErr: "scripts/migration-test/lib still exists"},
		{name: "release catalog", set: map[string]string{"scripts/migration-test/release-catalog.json": "{}\n"}, wantErr: "scripts/migration-test/release-catalog.json still exists"},
		{name: "run script", set: map[string]string{"scripts/migration-test/run.sh": "#!/bin/sh\n"}, wantErr: "scripts/migration-test/run.sh still exists"},
		{name: "Makefile names test-migration", set: map[string]string{"Makefile": "test-migration: build\n"}, wantErr: "Makefile still names test-migration"},
		{name: "kept bridge test missing", set: map[string]string{"scripts/migration-test/run.sh": "#!/bin/sh\n"}, del: []string{"scripts/migration-test/legacy-bridge-test.sh"}, wantErr: "scripts/migration-test/legacy-bridge-test.sh is missing"},
		{name: "Makefile missing", del: []string{"Makefile"}, wantErr: "read Makefile:"},
		{name: "migration-test directory missing", del: []string{"scripts/migration-test/legacy-bridge-test.sh"}, wantErr: "read scripts/migration-test:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tree := base()
			for path, content := range tc.set {
				tree[path] = &fstest.MapFile{Data: []byte(content)}
			}
			for _, path := range tc.del {
				delete(tree, path)
			}
			err := checkHistoricalUpgradeHarnessGone(tree)
			if (tc.wantErr == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("checkHistoricalUpgradeHarnessGone() = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}
