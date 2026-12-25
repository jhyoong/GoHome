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
