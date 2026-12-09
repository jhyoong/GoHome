package tools

import (
	"strings"
	"testing"
	"time"
)

func TestHTMLToText(t *testing.T) {
	tests := []struct {
		name, in, wantTitle, want string
	}{
		{"basic", `<html><head><title>My Page</title><style>p{}</style></head><body><h1>Head</h1><p>One <b>two</b></p><p>Three</p></body></html>`, "My Page", "Head\n\nOne two\n\nThree"},
		{"whitespace", "<p>a\n   b\t c</p>", "", "a b c"},
		{"br run", "a<br><br><br><br>b", "", "a\n\nb"},
		{"pre", "<pre>  x\n    y</pre>", "", "  x\n    y"},
		{"list items", "<ul><li>a</li><li>b</li></ul>", "", "- a\n- b"},
		{"entities", "<p>a &amp; b &lt;c&gt;</p>", "", "a & b <c>"},
		{"list item with div", "<ul><li><div>text</div></li></ul>", "", "- text"},
		{"list item with p", "<ul><li><p>text</p></li></ul>", "", "- text"},
		{"two list items with blocks", "<ul><li><p>a</p></li><li><div>b</div></li></ul>", "", "- a\n- b"},
		{"unclosed list items reset at list end", "<ul><li>a<li>b</ul><p>x</p><p>y</p>", "", "- a\n- b\n\nx\n\ny"},
		{"unclosed list items do not tighten later blocks", "<ul><li>a<li>b</ul><p>x</p>y", "", "- a\n- b\n\nx\n\ny"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			title, text, err := htmlToText(strings.NewReader(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			if title != tt.wantTitle {
				t.Errorf("title = %q, want %q", title, tt.wantTitle)
			}
			if text != tt.want {
				t.Errorf("text = %q, want %q", text, tt.want)
			}
		})
	}
}

func TestHTMLToText_DropsHiddenElements(t *testing.T) {
	for _, tag := range []string{"script", "style", "noscript", "svg", "template", "iframe", "nav", "footer"} {
		in := "<body><p>keep</p><" + tag + "><div>SECRET <span>x</span></div></" + tag + "><p>after</p></body>"
		_, text, err := htmlToText(strings.NewReader(in))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "SECRET") {
			t.Errorf("%s content leaked: %q", tag, text)
		}
		if text != "keep\n\nafter" {
			t.Errorf("%s: text = %q", tag, text)
		}
	}
}

func TestHTMLToText_ManyBlocks(t *testing.T) {
	const n = 20000
	in := "<body>" + strings.Repeat("<p>x <b>y</b> </p>", n) + "</body>"
	start := time.Now()
	_, text, err := htmlToText(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v", d)
	}
	want := strings.TrimSuffix(strings.Repeat("x y\n\n", n), "\n\n")
	if text != want {
		t.Errorf("unexpected output (len %d, want %d)", len(text), len(want))
	}
}
