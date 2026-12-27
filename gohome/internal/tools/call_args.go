package tools

import "encoding/json"

var callArgs = map[string][]string{
	"shell":      {"command", "timeout_ms"},
	"read":       {"path", "offset", "limit"},
	"write":      {"path", "content"},
	"edit":       {"path", "old_string", "new_string", "replace_all"},
	"subagent":   {"task", "system_prompt", "resume_id"},
	"web_search": {"query", "max_results"},
	"web_fetch":  {"url"},
	"skill":      {"name"},
}

func CallArgs(tool string) (mainFirst []string) { return callArgs[tool] }

func MainArg(tool string, input json.RawMessage) (value string, ok bool) {
	names := CallArgs(tool)
	if len(names) == 0 {
		return "", false
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(input, &args) != nil {
		return "", false
	}
	raw, ok := args[names[0]]
	return value, ok && json.Unmarshal(raw, &value) == nil
}
