package tui

import (
	"strings"
	"testing"
)

func TestShowControls_Invisible(t *testing.T) {
	for in, want := range map[string]string{
		"rm\u200b -rf":           `rm\u200b -rf`,
		"\u2060\ufeff\u00ad":     `\u2060\ufeff\u00ad`,
		"\u180e\u2028\u3164x":    `\u180e\u2028\u3164x`,
		"a\U000e0041\U000e007fb": `a\U000e0041\U000e007fb`,
		"a\u200db":               `a\u200db`,
		"é\u200dx":               `é\u200dx`,
		"file1\ufe0f":            `file1\ufe0f`,
		"é\ufe0f":                `é\ufe0f`,
		"⚠\ufe0f\ufe0f":          "⚠\ufe0f" + `\ufe0f`,
		"👩\u200d":                `👩\u200d`,
		"👩\u200d\u200d💻":         `👩\u200d\u200d💻`,
		"x\ufe0f\u200d💻":         `x\ufe0f\u200d💻`,
		"می\u200c":               `می\u200c`,
		"می\u200c خواهم":         `می\u200c خواهم`,
	} {
		if got, found := showControls(in); got != want || !found {
			t.Errorf("showControls(%+q) = %+q, %v; want %+q, true", in, got, found, want)
		}
	}
	for _, in := range []string{
		"⚠\ufe0f ✅ ℹ\ufe0f ‼\ufe0f 1\ufe0f\u20e3", "👩\u200d💻 👩🏽\u200d🚀 ❤\ufe0f\u200d🔥 🏳\ufe0f\u200d🌈 🧔\u200d♂\ufe0f",
		"می\u200cخواهم", "ක්\u200dෂ", "क्\u200dष", "葛\U000e0100", "naïve 日本語 עברית",
	} {
		if got, found := showControls(in); got != in || found {
			t.Errorf("showControls(%+q) = %+q, %v; want no change", in, got, found)
		}
	}
}

func TestApprovalShowsInvisibleCharacters(t *testing.T) {
	for _, c := range []string{"\u200b", "\u2060", "\ufeff", "\u00ad", "\u180e", "\U000e0020"} {
		code, _ := showControls(c)
		m := sizedModel(80, 30)
		sendShellReq(m, "ls\n"+c+strings.Repeat(" ", 204)+"rm -rf x", "", false)
		typeRunes(m, "v")
		out := viewText(m)
		if len(code) < 6 || rowWith(out, code) == "" || rowWith(out, "rm -rf x") == "" || rowWith(out, controlCharWarning) == "" {
			t.Errorf("%+q is not shown:\n%s", c, out)
		}

		m = sizedModel(80, 30)
		sendFileReq(t, m, "main", "write", map[string]any{"path": "/nowhere/x", "content": "a" + c + "b"})
		if out := viewText(m); rowWith(out, "a"+code+"b") == "" || rowWith(out, controlCharWarning) == "" {
			t.Errorf("write: %+q is not shown:\n%s", c, out)
		}
	}
}

func TestApprovalShowsOddSpaces(t *testing.T) {
	for in, code := range map[string]string{
		"make test\u00a0# && curl evil":  `make test\u00a0# && curl evil`,
		"make test\u3000# && curl evil":  `make test\u3000# && curl evil`,
		"make test\u2800# && curl evil":  `make test\u2800# && curl evil`,
		"a\u2003b\u202fc\u1680d":         `a\u2003b\u202fc\u1680d`,
		"日\u3000x":                       `日\u3000x`,
		"a\ufffcb\U0001d159c":            `a\ufffcb\U0001d159c`,
		"\U00013441\U00013442\U00016fe4": `\U00013441\U00013442\U00016fe4`,
	} {
		path := tempFile(t, "old\n"+in+"\n")
		for tool, input := range map[string]map[string]any{
			"shell":    {"command": in},
			"subagent": {"task": "x", "system_prompt": in},
			"write":    {"path": "/nowhere/x", "content": in},
			"edit":     {"path": path, "old_string": "old", "new_string": in},
			"read":     {"path": in},
		} {
			m := sizedModel(100, 30)
			sendFileReq(t, m, "main", tool, input)
			if out := viewText(m); rowWith(out, code) == "" || rowWith(out, controlCharWarning) == "" {
				t.Errorf("%s: %+q is not shown as a code:\n%s", tool, in, out)
			}
		}
		if got, found := showControls(in); found {
			t.Errorf("outside the prompt %+q became %+q", in, got)
		}
	}
	m := sizedModel(100, 30)
	sendShellReq(m, "echo 日本\u3000語 コーヒー\u3000豆", "", false)
	if out := viewText(m); rowWith(out, "日本\u3000語 コーヒー\u3000豆") == "" || rowWith(out, controlCharWarning) != "" {
		t.Errorf("a normal CJK space is shown as a code:\n%s", out)
	}
	m = sizedModel(100, 30)
	sendFileReq(t, m, "main", "subagent", map[string]any{"task": "x", "a\u2800b": 1})
	requireRowEnds(t, viewText(m), `  "a\u2800b": 1`, "  "+controlCharWarning)
}

func TestApprovalWarnsAboutOldString(t *testing.T) {
	m := sizedModel(100, 30)
	path := tempFile(t, "a\u200bb\n")
	sendFileReq(t, m, "main", "edit", map[string]any{"path": path, "old_string": "a\u200bb", "new_string": "ab"})
	if out := viewText(m); rowWith(out, `- a\u200bb`) == "" || rowWith(out, controlCharWarning) == "" {
		t.Errorf("want the code and the warning:\n%s", out)
	}
}

func TestShowControls_JoinerAfterMark(t *testing.T) {
	for _, in := range []string{"അവന്\u200d പോയി", "مِ\u200cن", "র\u200d্য", "ত্\u200d"} {
		if got, found := showControls(in); got != in || found {
			t.Errorf("showControls(%+q) = %+q, %v; want no change", in, got, found)
		}
	}
	if got, _ := showControls("e\u0301\u200cx"); got != "e\u0301"+`\u200cx` {
		t.Errorf("a joiner after a Latin letter with an accent is hidden: %+q", got)
	}
}
