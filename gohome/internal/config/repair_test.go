package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func obj(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestBackupCopiesOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(p, []byte(`{"x":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Backup(p, time.Date(2026, 12, 6, 17, 12, 5, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	if want := p + ".bak-20261206-171205"; got != want {
		t.Errorf("backup path = %q, want %q", got, want)
	}
	data, _ := os.ReadFile(got)
	if string(data) != `{"x":1}` {
		t.Errorf("backup content = %q", data)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(got); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
		}
	}
	if orig, _ := os.ReadFile(p); string(orig) != `{"x":1}` {
		t.Error("original changed")
	}
}

func TestLoadGlobalObjectMergesProject(t *testing.T) {
	p := writeRaw(t, t.TempDir(), "p.json", `{"shellTimeoutMs": 7}`)
	s, err := LoadGlobalObject(obj(t, `{"shellTimeoutMs": 5, "defaultModel": "a"}`), p)
	if err != nil {
		t.Fatal(err)
	}
	if s.ShellTimeoutMs != 7 || s.DefaultModel != "a" {
		t.Errorf("got %+v", s)
	}
	if _, err := LoadGlobalObject(obj(t, `{"systemPrompt": "old"}`), ""); err == nil {
		t.Error("string systemPrompt accepted")
	}
}

func TestReadWriteObjectRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "s.json")
	if _, err := WriteObject(p, obj(t, `{"a": "x&y"}`)); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if !strings.Contains(string(data), `"x&y"`) {
		t.Errorf("escaped: %s", data)
	}
	got, err := ReadObject(p)
	if err != nil || string(got["a"]) != `"x&y"` {
		t.Errorf("ReadObject = %v, %v", got, err)
	}
	if _, err := ReadObject(writeRaw(t, t.TempDir(), "bad.json", `{bad`)); err == nil {
		t.Error("ReadObject accepted invalid JSON")
	}
}

func loads(m map[string]json.RawMessage) error {
	_, err := LoadGlobalObject(m, "")
	return err
}

func TestCarryOverKeepsValid(t *testing.T) {
	base := obj(t, `{"defaultModel": "a"}`)
	old := obj(t, `{"shellTimeoutMs": 5000, "systemPrompt": "old", "someUnknownKey": 1}`)
	got, dropped := CarryOver(base, old, func([]string) bool { return false }, loads)
	if string(got["shellTimeoutMs"]) != "5000" || string(got["someUnknownKey"]) != "1" {
		t.Errorf("valid keys not kept: %v", got)
	}
	if _, ok := got["systemPrompt"]; ok {
		t.Error("string systemPrompt carried over")
	}
	if !reflect.DeepEqual(dropped, []string{"systemPrompt"}) {
		t.Errorf("dropped = %v", dropped)
	}
}

func TestCarryOverRecursesIntoEntry(t *testing.T) {
	base := obj(t, `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://new", "modelName": "m", "contextWindow": 8000}}}`)
	old := obj(t, `{"modelConfig": {"a": {"baseURL": "http://old", "headers": {"X": "1"}, "contextWindow": -5}}}`)
	got, dropped := CarryOver(base, old, func([]string) bool { return false }, loads)
	var mc map[string]ModelConfig
	_ = json.Unmarshal(got["modelConfig"], &mc)
	if mc["a"].BaseURL != "http://new" || mc["a"].Headers["X"] != "1" || mc["a"].ContextWindow != 8000 {
		t.Errorf("entry = %+v", mc["a"])
	}
	if len(dropped) != 0 {
		t.Errorf("dropped = %v (base values win, so nothing to drop)", dropped)
	}
}

func TestCarryOverSkipsOwned(t *testing.T) {
	base := obj(t, `{}`)
	old := obj(t, `{"webSearch": {"backend": "searxng", "baseURL": "http://s"}, "theme": {"selection": "teal"}}`)
	skip := func(p []string) bool { return p[0] == "webSearch" }
	got, dropped := CarryOver(base, old, skip, loads)
	if _, ok := got["webSearch"]; ok {
		t.Error("skipped webSearch was added back")
	}
	if _, ok := got["theme"]; !ok {
		t.Error("theme not carried over")
	}
	if len(dropped) != 0 {
		t.Errorf("dropped = %v, skipped paths are not dropped", dropped)
	}
}

func TestCarryOverSkipsOwnedSubField(t *testing.T) {
	base := obj(t, `{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}}`)
	old := obj(t, `{"modelConfig": {"a": {"reasoningEffort": "high", "headers": {"X": "1"}}}}`)
	skip := func(p []string) bool { return len(p) == 3 && p[2] == "reasoningEffort" }
	got, _ := CarryOver(base, old, skip, loads)
	var mc map[string]ModelConfig
	_ = json.Unmarshal(got["modelConfig"], &mc)
	if mc["a"].ReasoningEffort != "" || mc["a"].Headers["X"] != "1" {
		t.Errorf("entry = %+v", mc["a"])
	}
}

func TestCarryOverAddsOtherModelEntries(t *testing.T) {
	base := obj(t, `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}}`)
	old := obj(t, `{"modelConfig": {"b": {"wire": "openai", "baseURL": "http://b", "modelName": "m", "contextWindow": 4000}, "c": {"wire": "openai", "baseURL": "http://c", "modelName": "m"}}}`)
	got, dropped := CarryOver(base, old, func([]string) bool { return false }, loads)
	var mc map[string]ModelConfig
	_ = json.Unmarshal(got["modelConfig"], &mc)
	if _, ok := mc["b"]; !ok {
		t.Error("valid entry b not carried over")
	}
	if _, ok := mc["c"]; ok {
		t.Error("entry c without contextWindow carried over")
	}
	if !reflect.DeepEqual(dropped, []string{"modelConfig.c"}) {
		t.Errorf("dropped = %v", dropped)
	}
}

func TestCarryOverPrunesOwnedInsideNewObject(t *testing.T) {
	base := obj(t, `{}`)
	old := obj(t, `{"theme": {"selection": "teal"}, "systemPrompt": {"append": "old", "style": "x"}}`)
	skip := func(p []string) bool {
		return len(p) == 2 && (p[1] == "selection" || p[1] == "append")
	}
	got, dropped := CarryOver(base, old, skip, loads)
	if _, ok := got["theme"]; ok {
		t.Errorf("theme with only an owned field was added: %s", got["theme"])
	}
	var sp map[string]any
	_ = json.Unmarshal(got["systemPrompt"], &sp)
	if _, ok := sp["append"]; ok || sp["style"] != "x" {
		t.Errorf("systemPrompt = %v, want style kept and append left out", sp)
	}
	if len(dropped) != 0 {
		t.Errorf("dropped = %v", dropped)
	}
}

func TestCarryOverKeepsEmptyObject(t *testing.T) {
	base := obj(t, `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}}`)
	old := obj(t, `{"modelConfig": {"a": {"headers": {}}}}`)
	got, _ := CarryOver(base, old, func([]string) bool { return false }, loads)
	if !strings.Contains(string(got["modelConfig"]), `"headers":{}`) {
		t.Errorf("empty headers object lost: %s", got["modelConfig"])
	}
}

func TestMustMarshalKeepsHTMLCharacters(t *testing.T) {
	m := obj(t, `{"baseURL": "http://h/?a=1&b=2", "t": "<x>"}`)
	got := string(mustMarshal(m))
	if strings.Contains(got, `\u00`) {
		t.Errorf("mustMarshal escaped HTML characters: %s", got)
	}
	if !strings.Contains(got, "a=1&b=2") || !strings.Contains(got, "<x>") {
		t.Errorf("mustMarshal = %s, want the text kept as is", got)
	}
}

func TestWriteObjectKeepsModeAndLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes and symlinks differ on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteObject(link, obj(t, `{"a": 1}`)); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link replaced: %v %v", fi, err)
	}
	fi, err := os.Stat(target)
	if err != nil || fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, %v", fi.Mode(), err)
	}
	if got, _ := ReadObject(target); string(got["a"]) != "1" {
		t.Errorf("content = %v", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("temp file left: %v", entries)
	}
	n := filepath.Join(dir, "new", "s.json")
	if _, err := WriteObject(n, obj(t, `{}`)); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(n); fi.Mode().Perm() != 0o600 {
		t.Errorf("new file mode = %v", fi.Mode())
	}
}

func TestCarryOverKeepsPairThatNeedsBoth(t *testing.T) {
	old := obj(t, `{"contextCritPct": 0.7, "contextWarnPct": 0.5, "systemPrompt": "old"}`)
	got, dropped := CarryOver(obj(t, `{}`), old, func([]string) bool { return false }, loads)
	if string(got["contextCritPct"]) != "0.7" || string(got["contextWarnPct"]) != "0.5" {
		t.Errorf("got %v, want both percentages", got)
	}
	if !reflect.DeepEqual(dropped, []string{"systemPrompt"}) {
		t.Errorf("dropped = %v", dropped)
	}
}
