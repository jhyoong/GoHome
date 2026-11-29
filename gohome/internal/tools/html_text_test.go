package tools

import (
	"strings"
	"testing"
	"time"
)

func TestHTMLToText_Basic(t *testing.T) {
	in := `<html><head><title>My Page</title><style>p{}</style></head><body><h1>Head</h1><p>One <b>two</b></p><p>Three</p></body></html>`
	title, text, err := htmlToText(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if title != "My Page" {
		t.Errorf("title = %q", title)
	}
	if want := "Head\n\nOne two\n\nThree"; text != want {
		t.Errorf("text = %q, want %q", text, want)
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

func TestHTMLToText_Whitespace(t *testing.T) {
	_, text, _ := htmlToText(strings.NewReader("<p>a\n   b\t c</p>"))
	if text != "a b c" {
		t.Errorf("text = %q", text)
	}
	_, text, _ = htmlToText(strings.NewReader("a<br><br><br><br>b"))
	if text != "a\n\nb" {
		t.Errorf("br text = %q", text)
	}
}

func TestHTMLToText_Pre(t *testing.T) {
	_, text, _ := htmlToText(strings.NewReader("<pre>  x\n    y</pre>"))
	if text != "  x\n    y" {
		t.Errorf("text = %q", text)
	}
}

func TestHTMLToText_ListItems(t *testing.T) {
	_, text, _ := htmlToText(strings.NewReader("<ul><li>a</li><li>b</li></ul>"))
	if text != "- a\n- b" {
		t.Errorf("text = %q", text)
	}
}

func TestHTMLToText_Entities(t *testing.T) {
	_, text, _ := htmlToText(strings.NewReader("<p>a &amp; b &lt;c&gt;</p>"))
	if text != "a & b <c>" {
		t.Errorf("text = %q", text)
	}
}

func TestHTMLToText_ListItemWithBlock(t *testing.T) {
	for _, in := range []string{
		"<ul><li><div>text</div></li></ul>",
		"<ul><li><p>text</p></li></ul>",
	} {
		_, text, _ := htmlToText(strings.NewReader(in))
		if text != "- text" {
			t.Errorf("%s: text = %q", in, text)
		}
	}
	_, text, _ := htmlToText(strings.NewReader("<ul><li><p>a</p></li><li><div>b</div></li></ul>"))
	if text != "- a\n- b" {
		t.Errorf("two items: text = %q", text)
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

func TestHTMLToText_UnclosedListItemsResetAtListEnd(t *testing.T) {
	_, text, err := htmlToText(strings.NewReader("<ul><li>a<li>b</ul><p>x</p><p>y</p>"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := text, "- a\n- b\n\nx\n\ny"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestHTMLToText_UnclosedListItemsDoNotTightenLaterBlocks(t *testing.T) {
	_, text, err := htmlToText(strings.NewReader("<ul><li>a<li>b</ul><p>x</p>y"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := text, "- a\n- b\n\nx\n\ny"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
