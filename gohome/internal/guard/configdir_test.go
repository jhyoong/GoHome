package guard

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func pathInput(p string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"path": p})
	return b
}

func configDirs(t *testing.T) (proj, home string) {
	t.Helper()
	proj = t.TempDir()
	home = t.TempDir()
	for _, d := range []string{proj, home} {
		if err := os.MkdirAll(filepath.Join(d, ".gohome"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(proj)
	return proj, home
}

func resolvedDirs(t *testing.T, proj, home string) []string {
	t.Helper()
	g := NewGuard(emptyWhitelist(t), &fakeFrontend{}, nil, filepath.Join(home, ".gohome"), filepath.Join(proj, ".gohome"))
	return g.configDirs
}

func TestIsConfigWrite(t *testing.T) {
	proj, home := configDirs(t)
	dirs := resolvedDirs(t, proj, home)
	symOK := true
	mk := func(target, link string) {
		if err := os.Symlink(target, link); err != nil {
			symOK = false
		}
	}
	mk(filepath.Join(proj, ".gohome"), filepath.Join(proj, "link"))
	mk(filepath.Join(proj, ".gohome", "whitelist.json"), filepath.Join(proj, "dangle"))
	_ = os.MkdirAll(filepath.Join(proj, ".gohome", "sessions"), 0o755)
	_ = os.MkdirAll(filepath.Join(proj, "sub"), 0o755)
	mk(filepath.Join(proj, ".gohome", "sessions"), filepath.Join(proj, "sub", "lnk"))

	tests := []struct {
		name  string
		tool  string
		input json.RawMessage
		want  bool
		sym   bool
	}{
		{"write project whitelist", "write", pathInput(filepath.Join(proj, ".gohome", "whitelist.json")), true, false},
		{"edit home settings", "edit", pathInput(filepath.Join(home, ".gohome", "settings.json")), true, false},
		{"relative path", "write", pathInput(".gohome/x"), true, false},
		{"dotdot path", "write", pathInput(filepath.Join(proj, "sub", "..", ".gohome", "x")), true, false},
		{"symlink to config dir", "write", pathInput(filepath.Join(proj, "link", "new.json")), true, true},
		{"dangling symlink to config file", "write", pathInput(filepath.Join(proj, "dangle")), true, true},
		{"dotdot after symlink", "write", pathInput(filepath.Join(proj, "sub", "lnk") + "/../settings.json"), true, true},
		{"read tool", "read", pathInput(filepath.Join(proj, ".gohome", "whitelist.json")), false, false},
		{"shell tool", "shell", shellInput("echo hi"), false, false},
		{"similar name", "write", pathInput(filepath.Join(proj, ".gohomex", "a")), false, false},
		{"source file", "write", pathInput(filepath.Join(proj, "src", "a.go")), false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.sym && !symOK {
				t.Skip("symlinks unsupported")
			}
			if got := isConfigWrite(context.Background(), dirs, tt.tool, tt.input); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsConfigWriteCaseInsensitive(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("case-insensitive file systems only")
	}
	proj, home := configDirs(t)
	dirs := resolvedDirs(t, proj, home)
	if !isConfigWrite(context.Background(), dirs, "write", pathInput(filepath.Join(proj, ".GOHOME", "whitelist.json"))) {
		t.Error("expected true for upper-case config dir")
	}
}

func TestCheckConfigWritePrompts(t *testing.T) {
	proj, home := configDirs(t)
	target := filepath.Join(proj, ".gohome", "a")

	setup := func(t *testing.T, mode string) (*Guard, *fakeFrontend, *fakeClassifier) {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
		fc := &fakeClassifier{verdict: Verdict{Safe: true}}
		g := NewGuard(whitelistWith(t, []string{"write"}, nil), fe, nil, filepath.Join(home, ".gohome"), filepath.Join(proj, ".gohome"))
		g.SetClassifier(fc)
		switch mode {
		case "yolo":
			g.SetYolo(true)
		case "auto":
			g.SetAuto(true)
		}
		return g, fe, fc
	}

	for _, mode := range []string{"whitelisted", "yolo", "auto"} {
		t.Run(mode, func(t *testing.T) {
			g, fe, fc := setup(t, mode)
			dec, err := g.Check(context.Background(), "s", "write", pathInput(target))
			if err != nil {
				t.Fatal(err)
			}
			if !fe.called {
				t.Fatal("frontend was not asked")
			}
			if !fe.lastReq.ConfigWrite || fe.lastReq.SuggestedPattern != "" {
				t.Errorf("ConfigWrite=%v SuggestedPattern=%q", fe.lastReq.ConfigWrite, fe.lastReq.SuggestedPattern)
			}
			if fc.calls != 0 {
				t.Errorf("classifier calls: %d", fc.calls)
			}
			if !dec.Allow || dec.Reason != "user_once" {
				t.Errorf("got allow=%v reason=%q", dec.Allow, dec.Reason)
			}
		})
	}

	t.Run("allow always adds no rule", func(t *testing.T) {
		proj2, home2 := configDirs(t)
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowAlways, SavedPattern: "write"}}
		g := NewGuard(emptyWhitelist(t), fe, nil, filepath.Join(home2, ".gohome"), filepath.Join(proj2, ".gohome"))
		in := pathInput(filepath.Join(proj2, ".gohome", "a"))
		dec, err := g.Check(context.Background(), "s", "write", in)
		if err != nil {
			t.Fatal(err)
		}
		if !dec.Allow || dec.SavedPattern != "" {
			t.Errorf("got allow=%v saved=%q", dec.Allow, dec.SavedPattern)
		}
		if g.whitelist.Allows("write", in) {
			t.Error("whitelist rule was added")
		}
	})
}

func TestIsConfigWriteCaseSensitiveOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("case-sensitive file systems only")
	}
	proj, home := configDirs(t)
	dirs := resolvedDirs(t, proj, home)
	withGOOS(t, "linux")
	if isConfigWrite(context.Background(), dirs, "write", pathInput(filepath.Join(proj, ".GOHOME", "x"))) {
		t.Error("expected false on linux for upper-case config dir")
	}
}

func TestIsConfigWriteSameFolderOtherSpelling(t *testing.T) {
	proj, home := configDirs(t)
	skills := filepath.Join(proj, ".agents", "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".agents", "sibling"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(proj, ".agents", "skill\u017f")
	a, errA := os.Stat(skills)
	b, errB := os.Stat(other)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Skip("file system does not fold U+017F")
	}
	g := NewGuard(emptyWhitelist(t), &fakeFrontend{}, nil, filepath.Join(home, ".gohome"), skills)
	for _, p := range []string{
		filepath.Join(other, "x", "SKILL.md"),
		filepath.Join(other, "SKILL.md"),
	} {
		if !isConfigWrite(context.Background(), g.configDirs, "write", pathInput(p)) {
			t.Errorf("%s not protected", p)
		}
	}
	if isConfigWrite(context.Background(), g.configDirs, "write", pathInput(filepath.Join(proj, ".agents", "sibling", "a"))) {
		t.Error("unrelated folder protected")
	}
}

func TestIsConfigWriteSameFolderBySymlink(t *testing.T) {
	proj, _ := configDirs(t)
	real := filepath.Join(proj, "real", "skills")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(proj, "link")
	if err := os.Symlink(filepath.Join(proj, "real"), link); err != nil {
		t.Skip("symlinks unsupported")
	}
	dirs := []string{filepath.Join(link, "skills")}
	if !sameAsDir(dirs, filepath.Join(real, "new", "SKILL.md")) {
		t.Error("target under the real folder not protected")
	}
	if sameAsDir(dirs, filepath.Join(proj, "real", "other", "a")) {
		t.Error("sibling protected")
	}
}

func TestIsConfigWriteWithoutAWorkingFolder(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(gone)
	if err := os.Remove(gone); err != nil {
		t.Skip("cannot remove the working folder:", err)
	}
	if _, err := os.Getwd(); err == nil {
		t.Skip("the system still names the removed folder")
	}
	other := pathInput(filepath.Join(os.TempDir(), "a.go"))
	for _, tt := range []struct {
		name, dir string
		input     json.RawMessage
	}{
		{"relative target", filepath.Join(os.TempDir(), ".gohome"), pathInput("a.go")},
		{"relative config folder", ".gohome", other},
	} {
		if !isConfigWrite(context.Background(), resolveConfigDirs([]string{tt.dir}), "write", tt.input) {
			t.Errorf("%s: not treated as a config write", tt.name)
		}
	}
	if isConfigWrite(context.Background(), []string{filepath.Join(os.TempDir(), ".gohome")}, "write", other) {
		t.Error("an unrelated path is treated as a config write")
	}
}
