package guard

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

func TestSuggest_NonBash(t *testing.T) {
	if got := suggestedPattern("read", nil); got != "" {
		t.Errorf("Suggest(read) = %q, want %q", got, "")
	}
	if got := suggestedPattern("write", shellInput("anything")); got != "" {
		t.Errorf("Suggest(write) = %q, want %q", got, "")
	}
}

func TestSuggest_EscapesSpecialChars(t *testing.T) {
	got := suggestedPattern("shell", shellInput("./build.sh"))
	re := regexp.MustCompile(got)
	if re.MatchString("./buildXsh") {
		t.Errorf("suggestion %q is not escaped", got)
	}
	if _, err := regexp.Compile(suggestedPattern("shell", shellInput("c++ main.cpp"))); err != nil {
		t.Errorf("c++ suggestion is not a valid regex: %v", err)
	}
}

func TestSuggest_AllowsOriginalCommand(t *testing.T) {
	for _, cmd := range []string{"./build.sh", "c++ main.cpp", "sudo apt install x", "git status -sb"} {
		wl := Compile(WhitelistFile{}, WhitelistFile{}, t.TempDir()+"/w.json")
		if err := wl.AddProject("shell", suggestedPattern("shell", shellInput(cmd))); err != nil {
			t.Fatalf("%q: AddProject: %v", cmd, err)
		}
		if !wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("%q: not allowed after saving its suggestion", cmd)
		}
	}
	wl := Compile(WhitelistFile{}, WhitelistFile{}, t.TempDir()+"/w.json")
	_ = wl.AddProject("shell", suggestedPattern("shell", shellInput("sudo apt install x")))
	if wl.Allows("shell", shellInput("sudo rm -rf /")) {
		t.Error("sudo suggestion whitelisted other sudo commands")
	}
	wl = Compile(WhitelistFile{}, WhitelistFile{}, t.TempDir()+"/w.json")
	_ = wl.AddProject("shell", suggestedPattern("shell", shellInput("./build.sh")))
	if wl.Allows("shell", shellInput("./build.shred")) || wl.Allows("shell", shellInput("./buildXsh")) {
		t.Error("escaped suggestion matched a different command")
	}
}

func TestSuggest_SudoDoesNotCoverExtraArgs(t *testing.T) {
	wl := Compile(WhitelistFile{}, WhitelistFile{}, t.TempDir()+"/w.json")
	if err := wl.AddProject("shell", suggestedPattern("shell", shellInput("sudo chmod 644 f"))); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if !wl.Allows("shell", shellInput("sudo chmod 644 f")) {
		t.Error("same sudo command not allowed")
	}
	if wl.Allows("shell", shellInput("sudo chmod 644 f /etc/shadow")) {
		t.Error("sudo suggestion allowed an extra argument")
	}
}

func TestSuggest_ControlCharsGiveNoSuggestion(t *testing.T) {
	for _, cmd := range []string{"\x1b.\x1b* foo", "ls\rfoo", "ls \x7f", "sudo ls\x07", "ls \u009b"} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != "" {
			t.Errorf("%q: got %q, want no suggestion", cmd, got)
		}
	}
	if got := suggestedPattern("shell", shellInput("ls\t-la")); got != "^ls -la" {
		t.Errorf("tab command: got %q, want %q", got, "^ls -la")
	}
}

func TestSuggest_BidiGivesNoSuggestion(t *testing.T) {
	for _, cmd := range []string{"ls # \u202etxt.exe", "ls \u2066x", "ls \u200f", "ls \u061c"} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != "" {
			t.Errorf("%q: got %q, want no suggestion", cmd, got)
		}
	}
}

func TestSuggest_ShellOperatorGivesNoSuggestion(t *testing.T) {
	for _, cmd := range []string{"git status; echo x", "ls | wc", "echo $(id)", "ls > out", "sudo ls; id", "sudo ls && id"} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != "" {
			t.Errorf("%q: got %q, want no suggestion", cmd, got)
		}
	}
}

func TestSuggest_UnmatchableCommandGivesNoSuggestion(t *testing.T) {
	for _, cmd := range []string{
		"ls *.go", "ls file?.txt", "ls {a,b}", "ls [ab]", "echo ${HOME}", "git log ${X#a}",
		"find . -name $'\\x2a'", "echo $'a b'",
	} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != "" {
			t.Errorf("%q: got %q, want no suggestion", cmd, got)
		}
	}
	if got := suggestedPattern("shell", shellInput("ls 'file?.txt' x")); got != `^ls 'file\?\.txt'` {
		t.Errorf("quoted ?: got %q", got)
	}
}

func TestSuggest_Table(t *testing.T) {
	cases := map[string]string{
		"rm -rf build":                  `^rm -rf build$`,
		"bash -c 'echo hi'":             "",
		"bash":                          "",
		"python script.py":              `^python script\.py$`,
		"python -m pytest -q":           `^python -m pytest`,
		"ls":                            `^ls$`,
		"cat a.txt b.txt":               `^cat a\.txt`,
		"git status --short":            `^git status`,
		"npm run build x":               `^npm run build`,
		"python3 tool.py a":             `^python3 tool\.py a$`,
		"/bin/rm -rf x":                 `^/bin/rm -rf x$`,
		"node app.js":                   `^node app\.js$`,
		"git status -sb":                "^git status",
		"npm run build foo":             "^npm run build",
		"npm install lodash":            "^npm install",
		"ls -la /tmp":                   "^ls -la",
		"python -m pytest tests/":       "^python -m pytest",
		"/usr/bin/python3 -m pytest -q": "^/usr/bin/python3 -m pytest",
		"pnpm run dev":                  "^pnpm run dev",
		"go test ./...":                 "^go test",
		"sudo apt install x":            "^sudo apt install x$",
		"":                              "",
	}
	for cmd, want := range cases {
		if got := suggestedPattern("shell", shellInput(cmd)); got != want {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
}

func TestSuggestNeverRefused(t *testing.T) {
	cmds := []string{"ls", "cat a.txt", "git status", "npm run build", "python -m pytest", "python x.py", "go test ./...", "./build.sh", "make all"}
	for _, set := range []map[string]struct{}{interpreters, destructive, wrappers} {
		for name := range set {
			cmds = append(cmds, name+" arg", name, name+" -c x", name+" a b c", "FOO=1 "+name+" arg", "FOO=1 "+name+" -c x")
		}
	}
	for _, cmd := range cmds {
		got := suggestedPattern("shell", shellInput(cmd))
		if got == "" {
			continue
		}
		if _, _, err := ValidatePattern(got); err != nil {
			t.Errorf("%q: suggestion %q refused: %v", cmd, got, err)
		}
	}
}

func TestSuggest_Assignments(t *testing.T) {
	cases := map[string]string{
		"PYTHONPATH=. python script.py": `^PYTHONPATH=\. python script\.py$`,
		"FOO=1 bash run.sh":             `^FOO=1 bash run\.sh$`,
		"GOFLAGS=-x go test ./...":      `^GOFLAGS=-x go test`,
		"FOO=1 BAR=2 git status -sb":    `^FOO=1 BAR=2 git status`,
		"FOO=1 ls":                      `^FOO=1 ls$`,
		"FOO=1":                         "",
		"FOO=1 rm -rf build":            `^FOO=1 rm -rf build$`,
		"PYTHONPATH=. python -m pytest": `^PYTHONPATH=\. python -m pytest`,
		"FOO='a b' go test ./...":       `^FOO='a b' go test \./\.\.\.$`,
	}
	for cmd, want := range cases {
		if got := suggestedPattern("shell", shellInput(cmd)); got != want {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
	wl := Compile(WhitelistFile{}, WhitelistFile{}, t.TempDir()+"/w.json")
	for _, cmd := range []string{"PYTHONPATH=. python script.py", "FOO=1 bash run.sh"} {
		if err := wl.AddProject("shell", suggestedPattern("shell", shellInput(cmd))); err != nil {
			t.Fatalf("%q: AddProject: %v", cmd, err)
		}
		if !wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("%q: not allowed after saving its suggestion", cmd)
		}
	}
	for _, cmd := range []string{"PYTHONPATH=. python -c 'import os'", "FOO=1 bash -c 'id'"} {
		if wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("%q: allowed by an assignment suggestion", cmd)
		}
	}
}

func TestSuggest_UnsafeFormGivesNoSuggestion(t *testing.T) {
	withGOOS(t, "linux")
	for _, cmd := range []string{
		"find . -delete", "find . -exec rm {} +", "find . -name x -fprint out", "sudo find . -delete",
		"git diff --output=x", "git -c a.b=c log", "git format-patch -o out HEAD", "timeout 5 git -p log",
		"echo 'open", `echo \`, "FOO=1 find . -delete",
	} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != "" {
			t.Errorf("%q: got %q, want no suggestion", cmd, got)
		}
	}
	for cmd, want := range map[string]string{"find . -name x": `^find \.`, "git diff --stat": "^git diff"} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != want {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
}

func suggestedPattern(tool string, inputJSON []byte) string {
	pattern, _ := Suggest(tool, inputJSON)
	return pattern
}

func TestCheck_PassesWarningOfSuggestedRule(t *testing.T) {
	for cmd, want := range map[string]string{
		"xargs echo":          "this rule lets xargs run code from its arguments",
		"python -m pytest -q": "this rule lets python run code from its arguments",
		"git status":          "",
		"find . -delete":      "",
	} {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
		if _, err := NewGuard(whitelistWith(t, nil, nil), fe, nil).Check(context.Background(), "s", "shell", shellInput(cmd)); err != nil {
			t.Fatal(err)
		}
		if got := fe.lastReq.PatternWarning; got != want {
			t.Errorf("%q: PatternWarning = %q, want %q", cmd, got, want)
		}
	}
}

func TestExactRuleHasNoWarning(t *testing.T) {
	const xargs = "this rule lets xargs run code from its arguments"
	for cmd, want := range map[string]string{
		"sudo apt install x":       "",
		"python3 build.py":         "",
		"time go build":            "",
		"env A=1 go test":          "",
		"FOO=1 bash run.sh":        "",
		"xargs echo":               xargs,
		"/usr/bin/xargs -n 1 echo": xargs,
		"nice -n 5 xargs echo":     xargs,
		"sudo xargs echo":          xargs,
		"nice grep xargs f":        "",
	} {
		pattern, warning := Suggest("shell", shellInput(cmd))
		if !strings.HasSuffix(pattern, "$") || warning != want {
			t.Errorf("Suggest(%q) = %q, %q, want an exact rule and %q", cmd, pattern, warning, want)
		}
		if _, edited, err := NormalizeRule("shell", pattern); err != nil || edited != want {
			t.Errorf("NormalizeRule(%q) = %q, %v, want %q", pattern, edited, err, want)
		}
	}
	for _, open := range []string{
		`^python3 build\.py`, "^python3 -m pytest", "^sudo apt install x", "^sudo apt install .*$", "^sudo apt install [a-z]$",
		`^(sudo apt install x)$`, "^sudo apt$|^sudo ls", `(?i)^sudo apt$`, "^sudo apt$ x", "(?m)^sudo apt$",
	} {
		if _, warning, err := NormalizeRule("shell", open); err == nil && warning == "" {
			t.Errorf("NormalizeRule(%q): no warning for an open rule", open)
		}
	}
	if pattern, warning := Suggest("shell", shellInput("python3 -m pytest -q")); pattern != "^python3 -m pytest" || warning == "" {
		t.Errorf("python3 -m pytest: got %q, %q", pattern, warning)
	}
}

func TestSuggest_AlwaysAllowsItsOwnCommand(t *testing.T) {
	commands := []string{
		"git status", "git log --oneline", "git --no-pager log -p", "git -C sub status", "git -C 'my  dir' status -sb", "git --version",
		"go test ./...", "npm run build x", "python -m pytest -q", "python x.py a", "ls", "cat 'a  b' c", `cat a\ b c`, "'my  prog' x y",
		"rm -rf build", "sudo apt install x", "sudo echo 'a  b'", "timeout 5 go test", "taskset ff go test", "strace -f ls x",
		"FOO=1 go test ./x", "FOO='a  b' go test", "A=1 B=2 git -P log x", "xargs -0 echo a", "echo \"it's\" x", `echo a\ `, "echo \u00a0x y",
		"make -j4 all", "/usr/bin/git  log x", "docker compose up", "bash run.sh", "git", "git --no-pager",
	}
	blanks := []func(string) string{
		func(c string) string { return c },
		func(c string) string { return " " + c },
		func(c string) string { return "\t  " + c + "  " },
		func(c string) string { return strings.ReplaceAll(c, " ", "  ") },
		func(c string) string { return strings.ReplaceAll(c, " ", "\t") },
		func(c string) string { return strings.ReplaceAll(c, " ", " \t ") + "\t" },
	}
	for _, goos := range []string{"linux", "windows"} {
		withGOOS(t, goos)
		for _, base := range commands {
			for _, spaced := range blanks {
				cmd := spaced(base)
				pattern := suggestedPattern("shell", shellInput(cmd))
				if pattern == "" {
					t.Errorf("%s: Suggest(%q): no rule", goos, cmd)
					continue
				}
				wl := Compile(WhitelistFile{Shell: []string{pattern}}, WhitelistFile{}, "")
				if !wl.Allows("shell", shellInput(cmd)) {
					t.Errorf("%s: Suggest(%q) = %q does not allow it", goos, cmd, pattern)
				}
			}
		}
	}
}

func FuzzSuggest_AllowsItsOwnCommand(f *testing.F) {
	for _, cmd := range []string{"git  status", "\tgit -C 'a  b' log", `x\ y  z`, "FOO=1  go test", "$\"a\"  b", "ls \u00a0 x", "''A= 0"} {
		f.Add(cmd)
	}
	f.Fuzz(func(t *testing.T, cmd string) {
		pattern := suggestedPattern("shell", shellInput(cmd))
		if pattern == "" {
			return
		}
		wl := Compile(WhitelistFile{Shell: []string{pattern}}, WhitelistFile{}, "")
		if !wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("Suggest(%q) = %q does not allow it", cmd, pattern)
		}
	})
}

func TestBlanksInsideQuotesStillCount(t *testing.T) {
	withGOOS(t, "linux")
	wl := Compile(WhitelistFile{Shell: []string{"^rm 'a b'$", `^rm c\\ d$`}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"rm   'a b' ": true,
		"rm 'a  b'":   false,
		"rm 'a\tb'":   false,
		`rm  c\ d`:    true,
		"rm c d":      false,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestSuggest_LeadingFlags(t *testing.T) {
	for cmd, want := range map[string]string{
		"git --no-pager log --oneline":               "^git --no-pager log",
		"git -C sub status":                          "^git -C sub status",
		"git -C sub status -sb":                      "^git -C sub status",
		"git -C 'my dir' status -sb":                 "^git -C 'my dir' status",
		"git --git-dir=x -P --work-tree y diff --st": "^git --git-dir=x -P --work-tree y diff",
		"GIT_PAGER=cat git -P log x":                 "^GIT_PAGER=cat git -P log",
		"/usr/bin/git -P log x":                      "^/usr/bin/git -P log",
		"git --no-pager":                             "^git --no-pager$",
		"git -C sub":                                 "^git -C sub$",
		"git --version":                              "^git --version$",
		"git log --oneline":                          "^git log",
		"make -C dir test":                           "^make -C dir test",
		"make -C dir":                                "^make -C dir$",
		"make -j4 all":                               "^make -j4",
		"go -C dir test ./x":                         "^go -C dir test",
		"go test ./x":                                "^go test",
	} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != want {
			t.Errorf("Suggest(%q) = %q, want %q", cmd, got, want)
		}
	}
	wl := Compile(WhitelistFile{Shell: []string{suggestedPattern("shell", shellInput("git --no-pager log"))}}, WhitelistFile{}, "")
	if wl.Allows("shell", shellInput("git --no-pager push --force")) {
		t.Error("the rule of git --no-pager log allows a push")
	}
}
