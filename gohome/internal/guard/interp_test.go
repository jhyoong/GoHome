package guard

import (
	"context"
	"strings"
	"testing"
)

func TestValidatePatternRefused(t *testing.T) {
	for _, p := range []string{"^bash", "bash", "^bash ", "^python", "^python3?", "^env", "^(?:ba|z)sh", "^b.sh", "^.*",
		"^/bin/bash", "^/usr/bin/env", `^\\bash`, `^"bash"`, "^BASH", "^Bash", "^PowerShell", `^python3\.12`, `^python\.exe`, `^bash\.exe`, `^cmd\.exe`, "^python3.12",
		"^bash -lc", "^bash --login -c", "^sh -x", "^python -u", "^bash -l", "^nice -n 5", "^timeout 5", "^/bin/bash -c",
		"^bash -euc", "^bash -ic", "^sh -exc", "^python -Bc", "^bash -o pipefail -c", "^bash -O extglob -c", "^python -I -c",
		"^pwsh -NoProfile -Command", "^powershell -nop -c", "^perl -ne", "^ruby -ne", "^cmd /c", "^cmd /C",
		"^timeout [0-9]+", `^timeout \d+`, "^timeout 5s?", "^(timeout) 5", "^nice -n [0-9]+", "^nice -n +5", "^env [A-Z]+=1", "^xargs -n ?1",
		"^env sh", "^busybox sh", "^exec sh", "^timeout 5 sh", "^nohup python", "^env python3", "^xargs perl", "^nice node",
		"^timeout -s KILL", "^env -u HOME", "^env -C /tmp", "^xargs -I {}", "^eval echo", "^time bash", "^sudo bash",
		"^(git|go) test", "^python3?", "^g.*", "^python3.12 -m pytest", "^python -m t.*", "^python -m py.*", "^bash scripts/.*", "^bash s.*", "^bash /.*", `^bash scripts/\S+`, "^timeout 5 s.*", "^timeout 5 go.*", "^bash -c", "^python -c", "^node -e", "^perl -e", "^pwsh -Command", "^pwsh -command", "^powershell -EncodedCommand"} {
		if _, _, err := ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q): want error", p)
		}
	}
}

func TestValidatePatternPartialWordNamesAllMatches(t *testing.T) {
	first := ""
	for range 50 {
		_, _, err := ValidatePattern(`^p\S`)
		if err == nil {
			t.Fatal("want error")
		}
		if first == "" {
			first = err.Error()
		}
		if err.Error() != first {
			t.Fatalf("message changed between runs:\n%s\n%s", first, err.Error())
		}
	}
	want := "perl, php, powershell, pwsh, python, python3"
	if !strings.Contains(first, want) {
		t.Errorf("message %q does not name %q", first, want)
	}
}

func TestValidatePatternWarns(t *testing.T) {
	for _, p := range []string{"^python -m pytest", "^bash scripts/build.sh", "^timeout 5 go test", "^env FOO=1 go test", "^node scripts/x.js", "^time go test"} {
		_, w, err := ValidatePattern(p)
		if err != nil || w == "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want warning, nil", p, w, err)
		}
	}
}

func TestValidatePatternPlain(t *testing.T) {
	for _, p := range []string{"^git status", "^ls", "^go test", "^npm run build", "^make", "^cat", "^git", "^find", "^grep -r", "^sleep 5", "^envsubst", "^nodemon", "^printenv", "^ls.*", "^gi.*"} {
		_, w, err := ValidatePattern(p)
		if err != nil || w != "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want empty, nil", p, w, err)
		}
	}
}

func TestCompileSkipsRefused(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^bash", "^git status"}}, WhitelistFile{}, "")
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
	wl := Compile(WhitelistFile{}, WhitelistFile{}, "")
	if err := wl.AddProject("shell", "^bash"); err == nil {
		t.Error("want error")
	}
}

func TestAllowsMatchTimeChecks(t *testing.T) {
	withGOOS(t, "linux")
	wl := Compile(WhitelistFile{Shell: []string{"^find", "^git", "^/usr/bin/find", `^\\git`}}, WhitelistFile{}, "")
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
		"git --exec-path=/tmp/x log": false,
		"git --exec-path log":        false,
		"git log --output=out":       false,
		"git log --output out":       false,
		"git diff --output=out":      false,
		"find . -okdir x":            false,
		"find . -fprint0 o":          false,
		"find . -fprintf o x":        false,
		"find . -fls o":              false,
		"find . '-exec' rm {} +":     false,
		`find . "-delete"`:           false,
		`find . \-delete`:            false,
		"find . -de''lete":           false,
		"git '-c' core.pager=x log":  false,
		`git "-c" x log`:             false,
		`git \-c x log`:              false,
		"/usr/bin/find . -delete":    false,
		`\git -c x log`:              false,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestAllowsParenOnWindows(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^echo"}}, WhitelistFile{}, "")
	withGOOS(t, "windows")
	if wl.Allows("shell", shellInput("echo (Remove-Item x)")) {
		t.Error("paren should block on windows")
	}
	withGOOS(t, "linux")
	if !wl.Allows("shell", shellInput("echo (Remove-Item x)")) {
		t.Error("paren should be allowed on linux")
	}
}

func TestValidatePatternKeepsWordBoundary(t *testing.T) {
	if _, _, err := ValidatePattern(`^\bash`); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

var boundedEscapes = []string{
	"^bash scripts/.{0,500}", "^bash s.{0,300}", `^bash scripts/\S{1,64}`, "^bash scripts/(build.sh|.{0,200})",
	"^bash s(?:.{0,30}){0,30}", "^bash scripts/.{0,1000}", "^bash scripts/" + strings.Repeat(".", 19),
	"^bash scripts/" + strings.Repeat(".?", 20), "^bash scripts/.?", "^bash scripts/x...", `^bash scripts/[a-z]?`,
	"^timeout 5 s.{0,100}", "^timeout 5 g...", "^python manage.py .*", "^sudo apt.*",
}

func TestValidatePatternRefusesBoundedEscapes(t *testing.T) {
	for _, p := range boundedEscapes {
		if _, _, err := ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q): want error", p)
		}
	}
}

func TestValidatePatternPartialWordRules(t *testing.T) {
	warn := []string{"^bash scripts/build.sh", "^python -m pytest", `^bash scripts/build\.sh .*`, "^bash scripts/b.ild.sh", "^timeout 5 go test"}
	for _, p := range warn {
		if _, w, err := ValidatePattern(p); err != nil || w == "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want warning, nil", p, w, err)
		}
	}
	plain := []string{"^git status", "^go test", "^ls", "^npm run build", "^make", "^go test.*", "^git .*", "^ls.*"}
	for _, p := range plain {
		if _, w, err := ValidatePattern(p); err != nil || w != "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want empty, nil", p, w, err)
		}
	}
}

func TestCheckBoundedEscapeNotWhitelisted(t *testing.T) {
	const pat = "^bash scripts/.{0,500}"
	wl := whitelistWith(t, nil, []string{pat})
	w := wl.Warnings()
	if len(w) != 1 || !strings.Contains(w[0], pat) || !strings.Contains(w[0], "skipped") {
		t.Errorf("Warnings = %v; want one skipped entry for %q", w, pat)
	}
	fe := &fakeFrontend{response: ApprovalDecision{Outcome: Deny}}
	g := NewGuard(wl, fe, nil)
	dec, err := g.Check(context.Background(), "s", "shell", shellInput("bash scripts/../../tmp/evil.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if dec.Allow || dec.Reason == "whitelisted" {
		t.Errorf("Check = %+v; want not whitelisted", dec)
	}
	if !fe.called {
		t.Error("want the user to be asked")
	}
}

func TestValidatePatternAssignments(t *testing.T) {
	refused := []string{"^FOO=1", "^FOO=1 ", "^FOO=1 BAR=2", `^PYTHONPATH=\. python`, "^FOO=1 bash", "^FOO=.*", "^FOO=1 BAR=.*",
		"^FOO=1 b.*", "^FOO=1 sh -c", `^env -i sh -c '\$@' x`, "^env -i sh -c '$@' x", "^env -0 sh -c", "^env --ignore-environment sh -c", "^env --null sh -c",
		"^bash '-c'", `^bash "-c"`, "^FOO='a b' bash", "^FOO='a b' bash -c", "^FOO='a.*"}
	for _, p := range refused {
		if _, _, err := ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q): want error", p)
		}
	}
	warn := []string{`^PYTHONPATH=\. python script\.py`, `^FOO=1 bash run\.sh`, `^PYTHONPATH=\. python -m pytest`, "^FOO=1 env BAR=2 go test"}
	for _, p := range warn {
		if _, w, err := ValidatePattern(p); err != nil || w == "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want warning, nil", p, w, err)
		}
	}
	plain := []string{"^GOFLAGS=-x go test", "^FOO=1 git status", "^FOO='a b' go test"}
	for _, p := range plain {
		if _, w, err := ValidatePattern(p); err != nil || w != "" {
			t.Errorf("ValidatePattern(%q) = %q, %v; want empty, nil", p, w, err)
		}
	}
}

func TestAssignmentRulesDoNotWhitelistCode(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{`^PYTHONPATH=\. python`, "^FOO=1 bash", "^FOO=1"}}, WhitelistFile{}, "")
	for _, cmd := range []string{"PYTHONPATH=. python -c 'import os'", "FOO=1 bash -c 'id'", "FOO=1 rm -rf x"} {
		if wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("Allows(%q) = true, want false", cmd)
		}
	}
}

func TestAllowsMatchTimeChecksAfterWrappers(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^nice -n 5 find", "^timeout 60 git", "^GIT_PAGER=cat git", "^env FOO=1 find", "^GIT_PAGER='a b' git", "^xargs -0 find"}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"nice -n 5 find . -exec rm {} +":      false,
		"nice -n 5 find . -name x":            true,
		"timeout 60 git -c core.pager=id log": false,
		"timeout 60 git log":                  true,
		"GIT_PAGER=cat git -c alias.x=!id x":  false,
		"GIT_PAGER=cat git log":               true,
		"env FOO=1 find . -delete":            false,
		"env FOO=1 find . -name x":            true,
		"GIT_PAGER='a b' git -c x log":        false,
		"xargs -0 find . -delete":             false,
		"env FOO=1 find . $'-delete'":         false,
		`timeout 60 git $"-c" x log`:          false,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestValidatePatternMoreInterpreters(t *testing.T) {
	for _, p := range []string{"^osascript -e", "^osascript", "^Rscript -e", "^rscript -e", "^julia -e", "^tclsh", "^wish", "^env julia"} {
		if _, _, err := ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q): want error", p)
		}
	}
	if _, w, err := ValidatePattern(`^Rscript analysis\.R`); err != nil || w == "" {
		t.Errorf("Rscript script: got %q, %v; want warning, nil", w, err)
	}
}

func TestAllowsLeadingAssignmentNeedsNamedRule(t *testing.T) {
	for _, tc := range []struct {
		rule, cmd string
		want      bool
	}{
		{"^ls.*", "ls=1 bash -c 'id'", false},
		{"^ls.*", "FOO=1 ls", false},
		{"^ls", "ls -la", true},
		{"^GIT_PAGER=cat git", "GIT_PAGER=cat git log", true},
		{`^PYTHONPATH=\. python script\.py$`, "PYTHONPATH=. python script.py", true},
		{"^GIT_PAGER=cat git", "FOO=1 GIT_PAGER=cat git log", false},
	} {
		wl := Compile(WhitelistFile{Shell: []string{tc.rule}}, WhitelistFile{}, "")
		if got := wl.Allows("shell", shellInput(tc.cmd)); got != tc.want {
			t.Errorf("rule %q: Allows(%q) = %v, want %v", tc.rule, tc.cmd, got, tc.want)
		}
	}
}

func TestAllowsRefusesAnsiCQuotesAndOpenQuotes(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^find", "^git", "^echo"}}, WhitelistFile{}, "")
	for _, cmd := range []string{
		`find . $'\'' -delete`, `find sub $'\'' -exec bash -c id {} +`, `find . $'-\x64elete'`,
		`find . $'\055delete'`, `git $'\'' -c x log`, `echo 'unterminated`, `echo $'hi'`,
	} {
		if wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("Allows(%q) = true, want false", cmd)
		}
	}
	if !wl.Allows("shell", shellInput(`echo 'a b' "c"`)) {
		t.Error("balanced quotes should still be allowed")
	}
}

func TestOtherAssignmentSpellings(t *testing.T) {
	for _, p := range []string{"^FOO+=1 bash", `^FOO\+=1 bash`, `^ls\[0\]=1 bash`, `^ls\[0\]\+=1 bash -c`, `^FOO\+=1`} {
		if _, _, err := ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q): want error", p)
		}
	}
	for cmd, want := range map[string]string{
		"FOO+=1 bash run.sh": `^FOO\+=1 bash run\.sh$`,
		"ls[0]=1 bash x":     `^ls\[0\]=1 bash x$`,
		"FOO+=1 go test ./x": `^FOO\+=1 go test`,
	} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != want && got != "" {
			t.Errorf("Suggest(%q) = %q, want %q or empty", cmd, got, want)
		}
	}
	wl := Compile(WhitelistFile{Shell: []string{"^ls.*", `^FOO\+=1 go test`}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"ls+=1 bash -c 'id'":    false,
		"ls[0]=1 bash -c 'id'":  false,
		"ls[0]+=1 bash -c 'id'": false,
		"FOO+=1 go test ./x":    true,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestUnquotedBracesAndBrackets(t *testing.T) {
	withGOOS(t, "linux")
	wl := Compile(WhitelistFile{Shell: []string{"^ls.*", "^find", "^git", "^echo"}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"ls[0 ]=1 bash -c id":            false,
		"ls[ 0]=1 bash -c id":            false,
		"find . -{delete,true}":          false,
		"git {-c,core.pager=id} log":     false,
		"find . -delet[e]":               false,
		"git log --format='{%H}'":        true,
		`echo "[x]"`:                     true,
		`echo \[x\]`:                     true,
		"git log --format=\"{%H} [%s]\"": true,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
	for _, p := range []string{`^ls\[0 \]=1 bash`, `^ls\[ 0\]=1 bash`, "^FO[O]=1 bash"} {
		if _, _, err := ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q): want error", p)
		}
	}
	for _, cmd := range []string{"ls[0 ]=1 bash x", "find . -{delete,true}", "git {-c,core.pager=id} log", "ls [ab]"} {
		if got := suggestedPattern("shell", shellInput(cmd)); got != "" {
			t.Errorf("Suggest(%q) = %q, want empty", cmd, got)
		}
	}
	if got := suggestedPattern("shell", shellInput("git log --format='{%H}'")); got != "^git log" {
		t.Errorf("quoted brace suggestion = %q, want ^git log", got)
	}
}

func TestUnquotedGlobsRefused(t *testing.T) {
	withGOOS(t, "linux")
	wl := Compile(WhitelistFile{Shell: []string{"^find ", "^echo"}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"find . -delet?":                            false,
		"find . -del*":                              false,
		"find . -name *.go":                         false,
		"find . -name '*.go'":                       true,
		`find . -name "*.go"`:                       true,
		`find . -name \*.go`:                        true,
		`echo "a?" '*' \?`:                          true,
		`echo "a\"" *`:                              false,
		`echo "a\"*"`:                               true,
		`find "${X#'"'}." -del* "${X#'"'}-print"`:   false,
		`find "${X#'"'}." -delete "${X#'"'}-print"`: false,
		`echo "${HOME}"`:                            false,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
	if got := suggestedPattern("shell", shellInput("find . -del*")); got != "" {
		t.Errorf("Suggest for a glob = %q, want empty", got)
	}
}

func TestValidatePattern_PartlyKnownNamesSorted(t *testing.T) {
	want := `"^n\\w* x" would let nice, node, nohup run any code`
	for range 20 {
		_, _, err := ValidatePattern(`^n\w* x`)
		if err == nil || err.Error() != want {
			t.Fatalf("got %v, want %s", err, want)
		}
	}
}

func TestAllowsGitWriteAndRunFlags(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^git"}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"git format-patch -o out HEAD~1":             false,
		"git format-patch -oout HEAD~1":              false,
		"git format-patch -ko out HEAD~1":            false,
		"git format-patch --output-directory=o HEAD": false,
		"git format-patch --output-directory o HEAD": false,
		"git format-patch --output-dir=o HEAD":       false,
		"git format-patch --stdout HEAD~1":           true,
		"git archive -o x.tar HEAD":                  false,
		"git archive HEAD":                           true,
		"git ls-files -o":                            true,
		"git clone --upload-pack=/tmp/x a b":         false,
		"git clone --upload-pack /tmp/x a b":         false,
		"git clone -u /tmp/x a b":                    false,
		"git clone a b":                              true,
		"git push -u origin main":                    true,
		"git push --receive-pack=/tmp/x o m":         false,
		"git push --exec=/tmp/x o m":                 false,
		"git rebase --exec 'rm x' main":              false,
		"git rebase -x 'rm x' main":                  false,
		"git rebase main":                            true,
		"git clean -n -x":                            true,
		"git diff --ext-diff":                        false,
		"git diff --no-ext-diff":                     true,
		"git show --textconv HEAD:x":                 false,
		"git diff --textc":                           false,
		"git diff --text":                            true,
		"git diff -Oorder":                           false,
		"git grep -O x":                              false,
		"git grep -nOless x":                         false,
		"git grep --open-files-in-pager=less x":      false,
		"git grep -n x":                              true,
		"git -p log":                                 false,
		"git --paginate log":                         false,
		"git -C sub -p log":                          false,
		"git log -p":                                 true,
		"git --no-pager log -p":                      true,
		"git log --outp=x":                           false,
		"git clone -c core.x=y a b":                  false,
		"git clone -ccore.x=y a b":                   false,
		"git clone -qc core.x=y a b":                 false,
		"git clone --config core.x=y a b":            false,
		"git clone --config=core.x=y a b":            false,
		"git clone --conf core.x=y a b":              false,
		"git -C sub clone -c core.x=y a":             false,
		"git clone --template=/tmp/t a b":            false,
		"git clone --template /tmp/t a b":            false,
		"git clone --templ=/tmp/t a b":               false,
		"git init --template=/tmp/t":                 false,
		"git init --template /tmp/t":                 false,
		"git -C x init --bare --template=t":          false,
		"git init --bare x":                          true,
		"git commit --template=msg":                  true,
		"git clone --depth 1 -b main a b":            true,
		"git commit -c HEAD":                         true,
		"git switch -c topic":                        true,
		"git branch --contains HEAD":                 true,
		"git diff --color --cached":                  true,
		"git log --oneline --all -- a":               true,
		"git show --pretty=format:%H --stat":         true,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestAllowsGitFlagsBeforeSubcommand(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^git"}}, WhitelistFile{}, "")
	for flag := range gitGlobalFlags {
		if cmd := "git " + flag + " log"; !wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("Allows(%q) = false", cmd)
		}
		if cmd := "git " + flag + " -c a.b=c log"; wl.Allows("shell", shellInput(cmd)) {
			t.Errorf("Allows(%q) = true", cmd)
		}
	}
	for flag := range gitGlobalValueFlags {
		for _, given := range []string{flag + " x", flag + "=x"} {
			if flag == "-C" && strings.Contains(given, "=") {
				continue
			}
			if cmd := "git " + given + " log"; !wl.Allows("shell", shellInput(cmd)) {
				t.Errorf("Allows(%q) = false", cmd)
			}
			for _, bad := range []string{"format-patch -o d", "clone -c a.b=c u", "-p log", "-c a.b=c log"} {
				if cmd := "git " + given + " " + bad; wl.Allows("shell", shellInput(cmd)) {
					t.Errorf("Allows(%q) = true", cmd)
				}
			}
		}
	}
	for cmd, want := range map[string]bool{
		"git":                                 true,
		"git --version":                       true,
		"git --no-pager -C a --git-dir=b log": true,
		"git --new-flag log":                  false,
		"git --new-flag x format-patch -o d":  false,
		"git --new-flag=x log":                false,
		"git --no-pager=x log":                false,
		"git -Cdir log":                       false,
		"git -- log":                          false,
		"git -Pp log":                         false,
		"timeout 5 git --new-flag log":        false,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestAllowsGitSubcommandsThatRunAProgram(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^git"}}, WhitelistFile{}, "")
	for cmd, want := range map[string]bool{
		"git bisect run make":                             false,
		"git -C sub bisect run make":                      false,
		"git bisect 'run' make":                           false,
		"git bisect view git log":                         false,
		"git bisect visualize":                            false,
		"git bisect start HEAD v1":                        true,
		"git bisect good":                                 true,
		"git submodule foreach 'rm x'":                    false,
		"git submodule --quiet foreach --recursive ls":    false,
		"git submodule update --init":                     true,
		"git submodule status":                            true,
		"git difftool -x rm HEAD":                         false,
		"git difftool --extcmd=rm HEAD":                   false,
		"git difftool HEAD":                               false,
		"git mergetool":                                   false,
		"git filter-branch --tree-filter 'rm x' HEAD":     false,
		"git filter-repo --name-callback x":               false,
		"git send-email --to-cmd=x a.patch":               false,
		"git merge-index git-merge-one-file -a":           false,
		"git remote-ext x 'sh -c id'":                     false,
		"git svn fetch --authors-prog=x":                  false,
		"git svn info":                                    true,
		"git daemon --access-hook=x":                      false,
		"git config alias.x '!id'":                        false,
		"git config --global core.pager x":                false,
		"git config --add core.pager x":                   false,
		"git config set core.pager x":                     false,
		"git config --edit":                               false,
		"git config edit":                                 false,
		"git config --unset core.pager":                   false,
		"git config --comment --get alias.x '!id'":        false,
		"git config alias.x '!id' -- --get":               false,
		"git config --file list alias.x '!id'":            false,
		"git config --file=x alias.x '!id'":               false,
		"git config --new-flag --get a.b":                 false,
		"git config":                                      true,
		"git config user.name":                            true,
		"git config --global user.name":                   true,
		"git config --get user.name":                      true,
		"git config --get-regexp '^alias'":                true,
		"git config -l --show-origin":                     true,
		"git config --global --list":                      true,
		"git config list":                                 true,
		"git config get --all user.name":                  true,
		"git config -f .gitmodules --get submodule.x.url": true,
		"git config --file=.gitmodules --list":            true,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestAllowsPowerShellQuoting(t *testing.T) {
	wl := Compile(WhitelistFile{Shell: []string{"^find", "^git", "^cat", `^C:\\Git\\bin\\git\.exe`}}, WhitelistFile{}, "")
	withGOOS(t, "windows")
	for cmd, want := range map[string]bool{
		`find "a\" -del* "b\"`:                false,
		`find "a\" -delete "b\"`:              false,
		`find a\ -delete`:                     false,
		`find "a b\" "x -delete y\" "c"`:      false,
		`find 'a" -delete "b'`:                false,
		`find "a"" -delete ""b"`:              false,
		"find \u201c-delete\u201d":            false,
		"find \u2018-delete\u2019":            false,
		"find \u2013delete":                   false,
		`find . --% \" -delete \"`:            false,
		`find . -del\*`:                       false,
		`C:\Git\bin\git.exe -c alias.x=!id x`: false,
		`C:\Git\bin\git.exe log`:              true,
		`cat C:\src\a.txt 'C:\my dir\b.txt'`:  true,
		`git log --format="%H %s" -- src\a`:   true,
		`git commit -m "it's done"`:           true,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
	if _, _, err := ValidatePattern(`^C:\\msys\\bash\.exe -c`); err == nil {
		t.Error("a Windows path hides the interpreter")
	}
	withGOOS(t, "linux")
	for cmd, want := range map[string]bool{
		`find a\ -delete`:          true,
		`find . 'a"b' "c\"d"`:      true,
		`cat "a""b" --%`:           true,
		"cat \u201cx\u201d \u2013": true,
	} {
		if got := wl.Allows("shell", shellInput(cmd)); got != want {
			t.Errorf("linux: Allows(%q) = %v, want %v", cmd, got, want)
		}
	}
}
