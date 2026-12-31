//go:build cgo

package main

import (
	"testing"
)

// TestMigrateCommand removed: detectDatabases, getDBVersion, formatDBList, dbInfo
// were removed in Dolt-native pruning. Migration is now handled by bd init --from-jsonl.

// TestFormatDBList removed: formatDBList and dbInfo types were removed.

func TestMigrateSchemaFlagBoundaries(t *testing.T) {
	// Registration only: strict subprocess tests use the unique root persistent
	// --format=json alias because duplicate local --json registration can shadow
	// whether PersistentPreRunE sees the root flag as explicitly set.
	for _, name := range []string{"inspect", "dry-run"} {
		if flag := migrateSchemaCmd.Flags().Lookup(name); flag != nil {
			t.Errorf("migrate schema unexpectedly registers local --%s", name)
		}
	}
	for _, name := range []string{"json", "force"} {
		if flag := migrateSchemaCmd.Flags().Lookup(name); flag == nil {
			t.Errorf("migrate schema must register local --%s", name)
		}
	}
	if flag := rootCmd.PersistentFlags().Lookup("json"); flag == nil {
		t.Error("root command must register persistent --json")
	}
	if flag := rootCmd.PersistentFlags().Lookup("format"); flag == nil {
		t.Error("root command must register persistent --format")
	}
}
