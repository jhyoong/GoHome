package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const searxBody = `{"results":[{"title":"T1","url":"https://a","content":"S1"},{"title":"T2","url":"https://b","content":"S2"},{"title":"T3","url":"https://c","content":"S3"}]}`

func TestSearXNG_Search(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("q"); got != "go generics" {
			t.Errorf("q = %q", got)
		}
		if got := r.URL.Query().Get("format"); got != "json" {
			t.Errorf("format = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "gohome/test" {
			t.Errorf("User-Agent = %q", got)
		}
		_, _ = w.Write([]byte(searxBody))
	}))
	defer srv.Close()

	hits, err := NewSearXNG(srv.URL, "gohome/test", time.Second).Search(context.Background(), "go generics", 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []SearchHit{{"T1", "https://a", "S1"}, {"T2", "https://b", "S2"}}
	if !reflect.DeepEqual(hits, want) {
		t.Errorf("hits = %+v, want %+v", hits, want)
	}
}

func TestSearXNG_BaseURLWithPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/searx/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(searxBody))
	}))
	defer srv.Close()

	if _, err := NewSearXNG(srv.URL+"/searx/", "ua", time.Second).Search(context.Background(), "q", 1); err != nil {
		t.Fatal(err)
	}
}

func TestSearXNG_CleansFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[{"title":"A\u001b[2Jb","url":"https://a","content":"\u202ex"}]}`))
	}))
	defer srv.Close()

	hits, err := NewSearXNG(srv.URL, "ua", time.Second).Search(context.Background(), "q", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Title != "Ab" || hits[0].Snippet != "x" {
		t.Errorf("hits = %+v", hits)
	}
}

func TestSearXNG_Errors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		wants  []string
	}{
		{"json disabled", 403, "", []string{"403", "search.formats"}},
		{"bad status", 500, "", []string{"500"}},
		{"bad json", 200, "<html>", []string{"decode"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			_, err := NewSearXNG(srv.URL, "ua", time.Second).Search(context.Background(), "q", 3)
			if err == nil {
				t.Fatal("expected error")
			}
			for _, w := range tt.wants {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q missing %q", err, w)
				}
			}
		})
	}
}
