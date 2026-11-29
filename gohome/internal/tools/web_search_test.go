package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeBackend struct {
	query string
	n     int
	hits  []SearchHit
	err   error
}

func (f *fakeBackend) Search(_ context.Context, q string, n int) ([]SearchHit, error) {
	f.query, f.n = q, n
	return f.hits, f.err
}

func TestWebSearch_Format(t *testing.T) {
	fb := &fakeBackend{hits: []SearchHit{{"T1", "https://a", "S1"}, {"T2", "https://b", ""}}}
	res, err := WebSearchTool{Backend: fb, MaxResults: 5}.Execute(context.Background(), json.RawMessage(`{"query":"x"}`), nil)
	if err != nil || res.IsError {
		t.Fatalf("unexpected: %v %+v", err, res)
	}
	want := "1. T1\n   https://a\n   S1\n\n2. T2\n   https://b\n"
	if res.Content != want {
		t.Fatalf("got %q want %q", res.Content, want)
	}
}

func TestWebSearch_DefaultAndCapMaxResults(t *testing.T) {
	rows := []struct {
		name  string
		in    string
		field int
		want  int
	}{
		{"default", `{"query":"x"}`, 5, 5},
		{"cap", `{"query":"x","max_results":50}`, 5, 20},
		{"zero", `{"query":"x","max_results":0}`, 5, 5},
		{"negative", `{"query":"x","max_results":-3}`, 5, 5},
		{"bad config field", `{"query":"x"}`, -1, 5},
		{"explicit", `{"query":"x","max_results":7}`, 5, 7},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			fb := &fakeBackend{}
			_, _ = WebSearchTool{Backend: fb, MaxResults: r.field}.Execute(context.Background(), json.RawMessage(r.in), nil)
			if fb.n != r.want {
				t.Fatalf("n=%d want %d", fb.n, r.want)
			}
		})
	}
}

func TestWebSearch_EmptyQuery(t *testing.T) {
	fb := &fakeBackend{}
	res, _ := WebSearchTool{Backend: fb, MaxResults: 5}.Execute(context.Background(), json.RawMessage(`{"query":"  "}`), nil)
	if !res.IsError || !strings.Contains(res.Content, "query is required") {
		t.Fatalf("got %+v", res)
	}
}

func TestWebSearch_NoResults(t *testing.T) {
	res, _ := WebSearchTool{Backend: &fakeBackend{}, MaxResults: 5}.Execute(context.Background(), json.RawMessage(`{"query":"x"}`), nil)
	if res.IsError || res.Content != `No results for "x".` {
		t.Fatalf("got %+v", res)
	}
}

func TestWebSearch_BackendError(t *testing.T) {
	fb := &fakeBackend{err: errors.New("boom")}
	res, _ := WebSearchTool{Backend: fb, MaxResults: 5}.Execute(context.Background(), json.RawMessage(`{"query":"x"}`), nil)
	if !res.IsError || res.Content != "web_search: boom" {
		t.Fatalf("got %+v", res)
	}
}

func TestWebSearch_ToolMeta(t *testing.T) {
	tl := WebSearchTool{}
	if tl.Name() != "web_search" {
		t.Fatal(tl.Name())
	}
	var s struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tl.InputSchema(), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Required) != 1 || s.Required[0] != "query" {
		t.Fatalf("required=%v", s.Required)
	}
}
