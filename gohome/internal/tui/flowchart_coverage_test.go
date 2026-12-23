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

func TestFlowchartLists(t *testing.T) {
	lists := mustFcLists(t)
	exact := map[string]string{
		"outcome": "allow_always allow_once deny deny_continue deny_steer refuse",
		"reason":  "auto_safe denylisted policy_refused question skill unknown_outcome user_always user_denied user_denied_continue user_denied_steer user_once whitelisted yolo",
		"block":   "image redacted_thinking text thinking tool_result tool_use",
		"tool":    "edit question read shell skill subagent web_fetch web_search write",
		"policy":  "ask auto deny yolo",

		"background-policy": "auto deny park yolo",
		"viewer-state":      "finished lost parked running stopping",
	}
	for name, want := range exact {
		if got := strings.Join(lists[name], " "); got != want {
			t.Errorf("list %s = %q, want %q", name, got, want)
		}
	}
	sized := []struct {
		name     string
		n        int
		includes string
	}{
		{"agent-event", 23, "rewound"},
		{"llm-event", 7, "tool_call_done"},
		{"slash", 16, "/skills"},
	}
	for _, s := range sized {
		if len(lists[s.name]) != s.n || !slices.Contains(lists[s.name], s.includes) {
			t.Errorf("list %s = %q, want %d values including %q", s.name, lists[s.name], s.n, s.includes)
		}
	}
	if len(lists) != 10 {
		t.Errorf("got %d lists, want 10", len(lists))
	}
}

func TestFlowchartCoversKnown(t *testing.T) {
	lists := mustFcLists(t)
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
	lists := mustFcLists(t)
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

// mustFcLists returns the fixed lists, and fails the test when they cannot be read.
func mustFcLists(t *testing.T) map[string][]string {
	t.Helper()
	lists, err := fcLists("../..")
	if err != nil {
		t.Fatal(err)
	}
	return lists
}

// fcLists reads the fixed lists the flowchart must cover from source.
func fcLists(root string) (map[string][]string, error) {
	pkgs := map[string][]*ast.File{}
	for _, dir := range []string{"internal/agent", "internal/guard", "internal/llm/common", "internal/tui", "internal/tools", "internal/headless"} {
		files, err := fcPkgFiles(root, dir)
		if err != nil {
			return nil, err
		}
		pkgs[dir] = files
	}
	agent, guard := pkgs["internal/agent"], pkgs["internal/guard"]
	common, tuiFiles := pkgs["internal/llm/common"], pkgs["internal/tui"]
	toolFiles, headless := pkgs["internal/tools"], pkgs["internal/headless"]
	lists := map[string][]string{
		"agent-event": constsOfType(agent, "EventKind"),
		"outcome":     constsOfType(guard, "ApprovalOutcome"),
		"reason":      reasonValues(guard),
		"llm-event":   constsOfType(common, "EventKind"),
		"block":       constsOfType(common, "BlockKind"),
		"slash":       varStrings(tuiFiles, "slashCommands"),
		"tool":        toolNames(toolFiles),
		"policy":      constsOfType(headless, "Policy"),

		"background-policy": constsOfType(tuiFiles, "BackgroundPolicy"),
		"viewer-state":      constsOfType(tuiFiles, "ViewerState"),
	}
	for k, v := range lists {
		slices.Sort(v)
		lists[k] = slices.Compact(v)
	}
	return lists, nil
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// constsOfType returns the string values of consts declared with type typ.
func constsOfType(files []*ast.File, typ string) []string {
	var out []string
	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != typ {
					continue
				}
				for _, v := range vs.Values {
					if s, ok := stringLit(v); ok {
						out = append(out, s)
					}
				}
			}
		}
	}
	return out
}

// reasonValues returns string literals set as a Reason field, either in a
// composite literal (Reason: "x") or by assignment (d.Reason = "x").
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

// varStrings returns the string elements of the composite literal assigned
// to the package-level var name.
func varStrings(files []*ast.File, name string) []string {
	var out []string
	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if n.Name != name || i >= len(vs.Values) {
						continue
					}
					if cl, ok := vs.Values[i].(*ast.CompositeLit); ok {
						for _, el := range cl.Elts {
							if s, ok := stringLit(el); ok {
								out = append(out, s)
							}
						}
					}
				}
			}
		}
	}
	return out
}

// toolNames returns the literals returned by Name() methods.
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

// unknownCovers returns one message per Covers token that is malformed or
// names a value not in its list.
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
