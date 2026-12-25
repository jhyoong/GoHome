package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	maxArgRows   = 4
	argIndent    = "  "
	minShortText = 12
)

var callKeys = map[string][]string{
	"shell":      {"command", "timeout_ms"},
	"read":       {"path", "offset", "limit"},
	"write":      {"path", "content"},
	"edit":       {"path", "old_string", "new_string", "replace_all"},
	"subagent":   {"task", "system_prompt", "resume_id"},
	"web_search": {"query", "max_results"},
	"web_fetch":  {"url"},
	"skill":      {"name"},
}

func mainArgKey(tool string) string {
	if keys := callKeys[tool]; len(keys) > 0 {
		return keys[0]
	}
	return ""
}

type callArg struct {
	name, value string
}

func splitCall(tool string, input json.RawMessage) (main string, hasMain bool, args []callArg) {
	whole := strings.TrimSpace(string(input))
	dec := json.NewDecoder(bytes.NewReader(input))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') || !json.Valid(input) {
		return whole, true, nil
	}
	mainKey, mainAt := mainArgKey(tool), -1
	for dec.More() {
		key, err := dec.Token()
		var raw json.RawMessage
		if err != nil || dec.Decode(&raw) != nil {
			return whole, true, nil
		}
		value, isText := argValue(raw)
		if mainKey != "" && key == mainKey && isText {
			mainAt = len(args)
		}
		args = append(args, callArg{key.(string), value})
	}
	switch {
	case len(args) == 0:
		return whole, true, nil
	case mainAt >= 0:
		main = args[mainAt].value
		args = slices.Delete(args, mainAt, mainAt+1)
	}
	known := callKeys[tool]
	rank := func(a callArg) int {
		if i := slices.Index(known, a.name); i >= 0 {
			return i
		}
		return len(known)
	}
	slices.SortStableFunc(args, func(a, b callArg) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	return main, mainAt >= 0, args
}

func argValue(raw json.RawMessage) (value string, isText bool) {
	if raw[0] == '"' && json.Unmarshal(raw, &value) == nil {
		return value, true
	}
	var b bytes.Buffer
	_ = json.Compact(&b, raw)
	return b.String(), false
}

func (a callArg) shown() (clean callArg, controls bool) {
	_, nameCtl := promptText(a.name)
	if a.name == "" || strings.Trim(a.name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-.") != "" {
		a.name, _ = promptText(strconv.Quote(a.name))
	}
	value, valueCtl := promptText(a.value)
	if value == "" {
		value = `""`
	}
	return callArg{a.name, expandTabs(value)}, nameCtl || valueCtl
}

func (a callArg) brief(width int) (line string, cut bool) {
	first, _, more := strings.Cut(a.value, "\n")
	whole := a.name + ": " + first
	if more {
		whole += "…"
	}
	line = ellipsize(whole, width)
	return line, more || line != whole
}

func (a callArg) rows(width int) []string {
	if line, cut := a.brief(width); !cut {
		return []string{line}
	}
	rows := hangText(a.name+":", width)
	for _, l := range WrapText(a.value, max(width-len(argIndent), 1)) {
		rows = append(rows, argIndent+l)
	}
	return rows
}

func hangText(s string, width int) []string {
	if _, rest := takeWidth(s, width); rest == "" && !strings.Contains(s, "\n") {
		return WrapText(s, width)
	}
	lines := WrapText(s, max(width-len(argIndent), 1))
	for i := range lines[1:] {
		lines[i+1] = argIndent + lines[i+1]
	}
	return lines
}

func (a callArg) draw(line string) string {
	if rest, ok := strings.CutPrefix(line, a.name+":"); ok {
		line = tlTheme.Hint.Render(a.name+":") + rest
	}
	return panelIndent + line
}

func (ap *approvalPrompt) briefArgs(width int) (rows []string, note string) {
	cut := false
	for _, a := range ap.args[:min(len(ap.args), maxArgRows)] {
		line, c := a.brief(panelTextWidth(width))
		rows, cut = append(rows, a.draw(line)), cut || c
	}
	note = ap.expandKey() + " shows the full call"
	if n := len(ap.args) - maxArgRows; n > 0 {
		return rows, fmt.Sprintf("+%d more · %s", n, note)
	}
	if !cut {
		note = ""
	}
	return rows, note
}

func (ap *approvalPrompt) allArgs(width int) panelSection {
	if ap.argRowsW != width {
		ap.argRows, ap.argRowsW = nil, width
		for _, a := range ap.args {
			for _, l := range a.rows(panelTextWidth(width)) {
				ap.argRows = append(ap.argRows, a.draw(l))
			}
		}
	}
	return panelSection{lines: ap.argRows}
}

func (ap *approvalPrompt) expandKey() string {
	if ap.sudoStage {
		return "Tab"
	}
	return "v"
}

func hiddenArgs(n int) string {
	if n == 1 {
		return "+1 arg"
	}
	return fmt.Sprintf("+%d args", n)
}

func (ap *approvalPrompt) shortSummary(first string, cut bool, hidden, width int) string {
	notes := []string{" · " + ap.expandKey() + " shows all"}
	if hidden > 0 {
		notes = []string{" · " + hiddenArgs(hidden) + notes[0], " · " + hiddenArgs(hidden) + " · " + ap.expandKey()}
	}
	note := notes[0]
	if width-VisualWidth(note) < minShortText {
		note = notes[len(notes)-1]
	}
	line := TruncateText(first, max(width-VisualWidth(note)-1, 1))
	if cut || line != first {
		line += "…"
	}
	return tlTheme.ToolName.Render(line) + tlTheme.Hint.Render(note)
}
