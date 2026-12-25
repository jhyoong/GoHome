package guard

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fetchInput(url string) []byte {
	b, _ := json.Marshal(map[string]string{"url": url})
	return b
}

func TestNormalizeHost(t *testing.T) {
	good := map[string]string{
		"docs.python.org":     "docs.python.org",
		" Docs.Python.ORG ":   "docs.python.org",
		"example.com.":        "example.com",
		"*.github.com":        "*.github.com",
		"localhost":           "localhost",
		"8.8.8.8":             "8.8.8.8",
		"2606:4700::1111":     "2606:4700::1111",
		"xn--bcher-kva.de":    "xn--bcher-kva.de",
		"my_host.example.com": "my_host.example.com",
		"_dmarc.example.com":  "_dmarc.example.com",
		"münchen.de":          "xn--mnchen-3ya.de",
		"MÜNCHEN.de.":         "xn--mnchen-3ya.de",
		"*.münchen.de":        "*.xn--mnchen-3ya.de",
		"аpple.com":           "xn--pple-43d.com",
		"example.com。":        "example.com",
	}
	for in, want := range good {
		got, err := NormalizeHost(in)
		if err != nil || got != want {
			t.Errorf("NormalizeHost(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "*", "*.", "*.com", "https://example.com", "example.com/path",
		"example.com:443", "user@example.com", "exa mple.com", "-bad.com", "bad-.com", "a..b", "*.8.8.8.8", "**.example.com",
		"my_münchen.de", "*.рф", "*.com。", "＊.example.com", "exa\u00a0mple.com", "example.com\u00a0"} {
		if got, err := NormalizeHost(in); err == nil {
			t.Errorf("NormalizeHost(%q) = %q, want an error", in, got)
		}
	}
}

func TestWhitelistAllowsWebFetchHost(t *testing.T) {
	wl := Compile(WhitelistFile{WebFetchHosts: []string{"docs.python.org", "*.github.com"}}, WhitelistFile{}, "")
	tests := []struct {
		url  string
		want bool
	}{
		{"https://docs.python.org/3/library/", true},
		{"http://DOCS.python.org", true},
		{"https://docs.python.org./x", true},
		{"https://docs.python.org:8443/x", true},
		{" https://docs.python.org/ ", true},
		{"https://api.github.com/repos", true},
		{"https://a.b.github.com/", true},
		{"https://github.com/", false},
		{"https://evil.com/?u=docs.python.org", false},
		{"https://docs.python.org@evil.com/", false},
		{"https://docs.python.org.evil.com/", false},
		{"https://evilgithub.com/", false},
		{"ftp://docs.python.org/", false},
		{"docs.python.org", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := wl.Allows("web_fetch", fetchInput(tt.url)); got != tt.want {
			t.Errorf("Allows(web_fetch, %q) = %v, want %v", tt.url, got, tt.want)
		}
	}
	if wl.Allows("web_fetch", []byte("not json")) {
		t.Error("invalid JSON must not be allowed")
	}
}

func TestWhitelistWebFetchToolAllowsAll(t *testing.T) {
	wl := Compile(WhitelistFile{Tools: []string{"web_fetch"}}, WhitelistFile{}, "")
	if !wl.Allows("web_fetch", fetchInput("https://anything.example/")) {
		t.Error(`tools: ["web_fetch"] must allow every URL`)
	}
}

func TestWhitelistWebFetchHostsMergedAndInvalidSkipped(t *testing.T) {
	wl := Compile(
		WhitelistFile{WebFetchHosts: []string{"go.dev", "*"}},
		WhitelistFile{WebFetchHosts: []string{"pkg.go.dev"}}, "")
	if !wl.Allows("web_fetch", fetchInput("https://go.dev/")) || !wl.Allows("web_fetch", fetchInput("https://pkg.go.dev/")) {
		t.Error("global and project hosts must both be allowed")
	}
	if wl.Allows("web_fetch", fetchInput("https://other.dev/")) {
		t.Error(`the invalid rule "*" must not allow other hosts`)
	}
	if len(wl.Warnings()) != 1 {
		t.Errorf("Warnings() = %q, want one warning", wl.Warnings())
	}
}

func TestAddProject_WebFetchHost(t *testing.T) {
	projPath := filepath.Join(t.TempDir(), "whitelist.json")
	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	if err := wl.AddProject("web_fetch", "Docs.Python.org"); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if err := wl.AddProject("web_fetch", "docs.python.org"); err != nil {
		t.Fatalf("AddProject again: %v", err)
	}
	if !wl.Allows("web_fetch", fetchInput("https://docs.python.org/3/")) {
		t.Error("host must be allowed in memory after AddProject")
	}
	if wl.Allows("web_fetch", fetchInput("https://evil.com/")) {
		t.Error("other hosts must still prompt")
	}

	data, err := os.ReadFile(projPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var wf WhitelistFile
	if err := json.Unmarshal(data, &wf); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(wf.WebFetchHosts) != 1 || wf.WebFetchHosts[0] != "docs.python.org" || len(wf.Tools) != 0 {
		t.Errorf("file = %+v, want webFetchHosts [docs.python.org] and no tools", wf)
	}
}

func TestAddEveryURL(t *testing.T) {
	projPath := filepath.Join(t.TempDir(), "whitelist.json")
	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)
	if err := wl.AddProject("web_fetch", ""); err == nil {
		t.Error("an empty host must not be saved")
	}
	if wl.Allows("web_fetch", fetchInput("https://any.example/")) {
		t.Error("an empty host must not allow a call")
	}
	if err := wl.AddEveryURL(); err != nil {
		t.Fatalf("AddEveryURL: %v", err)
	}
	if !wl.Allows("web_fetch", fetchInput("https://any.example/")) {
		t.Error("every URL must be allowed after AddEveryURL")
	}
	if got := readWhitelistFile(t, projPath); !slices.Equal(got.Tools, []string{"web_fetch"}) || len(got.WebFetchHosts) != 0 {
		t.Errorf("file = %+v, want tools [web_fetch] and no hosts", got)
	}
}

func TestAddProject_WebFetchInvalidHost(t *testing.T) {
	wl := Compile(WhitelistFile{}, WhitelistFile{}, "")
	if err := wl.AddProject("web_fetch", "https://example.com/x"); err == nil {
		t.Error("a URL is not a host rule and must be refused")
	}
	if wl.Allows("web_fetch", fetchInput("https://example.com/x")) {
		t.Error("a refused rule must not change the whitelist")
	}
}

func TestSuggestWebFetchHost(t *testing.T) {
	if got := suggestedPattern("web_fetch", fetchInput("https://Docs.Python.org/3/library/")); got != "docs.python.org" {
		t.Errorf("Suggest = %q, want docs.python.org", got)
	}
	if got := suggestedPattern("web_fetch", fetchInput("not a url")); got != "" {
		t.Errorf("Suggest for a bad URL = %q, want empty", got)
	}
}

func dialledHost(t *testing.T, url string) string {
	t.Helper()
	var host string
	tr := &http.Transport{DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
		host, _, _ = net.SplitHostPort(addr)
		return nil, errors.New("no network in this test")
	}}
	if resp, err := (&http.Client{Transport: tr}).Get(url); err == nil {
		_ = resp.Body.Close()
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func TestWebFetchHostIsTheDialledHost(t *testing.T) {
	for url, want := range map[string]string{
		"https://münchen.de/":              "xn--mnchen-3ya.de",
		"https://MÜNCHEN.de./x":            "xn--mnchen-3ya.de",
		"https://m%C3%BCnchen.de/":         "xn--mnchen-3ya.de",
		"https://xn--mnchen-3ya.de:8443/":  "xn--mnchen-3ya.de",
		"https://аpple.com/":               "xn--pple-43d.com",
		"https://İstanbul.com/":            "xn--istanbul-o0e.com",
		"https://faß.de/":                  "xn--fa-hia.de",
		"https://my_host.example.com/":     "my_host.example.com",
		"https://r3---sn-abc.example.com/": "r3---sn-abc.example.com",
	} {
		if got := webFetchHost(fetchInput(url)); got != want {
			t.Errorf("webFetchHost(%q) = %q, want %q", url, got, want)
		}
		if got := dialledHost(t, url); got != want {
			t.Errorf("net/http dials %q for %q, want %q", got, url, want)
		}
	}
}

func TestWhitelistMatchesHostInEveryForm(t *testing.T) {
	for _, c := range []struct {
		rule, url string
		want      bool
	}{
		{"xn--mnchen-3ya.de", "https://münchen.de/", true},
		{"münchen.de", "https://xn--mnchen-3ya.de/", true},
		{"*.münchen.de", "https://www.MÜNCHEN.de/", true},
		{"my_host.example.com", "https://my_host.example.com/", true},
		{"apple.com", "https://аpple.com/", false},
		{"istanbul.com", "https://İstanbul.com/", false},
		{"example.com", "https://example.com%C2%A0/", false},
		{"*.example.com", "https://my_münchen.example.com/", false},
	} {
		wl := Compile(WhitelistFile{WebFetchHosts: []string{c.rule}}, WhitelistFile{}, "")
		if got := wl.Allows("web_fetch", fetchInput(c.url)); got != c.want {
			t.Errorf("rule %q allows %q = %v, want %v", c.rule, c.url, got, c.want)
		}
	}
}

func TestCheck_WebFetchEveryURLIsExplicit(t *testing.T) {
	const url = "https://my_münchen.de/"
	for _, c := range []struct {
		name   string
		answer ApprovalDecision
		reason string
		every  bool
	}{
		{"no host", ApprovalDecision{Outcome: AllowAlways}, "user_once", false},
		{"every URL", ApprovalDecision{Outcome: AllowAlways, EveryURL: true}, "user_always", true},
	} {
		fe := &fakeFrontend{response: c.answer}
		wl := Compile(WhitelistFile{}, WhitelistFile{}, filepath.Join(t.TempDir(), "whitelist.json"))
		dec, err := newTestGuard(wl, fe).Check(context.Background(), "s", "web_fetch", fetchInput(url))
		if err != nil || !dec.Allow || dec.Reason != c.reason {
			t.Errorf("%s: decision = %+v (err %v), want allowed as %s", c.name, dec, err, c.reason)
		}
		if got := wl.Allows("web_fetch", fetchInput("https://other.example/")); got != c.every {
			t.Errorf("%s: another URL is allowed = %v, want %v", c.name, got, c.every)
		}
	}
}

func TestCheck_EveryURLIsOnlyForWebFetch(t *testing.T) {
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowAlways, EveryURL: true}}
	wl := emptyWhitelist(t)
	if _, err := newTestGuard(wl, fe).Check(context.Background(), "s", "shell", shellInput("git status")); err != nil {
		t.Fatal(err)
	}
	if wl.Allows("web_fetch", fetchInput("https://other.example/")) || wl.Allows("shell", shellInput("git status")) {
		t.Error("the answer to a shell call must not save a web_fetch rule or an empty shell rule")
	}
}
