package main

import (
	"strings"
	"testing"
)

func TestMolBurnRefusal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		json    bool
		dryRun  bool
		force   bool
		wantErr bool
	}{
		{name: "json alone refuses", json: true, wantErr: true},
		{name: "json with force", json: true, force: true},
		{name: "json with dry-run", json: true, dryRun: true},
		{name: "json with force and dry-run", json: true, dryRun: true, force: true},
		{name: "plain text prompts", dryRun: false, force: false},
		{name: "plain text with force", force: true},
		{name: "plain text with dry-run", dryRun: true},
		{name: "plain text with force and dry-run", dryRun: true, force: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := molBurnRefusal(tt.json, tt.dryRun, tt.force)
			if (err != nil) != tt.wantErr {
				t.Fatalf("molBurnRefusal(json=%v, dryRun=%v, force=%v) error = %v, wantErr %v", tt.json, tt.dryRun, tt.force, err, tt.wantErr)
			}
			if err == nil {
				return
			}
			for _, want := range []string{"permanently", "--force", "--dry-run"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %s", err, want)
				}
			}
		})
	}
}
