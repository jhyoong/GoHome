package tui

import (
	"strings"
	"testing"
)

func linkOpenAtEnd(line string) bool {
	var s sgrState
	s.applyAll(line)
	return s.link != ""
}

const testLink = "\x1b]8;;https://example.com/a\x1b\\"

func TestWrapTextClosesLinkAtEveryLineEnd(t *testing.T) {
	text := "see " + testLink + ansiCyan + "alpha beta gamma delta epsilon zeta" + ansiReset + osc8Close + " done"
	lines := WrapText(text, 12)
	if len(lines) < 3 {
		t.Fatalf("want a wrapped link, got %q", lines)
	}
	inLink := 0
	for i, l := range lines {
		if linkOpenAtEnd(l) {
			t.Errorf("line %d ends with a link open: %q", i, l)
		}
		if strings.Contains(l, "https://example.com/a") {
			inLink++
		}
	}
	if inLink < 3 {
		t.Errorf("link not reopened on continuation lines: %q", lines)
	}
}

func TestWrapTextLinkAcrossNewline(t *testing.T) {
	lines := WrapText(testLink+"one\ntwo"+osc8Close, 20)
	for i, l := range lines {
		if linkOpenAtEnd(l) {
			t.Errorf("line %d ends with a link open: %q", i, l)
		}
	}
	if !strings.Contains(lines[1], "https://example.com/a") {
		t.Errorf("second line lost the link: %q", lines[1])
	}
}

func TestHardWrapTextClosesLinkAtEveryLineEnd(t *testing.T) {
	lines := HardWrapText(testLink+"abcdefghijklmnopqrstuvwxyz\nsecond"+osc8Close, 10)
	if len(lines) < 4 {
		t.Fatalf("want several lines, got %q", lines)
	}
	for i, l := range lines {
		if linkOpenAtEnd(l) {
			t.Errorf("line %d ends with a link open: %q", i, l)
		}
	}
}

func TestTruncateTextClosesOpenLink(t *testing.T) {
	got := TruncateText("ab "+testLink+ansiCyan+"link text that is long"+ansiReset+osc8Close, 10)
	if linkOpenAtEnd(got) {
		t.Errorf("truncated line ends with a link open: %q", got)
	}
	if !strings.HasSuffix(got, osc8Close) {
		t.Errorf("want link close at the end, got %q", got)
	}
	whole := "ab " + testLink + "x" + osc8Close
	if got := TruncateText(whole, 10); got != whole {
		t.Errorf("fitting text changed: %q", got)
	}
}

func TestChatViewportCutKeepsLinksClosed(t *testing.T) {
	md := "Intro [a long link text that wraps over several lines](https://example.com/x) outro."
	tl := []TimelineEntry{{Kind: KindAssistant, Text: md}}
	full := (&ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 100, cursor: -1}).Render(24)
	if len(full) < 3 {
		t.Fatalf("want a wrapped entry, got %q", full)
	}
	for h := 1; h < len(full); h++ {
		for top := 0; top+h <= len(full); top++ {
			c := &ChatComponent{timeline: &tl, maxHeight: h, cursor: -1, scrollTop: top}
			for i, l := range c.Render(24) {
				if linkOpenAtEnd(l) {
					t.Fatalf("height %d top %d line %d ends with a link open: %q", h, top, i, l)
				}
			}
		}
	}
}

func TestHardWrapTextResetsAtEveryLineEnd(t *testing.T) {
	for _, s := range []string{"\x1b[31mabc", "\x1b[31mabcdefgh", "\x1b[31mab\ncd"} {
		for i, line := range HardWrapText(s, 5) {
			var st sgrState
			st.applyAll(line)
			if st.active() {
				t.Errorf("HardWrapText(%q) line %d = %q ends with the colour on", s, i, line)
			}
		}
	}
}

func TestMarkdownLinkInTableAndListIsClosed(t *testing.T) {
	const link = "[a long link text that has to wrap](https://example.com/page)"
	for name, md := range map[string]string{
		"table": "| a | b |\n|---|---|\n| " + link + " | x |\n",
		"list":  "- " + link + "\n",
	} {
		lines := RenderMarkdown(md, 24)
		if !strings.Contains(strings.Join(lines, "\n"), "https://example.com/page") {
			t.Errorf("%s: no link in %q", name, lines)
		}
		for i, line := range lines {
			if linkOpenAtEnd(line) {
				t.Errorf("%s: line %d = %q ends with the link open", name, i, line)
			}
			if w := VisualWidth(line); w > 24 {
				t.Errorf("%s: line %d is %d columns wide", name, i, w)
			}
		}
	}
}

func TestLinkWithStyledWordsWraps(t *testing.T) {
	lines := RenderMarkdown("[one **two** three `four` five six seven](https://e.com/x) end", 14)
	for i, l := range lines {
		if linkOpenAtEnd(l) {
			t.Errorf("line %d ends with the link open: %q", i, l)
		}
	}
	for _, word := range []string{"one", "three", "seven"} {
		if l := rowWith(strings.Join(lines, "\n"), word); !strings.Contains(l, "https://e.com/x") {
			t.Errorf("the line of %q lost the link: %q", word, l)
		}
	}
}
