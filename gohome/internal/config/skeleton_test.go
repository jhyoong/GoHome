package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestSkeletonJSON(t *testing.T) {
	data := skeletonJSON()
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("skeletonJSON is not valid JSON: %v", err)
	}
	mc, ok := raw["modelConfig"].(map[string]any)
	if !ok || len(mc) != 0 {
		t.Errorf("modelConfig should be an empty object, got %v", raw["modelConfig"])
	}
	for _, bad := range []string{`"string"`, `"example"`, "autoCompactTargetPct"} {
		if strings.Contains(string(data), bad) {
			t.Errorf("skeleton contains placeholder content %s:\n%s", bad, data)
		}
	}
}

// A skeleton project file must not change the user settings. The global file
// turns the boolean settings on, so a skeleton that sets them false would
// show up here.
func TestSkeletonJSON_ProjectChangesNothing(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"defaultModel": "a", "shellTimeoutMs": 5000, "systemPrompt": {"append": "x"},
		"autoCompact": true, "cacheSudoPassword": true,
		"modelConfig": {"a": {"wire": "openai", "baseURL": "http://g", "modelName": "m", "contextWindow": 8000}}}`)
	p := filepath.Join(dir, "proj", ".gohome", "settings.json")
	if err := EnsureConfigFile(p); err != nil {
		t.Fatal(err)
	}
	want, err := Load(g, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("skeleton project changed settings:\n got %+v\nwant %+v", got, want)
	}
	if !got.AutoCompact || !got.CacheSudoPassword {
		t.Errorf("got autoCompact=%v cacheSudoPassword=%v, want true/true", got.AutoCompact, got.CacheSudoPassword)
	}
}

func TestResolveEditor(t *testing.T) {
	fallback := "vi"
	if runtime.GOOS == "windows" {
		fallback = "notepad"
	}
	cases := []struct{ name, editor, visual, want string }{
		{"EDITOR", "nano", "", "nano"},
		{"VISUAL takes precedence", "nano", "code", "code"},
		{"fallback", "", "", fallback},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("EDITOR", c.editor)
			t.Setenv("VISUAL", c.visual)
			if got := ResolveEditor(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestResolveEditor_BlankIsNotSet(t *testing.T) {
	t.Setenv("VISUAL", "  ")
	t.Setenv("EDITOR", "nano")
	if got := ResolveEditor(); got != "nano" {
		t.Errorf("ResolveEditor = %q, want nano", got)
	}
}

func TestCreateFile_FailureLeavesNoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	boom := errors.New("disk full")
	err := createFile(path, func(f *os.File) error {
		_, _ = f.WriteString("{")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a partial file was left behind (err %v)", err)
	}
}

func TestEnsureConfigFile_CreatesWithSkeleton(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/sub/settings.json"

	err := EnsureConfigFile(path)
	if err != nil {
		t.Fatalf("EnsureConfigFile: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("written file is not valid JSON: %v", err)
	}
	if _, ok := raw["modelConfig"]; !ok {
		t.Error("written file missing modelConfig")
	}
}

func TestEnsureConfigFile_ExistingFileUntouched(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/settings.json"
	original := []byte(`{"defaultModel":"mine"}`)
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}

	err := EnsureConfigFile(path)
	if err != nil {
		t.Fatalf("EnsureConfigFile: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) {
		t.Errorf("existing file was modified: got %s", data)
	}
}

func TestEnsureConfigFile_OwnerOnlyPerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	path := filepath.Join(t.TempDir(), "newdir", "settings.json")
	if err := EnsureConfigFile(path); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}
	di, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := di.Mode().Perm(); got != 0o700 {
		t.Errorf("dir mode = %o, want 700", got)
	}
}
