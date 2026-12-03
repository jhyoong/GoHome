package guard

import (
	"strings"
	"testing"
)

func TestValidatePatternRefused(t *testing.T) {
	for _, p := range []string{"^bash", "bash", "^bash ", "^python", "^python3?", "^env", "^(?:ba|z)sh", "^b.sh", "^.*",
		"^bash -c", "^python -c", "^node -e", "^perl -e", "^pwsh -Command", "^pwsh -command", "^powershell -EncodedCommand"} {
		if _, err := ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q): want error", p)
		}
	}
}

func TestValidatePatternWarns(t *testing.T) {
	for _, p := range []string{"^python -m pytest", "^bash scripts/build.sh"} {
		w, err := ValidatePattern(p)
		if err != nil || w == "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want warning, nil", p, w, err)
		}
	}
}

func TestValidatePatternPlain(t *testing.T) {
	for _, p := range []string{"^git status", "^ls", "^go test"} {
		w, err := ValidatePattern(p)
		if err != nil || w != "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want empty, nil", p, w, err)
		}
	}
}

func TestCompileSkipsRefused(t *testing.T) {
	wl, err := Compile(WhitelistFile{Shell: []string{"^bash", "^git status"}}, WhitelistFile{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !wl.Allows("shell", shellInput("git status")) {
		t.Error("git status should be allowed")
	}
	if wl.Allows("shell", shellInput("bash -c 'rm x'")) {
		t.Error("bash should not be allowed")
	}
	w := wl.Warnings()
	if len(w) != 1 || !strings.Contains(w[0], `"^bash"`) || !strings.HasPrefix(w[0], "whitelist rule ") {
		t.Errorf("Warnings = %v", w)
	}
}

func TestAddProjectRefusesInterpreter(t *testing.T) {
	wl, _ := Compile(WhitelistFile{}, WhitelistFile{}, "")
	if err := wl.AddProject("shell", "^bash"); err == nil {
		t.Error("want error")
	}
}

func TestAllowsMatchTimeChecks(t *testing.T) {
	wl, _ := Compile(WhitelistFile{Shell: []string{"^find", "^git"}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"find . -name x":             true,
		"find . -delete":             false,
		"find . -exec rm {} +":       false,
		"find . -execdir x":          false,
		"find . -ok x":               false,
		"find . -fprint out":         false,
		"git status":                 true,
		"git -c core.pager=x log":    false,
		"git --config-env=a=b log":   false,
		"git --config-env a=b log":   false,
		"git -C x -c core.pager=x l": false,
		"git log -c":                 true,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestAllowsParenOnWindows(t *testing.T) {
	wl, _ := Compile(WhitelistFile{Shell: []string{"^echo"}}, WhitelistFile{}, "")
	withGOOS(t, "windows")
	if wl.Allows("shell", shellInput("echo (Remove-Item x)")) {
		t.Error("paren should block on windows")
	}
	withGOOS(t, "linux")
	if !wl.Allows("shell", shellInput("echo (Remove-Item x)")) {
		t.Error("paren should be allowed on linux")
	}
}
