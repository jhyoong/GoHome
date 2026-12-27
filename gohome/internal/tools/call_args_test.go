package tools

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

func TestCallArgsMatchTheTools(t *testing.T) {
	for _, tool := range []Tool{ShellTool{}, ReadTool{}, WriteTool{}, EditTool{},
		NewSubagentTool(nil), WebFetchTool{}, WebSearchTool{}, SkillTool{}} {
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema(), &schema); err != nil {
			t.Fatal(err)
		}
		want := slices.Sorted(maps.Keys(schema.Properties))
		if got := slices.Sorted(slices.Values(CallArgs(tool.Name()))); len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("CallArgs(%s) = %v, want %v", tool.Name(), got, want)
		}
	}
}

func TestMainArg(t *testing.T) {
	for _, c := range []struct {
		tool, input, want string
		ok                bool
	}{
		{"shell", `{"timeout_ms":5,"command":"ls"}`, "ls", true},
		{"shell", `{"command":""}`, "", true},
		{"shell", `{"command":5}`, "", false},
		{"shell", `{"timeout_ms":5}`, "", false},
		{"shell", `{bad`, "", false},
		{"other", `{"command":"ls"}`, "", false},
	} {
		if got, ok := MainArg(c.tool, json.RawMessage(c.input)); got != c.want || ok != c.ok {
			t.Errorf("MainArg(%s, %s) = %q, %v, want %q, %v", c.tool, c.input, got, ok, c.want, c.ok)
		}
	}
}
