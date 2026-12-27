package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

func readWhitelistFile(t *testing.T, path string) WhitelistFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var wf WhitelistFile
	if err := json.Unmarshal(data, &wf); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	return wf
}

func TestAddProject_SaveFailureAddsNoRule(t *testing.T) {
	projPath := filepath.Join(t.TempDir(), "whitelist.json")
	if err := os.WriteFile(projPath, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)
	for _, c := range []struct{ tool, pattern string }{
		{"shell", "^git status"},
		{"write", ""},
		{"web_fetch", "example.com"},
	} {
		if err := wl.AddProject(c.tool, c.pattern); err == nil {
			t.Errorf("AddProject(%s): want error", c.tool)
		}
	}
	if wl.Allows("shell", shellInput("git status")) {
		t.Error("shell rule is active after a failed save")
	}
	if wl.Allows("write", nil) {
		t.Error("write rule is active after a failed save")
	}
	if wl.Allows("web_fetch", fetchInput("https://example.com/")) {
		t.Error("host rule is active after a failed save")
	}
}

func TestCheck_AllowAlwaysSaveFailureIsAllowOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "whitelist.json")
	if err := os.WriteFile(file, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "whitelist.json")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, path, cause string }{
		{"malformed file", file, "invalid character"},
		{"cannot be opened", folder, ""},
		{"folder cannot be made", filepath.Join(file, "whitelist.json"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowAlways, SavedPattern: "^git status"}}
			g := newTestGuard(Compile(WhitelistFile{}, WhitelistFile{}, c.path), fe)
			for range 2 {
				fe.called = false
				dec, err := g.Check(context.Background(), "s", "shell", shellInput("git status"))
				if err != nil {
					t.Fatal(err)
				}
				if !dec.Allow || dec.Reason != "user_once" || dec.SavedPattern != "" || !fe.called {
					t.Errorf("got %+v asked=%v, want allowed once", dec, fe.called)
				}
				if dec.SaveError == nil {
					t.Fatal("SaveError is not set")
				}
				msg := dec.SaveError.Error()
				if !strings.HasPrefix(msg, c.path+": "+c.cause) || strings.Count(msg, c.path) != 1 {
					t.Errorf("SaveError = %q, want the file once, then the cause", msg)
				}
			}
		})
	}
}

func TestCheck_SavedRuleHasNoSaveError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "whitelist.json")
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowAlways, SavedPattern: "^git status"}}
	dec, err := newTestGuard(Compile(WhitelistFile{}, WhitelistFile{}, path), fe).Check(context.Background(), "s", "shell", shellInput("git status"))
	if err != nil || dec.Reason != "user_always" || dec.SaveError != nil {
		t.Errorf("decision = %+v (err %v), want user_always without a SaveError", dec, err)
	}
}

func TestAddProject_BashPattern(t *testing.T) {
	tmpDir := t.TempDir()
	projPath := tmpDir + "/whitelist.json"

	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	if err := wl.AddProject("shell", "^git status"); err != nil {
		t.Fatalf("AddProject shell: %v", err)
	}

	if !wl.Allows("shell", shellInput("git status")) {
		t.Error("expected in-memory to allow 'git status' after AddProject")
	}

	wf := readWhitelistFile(t, projPath)
	if !slices.Contains(wf.Shell, "^git status") {
		t.Errorf("disk: expected ^git status in shell list, got %v", wf.Shell)
	}
}

func TestAddProject_Tool(t *testing.T) {
	tmpDir := t.TempDir()
	projPath := tmpDir + "/whitelist.json"

	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	if err := wl.AddProject("read", ""); err != nil {
		t.Fatalf("AddProject tool: %v", err)
	}

	if !wl.Allows("read", nil) {
		t.Error("expected 'read' to be allowed in-memory after AddProject")
	}

	wf := readWhitelistFile(t, projPath)
	if !slices.Contains(wf.Tools, "read") {
		t.Errorf("disk: expected 'read' in tools list, got %v", wf.Tools)
	}
}

func TestAddProject_Idempotent(t *testing.T) {
	tmpDir := t.TempDir()
	projPath := tmpDir + "/whitelist.json"

	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	_ = wl.AddProject("shell", "^ls")
	_ = wl.AddProject("shell", "^ls")

	wf := readWhitelistFile(t, projPath)

	count := 0
	for _, p := range wf.Shell {
		if p == "^ls" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected exactly 1 occurrence of '^ls', got %d", count)
	}
}

func TestAddProject_MissingFile_Created(t *testing.T) {
	tmpDir := t.TempDir()
	projPath := tmpDir + "/nested/dir/whitelist.json"

	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	if err := wl.AddProject("shell", "^make build"); err != nil {
		t.Fatalf("AddProject with missing file: %v", err)
	}

	if _, err := os.Stat(projPath); err != nil {
		t.Errorf("expected file to be created: %v", err)
	}
}

func TestAddProject_ConcurrentBashPatterns(t *testing.T) {
	const N = 20

	tmpDir := t.TempDir()
	projPath := tmpDir + "/whitelist.json"

	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)

	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			pat := fmt.Sprintf("^pattern-%d", i)
			if err := wl.AddProject("shell", pat); err != nil {
				t.Errorf("goroutine %d AddProject: %v", i, err)
			}
		}()
	}
	wg.Wait()

	wf := readWhitelistFile(t, projPath)

	if len(wf.Shell) != N {
		t.Errorf("expected %d shell patterns on disk, got %d: %v", N, len(wf.Shell), wf.Shell)
	}

	seen := make(map[string]int)
	for _, p := range wf.Shell {
		seen[p]++
	}
	for i := 0; i < N; i++ {
		pat := fmt.Sprintf("^pattern-%d", i)
		if seen[pat] != 1 {
			t.Errorf("pattern %q: expected 1 occurrence, got %d", pat, seen[pat])
		}
	}
}

func TestAddProject_NoPath_InMemoryOnly(t *testing.T) {
	wl := Compile(WhitelistFile{}, WhitelistFile{}, "")

	if err := wl.AddProject("shell", "^echo"); err != nil {
		t.Fatalf("AddProject with no path: %v", err)
	}

	if !wl.Allows("shell", shellInput("echo hello")) {
		t.Error("expected 'echo hello' to be allowed in-memory when no projectPath set")
	}
}

func TestAddProject_RejectsEmptyAndInvalid(t *testing.T) {
	for _, pat := range []string{"", "   ", "^", "^ ", "^c++"} {
		projPath := t.TempDir() + "/whitelist.json"
		wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)
		if err := wl.AddProject("shell", pat); err == nil {
			t.Errorf("AddProject(%q): expected error", pat)
		}
		if _, err := os.Stat(projPath); err == nil {
			t.Errorf("AddProject(%q): file was written", pat)
		}
		if wl.Allows("shell", []byte(`{"command":"rm -rf /"}`)) {
			t.Errorf("AddProject(%q): whitelisted everything", pat)
		}
	}
}

func TestAddProject_NoDuplicateForms(t *testing.T) {
	projPath := t.TempDir() + "/whitelist.json"
	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)
	for _, pat := range []string{"ls", "^ls", "ls"} {
		if err := wl.AddProject("shell", pat); err != nil {
			t.Fatal(err)
		}
	}
	wf := readWhitelistFile(t, projPath)
	if len(wf.Shell) != 1 || wf.Shell[0] != "^ls" {
		t.Errorf("shell = %v, want [^ls]", wf.Shell)
	}
	if len(wl.shell) != 1 {
		t.Errorf("in-memory patterns = %d, want 1", len(wl.shell))
	}
}

func TestAddProject_DedupAgainstLegacyUnanchoredEntry(t *testing.T) {
	projPath := t.TempDir() + "/whitelist.json"
	if err := os.WriteFile(projPath, []byte(`{"shell":["ls"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	wl := Compile(WhitelistFile{}, WhitelistFile{Shell: []string{"ls"}}, projPath)
	if err := wl.AddProject("shell", "^ls"); err != nil {
		t.Fatal(err)
	}
	wf := readWhitelistFile(t, projPath)
	if len(wf.Shell) != 1 {
		t.Errorf("shell = %v, want one entry", wf.Shell)
	}
	if len(wl.shell) != 1 {
		t.Errorf("in-memory patterns = %d, want 1", len(wl.shell))
	}
}

func TestAlternationStaysAnchored(t *testing.T) {
	wl := Compile(WhitelistFile{}, WhitelistFile{Shell: []string{"ls|rm"}}, "")
	if err := wl.AddProject("shell", "^git status|git diff"); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"cat x --norm", "chmod 777 /etc/passwd --norm", "echo git diff", "ls-evil"} {
		if wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("%q should not be allowed", cmd)
		}
	}
	for _, cmd := range []string{"ls -la", "rm -rf x", "git diff", "git status"} {
		if !wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("%q should be allowed", cmd)
		}
	}
}

func TestAddProject_NewFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not enforced on Windows")
	}
	dir := filepath.Join(t.TempDir(), ".gohome")
	projPath := filepath.Join(dir, "whitelist.json")
	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)
	if err := wl.AddProject("shell", "^ls"); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	for path, want := range map[string]os.FileMode{projPath: 0o600, dir: 0o700} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Stat %s: %v", path, err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s mode = %o, want %o", path, got, want)
		}
	}
}

func TestNormalizeRule(t *testing.T) {
	cases := []struct {
		tool, pattern, want string
		wantErr             bool
	}{
		{"shell", "go test", "^go test", false},
		{"shell", "^go test", "^go test", false},
		{"shell", "  ", "", true},
		{"shell", "python", "", true},
		{"web_fetch", " Example.COM. ", "example.com", false},
		{"web_fetch", "", "", true},
		{"read", "anything", "anything", false},
	}
	for _, c := range cases {
		got, _, err := NormalizeRule(c.tool, c.pattern)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("NormalizeRule(%q, %q) = %q, %v; want %q, error %v", c.tool, c.pattern, got, err, c.want, c.wantErr)
		}
	}
}

func TestAddProject_NewFileHasNoNullLists(t *testing.T) {
	projPath := filepath.Join(t.TempDir(), "whitelist.json")
	wl := Compile(WhitelistFile{}, WhitelistFile{}, projPath)
	if err := wl.AddProject("shell", "^ls"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(projPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "null") || !strings.Contains(string(data), `"tools": []`) {
		t.Errorf("file = %s", data)
	}
}

func TestLoadJSONFile_WhileRulesAreSaved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a constant reader can block the rename there")
	}
	path := filepath.Join(t.TempDir(), "whitelist.json")
	const tools = 5000
	data, _ := json.Marshal(WhitelistFile{Tools: slices.Repeat([]string{"some_tool"}, tools)})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	wl := Compile(WhitelistFile{}, WhitelistFile{}, path)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 50 {
			if err := wl.AddProject("shell", fmt.Sprintf("^pattern-%d", i)); err != nil {
				t.Errorf("AddProject: %v", err)
				return
			}
		}
	}()
	defer func() { <-done }()
	for {
		wf, _, err := loadJSONFile[WhitelistFile](path)
		if err != nil || len(wf.Tools) != tools {
			t.Fatalf("a reader saw a partial file: %d tools, err %v", len(wf.Tools), err)
		}
		select {
		case <-done:
			return
		default:
		}
	}
}
