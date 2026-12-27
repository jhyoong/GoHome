package tui_test

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestFlowchartCoversKnown(t *testing.T) {
	lists := fcLists(t)
	nodes, _ := fcAll()
	for _, p := range unknownCovers(nodes, lists) {
		t.Error(p)
	}
	bad := []fcNode{{ID: "x", Covers: []string{"outcome:alow_once", "nolist", "outcome:allow_once"}}}
	if got := unknownCovers(bad, lists); len(got) != 2 {
		t.Errorf("unknownCovers on fixture = %q, want 2 problems", got)
	}
}

func TestFlowchartCoverage(t *testing.T) {
	lists := fcLists(t)
	nodes, _ := fcAll()
	covered := map[string]bool{}
	for _, n := range nodes {
		for _, c := range n.Covers {
			covered[c] = true
		}
	}
	for name, vals := range lists {
		for _, v := range vals {
			if !covered[name+":"+v] {
				t.Errorf("no node covers %s:%s", name, v)
			}
		}
	}
}

func fcLists(t *testing.T) map[string][]string {
	t.Helper()
	tuiFiles, guard := fcPkgFiles(t, "internal/tui"), fcPkgFiles(t, "internal/guard")
	common := fcPkgFiles(t, "internal/llm/common")
	return map[string][]string{
		"agent-event": constsOfType(fcPkgFiles(t, "internal/agent"), "EventKind"),
		"outcome":     constsOfType(guard, "ApprovalOutcome"),
		"reason":      reasonValues(guard),
		"llm-event":   constsOfType(common, "EventKind"),
		"block":       constsOfType(common, "BlockKind"),
		"slash":       varStrings(tuiFiles, "slashCommands"),
		"tool":        toolNames(fcPkgFiles(t, "internal/tools")),
		"policy":      constsOfType(fcPkgFiles(t, "internal/headless"), "Policy"),

		"background-policy": constsOfType(tuiFiles, "BackgroundPolicy"),
		"viewer-state":      constsOfType(tuiFiles, "ViewerState"),
	}
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func eachValue(files []*ast.File, fn func(spec *ast.ValueSpec, name string, value ast.Expr)) {
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if vs, ok := n.(*ast.ValueSpec); ok {
				for i, v := range vs.Values {
					fn(vs, vs.Names[i].Name, v)
				}
			}
			return true
		})
	}
}

func constsOfType(files []*ast.File, typ string) []string {
	var out []string
	eachValue(files, func(spec *ast.ValueSpec, _ string, v ast.Expr) {
		if id, ok := spec.Type.(*ast.Ident); ok && id.Name == typ {
			if s, ok := stringLit(v); ok {
				out = append(out, s)
			}
		}
	})
	return out
}

func reasonValues(files []*ast.File) []string {
	var out []string
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if id, ok := n.Key.(*ast.Ident); ok && id.Name == "Reason" {
					if s, ok := stringLit(n.Value); ok {
						out = append(out, s)
					}
				}
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == "Reason" && i < len(n.Rhs) {
						if s, ok := stringLit(n.Rhs[i]); ok {
							out = append(out, s)
						}
					}
				}
			}
			return true
		})
	}
	return out
}

func varStrings(files []*ast.File, name string) []string {
	var out []string
	eachValue(files, func(_ *ast.ValueSpec, n string, v ast.Expr) {
		if cl, ok := v.(*ast.CompositeLit); ok && n == name {
			for _, el := range cl.Elts {
				if s, ok := stringLit(el); ok {
					out = append(out, s)
				}
			}
		}
	})
	return out
}

func toolNames(files []*ast.File) []string {
	var out []string
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || fd.Name.Name != "Name" || fd.Body == nil || len(fd.Body.List) != 1 {
				continue
			}
			if ret, ok := fd.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
				if s, ok := stringLit(ret.Results[0]); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

func unknownCovers(nodes []fcNode, lists map[string][]string) []string {
	var probs []string
	for _, n := range nodes {
		for _, c := range n.Covers {
			name, val, ok := strings.Cut(c, ":")
			if !ok || !slices.Contains(lists[name], val) {
				probs = append(probs, fmt.Sprintf("node %s: unknown covers token %q", n.ID, c))
			}
		}
	}
	return probs
}

func TestFlowchartAreasHaveNodes(t *testing.T) {
	nodes, _ := fcAll()
	used := map[string]bool{}
	for _, n := range nodes {
		used[n.Area] = true
	}
	for _, a := range fcAreas {
		if !used[a.ID] {
			t.Errorf("area %s has no nodes", a.ID)
		}
	}
}
