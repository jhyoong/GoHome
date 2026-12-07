package tui

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func loadStreamFixture(tb testing.TB) string {
	tb.Helper()
	b, err := os.ReadFile("testdata/markdown_stream.md")
	if err != nil {
		tb.Fatal(err)
	}
	return string(b)
}

// streamTrickyDocs are small documents where a later line can change how an
// earlier block is parsed, or where a block can join the one before it.
var streamTrickyDocs = []string{
	"a\n***x\n",
	"a\n#x y\n",
	"a\n```x`\n",
	"Foo\n-\nbar\n",
	"Foo\n- b\n",
	"1. a\n\n2. b\n\n10. c\n",
	"1. a\n\n2\n",
	"- a\n\nb\n",
	"- a\n#x\n",
	"- a\n\n  b\n\nc\n",
	"> a\nb\n\n> c\n",
	"<div>\nx\n</div>\n\npara\n",
	"<!-- c\n\nstill -->\nafter\n",
	"    code\n\n    more\nx\n",
	"\tcode\n\n\tmore\nx\n",
	"a | b\n--- | ---\n1 | 2\n",
	"para\n| a | b |\n| - | - |\n| 1 | 2 |\n",
	"```go\n\tx := 1\n``\nmore\n",
	"# h\npara\n\n## h2\n",
}

// checkStreamPrefixes renders every prefix of src, cut at rune boundaries,
// through one mdStream and compares each result with RenderMarkdown.
func checkStreamPrefixes(t *testing.T, src string, width int) {
	t.Helper()
	var s mdStream
	for i := 0; i <= len(src); i++ {
		if i < len(src) && !utf8.RuneStart(src[i]) {
			continue
		}
		got := s.Render(src[:i], width)
		want := RenderMarkdown(src[:i], width)
		if !slices.Equal(got, want) {
			t.Fatalf("width %d, prefix %d %q:\ngot  %q\nwant %q", width, i, src[:i], got, want)
		}
	}
}

func TestMdStreamMatchesFullRender(t *testing.T) {
	src := loadStreamFixture(t)
	for _, w := range []int{40, 80} {
		checkStreamPrefixes(t, src, w)
	}
	for _, doc := range streamTrickyDocs {
		for _, w := range []int{40, 80} {
			checkStreamPrefixes(t, doc, w)
		}
	}
}

// TestMdStreamRandomChunks grows the text by random chunks of 1 to 64 bytes.
// Each cut moves forward to the next rune start, so every prefix is valid
// UTF-8.
func TestMdStreamRandomChunks(t *testing.T) {
	src := loadStreamFixture(t)
	rng := rand.New(rand.NewPCG(1, 2))
	for _, w := range []int{40, 80} {
		var s mdStream
		i := 0
		for i < len(src) {
			i = min(i+1+rng.IntN(64), len(src))
			for i < len(src) && !utf8.RuneStart(src[i]) {
				i++
			}
			got := s.Render(src[:i], w)
			want := RenderMarkdown(src[:i], w)
			if !slices.Equal(got, want) {
				t.Fatalf("width %d, prefix %d:\ngot  %q\nwant %q", w, i, got, want)
			}
		}
	}
}

func TestMdStreamRefDefinition(t *testing.T) {
	docs := []string{
		"[a][x]\n\ntext\n\n[x]: https://example.com\n",
		// A definition inside a container also applies to the whole document.
		"[a][x]\n\ntext\n\n> [x]: https://example.com\n",
		"[a][x]\n\ntext\n\n- [x]: https://example.com\n",
	}
	for _, doc := range docs {
		checkStreamPrefixes(t, doc, 80)
	}
}

func TestMdStreamWidthChangeResets(t *testing.T) {
	src := loadStreamFixture(t)
	var s mdStream
	s.Render(src, 80)
	if got, want := s.Render(src, 40), RenderMarkdown(src, 40); !slices.Equal(got, want) {
		t.Fatalf("after width change:\ngot  %q\nwant %q", got, want)
	}
}

func TestMdStreamTextReplaced(t *testing.T) {
	var s mdStream
	s.Render("a\n\nb\n\nc", 80)
	if got, want := s.Render("x\n\ny", 80), RenderMarkdown("x\n\ny", 80); !slices.Equal(got, want) {
		t.Fatalf("after replace:\ngot  %q\nwant %q", got, want)
	}
}

// TestMdStreamSharedByCopies renders two entry copies whose text diverges
// through the one mdStream they share.
func TestMdStreamSharedByCopies(t *testing.T) {
	s := &mdStream{}
	a := "# Title\n\nfirst paragraph\n\nsecond from a\n"
	b := "# Title\n\nfirst paragraph\n\nother text from b\n\n- item\n"
	for range 3 {
		for _, src := range []string{a, b} {
			if got, want := s.Render(src, 40), RenderMarkdown(src, 40); !slices.Equal(got, want) {
				t.Fatalf("source %q:\ngot  %q\nwant %q", src, got, want)
			}
		}
	}
}

func TestMdStreamBlank(t *testing.T) {
	var s mdStream
	if got := s.Render(" \n\t\n", 80); got != nil {
		t.Fatalf("blank source: got %q, want nil", got)
	}
}

func BenchmarkStreamingRender(b *testing.B) {
	fixture := loadStreamFixture(b)
	src := strings.Repeat(fixture+"\n", 30*1024/len(fixture)+1)[:30*1024]
	start := len(src) - 2048
	b.Run("full", func(b *testing.B) {
		for b.Loop() {
			for i := start; i <= len(src); i += 20 {
				RenderMarkdown(src[:i], 80)
			}
		}
	})
	b.Run("incremental", func(b *testing.B) {
		for b.Loop() {
			var s mdStream
			for i := start; i <= len(src); i += 20 {
				s.Render(src[:i], 80)
			}
		}
	})
}
