package guard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func fetchInput(url string) []byte {
	b, _ := json.Marshal(map[string]string{"url": url})
	return b
}

func TestNormalizeHost(t *testing.T) {
	good := map[string]string{
		"docs.python.org":   "docs.python.org",
		" Docs.Python.ORG ": "docs.python.org",
		"example.com.":      "example.com",
		"*.github.com":      "*.github.com",
		"localhost":         "localhost",
		"8.8.8.8":           "8.8.8.8",
		"2606:4700::1111":   "2606:4700::1111",
		"xn--bcher-kva.de":  "xn--bcher-kva.de",
	}
	for in, want := range good {
		got, err := NormalizeHost(in)
		if err != nil || got != want {
			t.Errorf("NormalizeHost(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "*", "*.", "*.com", "https://example.com", "example.com/path",
		"example.com:443", "user@example.com", "exa mple.com", "-bad.com", "bad-.com", "a..b", "*.8.8.8.8", "**.example.com"} {
		if got, err := NormalizeHost(in); err == nil {
			t.Errorf("NormalizeHost(%q) = %q, want an error", in, got)
		}
	}
}

func TestWhitelistAllowsWebFetchHost(t *testing.T) {
	wl, _ := Compile(WhitelistFile{WebFetchHosts: []string{"docs.python.org", "*.github.com"}}, WhitelistFile{}, "")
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
	wl, _ := Compile(WhitelistFile{Tools: []string{"web_fetch"}}, WhitelistFile{}, "")
	if !wl.Allows("web_fetch", fetchInput("https://anything.example/")) {
		t.Error(`tools: ["web_fetch"] must allow every URL`)
	}
}

func TestWhitelistWebFetchHostsMergedAndInvalidSkipped(t *testing.T) {
	wl, _ := Compile(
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
	wl, _ := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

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

func TestAddProject_WebFetchEmptyPatternAllowsTool(t *testing.T) {
	projPath := filepath.Join(t.TempDir(), "whitelist.json")
	wl, _ := Compile(WhitelistFile{}, WhitelistFile{}, projPath)
	if err := wl.AddProject("web_fetch", ""); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if !wl.Allows("web_fetch", fetchInput("https://any.example/")) {
		t.Error("an empty pattern must allow every web_fetch call")
	}
}

func TestAddProject_WebFetchInvalidHost(t *testing.T) {
	wl, _ := Compile(WhitelistFile{}, WhitelistFile{}, "")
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
