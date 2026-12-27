package tools

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fetchArgs(url string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"url": url})
	return b
}

func newFetch() WebFetchTool {
	return WebFetchTool{MaxBytes: 50000, UserAgent: "gohome/test", Timeout: 5 * time.Second, allowPrivate: true}
}

func TestBlockedIP(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "0.0.0.0", "::", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "fe80::1", "fc00::1", "224.0.0.1",
		"100.100.100.200", "100.64.0.1", "0.1.2.3", "198.18.0.1", "240.0.0.1", "255.255.255.255", "64:ff9b::a00:1", "2002:7f00:1::1", "::ffff:127.0.0.1", "::ffff:100.100.100.200", "::7f00:1", "::a00:1", "2001:0:4136:e378:8000:63bf:3fff:fdd2"} {
		if !blockedIP(net.ParseIP(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "2606:4700::1111", "100.63.255.255", "100.128.0.0", "2001:db8::1"} {
		if blockedIP(net.ParseIP(s)) {
			t.Errorf("%s should not be blocked", s)
		}
	}
}

func TestWebFetch_BlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hi"))
	}))
	defer srv.Close()
	tool := newFetch()
	tool.allowPrivate = false
	res, err := tool.Execute(context.Background(), fetchArgs(srv.URL))
	if err != nil || !res.IsError || !strings.Contains(res.Content, "blocked") {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func serve(t *testing.T, ctype, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ctype)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWebFetch_HTML(t *testing.T) {
	srv := serve(t, "text/html; charset=utf-8", "<html><head><title>T</title></head><body><p>hello</p></body></html>")
	res, err := newFetch().Execute(context.Background(), fetchArgs(srv.URL+"/page"))
	if err != nil || res.IsError {
		t.Fatalf("got %+v, %v", res, err)
	}
	if want := "URL: " + srv.URL + "/page\nTitle: T\n\nhello"; res.Content != want {
		t.Fatalf("got %q want %q", res.Content, want)
	}
}

func TestWebFetch_PlainText(t *testing.T) {
	srv := serve(t, "text/plain", "a\nb")
	res, _ := newFetch().Execute(context.Background(), fetchArgs(srv.URL))
	if want := "URL: " + srv.URL + "\n\na\nb"; res.IsError || res.Content != want {
		t.Fatalf("got %+v want %q", res, want)
	}
}

func TestWebFetch_FinalURLAfterRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusFound) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("x"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, _ := newFetch().Execute(context.Background(), fetchArgs(srv.URL+"/a"))
	if res.IsError || !strings.HasPrefix(res.Content, "URL: "+srv.URL+"/b") {
		t.Fatalf("got %+v", res)
	}
}

func TestWebFetch_RejectsScheme(t *testing.T) {
	for _, u := range []string{"file:///etc/passwd", "ftp://x"} {
		res, _ := newFetch().Execute(context.Background(), fetchArgs(u))
		if !res.IsError || !strings.Contains(res.Content, "only http and https") {
			t.Errorf("%s: got %+v", u, res)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	defer srv.Close()
	res, _ := newFetch().Execute(context.Background(), fetchArgs(srv.URL))
	if !res.IsError {
		t.Fatalf("redirect to file: should fail, got %+v", res)
	}
}

func TestWebFetch_UnsupportedType(t *testing.T) {
	srv := serve(t, "application/pdf", "%PDF")
	res, _ := newFetch().Execute(context.Background(), fetchArgs(srv.URL))
	if !res.IsError || !strings.Contains(res.Content, "unsupported content type") {
		t.Fatalf("got %+v", res)
	}
}

func TestWebFetch_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	res, _ := newFetch().Execute(context.Background(), fetchArgs(srv.URL))
	if !res.IsError || !strings.Contains(res.Content, "404") {
		t.Fatalf("got %+v", res)
	}
}

func TestWebFetch_LargeBodyCut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		chunk := []byte(strings.Repeat("x", 1<<20))
		for i := 0; i < 10; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	tool := newFetch()
	tool.MaxBytes = 1000
	res, _ := tool.Execute(context.Background(), fetchArgs(srv.URL))
	marker := "\n\n[truncated: page text is longer than 1000 bytes]"
	if res.IsError || !strings.HasSuffix(res.Content, "[truncated: page text is longer than 1000 bytes]") {
		t.Fatalf("got error=%v len=%d", res.IsError, len(res.Content))
	}
	if max := 1000 + len("URL: "+srv.URL+"\n\n") + len(marker); len(res.Content) > max {
		t.Fatalf("len %d > %d", len(res.Content), max)
	}
}

func TestWebFetch_NoteWhenThePageIsCut(t *testing.T) {
	const note = "\n\n[truncated: only the first 5 MiB of the page were read]"
	page := func(size int) string {
		const start, end = "<p>hello</p><script>", "</script>"
		return start + strings.Repeat("x", size-len(start)-len(end)) + end
	}
	for name, c := range map[string]struct {
		size int
		want string
	}{
		"at the limit":  {fetchReadLimit, "hello"},
		"one byte more": {fetchReadLimit + 1, "hello" + note},
	} {
		t.Run(name, func(t *testing.T) {
			srv := serve(t, "text/html", page(c.size))
			res, _ := newFetch().Execute(context.Background(), fetchArgs(srv.URL))
			if want := "URL: " + srv.URL + "\n\n" + c.want; res.IsError || res.Content != want {
				t.Errorf("got error=%v %q, want %q", res.IsError, res.Content, want)
			}
		})
	}
}

func TestWebFetch_DefaultMaxBytes(t *testing.T) {
	srv := serve(t, "text/plain", strings.Repeat("x", 60000))
	tool := newFetch()
	tool.MaxBytes = 0
	res, _ := tool.Execute(context.Background(), fetchArgs(srv.URL))
	if res.IsError || !strings.Contains(res.Content, "longer than 50000 bytes") {
		t.Fatalf("got error=%v len=%d", res.IsError, len(res.Content))
	}
}

func TestWebFetch_StripsControls(t *testing.T) {
	srv := serve(t, "text/html", "<p>a\x1b[31mb\u202ec</p>")
	res, _ := newFetch().Execute(context.Background(), fetchArgs(srv.URL))
	if want := "URL: " + srv.URL + "\n\nabc"; res.IsError || res.Content != want {
		t.Fatalf("got %q want %q", res.Content, want)
	}
}

func TestWebFetch_ContextCancel(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	res, _ := newFetch().Execute(ctx, fetchArgs(srv.URL))
	if !res.IsError || time.Since(start) > 2*time.Second {
		t.Fatalf("got %+v after %v", res, time.Since(start))
	}
}

func TestWebFetch_SetsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	_, _ = newFetch().Execute(context.Background(), fetchArgs(srv.URL))
	if got != "gohome/test" {
		t.Fatalf("UA %q", got)
	}
}

func TestWebFetch_NoGoroutineLeak(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	tool := newFetch()
	before := runtime.NumGoroutine()
	for i := 0; i < 20; i++ {
		if _, err := tool.Execute(context.Background(), fetchArgs(srv.URL)); err != nil {
			t.Fatal(err)
		}
	}
	var after int
	for i := 0; i < 20; i++ {
		after = runtime.NumGoroutine()
		if after-before <= 5 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("goroutines grew from %d to %d after 20 fetches", before, after)
}

func TestWebFetch_Charset(t *testing.T) {
	cases := []struct {
		name, ctype, body, want string
	}{
		{"html header charset", "text/html; charset=iso-8859-1", "<html><body><p>caf\xe9</p></body></html>", "café"},
		{"text header charset", "text/plain; charset=ISO-8859-1", "caf\xe9", "café"},
		{"html meta charset", "text/html", `<html><head><meta charset="shift_jis"></head><body><p>` + "\x93\xfa\x96\x7b" + `</p></body></html>`, "日本"},
		{"utf-8 unchanged", "text/html; charset=utf-8", "<p>café 日本</p>", "café 日本"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := serve(t, c.ctype, c.body)
			res, err := newFetch().Execute(context.Background(), fetchArgs(srv.URL))
			if err != nil || res.IsError {
				t.Fatalf("got %+v, %v", res, err)
			}
			if !strings.Contains(res.Content, c.want) {
				t.Errorf("content = %q, want it to contain %q", res.Content, c.want)
			}
		})
	}
}
