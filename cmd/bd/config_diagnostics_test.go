package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// configDiagnostics names each config.yaml under the named roots, at most 4
// directory levels deep and 20 files, with its sync.remote lines or read error.
// A directory that cannot be listed is named with its error.
func configDiagnostics(roots map[string]fs.FS) string {
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(roots)) {
		fsys := roots[name]
		var body strings.Builder
		files, depthHit, full := 0, false, false
		var walk func(dir string, depth int)
		walk = func(dir string, depth int) {
			entries, err := fs.ReadDir(fsys, dir)
			if err != nil {
				fmt.Fprintf(&body, "  %s: cannot list: %v\n", dir, err)
				return
			}
			for _, e := range entries {
				p := path.Join(dir, e.Name())
				switch {
				case full:
					return
				case e.IsDir() && depth == 4:
					depthHit = true
				case e.IsDir():
					walk(p, depth+1)
				case e.Name() == "config.yaml" && files == 20:
					full = true
					return
				case e.Name() == "config.yaml":
					files++
					data, err := fs.ReadFile(fsys, p)
					if err != nil {
						fmt.Fprintf(&body, "  %s: read error: %v\n", p, err)
						continue
					}
					found := false
					for _, line := range strings.Split(string(data), "\n") {
						if t := strings.TrimSpace(line); strings.HasPrefix(t, "sync.remote:") {
							found = true
							fmt.Fprintf(&body, "  %s: %s\n", p, t)
						}
					}
					if !found {
						fmt.Fprintf(&body, "  %s: no sync.remote\n", p)
					}
				}
			}
		}
		walk(".", 0)
		fmt.Fprintf(&out, "root %s: %d config.yaml\n%s", name, files, body.String())
		if depthHit {
			out.WriteString("  stopped: depth bound 4 reached; deeper directories were not read\n")
		}
		if full {
			out.WriteString("  stopped: file bound 20 reached; the rest were not read\n")
		}
	}
	return out.String()
}

type faultFS struct {
	fs.FS
	failRead, failList string
}

func (f faultFS) ReadFile(name string) ([]byte, error) {
	if name == f.failRead {
		return nil, errors.New("injected read failure")
	}
	return fs.ReadFile(f.FS, name)
}

func (f faultFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == f.failList {
		return nil, errors.New("injected list failure")
	}
	return fs.ReadDir(f.FS, name)
}

func TestRemoteAddDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("reports sync.remote lines and forced errors", func(t *testing.T) {
		t.Parallel()
		caller := faultFS{FS: fstest.MapFS{
			"config.yaml":        {Data: []byte("prefix: bd\nsync.remote: git+ssh://example.com/a.git\n")},
			"a/config.yaml":      {Data: []byte("sync.remote: https://example.com/b.git\n")},
			"bad/config.yaml":    {Data: []byte("sync.remote: unused\n")},
			"locked/config.yaml": {Data: []byte("sync.remote: hidden\n")},
		}, failRead: "bad/config.yaml", failList: "locked"}
		want := "root caller: 3 config.yaml\n" +
			"  a/config.yaml: sync.remote: https://example.com/b.git\n" +
			"  bad/config.yaml: read error: injected read failure\n" +
			"  config.yaml: sync.remote: git+ssh://example.com/a.git\n" +
			"  locked: cannot list: injected list failure\n"
		if got := configDiagnostics(map[string]fs.FS{"caller": caller}); got != want {
			t.Errorf("configDiagnostics() =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("stops at the depth bound", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{
			"d1/d2/d3/d4/config.yaml":    {Data: []byte("prefix: b\n")},
			"d1/d2/d3/d4/d5/config.yaml": {Data: []byte("sync.remote: deep\n")},
		}
		want := "root deep: 1 config.yaml\n" +
			"  d1/d2/d3/d4/config.yaml: no sync.remote\n" +
			"  stopped: depth bound 4 reached; deeper directories were not read\n"
		if got := configDiagnostics(map[string]fs.FS{"deep": fsys}); got != want {
			t.Errorf("configDiagnostics() =\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("stops at the file bound", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{}
		var want strings.Builder
		for i := range 21 {
			dir := fmt.Sprintf("c%02d", i)
			fsys[dir+"/config.yaml"] = &fstest.MapFile{Data: []byte("prefix: x\n")}
			if i < 20 {
				fmt.Fprintf(&want, "  %s/config.yaml: no sync.remote\n", dir)
			}
		}
		wantText := "root bulk: 20 config.yaml\n" + want.String() +
			"  stopped: file bound 20 reached; the rest were not read\n"
		if got := configDiagnostics(map[string]fs.FS{"bulk": fsys}); got != wantText {
			t.Errorf("configDiagnostics() =\n%s\nwant\n%s", got, wantText)
		}
	})
}
