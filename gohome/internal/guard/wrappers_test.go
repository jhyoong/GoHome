package guard

import (
	"regexp"
	"strings"
	"testing"
)

var wrapperForms = map[string][]string{
	"env":     {"env -i", "env -u HOME", "env --unset HOME", "env -C /tmp A=1", "env A=1 B=2", "env --"},
	"xargs":   {"xargs -0", "xargs -n 1", "xargs -I {}", "xargs -I{}", "xargs -0I {}", "xargs -P4 -n1", "xargs -d , -r", "xargs --max-args 1", "xargs -L 1", "xargs -E eof", "xargs -n $N", "xargs -rn $N", "xargs --max-procs $(nproc)", `xargs -P "$N" -r`},
	"nice":    {"nice -n 5", "nice -n -5", "nice -5", "nice --adjustment=5", "nice --adjustment 5", "nice -n $N", `nice -n "5"`, "nice -n '5'", `nice -n "$N"`, "nice -n $((5+5))", "nice -n ${N:-5}"},
	"timeout": {"timeout 5", "timeout 5s", "timeout .5", "timeout 1.5m", "timeout -k 1 5", "timeout -k 1m 5m", "timeout -s KILL 5", "timeout --signal KILL 5", "timeout --signal=KILL --kill-after=2 5", "timeout --foreground 5", "timeout $T", `timeout "5"`, "timeout '5s'", `timeout "$T"`, "timeout ${T}s", "timeout -k $K $T"},
	"exec":    {"exec -a name", "exec -c"},
	"command": {"command -p", "command --", "command -p --"},
	"time":    {"time -p", "time -f %e", "time -o out"},
	"stdbuf":  {"stdbuf -oL", "stdbuf -o L", "stdbuf -i0 -o0 -e0", "stdbuf --output=L", "stdbuf --output L"},
	"ionice":  {"ionice -c 3", "ionice -c2 -n7", "ionice -c idle", "ionice --class idle"},
	"setsid":  {"setsid -w"},
	"chrt":    {"chrt 10", "chrt -f 10", "chrt --rr 10", "chrt -f $P"},
	"taskset": {"taskset 0x3", "taskset 3", "taskset ff", "taskset -a f0,ffffffff", "taskset -c 0-3", "taskset -c 0,2", "taskset --cpu-list 0-3,6", "taskset $M", `taskset "$M"`},
	"strace":  {"strace -f", "strace -f -e trace=open", "strace -e open", "strace -fo out", "strace --output out", "strace -s 100 -o out"},
	"unshare": {"unshare -r", "unshare -rm --mount-proc", "unshare -w /tmp", "unshare --wd /tmp -n", "unshare -S 0"},
	"doas":    {"doas -n", "doas -u root"},
	"sudo":    {"sudo -n", "sudo -u root", "sudo -nu root", "sudo --user root", "sudo -p ''", "sudo -S -p '' -k", "sudo -E A=1", "sudo -g wheel", "sudo -T 5", "sudo --", "sudo --login-class staff", "sudo --auth-type x"},
}

func allWrapperForms() []string {
	var forms []string
	for _, name := range sortedKeys(wrappers) {
		forms = append(append(forms, name), wrapperForms[name]...)
	}
	return append(forms, "/usr/bin/nice -n 5", `\timeout 5`, "sudo -n /usr/bin/env -i", `sudo -n \sudo`, "nice -n 5 timeout -k 1 5", "env A=1 nice stdbuf -oL", "A=1 timeout 5", "time nice")
}

func TestWrappersInDenylistAndSudoCheck(t *testing.T) {
	dl := defaultDenylist(t)
	for _, w := range allWrapperForms() {
		for _, before := range []string{"", "ls; ", "ls | ", "if ", "  ", "\t", "\n \n\t"} {
			for _, target := range []string{"rm -rf /", "/bin/rm -rf ~", "mkfs /dev/x"} {
				cmd := before + w + " " + target
				if ok, _ := dl.Denies("shell", shellInput(cmd)); !ok {
					t.Errorf("Denies(%q) = false", cmd)
				}
			}
			if cmd := before + w + " sudo ls"; !isSudoCommand(cmd) {
				t.Errorf("isSudoCommand(%q) = false", cmd)
			}
		}
	}
}

func TestKeywordsInDenylistAndSudoCheck(t *testing.T) {
	dl := defaultDenylist(t)
	for _, kw := range sortedKeys(keywords) {
		for _, cmd := range []string{kw + " ", "ls; " + kw + " ", kw + " ! ", kw + " timeout 5 ", kw + " A=1 "} {
			if ok, _ := dl.Denies("shell", shellInput(cmd+"rm -rf /; x")); !ok {
				t.Errorf("Denies(%q) = false", cmd+"rm -rf /; x")
			}
			if !isSudoCommand(cmd + "sudo ls; x") {
				t.Errorf("isSudoCommand(%q) = false", cmd+"sudo ls; x")
			}
		}
	}
}

func lastWordIsFlag(w string) bool {
	words := strings.Fields(w)
	return strings.HasPrefix(words[len(words)-1], "-")
}

func TestUnknownWordAfterWrapperFlagIsDenied(t *testing.T) {
	dl := defaultDenylist(t)
	for _, w := range []string{"sudo -n strace", "env -i unshare", "nice -5 caffeinate", "xargs -0 parallel", "sudo -n echo"} {
		for _, target := range []string{"rm -rf /", "mkfs.ext4 x"} {
			if ok, _ := dl.Denies("shell", shellInput(w+" "+target)); !ok {
				t.Errorf("Denies(%q) = false", w+" "+target)
			}
		}
	}
}

func TestLeadingWhiteSpace(t *testing.T) {
	dl := defaultDenylist(t)
	for _, space := range []string{" ", "   ", "\t", " \t ", "\n", "\n  ", " \n\t"} {
		for _, target := range []string{"rm -rf /", "mkfs.ext4 x"} {
			if ok, _ := dl.Denies("shell", shellInput(space+target)); !ok {
				t.Errorf("Denies(%q) = false", space+target)
			}
		}
		if !isSudoCommand(space + "sudo ls") {
			t.Errorf("isSudoCommand(%q) = false", space+"sudo ls")
		}
	}
	for _, cmd := range []string{" echo rm -rf /", " ls; echo mkfs"} {
		if ok, _ := dl.Denies("shell", shellInput(cmd)); ok {
			t.Errorf("Denies(%q) = true", cmd)
		}
	}
}

func TestWrapperNearMisses(t *testing.T) {
	dl := defaultDenylist(t)
	for _, w := range allWrapperForms() {
		cmds := []string{
			w + " echo %s", w + " grep -r %s", "echo " + w + " %s", "man " + w + " %s", "git log " + w + " %s", "echo 'a' " + w + " %s",
		}
		for _, form := range cmds {
			takesNextWord := strings.HasPrefix(form, w) && lastWordIsFlag(w)
			deny := strings.Replace(form, "%s", "rm -rf /", 1)
			if ok, _ := dl.Denies("shell", shellInput(deny)); ok && !takesNextWord {
				t.Errorf("Denies(%q) = true", deny)
			}
			if strings.Contains(w, "sudo") {
				continue
			}
			if cmd := strings.Replace(form, "%s", "sudo ls", 1); isSudoCommand(cmd) {
				t.Errorf("isSudoCommand(%q) = true", cmd)
			}
		}
	}
	for _, name := range sortedKeys(wrappers) {
		for _, cmd := range []string{"cat " + name, "grep " + name + " x", "ls " + name + " /", "rm -rf " + name, name + "x rm -rf /", "x" + name + " rm -rf /", "./my-" + name + " rm -rf /", "rm -rf ./" + name} {
			if ok, _ := dl.Denies("shell", shellInput(cmd)); ok {
				t.Errorf("Denies(%q) = true", cmd)
			}
		}
		if name == "sudo" {
			continue
		}
		for _, cmd := range []string{"cat " + name + " sudo", "grep " + name + " sudo", name + "x sudo ls", "x" + name + " sudo ls", name + " grep sudo /etc/group", name + " ls sudo"} {
			if isSudoCommand(cmd) {
				t.Errorf("isSudoCommand(%q) = true", cmd)
			}
		}
	}
	for _, cmd := range []string{"command -v sudo", "command -V sudo", "xargs -0 grep sudo", "time -p grep sudo f", "timeout -k 1 5 grep sudo f", "env | grep sudo", "redo sudo", "iffy sudo", "then-x sudo"} {
		if isSudoCommand(cmd) {
			t.Errorf("isSudoCommand(%q) = true", cmd)
		}
	}
	for _, cmd := range []string{"iffy rm -rf /", "echo if rm -rf /", "timeout 5 ls /", "if test -d /; then rm -r x; fi"} {
		if ok, _ := dl.Denies("shell", shellInput(cmd)); ok {
			t.Errorf("Denies(%q) = true", cmd)
		}
	}
}

func TestWrappersInRules(t *testing.T) {
	for _, w := range allWrapperForms() {
		if _, _, err := ValidatePattern(regexp.QuoteMeta(w)); err == nil {
			t.Errorf("ValidatePattern(%q): want error", w)
		}
		if _, _, err := ValidatePattern(regexp.QuoteMeta(w) + " bash"); err == nil {
			t.Errorf("ValidatePattern(%q): want error", w+" bash")
		}
		for _, bad := range []string{"find . -delete", "git -c a.b=c log"} {
			if !neverMatches(w + " " + bad) {
				t.Errorf("neverMatches(%q) = false", w+" "+bad)
			}
		}
	}
	for _, kw := range sortedKeys(keywords) {
		for _, cmd := range []string{kw + " bash x.sh", kw + " ls", "time " + kw + " ls"} {
			if !neverMatches(cmd) {
				t.Errorf("neverMatches(%q) = false", cmd)
			}
			if got := suggestedPattern("shell", shellInput(cmd)); got != "" {
				t.Errorf("Suggest(%q) = %q, want none", cmd, got)
			}
		}
	}
	for _, cmd := range []string{"./do x", "scripts/if x", "echo do", "echo !"} {
		if neverMatches(cmd) {
			t.Errorf("neverMatches(%q) = true", cmd)
		}
	}
}

func TestEvalInQuotesIsDenied(t *testing.T) {
	dl := defaultDenylist(t)
	for _, cmd := range []string{
		`eval "rm -rf /"`, `eval 'rm -rf /'`, `eval "rm -rf ~"; ls`, `eval " rm -rf /"`, `eval -- "rm -rf /"`, `eval $'rm -rf /'`,
		`eval "mkfs.ext4 /dev/x"`, `ls; eval 'sudo -n rm -rf /'`, `if eval "rm -rf /"; then x; fi`, `sudo eval "rm -rf /"`,
		`eval "if rm -rf /; then x; fi"`, `eval "/bin/rm -rf /"`,
	} {
		if ok, _ := dl.Denies("shell", shellInput(cmd)); !ok {
			t.Errorf("Denies(%q) = false", cmd)
		}
	}
	for _, cmd := range []string{`eval "echo rm -rf /"`, `echo eval "rm -rf /"`, `eval "rm -rf /tmp/x"`, `git commit -m "eval 'rm -rf /'"`, `eval "$(ssh-agent)"`} {
		if ok, _ := dl.Denies("shell", shellInput(cmd)); ok {
			t.Errorf("Denies(%q) = true", cmd)
		}
	}
}

func TestLookingForAProgramIsNotDenied(t *testing.T) {
	dl := defaultDenylist(t)
	for _, cmd := range []string{"command -v mkfs", "if command -v mkfs; then x; fi", "command -v mkfs.ext4 >/dev/null", "command -V mkfs", "command -pv mkfs"} {
		if ok, _ := dl.Denies("shell", shellInput(cmd)); ok {
			t.Errorf("Denies(%q) = true", cmd)
		}
	}
}

func TestHexMaskIsOnlyTheFirstArgumentOfTaskset(t *testing.T) {
	for rule, ok := range map[string]bool{
		"^taskset ff bash":           false,
		"^taskset -a ff bash":        false,
		"^taskset ff":                false,
		"^taskset ff go test":        true,
		"^taskset -c 0 dd status=no": true,
		"^nice ff bash":              true,
	} {
		if _, _, err := ValidatePattern(rule); (err == nil) != ok {
			t.Errorf("ValidatePattern(%q) = %v, want accepted %v", rule, err, ok)
		}
	}
	if !neverMatches("taskset ff find . -delete") {
		t.Error("find after a hex mask is not checked")
	}
}
