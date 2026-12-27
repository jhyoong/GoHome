package guard

import "testing"

func TestSuggest_SudoInParenthesesIsTheWholeCommand(t *testing.T) {
	for _, tc := range []struct{ allowed, other string }{
		{"( sudo systemctl status nginx )", "( sudo rm -rf /etc )"},
		{"(sudo apt list)", "(sudo apt purge -y openssh-server)"},
		{"{ sudo apt list", "{ sudo apt purge x"},
		{"( rm -rf build )", "( rm -rf src )"},
	} {
		pattern := suggestedPattern("shell", shellInput(tc.allowed))
		if pattern == "" {
			continue
		}
		wl := Compile(WhitelistFile{Shell: []string{pattern}}, WhitelistFile{}, "")
		if wl.Allows("shell", shellInput(tc.other)) {
			t.Errorf("the rule %q of %q also allows %q", pattern, tc.allowed, tc.other)
		}
	}
}

func TestDenylist_RedirectAfterCommand(t *testing.T) {
	dl := CompileDenylist(DefaultDenyPatterns)
	for cmd, want := range map[string]bool{
		"command 2>/dev/null rm -rf /":    true,
		"command -p 2>/dev/null rm -rf /": true,
		"command >/dev/null rm -rf /":     true,
		"nohup 2>/dev/null rm -rf /":      true,
		"command -v mkfs":                 false,
		"command -v mkfs 2>/dev/null":     false,
	} {
		if got, _ := dl.Denies("shell", shellInput(cmd)); got != want {
			t.Errorf("denied(%q) = %v, want %v", cmd, got, want)
		}
	}
}
