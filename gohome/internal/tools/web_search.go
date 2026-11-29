package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	maxWebSearchResults     = 20
	fallbackWebSearchResult = 5
)

// WebSearchTool implements the "web_search" tool.
type WebSearchTool struct {
	Backend    SearchBackend
	MaxResults int // default number of results
}

func (WebSearchTool) Name() string { return "web_search" }

func (WebSearchTool) Description() string {
	return "Search the web. Returns a numbered list of title, URL and snippet. Use web_fetch to read a result."
}

var webSearchSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "query":       {"type": "string", "description": "Search query"},
    "max_results": {"type": "integer", "description": "Maximum number of results (default from config, max 20)"}
  },
  "required": ["query"]
}`)

func (WebSearchTool) InputSchema() json.RawMessage { return webSearchSchema }

type webSearchInput struct {
	Query      string `json:"query"`
	MaxResults *int   `json:"max_results"`
}

func (w WebSearchTool) Execute(ctx context.Context, in json.RawMessage, sink ProgressSink) (Result, error) {
	var inp webSearchInput
	if err := json.Unmarshal(in, &inp); err != nil {
		return Result{IsError: true, Content: "web_search: invalid input: " + err.Error()}, nil
	}
	query := strings.TrimSpace(inp.Query)
	if query == "" {
		return Result{IsError: true, Content: "web_search: query is required"}, nil
	}

	n := w.MaxResults
	if n <= 0 {
		n = fallbackWebSearchResult
	}
	if inp.MaxResults != nil && *inp.MaxResults > 0 {
		n = *inp.MaxResults
	}
	if n > maxWebSearchResults {
		n = maxWebSearchResults
	}

	hits, err := w.Backend.Search(ctx, query, n)
	if err != nil {
		return Result{IsError: true, Content: "web_search: " + err.Error()}, nil
	}
	if len(hits) == 0 {
		return Result{Content: fmt.Sprintf("No results for %q.", query)}, nil
	}

	var sb strings.Builder
	for i, h := range hits {
		if i > 0 {
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "%d. %s\n   %s\n", i+1, h.Title, h.URL)
		if h.Snippet != "" {
			fmt.Fprintf(&sb, "   %s\n", h.Snippet)
		}
	}
	return Result{Content: sb.String()}, nil
}
