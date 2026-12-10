package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// SearchHit is one web search result.
type SearchHit struct{ Title, URL, Snippet string }

// SearchBackend runs a web search and returns up to n hits.
type SearchBackend interface {
	Search(ctx context.Context, query string, n int) ([]SearchHit, error)
}

// SearXNG is a SearchBackend that queries a SearXNG instance's JSON API.
type SearXNG struct {
	BaseURL   string
	Client    *http.Client
	UserAgent string
}

// NewSearXNG returns a SearXNG backend whose HTTP client uses timeout.
func NewSearXNG(baseURL, userAgent string, timeout time.Duration) *SearXNG {
	return &SearXNG{
		BaseURL:   baseURL,
		Client:    &http.Client{Timeout: timeout},
		UserAgent: userAgent,
	}
}

// Search queries SearXNG and returns the first n results with cleaned text.
func (s *SearXNG) Search(ctx context.Context, query string, n int) ([]SearchHit, error) {
	u, err := url.JoinPath(s.BaseURL, "search")
	if err != nil {
		return nil, fmt.Errorf("searxng: bad base URL: %w", err)
	}
	q := url.Values{"q": {query}, "format": {"json"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u+"?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("searxng: build request: %w", err)
	}
	req.Header.Set("User-Agent", s.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("searxng: request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("searxng returned 403: enable the json format in SearXNG settings.yml (search.formats)")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("searxng returned %s", resp.Status)
	}

	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("searxng: decode response: %w", err)
	}

	results := out.Results[:max(0, min(n, len(out.Results)))]
	hits := make([]SearchHit, 0, len(results))
	for _, r := range results {
		hits = append(hits, SearchHit{
			Title:   cleanText(r.Title),
			URL:     cleanText(r.URL),
			Snippet: cleanText(r.Content),
		})
	}
	return hits, nil
}
