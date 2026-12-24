package tools

import (
	"encoding/json"
	"testing"
)

func TestCheckKeys(t *testing.T) {
	r := NewRegistry()
	r.Register(ShellTool{})
	r.Register(EditTool{})
	r.Register(NewSubagentTool(nil))
	r.Register(makeTestTool("plain"))
	cases := []struct {
		name, tool, in, want string
	}{
		{"exact", "shell", `{"command":"ls","timeout_ms":5}`, ""},
		{"escaped exact", "shell", `{"\u0063ommand":"ls"}`, ""},
		{"second key", "shell", `{"command":"ls","Command":"x"}`, `the key "Command" must be written "command"`},
		{"wrong key first", "shell", `{"Command":"x","command":"ls"}`, `the key "Command" must be written "command"`},
		{"only key", "shell", `{"COMMAND":"x"}`, `the key "COMMAND" must be written "command"`},
		{"escaped wrong key", "shell", `{"\u0043ommand":"x"}`, `the key "Command" must be written "command"`},
		{"other property", "edit", `{"path":"a","Old_String":"x"}`, `the key "Old_String" must be written "old_string"`},
		{"long s", "subagent", `{"taſk":"x"}`, `the key "taſk" must be written "task"`},
		{"kelvin sign", "subagent", `{"tas\u212a":"x"}`, `the key "tas` + "\u212a" + `" must be written "task"`},
		{"repeated", "shell", `{"command":"x","command":null}`, `the key "command" is given more than once`},
		{"unknown key", "shell", `{"command":"ls","Reason":"x","reason":"y"}`, ""},
		{"nested keys", "shell", `{"command":"ls","extra":{"Command":"x"}}`, ""},
		{"no properties", "plain", `{"Command":"x"}`, ""},
		{"unknown tool", "nope", `{"Command":"x"}`, ""},
		{"not an object", "shell", `["Command"]`, ""},
		{"null", "shell", `null`, ""},
		{"empty", "shell", ``, ""},
		{"not JSON", "shell", `{"command":"ls"`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ""
			if err := r.CheckKeys(tc.tool, json.RawMessage(tc.in)); err != nil {
				got = err.Error()
			}
			if got != tc.want {
				t.Errorf("CheckKeys(%s) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
