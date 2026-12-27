package tools

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"golang.org/x/net/html"
)

var htmlSkipTags = map[string]bool{
	"script": true, "style": true, "noscript": true, "svg": true,
	"template": true, "iframe": true, "nav": true, "footer": true,
}

var htmlBlockBreaks = map[string]int{
	"p": 2, "div": 2, "h1": 2, "h2": 2, "h3": 2, "h4": 2, "h5": 2, "h6": 2,
	"section": 2, "article": 2, "header": 2, "main": 2, "blockquote": 2,
	"table": 2, "ul": 2, "ol": 2, "pre": 2, "hr": 2,
	"br": 1, "li": 1, "tr": 1,
}

type pageWriter struct {
	out, title        []byte
	pending           int
	bullet, inTitle   bool
	liDepth, preDepth int
	skipTag           string
	skipDepth         int
}

func htmlToText(r io.Reader) (title, text string, err error) {
	z := html.NewTokenizer(r)
	var w pageWriter
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			if e := z.Err(); !errors.Is(e, io.EOF) {
				err = e
			}
			return strings.Join(strings.Fields(string(w.title)), " "), w.text(), err
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			w.startTag(string(name), tt == html.StartTagToken)
		case html.EndTagToken:
			name, _ := z.TagName()
			w.endTag(string(name))
		case html.TextToken:
			w.addText(string(z.Text()))
		}
	}
}

func (w *pageWriter) startTag(name string, hasEnd bool) {
	breaks := htmlBlockBreaks[name]
	switch {
	case w.skipTag != "":
		if name == w.skipTag && hasEnd {
			w.skipDepth++
		}
	case htmlSkipTags[name]:
		if hasEnd {
			w.skipTag, w.skipDepth = name, 1
		}
	case name == "title" && hasEnd:
		w.inTitle = true
	case name == "br":
		w.pending = min(w.pending+1, 2)
	case name == "li":
		w.lineBreak(breaks)
		w.liDepth++
		w.bullet = true
	default:
		w.lineBreak(breaks)
		if name == "pre" && hasEnd {
			w.preDepth++
		}
	}
}

func (w *pageWriter) endTag(name string) {
	if w.skipTag != "" {
		if name == w.skipTag {
			w.skipDepth--
		}
		if w.skipDepth == 0 {
			w.skipTag = ""
		}
		return
	}
	breaks := htmlBlockBreaks[name]
	if w.liDepth > 0 {
		breaks = min(breaks, 1)
	}
	switch name {
	case "title":
		w.inTitle = false
	case "br":
		return
	case "pre":
		w.preDepth = max(w.preDepth-1, 0)
	case "li":
		w.liDepth = max(w.liDepth-1, 0)
	case "ul", "ol":
		w.liDepth = 0
	}
	w.lineBreak(breaks)
}

func (w *pageWriter) addText(s string) {
	switch {
	case w.skipTag != "":
		return
	case w.inTitle:
		w.title = append(w.title, s...)
		return
	case w.preDepth == 0:
		s = collapseSpaces(s)
		if w.pending > 0 || len(w.out) == 0 || w.out[len(w.out)-1] == '\n' {
			s = strings.TrimLeft(s, " ")
		}
		if s == "" {
			return
		}
	}
	if w.pending > 0 && len(w.out) > 0 {
		w.out = append(bytes.TrimRight(w.out, " \t"), strings.Repeat("\n", w.pending)...)
	}
	w.pending = 0
	if w.bullet {
		w.out = append(w.out, "- "...)
		w.bullet = false
	}
	w.out = append(w.out, s...)
}

func (w *pageWriter) lineBreak(n int) {
	if !w.bullet {
		w.pending = max(w.pending, n)
	}
}

func (w *pageWriter) text() string {
	text := string(w.out)
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return strings.TrimRight(strings.Trim(text, "\n"), " \t")
}

func collapseSpaces(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\f':
			if !space {
				b.WriteByte(' ')
			}
			space = true
		default:
			b.WriteRune(r)
			space = false
		}
	}
	return b.String()
}
