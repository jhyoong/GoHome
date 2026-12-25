package guard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeWhitelistFile(t *testing.T, path string, wf WhitelistFile) {
	t.Helper()
	data, err := json.Marshal(wf)
	if err != nil {
		t.Fatalf("writeWhitelistFile: marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("writeWhitelistFile: write: %v", err)
	}
}

func TestLoadWhitelist_BothMissing(t *testing.T) {
	dir := t.TempDir()
	wl := LoadWhitelist(
		filepath.Join(dir, "global", "whitelist.json"),
		filepath.Join(dir, "project", "whitelist.json"),
	)
	if wl == nil {
		t.Fatal("expected non-nil Whitelist")
	}
	if wl.Allows("read", nil) {
		t.Error("expected empty whitelist to deny 'read'")
	}
}

func TestLoadWhitelist_GlobalOnly(t *testing.T) {
	dir := t.TempDir()
	globalPath := filepath.Join(dir, "whitelist.json")
	writeWhitelistFile(t, globalPath, WhitelistFile{Tools: []string{"read"}})

	wl := LoadWhitelist(globalPath, filepath.Join(dir, "missing.json"))
	if !wl.Allows("read", nil) {
		t.Error("expected 'read' to be allowed from global")
	}
	if wl.Allows("write", nil) {
		t.Error("expected 'write' to be denied")
	}
}

func TestLoadWhitelist_ProjectOverridesGlobal(t *testing.T) {
	dir := t.TempDir()
	globalPath := filepath.Join(dir, "global.json")
	projectPath := filepath.Join(dir, "project.json")

	writeWhitelistFile(t, globalPath, WhitelistFile{Tools: []string{"read"}})
	writeWhitelistFile(t, projectPath, WhitelistFile{Tools: []string{"write", "edit"}})

	wl := LoadWhitelist(globalPath, projectPath)
	for _, tool := range []string{"read", "write", "edit"} {
		if !wl.Allows(tool, nil) {
			t.Errorf("expected %q to be allowed", tool)
		}
	}
}

func TestLoadWhitelist_MalformedJSON(t *testing.T) {
	dir := t.TempDir()
	globalPath := filepath.Join(dir, "global.json")
	projectPath := filepath.Join(dir, "project.json")

	if err := os.WriteFile(globalPath, []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeWhitelistFile(t, projectPath, WhitelistFile{Tools: []string{"read"}})

	wl := LoadWhitelist(globalPath, projectPath)
	if !wl.Allows("read", nil) {
		t.Error("expected 'read' from project to be allowed despite malformed global")
	}
	requireWarnings(t, wl.Warnings(), []string{"whitelist file skipped: " + globalPath + ": invalid character"})
}

func TestLoadWhitelist_ProjectPathForwarded(t *testing.T) {
	dir := t.TempDir()
	projectPath := filepath.Join(dir, "project.json")
	writeWhitelistFile(t, projectPath, WhitelistFile{})

	wl := LoadWhitelist(filepath.Join(dir, "missing_global.json"), projectPath)
	if err := wl.AddProject("write", ""); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if !wl.Allows("write", nil) {
		t.Error("expected 'write' to be allowed after AddProject")
	}
	if got := readWhitelistFile(t, projectPath).Tools; !slices.Equal(got, []string{"write"}) {
		t.Errorf("project file tools = %v, want [write]", got)
	}
}

func TestWhitelistWarningHasNoControlCharacters(t *testing.T) {
	path := writeIfSet(t, t.TempDir(), "project.json", `{"shell":["ls(\u001b]0;owned\u0007"]}`)
	wl := LoadWhitelist("", path)
	requireWarnings(t, wl.Warnings(), []string{`whitelist rule "ls(\x1b]0;owned\a" skipped: invalid pattern: missing closing )`})
	if strings.ContainsAny(wl.Warnings()[0], "\x1b\a") {
		t.Errorf("warning = %q, want the characters escaped", wl.Warnings()[0])
	}
}
