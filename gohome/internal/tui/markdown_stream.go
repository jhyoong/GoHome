package tui

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

type mdStream struct {
	width   int
	theme   int
	doneRaw int
	doneSrc string
	done    []string
}

func (s *mdStream) Render(source string, width int) []string {
	if strings.TrimSpace(source) == "" {
		return nil
	}
	if width != s.width || s.theme != themeVersion || !strings.HasPrefix(source, s.doneSrc) {
		s.reset(width)
	}
	tail := source[s.doneRaw:]
	if strings.ContainsAny(tail, "\r\x1b") {
		s.reset(width)
		return RenderMarkdown(source, width)
	}

	src := []byte(expandTabs(tail))
	pc := parser.NewContext()
	doc := mdParser.Parse(text.NewReader(src), parser.WithContext(pc))
	hasLinkDefs := len(pc.References()) > 0
	if hasLinkDefs && s.doneRaw > 0 {
		s.reset(width)
		return RenderMarkdown(source, width)
	}
	var children []ast.Node
	for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
		children = append(children, c)
	}

	if j, start := finishedChildren(children, src); j > 0 && !hasLinkDefs {
		for _, c := range children[:j] {
			renderNode(c, src, width, false, false, &s.done)
		}
		s.doneRaw += rawLineStart(tail, bytes.Count(src[:start], []byte("\n")))
		s.doneSrc = source[:s.doneRaw]
		children = children[j:]
	}

	var rest []string
	for _, c := range children {
		renderNode(c, src, width, false, false, &rest)
	}
	lines := make([]string, 0, len(s.done)+len(rest))
	lines = append(lines, s.done...)
	lines = append(lines, rest...)
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (s *mdStream) reset(width int) {
	s.width = width
	s.theme = themeVersion
	s.doneRaw = 0
	s.doneSrc = ""
	s.done = nil
}

func finishedChildren(children []ast.Node, src []byte) (int, int) {
	j := len(children) - 1
	if j <= 0 {
		return 0, 0
	}
	if !bytes.Contains(src[lineStart(src, children[j].Pos()):], []byte("\n")) {
		j--
	}
	for ; j > 0; j-- {
		cur, prev := children[j].Pos(), children[j-1].Pos()
		if cur >= 0 && prev >= 0 && lineStart(src, cur) > lineStart(src, prev) {
			return j, lineStart(src, cur)
		}
	}
	return 0, 0
}

func lineStart(src []byte, pos int) int {
	if pos < 0 {
		return 0
	}
	return bytes.LastIndexByte(src[:min(pos, len(src))], '\n') + 1
}

func rawLineStart(s string, n int) int {
	off := 0
	for range n {
		off += strings.IndexByte(s[off:], '\n') + 1
	}
	return off
}
