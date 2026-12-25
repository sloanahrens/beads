package schema

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"testing"
)

func TestBaselineManifestBuild(t *testing.T) {
	t.Parallel()
	got := BuildBaselineManifest()
	if err := CheckBaselineManifest(got); err != nil {
		t.Fatalf("CheckBaselineManifest(built) = %v", err)
	}
	want := BaselineManifest{}
	for _, name := range baselineSeries {
		for _, f := range baselineSources[name].list() {
			data, err := baselineSources[name].files.ReadFile(baselineSources[name].dir + "/" + f.name)
			if err != nil {
				t.Fatal(err)
			}
			want[name] = append(want[name], BaselineMigration{f.version, fmt.Sprintf("%x", sha256.Sum256(data))})
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("BuildBaselineManifest = %+v, want %+v", got, want)
	}
}

func TestBaselineManifestCheck(t *testing.T) {
	t.Parallel()
	built := BuildBaselineManifest()
	cases := []struct {
		name   string
		mutate func(*BaselineManifest)
		want   string
	}{
		{"empty", func(m *BaselineManifest) { *m = nil }, `baseline manifest: series "main" is empty or missing`},
		{"empty series", func(m *BaselineManifest) { (*m)["ignored"] = nil }, `baseline manifest: series "ignored" is empty or missing`},
		{"unknown", func(m *BaselineManifest) { (*m)["bogus"] = nil }, `baseline manifest: unknown series "bogus"`},
		{"hash", func(m *BaselineManifest) { (*m)["main"][0].SHA256 = "bad" }, fmt.Sprintf(`baseline manifest: series "main" version %d: embedded hash %q, manifest %q`, built["main"][0].Version, built["main"][0].SHA256, "bad")},
		{"missing", func(m *BaselineManifest) { (*m)["ignored"][0].Version = -1 }, fmt.Sprintf(`baseline manifest: series "ignored" version -1: embedded hash "", manifest %q`, built["ignored"][0].SHA256)},
	}
	for _, tc := range cases {
		m := BuildBaselineManifest()
		tc.mutate(&m)
		if err := CheckBaselineManifest(m); err == nil || err.Error() != tc.want {
			t.Errorf("%s: CheckBaselineManifest = %v, want %q", tc.name, err, tc.want)
		}
	}
	short := BuildBaselineManifest()
	short["main"] = short["main"][:len(short["main"])-1]
	if err := CheckBaselineManifest(short); err != nil {
		t.Errorf("short manifest: CheckBaselineManifest = %v, want nil", err)
	}
}
