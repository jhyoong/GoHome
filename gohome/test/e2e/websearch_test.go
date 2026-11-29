//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// TestE2EWebSearchSearXNG searches a local SearXNG instance, then fetches the
// first hit with web_fetch. GOHOME_E2E_SEARXNG must be a local IP URL, never
// a public search endpoint. The fetched page itself is a public URL.
func TestE2EWebSearchSearXNG(t *testing.T) {
	base := os.Getenv("GOHOME_E2E_SEARXNG")
	if base == "" {
		t.Skip("GOHOME_E2E_SEARXNG not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	hits, err := tools.NewSearXNG(base, "gohome/e2e", 30*time.Second).Search(ctx, "golang", 3)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) < 1 || len(hits) > 3 {
		t.Fatalf("want 1 to 3 hits, got %d", len(hits))
	}
	for i, h := range hits {
		if strings.TrimSpace(h.Title) == "" {
			t.Errorf("hit %d: empty title", i)
		}
		if !strings.HasPrefix(h.URL, "http://") && !strings.HasPrefix(h.URL, "https://") {
			t.Errorf("hit %d: bad URL %q", i, h.URL)
		}
	}

	fetch := tools.WebFetchTool{MaxBytes: 50000, UserAgent: "gohome/e2e", Timeout: 30 * time.Second}
	input, err := json.Marshal(map[string]string{"url": hits[0].URL})
	if err != nil {
		t.Fatal(err)
	}
	res, err := fetch.Execute(ctx, input, tools.NullSink{})
	if err != nil {
		t.Fatalf("web_fetch %s: %v", hits[0].URL, err)
	}
	if res.IsError {
		t.Fatalf("web_fetch %s returned an error result: %.200s", hits[0].URL, res.Content)
	}
	if !strings.HasPrefix(res.Content, "URL: ") {
		t.Errorf("fetch content should start with %q, got %.80q", "URL: ", res.Content)
	}
}
