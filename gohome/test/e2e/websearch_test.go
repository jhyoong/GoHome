//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestE2EWebSearchSearXNG(t *testing.T) {
	base := os.Getenv("GOHOME_E2E_SEARXNG")
	if base == "" {
		t.Skip("GOHOME_E2E_SEARXNG not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
	var failures []string
	for _, h := range hits {
		input, err := json.Marshal(map[string]string{"url": h.URL})
		if err != nil {
			t.Fatal(err)
		}
		res, err := fetch.Execute(ctx, input)
		switch {
		case err != nil:
			failures = append(failures, h.URL+": "+err.Error())
		case res.IsError:
			failures = append(failures, fmt.Sprintf("%s: %.200s", h.URL, res.Content))
		default:
			if !strings.HasPrefix(res.Content, "URL: ") {
				t.Errorf("fetch content should start with %q, got %.80q", "URL: ", res.Content)
			}
			return
		}
	}
	t.Fatalf("web_fetch could not get any hit:\n%s", strings.Join(failures, "\n"))
}
