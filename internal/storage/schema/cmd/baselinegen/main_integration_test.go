//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steveyegge/beads/internal/storage/schema"
	"github.com/steveyegge/beads/internal/testutil"
)

// TestRunMigratesEmptyDatabaseAndWritesBothFiles runs the command against a
// real Dolt server from an empty database and reads both files it writes.
func TestRunMigratesEmptyDatabaseAndWritesBothFiles(t *testing.T) {
	t.Parallel()
	ctr := testutil.StartIsolatedDoltContainerHandle(t)
	if ctr == nil {
		t.Fatal("isolated Dolt container returned no handle")
	}
	ctx := context.Background()
	admin, err := sql.Open("mysql", "root@tcp(127.0.0.1:"+ctr.Port+")/")
	if err != nil {
		t.Fatalf("open admin connection: %v", err)
	}
	defer admin.Close()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE baseline"); err != nil {
		t.Fatalf("CREATE DATABASE baseline: %v", err)
	}
	out := filepath.Join(t.TempDir(), "baseline")
	if err := run(ctx, []string{"--dsn", "root@tcp(127.0.0.1:" + ctr.Port + ")/baseline", "--out", out}); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	script, err := os.ReadFile(filepath.Join(out, baselineName))
	if err != nil {
		t.Fatalf("reading %s: %v", baselineName, err)
	}
	for _, want := range []string{"CREATE TABLE `issues`", "INSERT INTO `schema_migrations`"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("%s lacks %q", baselineName, want)
		}
	}
	if strings.Contains(string(script), "CREATE DATABASE") {
		t.Errorf("%s holds CREATE DATABASE; a baseline names no database", baselineName)
	}
	data, err := os.ReadFile(filepath.Join(out, manifestName))
	if err != nil {
		t.Fatalf("reading %s: %v", manifestName, err)
	}
	var manifest schema.BaselineManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("decoding %s: %v", manifestName, err)
	}
	if err := schema.CheckBaselineManifest(manifest); err != nil {
		t.Fatalf("CheckBaselineManifest = %v", err)
	}
}
