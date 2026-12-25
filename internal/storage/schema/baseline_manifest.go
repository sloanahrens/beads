package schema

import (
	"crypto/sha256"
	"fmt"
)

type BaselineMigration struct {
	Version int
	SHA256  string
}

// BaselineManifest maps each series to the migrations a baseline came from; it may stop below latest.
type BaselineManifest map[string][]BaselineMigration

var baselineSources = map[string]migrationSource{"main": mainSource, "ignored": ignoredSource}
var baselineSeries = []string{"main", "ignored"}

// BuildBaselineManifest lists both series up to latest with runMigrations' content_hash hashes.
func BuildBaselineManifest() BaselineManifest {
	m := BaselineManifest{}
	for _, name := range baselineSeries {
		hashes := migrationContentHashes(baselineSources[name])
		for _, mf := range baselineSources[name].list() {
			m[name] = append(m[name], BaselineMigration{mf.version, hashes[mf.version]})
		}
	}
	return m
}

// CheckBaselineManifest fails naming series and version on a missing embedded migration or hash drift; empty manifests or series and unknown series are errors.
func CheckBaselineManifest(m BaselineManifest) error {
	for name := range m {
		if _, ok := baselineSources[name]; !ok {
			return fmt.Errorf("baseline manifest: unknown series %q", name)
		}
	}
	for _, name := range baselineSeries {
		if len(m[name]) == 0 {
			return fmt.Errorf("baseline manifest: series %q is empty or missing", name)
		}
		hashes := migrationContentHashes(baselineSources[name])
		for _, e := range m[name] {
			got, ok := hashes[e.Version]
			if !ok || got != e.SHA256 {
				return fmt.Errorf("baseline manifest: series %q version %d: embedded hash %q, manifest %q", name, e.Version, got, e.SHA256)
			}
		}
	}
	return nil
}

func migrationContentHashes(src migrationSource) map[int]string {
	hashes := map[int]string{}
	for _, mf := range src.list() {
		data, err := src.files.ReadFile(src.dir + "/" + mf.name)
		if err != nil {
			panic(fmt.Sprintf("schema: read embedded migration %s: %v", mf.name, err))
		}
		hashes[mf.version] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	return hashes
}
