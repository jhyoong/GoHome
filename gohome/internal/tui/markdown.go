package tui

import (
	"bytes"
	"fmt"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	chromastyles "github.com/alecthomas/chroma/v2/styles"
	"github.com/jhyoong/GoHome/gohome/internal/lexers"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

const (
	ansiBold      = "\x1b[1m"
	ansiItalic    = "\x1b[3m"
	ansiUnderline = "\x1b[4m"
	ansiDim       = "\x1b[2m"
	ansiReset     = "\x1b[0m"
	ansiCyan      = "\x1b[36m"
)

var mdParser = goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()

func RenderMarkdown(source string, width int) []string {
	if strings.TrimSpace(source) == "" {
		return nil
	}

	src := []byte(expandTabs(source))
	reader := text.NewReader(src)
	doc := mdParser.Parse(reader)

	var lines []string
	renderNode(doc, src, width, false, false, &lines)

	return trimBlankEnd(lines)
}

func trimBlankEnd(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func renderNode(node ast.Node, src []byte, width int, bold, italic bool, out *[]string) {
	switch n := node.(type) {

	case *ast.Heading:
		style := ansiCyan + ansiBold
		if n.Level == 1 {
			style += ansiUnderline
		}
		prefix := ""
		if n.Level >= 3 {
			prefix = strings.Repeat("#", n.Level) + " "
		}
		text := extractInline(n, src, bold, italic)
		text = reapplyAfterReset(text, style)
		*out = append(*out, WrapText(style+prefix+text+ansiReset, width)...)
		*out = append(*out, "")

	case *ast.Paragraph:
		text := extractInline(n, src, bold, italic)
		wrapped := WrapText(text, width)
		*out = append(*out, wrapped...)
		*out = append(*out, "")

	case *ast.FencedCodeBlock:
		renderCode(blockText(n, src), string(n.Language(src)), fenceClosed(n, src), width, out)

	case *ast.CodeBlock:
		renderCode(blockText(n, src), "", !atSourceEnd(n, src), width, out)

	case *ast.HTMLBlock:
		html := blockText(n, src)
		if n.HasClosure() {
			html += string(n.ClosureLine.Value(src))
		}
		*out = append(*out, WrapText(strings.TrimRight(html, "\n"), width)...)
		*out = append(*out, "")

	case *ast.Blockquote:
		var inner []string
		renderChildren(n, src, width-2, bold, italic, &inner)
		for _, l := range inner {
			*out = append(*out, ansiDim+"| "+ansiReset+l)
		}

	case *ast.List:
		renderList(n, src, width, bold, italic, out)

	case *ast.ThematicBreak:
		*out = append(*out, ansiDim+strings.Repeat("─", max(width, 1))+ansiReset)
		*out = append(*out, "")

	default:
		if node.Kind() == east.KindTable {
			renderTable(node, src, width, bold, italic, out)
			break
		}
		renderChildren(node, src, width, bold, italic, out)
	}
}

func renderCode(code, lang string, finished bool, width int, out *[]string) {
	highlight := highlightUncached
	if finished {
		highlight = highlightCode
	}
	*out = append(*out, HardWrapText(strings.TrimRight(highlight(code, lang), "\n"), width)...)
	*out = append(*out, "")
}

func renderChildren(node ast.Node, src []byte, width int, bold, italic bool, out *[]string) {
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		renderNode(child, src, width, bold, italic, out)
	}
}

func renderList(list *ast.List, src []byte, width int, bold, italic bool, out *[]string) {
	itemNum := list.Start
	for child := list.FirstChild(); child != nil; child = child.NextSibling() {
		item, ok := child.(*ast.ListItem)
		if !ok {
			continue
		}

		var prefix string
		if list.IsOrdered() {
			prefix = fmt.Sprintf("%d. ", itemNum)
			itemNum++
		} else {
			prefix = "- "
		}
		innerWidth := max(width-len(prefix), 10)

		var itemLines []string
		for sub := item.FirstChild(); sub != nil; sub = sub.NextSibling() {
			switch sub.(type) {
			case *ast.Paragraph, *ast.TextBlock:
				itemLines = append(itemLines, WrapText(extractInline(sub, src, bold, italic), innerWidth)...)
			default:
				renderNode(sub, src, innerWidth, bold, italic, &itemLines)
			}
		}

		for i, l := range itemLines {
			if i > 0 {
				prefix = strings.Repeat(" ", len(prefix))
			}
			*out = append(*out, prefix+l)
		}
	}
	*out = append(*out, "")
}

func renderTable(node ast.Node, src []byte, width int, bold, italic bool, out *[]string) {
	var rows [][]string
	for row := node.FirstChild(); row != nil; row = row.NextSibling() {
		var cells []string
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			cells = append(cells, extractInline(cell, src, bold, italic))
		}
		rows = append(rows, cells)
	}

	colWidths := make([]int, len(rows[0]))
	for _, row := range rows {
		for c, cell := range row {
			colWidths[c] = max(colWidths[c], VisualWidth(cell))
		}
	}
	fitColumns(colWidths, width)

	border := func(left, mid, right string) {
		var parts []string
		for _, w := range colWidths {
			parts = append(parts, strings.Repeat("─", w+2))
		}
		*out = append(*out, ansiDim+left+strings.Join(parts, mid)+right+ansiReset)
	}
	const sep = ansiDim + "│" + ansiReset

	border("┌", "┬", "┐")
	for i, row := range rows {
		cells := make([][]string, len(row))
		height := 1
		for c, cell := range row {
			cells[c] = []string{cell}
			if VisualWidth(cell) > colWidths[c] {
				cells[c] = WrapText(cell, colWidths[c])
			}
			height = max(height, len(cells[c]))
		}
		for l := range height {
			line := sep
			for c, w := range colWidths {
				cell := ""
				if l < len(cells[c]) {
					cell = cells[c][l]
				}
				cell += strings.Repeat(" ", max(w-VisualWidth(cell), 0))
				if i == 0 {
					cell = ansiBold + cell + ansiReset
				}
				line += " " + cell + " " + sep
			}
			*out = append(*out, line)
		}
		if i == 0 {
			border("├", "┼", "┤")
		}
	}
	border("└", "┴", "┘")
	*out = append(*out, "")
}

func fitColumns(colWidths []int, width int) {
	avail := width - 3*len(colWidths) - 1
	total := 0
	for _, w := range colWidths {
		total += w
	}
	for total > avail {
		widest := 0
		for c, w := range colWidths {
			if w > colWidths[widest] {
				widest = c
			}
		}
		if colWidths[widest] <= 1 {
			return
		}
		colWidths[widest]--
		total--
	}
}

func fenceClosed(n *ast.FencedCodeBlock, src []byte) bool {
	lines := n.Lines()
	if lines.Len() == 0 {
		return false
	}
	rest := src[lines.At(lines.Len()-1).Stop:]
	line, _, _ := bytes.Cut(rest, []byte("\n"))
	fence := strings.TrimSpace(strings.TrimLeft(string(line), " \t>"))
	return len(fence) >= 3 && (strings.Trim(fence, "`") == "" || strings.Trim(fence, "~") == "")
}

func atSourceEnd(n ast.Node, src []byte) bool {
	lines := n.Lines()
	return lines.Len() == 0 || len(bytes.TrimSpace(src[lines.At(lines.Len()-1).Stop:])) == 0
}

func extractInline(node ast.Node, src []byte, bold, italic bool) string {
	var buf strings.Builder
	extractInlineAppend(node, src, bold, italic, &buf)
	return buf.String()
}

func extractInlineAppend(node ast.Node, src []byte, bold, italic bool, buf *strings.Builder) {
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		switch n := child.(type) {
		case *ast.Text:
			seg := n.Segment
			raw := string(seg.Value(src))
			if n.SoftLineBreak() {
				raw += " "
			} else if n.HardLineBreak() {
				raw += "\n"
			}
			applyInlineStyle(raw, bold, italic, buf)

		case *ast.CodeSpan:
			var code strings.Builder
			for cc := n.FirstChild(); cc != nil; cc = cc.NextSibling() {
				if t, ok := cc.(*ast.Text); ok {
					code.Write(t.Segment.Value(src))
				}
			}
			buf.WriteString(tlTheme.InlineCode.Render(code.String()))

		case *ast.Emphasis:
			if n.Level == 2 {
				buf.WriteString(ansiBold)
				extractInlineAppend(n, src, true, italic, buf)
			} else {
				buf.WriteString(ansiItalic)
				extractInlineAppend(n, src, bold, true, buf)
			}
			buf.WriteString(ansiReset)

		case *ast.Link:
			url := string(n.Destination)
			buf.WriteString("\x1b]8;;" + url + "\x1b\\")
			buf.WriteString(ansiCyan)
			extractInlineAppend(n, src, bold, italic, buf)
			buf.WriteString(ansiReset)
			buf.WriteString("\x1b]8;;\x1b\\")

		case *ast.AutoLink:
			url := string(n.URL(src))
			buf.WriteString("\x1b]8;;" + url + "\x1b\\")
			buf.WriteString(ansiCyan)
			applyInlineStyle(url, bold, italic, buf)
			buf.WriteString(ansiReset)
			buf.WriteString("\x1b]8;;\x1b\\")

		case *ast.RawHTML:
			for i := 0; i < n.Segments.Len(); i++ {
				seg := n.Segments.At(i)
				raw := strings.ReplaceAll(string(seg.Value(src)), "\n", " ")
				applyInlineStyle(raw, bold, italic, buf)
			}

		case *ast.String:
			applyInlineStyle(string(n.Value), bold, italic, buf)

		default:
			extractInlineAppend(child, src, bold, italic, buf)
		}
	}
}

func applyInlineStyle(text string, bold, italic bool, buf *strings.Builder) {
	if bold {
		buf.WriteString(ansiBold)
	}
	if italic {
		buf.WriteString(ansiItalic)
	}
	buf.WriteString(text)
	if bold || italic {
		buf.WriteString(ansiReset)
	}
}

const highlightCacheMax = 256

var (
	highlightStyle     = chromastyles.Get("monokai")
	highlightFormatter = formatters.Get("terminal256")

	highlightMu    sync.Mutex
	highlightCache = make(map[string]string)
	highlightKeys  []string
)

func highlightCode(code, lang string) string {
	key := lang + "\x00" + code
	highlightMu.Lock()
	cached, ok := highlightCache[key]
	highlightMu.Unlock()
	if ok {
		return cached
	}

	out := highlightUncached(code, lang)

	highlightMu.Lock()
	if _, ok := highlightCache[key]; !ok {
		if len(highlightKeys) >= highlightCacheMax {
			delete(highlightCache, highlightKeys[0])
			highlightKeys = highlightKeys[1:]
		}
		highlightKeys = append(highlightKeys, key)
	}
	highlightCache[key] = out
	highlightMu.Unlock()
	return out
}

func highlightUncached(code, lang string) string {
	var lexer chroma.Lexer
	if lang != "" {
		lexer = lexers.Get(lang)
	}
	if lexer == nil {
		lexer = lexers.Fallback
	}
	var stuck bool
	lexer = chroma.Coalesce(stuckGuard{Lexer: lexer, stuck: &stuck})

	iterator, err := lexer.Tokenise(nil, code)
	if err != nil {
		return code
	}

	var buf bytes.Buffer
	if err := highlightFormatter.Format(&buf, highlightStyle, iterator); err != nil || stuck {
		return code
	}
	return buf.String()
}

const maxEmptyTokens = 100

type stuckGuard struct {
	chroma.Lexer
	stuck *bool
}

func (g stuckGuard) Tokenise(opts *chroma.TokeniseOptions, text string) (chroma.Iterator, error) {
	it, err := g.Lexer.Tokenise(opts, text)
	if err != nil {
		return nil, err
	}
	empty := 0
	return func() chroma.Token {
		for {
			tok := it()
			if tok == chroma.EOF || tok.Value != "" {
				empty = 0
				return tok
			}
			if empty++; empty > maxEmptyTokens {
				*g.stuck = true
				return chroma.EOF
			}
		}
	}, nil
}

func blockText(n ast.Node, src []byte) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		line := lines.At(i)
		b.Write(line.Value(src))
	}
	return b.String()
}
