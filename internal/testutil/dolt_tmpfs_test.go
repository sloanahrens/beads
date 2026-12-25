//go:build !windows

package testutil

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/testcontainers/testcontainers-go"
)

func TestDoltTmpfsOption(t *testing.T) {
	t.Parallel()
	var req testcontainers.GenericContainerRequest
	if err := doltTmpfsOption().Customize(&req); err != nil {
		t.Fatal(err)
	}
	if mount := req.Tmpfs[doltDataDir]; !strings.Contains(mount, "size=2g") {
		t.Fatalf("tmpfs on %s = %q, want a size=2g cap (all: %v)", doltDataDir, mount, req.Tmpfs)
	}
}

func TestDoltTmpfsPassedAtEveryStart(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	starts := 0
	for _, name := range []string{"container_provider.go", "testdoltserver.go"} {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Run" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "dolt" {
				return true
			}
			starts++
			hasOpt := false
			for _, arg := range call.Args {
				if c, ok := arg.(*ast.CallExpr); ok {
					if fn, ok := c.Fun.(*ast.Ident); ok && fn.Name == "doltTmpfsOption" {
						hasOpt = true
					}
				}
			}
			if !hasOpt {
				t.Errorf("%s: dolt.Run omits doltTmpfsOption()", fset.Position(call.Pos()))
			}
			return true
		})
	}
	if starts != 3 {
		t.Fatalf("found %d dolt.Run calls, want 3", starts)
	}
}
