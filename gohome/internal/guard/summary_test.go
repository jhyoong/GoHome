package guard

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// echoSearch and echoAsker answer with what the tool decoded.
type echoSearch struct{}

func (echoSearch) Search(_ context.Context, query string, _ int) ([]tools.SearchHit, error) {
	return []tools.SearchHit{{Title: query}}, nil
}

type echoAsker struct{}

func (echoAsker) AskUser(_ context.Context, req tools.QuestionRequest) ([]tools.Answer, error) {
	return []tools.Answer{{Text: req.Questions[0].Question}}, nil
}

// TestSummaryIsWhatTheToolReads runs each tool with a summary on input whose
// keys could be read in two ways. Input that tools.CheckKeys accepts must give
// a summary with the value that the tool then uses.
func TestSummaryIsWhatTheToolReads(t *testing.T) {
	reg := tools.NewRegistry()
	for _, tool := range []tools.Tool{
		tools.ShellTool{}, tools.ReadTool{}, tools.WriteTool{}, tools.EditTool{}, tools.WebFetchTool{},
		tools.WebSearchTool{Backend: echoSearch{}}, tools.QuestionTool{Asker: echoAsker{}},
	} {
		reg.Register(tool)
	}

	// value returns a value for the key that holds the marker n. The result
	// of the tool shows it: no folder "none" exists, and web_fetch refuses a
	// local address.
	none := filepath.ToSlash(filepath.Join(t.TempDir(), "none"))
	str := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	path := func(n string) string { return str(none + "/" + n + "/file") }
	toolCases := []struct {
		tool, key, rest string
		value           func(n string) string
	}{
		{"shell", "command", "", func(n string) string { return str("echo " + n) }},
		{"read", "path", "", path},
		{"write", "path", `,"content":"x"`, path},
		{"edit", "path", `,"old_string":"a","new_string":"b"`, path},
		{"web_fetch", "url", "", func(n string) string { return str("http://127.0.0.1:1/" + n) }},
		{"web_search", "query", "", str},
		{"question", "questions", "", func(n string) string { return `[{"label":"l","question":` + str(n) + `}]` }},
	}
	const one, two = "marker1", "marker2"
	for _, tc := range toolCases {
		upper := strings.ToUpper(tc.key)
		v1, v2 := tc.value(one), tc.value(two)
		inputs := []struct {
			name, in string
			accepted bool
		}{
			{"exact key", `{"` + tc.key + `":` + v1 + tc.rest + `}`, true},
			{"unknown key", `{"` + tc.key + `":` + v1 + `,"x_` + tc.key + `":` + v2 + tc.rest + `}`, true},
			{"nested key", `{"` + tc.key + `":` + v1 + `,"x":{"` + tc.key + `":` + v2 + `}` + tc.rest + `}`, true},
			{"second key", `{"` + tc.key + `":` + v1 + `,"` + upper + `":` + v2 + tc.rest + `}`, false},
			{"only key", `{"` + upper + `":` + v1 + tc.rest + `}`, false},
			{"repeated key", `{"` + tc.key + `":` + v1 + `,"` + tc.key + `":` + v2 + tc.rest + `}`, false},
			{"null after the value", `{"` + tc.key + `":` + v1 + `,"` + tc.key + `":null` + tc.rest + `}`, false},
		}
		for _, in := range inputs {
			t.Run(tc.tool+"/"+in.name, func(t *testing.T) {
				raw := json.RawMessage(in.in)
				if err := reg.CheckKeys(tc.tool, raw); (err == nil) != in.accepted {
					t.Fatalf("CheckKeys(%s) = %v, want accepted = %v", raw, err, in.accepted)
				}
				if !in.accepted {
					return
				}
				tool, _ := reg.Get(tc.tool)
				res, err := tool.Execute(context.Background(), raw)
				if err != nil {
					t.Fatal(err)
				}
				for where, text := range map[string]string{"summary": summaryFor(tc.tool, raw), "result": res.Content} {
					if !strings.Contains(text, one) || strings.Contains(text, two) {
						t.Errorf("%s of %s = %q, want %s only", where, raw, text, one)
					}
				}
			})
		}
	}
}
