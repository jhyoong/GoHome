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

func TestMdStreamBracketColonStaysIncremental(t *testing.T) {
	docs := map[string]string{
		"fence":    "intro\n\n```python\nif x[0]:\n    pass\n```\n\nafter\n\nend\n",
		"indented": "intro\n\n    if x[0]:\n        pass\n\nafter\n\nend\n",
		"prose":    "intro\n\nsee x[0]: the first one\n\nafter\n\nend\n",
		"in fence": "intro\n\n```\n[x]: https://example.com\n```\n\nafter\n\nend\n",
		"undone":   "intro\n\n[x]: https://example.com is a site\n\nafter\n\nend\n",
	}
	for name, doc := range docs {
		t.Run(name, func(t *testing.T) {
			checkStreamPrefixes(t, doc, 80)
			var s mdStream
			s.Render(doc, 80)
			if want := strings.Index(doc, "after"); s.doneRaw < want {
				t.Errorf("finished part = %d bytes, want at least %d", s.doneRaw, want)
			}
		})
	}
}

func highlightKeysWith(marker string) int {
	highlightMu.Lock()
	defer highlightMu.Unlock()
	n := 0
	for _, k := range highlightKeys {
		if strings.Contains(k, marker) {
			n++
		}
	}
	return n
}

func TestMdStreamGrowingIndentedBlockNotCached(t *testing.T) {
	const marker = "growingIndentedBlock"
	doc := "intro\n\n    " + marker + " := 1\n    b := 2\n"
	var s mdStream
	for i := range len(doc) + 1 {
		s.Render(doc[:i], 80)
	}
	if n := highlightKeysWith(marker); n != 0 {
		t.Errorf("cached versions while the block can grow = %d, want 0", n)
	}
	s.Render(doc+"\nafter\n\nend\n", 80)
	if n := highlightKeysWith(marker); n != 1 {
		t.Errorf("cached versions of the finished block = %d, want 1", n)
	}
}

func BenchmarkStreamingRenderBracketColon(b *testing.B) {
	src := "```python\nif x[0]:\n    pass\n```\n\n" + strings.Repeat("Some text in a paragraph of a long reply.\n\n", 100*1024/43)
	for b.Loop() {
		var s mdStream
		for i := 0; i <= len(src); i += 512 {
			s.Render(src[:i], 80)
		}
	}
}
