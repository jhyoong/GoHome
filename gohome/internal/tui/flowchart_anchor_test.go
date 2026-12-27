package tui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnchorExists(t *testing.T) {
	tests := []struct {
		anchor string
		ok     bool
	}{
		{"internal/guard.(*Guard).check", true},
		{"internal/agent.(*Agent).dispatchTool", true},
		{"cmd/gohome.main", true},
		{"internal/tui.slashCommands", true},
		{"internal/guard.(Guard).check", false},
		{"internal/guard.(*Guard).nope", false},
		{"internal/tui.galleryStates", false},
		{"nodot", false},
	}
	for _, tt := range tests {
		if got := anchorExists(t, tt.anchor); got != tt.ok {
			t.Errorf("anchorExists(%q) = %v, want %v", tt.anchor, got, tt.ok)
		}
	}
}

func TestFlowchartAnchors(t *testing.T) {
	nodes, _ := fcAll()
	for _, n := range nodes {
		if !anchorExists(t, n.Anchor) {
			t.Errorf("node %s: anchor %q is not declared", n.ID, n.Anchor)
		}
	}
}

var fcParsed = map[string][]*ast.File{}

func fcPkgFiles(t *testing.T, dir string) []*ast.File {
	t.Helper()
	if files, ok := fcParsed[dir]; ok {
		return files
	}
	names, _ := filepath.Glob(filepath.Join("../..", filepath.FromSlash(dir), "*.go"))
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	fcParsed[dir] = files
	return files
}

func fcDecls(files []*ast.File) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				name := d.Name.Name
				if d.Recv != nil {
					name = "(" + types.ExprString(d.Recv.List[0].Type) + ")." + name
				}
				out[name] = true
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.ValueSpec:
						for _, n := range s.Names {
							out[n.Name] = true
						}
					case *ast.TypeSpec:
						out[s.Name.Name] = true
					}
				}
			}
		}
	}
	return out
}

func anchorExists(t *testing.T, anchor string) bool {
	t.Helper()
	slash := strings.LastIndex(anchor, "/")
	pkg, decl, _ := strings.Cut(anchor[slash+1:], ".")
	return fcDecls(fcPkgFiles(t, anchor[:slash+1]+pkg))[decl]
}
