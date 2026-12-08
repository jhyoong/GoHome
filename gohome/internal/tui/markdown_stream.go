package tui

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// mdStream renders markdown that only grows, such as a streaming reply. A
// top-level block is finished when a later block starts on a later line and
// that line is complete (see finishedChildren). Finished blocks keep their
// lines and only the text from the first unfinished block on is parsed again.
type mdStream struct {
	width   int
	doneRaw int      // byte offset in the raw source where the unfinished tail starts
	doneSrc string   // source[:doneRaw], to check that the text only grew
	done    []string // lines of the finished blocks, trailing blank lines kept
}

// Render returns the same lines as RenderMarkdown(source, width). It reuses
// the lines of finished blocks from the last call when source starts with
// the text of those blocks and width is the same.
func (s *mdStream) Render(source string, width int) []string {
	if strings.TrimSpace(source) == "" {
		return nil
	}
	if width != s.width || !strings.HasPrefix(source, s.doneSrc) {
		s.reset(width)
	}
	tail := source[s.doneRaw:]
	if streamNeedsFullRender(tail) {
		s.reset(width)
		return RenderMarkdown(source, width)
	}

	// The tail starts at a line start, so its tabs expand to the same
	// columns as they do in the whole source.
	src := []byte(expandTabs(tail, 4))
	doc := mdParser.Parse(text.NewReader(src))
	var children []ast.Node
	for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
		children = append(children, c)
	}

	if j, start := finishedChildren(children, src); j > 0 {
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
	s.doneRaw = 0
	s.doneSrc = ""
	s.done = nil
}

// streamNeedsFullRender reports whether the new text needs a parse of the
// whole source. Text already finished never holds these, because it was
// checked here while it was still in the tail.
//   - "]:" may be a link reference definition, which applies to the whole
//     document, also from inside a blockquote or list item.
//   - expandTabs does not reset its column after "\r\n", and an OSC escape
//     can span lines, so a tail may not expand as the whole source does.
func streamNeedsFullRender(tail string) bool {
	return strings.Contains(tail, "]:") || strings.ContainsAny(tail, "\r\x1b")
}

// finishedChildren returns how many top-level children are finished, and the
// offset in src of the line where the first unfinished child starts.
//
// A child is finished when a later child starts on a later line and that
// line is complete. While the later child's first line still grows, it can
// turn back into part of the earlier block: "a\n#" is a paragraph and an
// empty heading, but "a\n#x" is one paragraph, and "1. a\n\n2" becomes one
// list with "2.". Once that line is complete, later text cannot reopen the
// earlier block.
func finishedChildren(children []ast.Node, src []byte) (int, int) {
	j := len(children) - 1
	if j <= 0 {
		return 0, 0
	}
	if !bytes.Contains(src[lineStart(src, children[j].Pos()):], []byte("\n")) {
		j--
	}
	// The cut must fall between two blocks that start on different lines.
	// A table made from a paragraph can report the paragraph's position.
	for ; j > 0; j-- {
		cur, prev := children[j].Pos(), children[j-1].Pos()
		if cur >= 0 && prev >= 0 && lineStart(src, cur) > lineStart(src, prev) {
			return j, lineStart(src, cur)
		}
	}
	return 0, 0
}

// lineStart returns the offset of the start of the line that holds pos.
func lineStart(src []byte, pos int) int {
	if pos < 0 {
		return 0
	}
	return bytes.LastIndexByte(src[:min(pos, len(src))], '\n') + 1
}

// rawLineStart returns the offset in s where line n (counted from 0) starts.
func rawLineStart(s string, n int) int {
	off := 0
	for range n {
		off += strings.IndexByte(s[off:], '\n') + 1
	}
	return off
}
