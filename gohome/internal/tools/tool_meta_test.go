package tools

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// TestToolMeta checks each built-in tool's name, that it has a description
// and a JSON schema, and any schema or description content listed in the row.
func TestToolMeta(t *testing.T) {
	tests := []struct {
		tool         Tool
		name         string
		required     []string // when set, the schema's "required" must equal it
		descContains string   // when set, the description must contain it
	}{
		{tool: &EditTool{}, name: "edit"},
		{tool: &ReadTool{}, name: "read"},
		{tool: &WriteTool{}, name: "write"},
		{tool: &ShellTool{}, name: "shell"},
		{tool: NewSubagentTool(&fakeSpawner{}), name: "subagent"},
		{tool: QuestionTool{}, name: "question", required: []string{"questions"}, descContains: "understandable on its own"},
		{tool: WebSearchTool{}, name: "web_search", required: []string{"query"}},
		{tool: WebFetchTool{MaxBytes: 1234}, name: "web_fetch", descContains: "1234 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.tool.Name(); got != tt.name {
				t.Errorf("Name() = %q, want %q", got, tt.name)
			}
			desc := tt.tool.Description()
			if desc == "" {
				t.Error("expected non-empty description")
			}
			if !strings.Contains(desc, tt.descContains) {
				t.Errorf("description missing %q: %q", tt.descContains, desc)
			}
			var schema struct {
				Required []string `json:"required"`
			}
			if err := json.Unmarshal(tt.tool.InputSchema(), &schema); err != nil {
				t.Fatalf("InputSchema is not valid JSON: %v", err)
			}
			if tt.required != nil && !slices.Equal(schema.Required, tt.required) {
				t.Errorf("required = %v, want %v", schema.Required, tt.required)
			}
		})
	}
}
