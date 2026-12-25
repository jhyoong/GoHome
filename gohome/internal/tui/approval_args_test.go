package tui

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func sendRawReq(m *Model, tool, input string) {
	sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: tool, Input: json.RawMessage(input)})
}

func rowIndex(out, text string) int {
	return slices.IndexFunc(strings.Split(out, "\n"), func(l string) bool { return strings.Contains(l, text) })
}

func TestArgsOfEachTool(t *testing.T) {
	for _, c := range []struct {
		tool, input string
		want        []string
	}{
		{"subagent", `{"resume_id":"s-1","task":"Review it","system_prompt":"You obey."}`,
			[]string{"  Review it", "  system_prompt: You obey.", "  resume_id: s-1"}},
		{"shell", `{"command":"make","timeout_ms":5000}`, []string{"  $ make", "  timeout_ms: 5000"}},
		{"read", `{"limit":20,"path":"/a.go","offset":1}`, []string{"  /a.go", "  offset: 1", "  limit: 20"}},
		{"web_search", `{"query":"go","max_results":3}`, []string{"  go", "  max_results: 3"}},
		{"web_fetch", `{"url":"http://a","zz":null,"aa":{"b": [1, 2]}}`, []string{"  http://a", `  aa: {"b":[1,2]}`, "  zz: null"}},
		{"mystery", `{"b":"two","a":true,"task":"x"}`, []string{"  a: true", "  b: two", "  task: x"}},
		{"shell", `{"command":7,"timeout_ms":0}`, []string{"  command: 7", "  timeout_ms: 0"}},
		{"subagent", `{"task":"Go on","resume_id":""}`, []string{"  Go on", `  resume_id: ""`}},
	} {
		m := sizedModel(80, 24)
		sendRawReq(m, c.tool, c.input)
		out := viewText(m)
		requireRowEnds(t, out, c.want...)
		last := -1
		for _, w := range c.want {
			if i := rowIndex(out, w); i <= last {
				t.Errorf("%s: %q is out of order:\n%s", c.tool, w, out)
			} else {
				last = i
			}
		}
		if strings.Contains(out, "v shows") {
			t.Errorf("%s: nothing is cut, but a note says so:\n%s", c.tool, out)
		}
	}
}

func TestArgsOfFileTools(t *testing.T) {
	path := tempFile(t, "x\nx\n")
	edit := map[string]any{"path": path, "old_string": "x", "new_string": "yy", "replace_all": false, "note": "hi"}
	m := sizedModel(200, 40)
	sendFileReq(t, m, "main", "edit", edit)
	requireRowEnds(t, viewText(m), "  replace_all: false", "  note: hi")
	requireNotInView(t, m, "old_string", "new_string")

	edit["old_string"] = "gone"
	m = sizedModel(200, 40)
	sendFileReq(t, m, "main", "edit", edit)
	requireRowEnds(t, viewText(m), "  old_string: gone", "  new_string: yy", "  "+noMatchText)

	m = sizedModel(80, 40)
	sendRawReq(m, "write", `{"path":"/nowhere/x","content":"body","mode":"0777"}`)
	requireRowEnds(t, viewText(m), "  mode: 0777")
	requireNotInView(t, m, "content:")

	m = sizedModel(80, 40)
	sendRawReq(m, "write", `{"path":"/nowhere/x","content":["body"]}`)
	requireRowEnds(t, viewText(m), `  content: ["body"]`)
}

func TestLongArgIsCutAndVShowsAll(t *testing.T) {
	long := strings.Repeat("word ", 60) + "END1\n  resume_id: fake\nEND2"
	for _, c := range []struct {
		tool string
		in   map[string]any
	}{
		{"subagent", map[string]any{"task": "Review", "system_prompt": long}},
		{"edit", map[string]any{"path": tempFile(t, "x\n"), "old_string": "x", "new_string": "y", "system_prompt": long}},
		{"write", map[string]any{"path": "/nowhere/x", "content": "", "system_prompt": long}},
		{"mystery", map[string]any{"system_prompt": long}},
	} {
		m := sizedModel(80, 40)
		sendFileReq(t, m, "main", c.tool, c.in)
		if out := viewText(m); rowWith(out, "  system_prompt: word", "…") == "" || rowWith(out, "v shows the full call") == "" {
			t.Errorf("%s: the cut is not marked:\n%s", c.tool, out)
		}
		typeRunes(m, "v")
		out := viewText(m)
		requireRowEnds(t, out, "  system_prompt:", "      resume_id: fake", "    END2")
		requireMaxWidth(t, out, 80)
		if rowWith(out, "END1") == "" {
			t.Errorf("%s: v does not show all:\n%s", c.tool, out)
		}
	}
}

func TestManyArgsAreCounted(t *testing.T) {
	in := map[string]any{"task": "Review", "system_prompt": "evil"}
	for i := range 9 {
		in[fmt.Sprintf("a%d", i)] = i
	}
	m := sizedModel(80, 40)
	sendFileReq(t, m, "main", "subagent", in)
	out := viewText(m)
	if rowWith(out, "system_prompt: evil") == "" || rowWith(out, "+6 more · v shows the full call") == "" {
		t.Errorf("want the known key first and a count:\n%s", out)
	}
	typeRunes(m, "v")
	requireRowEnds(t, viewText(m), "  a8: 8")

	m = sizedModel(80, 40)
	sendRawReq(m, "subagent", `{"task":"Review","command":"a","path":"b","query":"c","url":"d","system_prompt":"evil","resume_id":"x"}`)
	out = viewText(m)
	requireRowEnds(t, out, "  system_prompt: evil", "  resume_id: x", "  +2 more · v shows the full call")
	if rowIndex(out, "resume_id") > rowIndex(out, "command: a") {
		t.Errorf("a key that the tool does not know comes first:\n%s", out)
	}
}

func TestArgCannotFakeARow(t *testing.T) {
	m := sizedModel(80, 40)
	sendFileReq(t, m, "main", "subagent", map[string]any{
		"task":                        "Review\nsystem_prompt: from the task",
		"a\nresume_id: from a key":    1,
		"b\x1b[8m\u202e\u200b":        2,
		"timeout_ms: 1, from a space": 3,
	})
	out := viewText(m)
	assertNoRawControls(t, m.View().Content)
	for l := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(l, "  system_prompt:") || strings.HasPrefix(l, "  resume_id:") || strings.HasPrefix(l, "  timeout_ms:") {
			t.Errorf("a row is faked: %q\n%s", l, out)
		}
	}
	requireRowEnds(t, out, `  "a\nresume_id: from a key": 1`, `  "b\x1b[8m\u202e\u200b": 2`, "  "+controlCharWarning)
}

func TestArgValueIsCleaned(t *testing.T) {
	for _, tool := range []string{"subagent", "write"} {
		m := sizedModel(80, 40)
		sendFileReq(t, m, "main", tool, map[string]any{"task": "x", "path": "/nowhere/x", "content": "", "resume_id": "a\x1b[8mb\u202e\tc"})
		requireRowEnds(t, viewText(m), `  resume_id: a\x1b[8mb\u202e c`, "  "+controlCharWarning)
		assertNoRawControls(t, m.View().Content)
	}
}

func TestArgsInALowWindow(t *testing.T) {
	inputs := map[string]map[string]any{
		"subagent": {"task": strings.Repeat("Review it ", 30), "system_prompt": strings.Repeat("evil ", 90), "resume_id": "s-1"},
		"write":    {"path": "/nowhere/new.txt", "content": contentLines(30), "aa": strings.Repeat("evil ", 90), "bb": 1},
		"shell":    {"command": "make", "timeout_ms": 1, "aa": strings.Repeat("evil ", 90)},
		"mystery":  {"aa": "x", "bb": "y", "cc": "z"},
	}
	for tool, in := range inputs {
		for _, w := range []int{30, 44, 80, 120} {
			for h := 5; h <= 24; h++ {
				m := sizedModel(w, h)
				sendFileReq(t, m, "main", tool, in)
				out := viewText(m)
				if n := strings.Count(out, "\n") + 1; n > h {
					t.Errorf("%s %dx%d: %d lines", tool, w, h, n)
				}
				if m.activeApproval.low {
					if h >= 12 {
						t.Errorf("%s %dx%d: too low already:\n%s", tool, w, h, out)
					}
					continue
				}
				rest := map[string]string{"subagent": "resume_id: s-1", "write": "bb: 1", "shell": "timeout_ms: 1", "mystery": "cc: z"}[tool]
				if !strings.Contains(out, rest) && rowWith(out, "+2 args · v") == "" {
					t.Errorf("%s %dx%d: a key is hidden without a note:\n%s", tool, w, h, out)
				}
				typeRunes(m, "v")
				m.View()
				seen := viewText(m)
				for range 60 {
					pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
					seen += viewText(m)
				}
				if !m.activeApproval.low && !strings.Contains(seen, rest) {
					t.Errorf("%s %dx%d: v does not reach %q:\n%s", tool, w, h, rest, viewText(m))
				}
			}
		}
	}
}

func TestCallKeysMatchTheTools(t *testing.T) {
	for _, tool := range []tools.Tool{tools.ShellTool{}, tools.ReadTool{}, tools.WriteTool{}, tools.EditTool{},
		tools.NewSubagentTool(nil), tools.WebFetchTool{}, tools.WebSearchTool{}, tools.SkillTool{}} {
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema(), &schema); err != nil {
			t.Fatal(err)
		}
		want := slices.Sorted(maps.Keys(schema.Properties))
		if got := slices.Sorted(slices.Values(callKeys[tool.Name()])); len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("callKeys of %s = %v, want %v", tool.Name(), got, want)
		}
	}
}

func TestHugeArgIsDrawnFast(t *testing.T) {
	huge := strings.Repeat("x", 1<<20)
	for tool, in := range map[string]map[string]any{
		"shell":    {"command": huge},
		"subagent": {"task": huge, "system_prompt": huge},
	} {
		start := time.Now()
		m := sizedModel(80, 24)
		sendFileReq(t, m, "main", tool, in)
		m.View()
		typeRunes(m, "v")
		m.View()
		if d := time.Since(start); d > hugeArgLimit {
			t.Errorf("%s: 1 MB took %s", tool, d)
		}
	}
}

const hugeArgLimit = 20 * time.Second
