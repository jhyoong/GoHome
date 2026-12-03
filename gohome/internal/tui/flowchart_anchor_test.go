package tui_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveAnchor(t *testing.T) {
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
		err := resolveAnchor("../..", tt.anchor)
		if (err == nil) != tt.ok {
			t.Errorf("resolveAnchor(%q) err = %v, want ok=%v", tt.anchor, err, tt.ok)
		}
	}
}

func TestFlowchartAnchors(t *testing.T) {
	nodes, _ := fcAll()
	for _, n := range nodes {
		if n.Anchor == "" {
			continue
		}
		if err := resolveAnchor("../..", n.Anchor); err != nil {
			t.Errorf("node %s: %v", n.ID, err)
		}
	}
}

// fcPkgFiles parses the non-test Go files in root/dir.
func fcPkgFiles(root, dir string) ([]*ast.File, error) {
	full := filepath.Join(root, filepath.FromSlash(dir))
	ents, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(full, name), nil, 0)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// parseAnchor splits "internal/guard.(*Guard).check" into
// "internal/guard" and "(*Guard).check".
func parseAnchor(a string) (dir, decl string, err error) {
	slash := strings.LastIndex(a, "/")
	dot := strings.Index(a[slash+1:], ".")
	if dot < 0 {
		return "", "", fmt.Errorf("anchor %q: want <dir>.<decl>", a)
	}
	dir, decl = a[:slash+1+dot], a[slash+2+dot:]
	if dir == "" || decl == "" {
		return "", "", fmt.Errorf("anchor %q: want <dir>.<decl>", a)
	}
	return dir, decl, nil
}

// fcDecls returns the names declared in files: funcs as Name, methods as
// (T).Name or (*T).Name, and package-level vars, consts and types.
func fcDecls(files []*ast.File) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil || len(d.Recv.List) == 0 {
					out[d.Name.Name] = true
					continue
				}
				out[recvString(d.Recv.List[0].Type)+"."+d.Name.Name] = true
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

func recvString(e ast.Expr) string {
	star := ""
	if s, ok := e.(*ast.StarExpr); ok {
		star, e = "*", s.X
	}
	switch x := e.(type) {
	case *ast.IndexExpr:
		e = x.X
	case *ast.IndexListExpr:
		e = x.X
	}
	if id, ok := e.(*ast.Ident); ok {
		return "(" + star + id.Name + ")"
	}
	return "(?)"
}

// resolveAnchor reports an error if anchor does not name a declaration in
// the non-test source under root.
func resolveAnchor(root, anchor string) error {
	dir, decl, err := parseAnchor(anchor)
	if err != nil {
		return err
	}
	files, err := fcPkgFiles(root, dir)
	if err != nil {
		return fmt.Errorf("anchor %q: %w", anchor, err)
	}
	if !fcDecls(files)[decl] {
		return fmt.Errorf("anchor %q: %s not declared in %s", anchor, decl, dir)
	}
	return nil
}
