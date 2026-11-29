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

// Block elements and the number of line breaks they force.
var htmlBlockBreaks = map[string]int{
	"p": 2, "div": 2, "h1": 2, "h2": 2, "h3": 2, "h4": 2, "h5": 2, "h6": 2,
	"section": 2, "article": 2, "header": 2, "main": 2, "blockquote": 2,
	"table": 2, "ul": 2, "ol": 2, "pre": 2, "hr": 2,
	"br": 1, "li": 1, "tr": 1,
}

// htmlToText returns the page title and the visible text of an HTML document.
func htmlToText(r io.Reader) (title, text string, err error) {
	z := html.NewTokenizer(r)
	var out []byte
	bullet := false
	liDepth := 0
	var titleB strings.Builder
	pending := 0
	skipTag, skipDepth := "", 0
	inTitle, preDepth := false, 0

	flush := func() {
		if pending > 0 && len(out) > 0 {
			out = out[:len(bytes.TrimRight(out, " \t"))]
			out = append(out, strings.Repeat("\n", pending)...)
		}
		pending = 0
	}
	// write emits text, preceded by a pending list bullet.
	write := func(s string) {
		flush()
		if bullet {
			out = append(out, "- "...)
			bullet = false
		}
		out = append(out, s...)
	}
	brk := func(n int) {
		if bullet {
			return
		}
		if n > pending {
			pending = n
		}
	}
	atLineStart := func() bool {
		return len(out) == 0 || out[len(out)-1] == '\n'
	}

	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if e := z.Err(); !errors.Is(e, io.EOF) {
				err = e
			}
			break
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			nameB, _ := z.TagName()
			name := string(nameB)
			if skipTag != "" {
				if name == skipTag && tt == html.StartTagToken {
					skipDepth++
				}
				continue
			}
			if htmlSkipTags[name] {
				if tt == html.StartTagToken {
					skipTag, skipDepth = name, 1
				}
				continue
			}
			if name == "title" && tt == html.StartTagToken {
				inTitle = true
				continue
			}
			if n, ok := htmlBlockBreaks[name]; ok {
				if name == "br" {
					pending = min(pending+1, 2)
				} else {
					brk(n)
				}
				if name == "pre" && tt == html.StartTagToken {
					preDepth++
				}
				if name == "li" {
					liDepth++
					bullet = true
				}
			}
		case html.EndTagToken:
			nameB, _ := z.TagName()
			name := string(nameB)
			if skipTag != "" {
				if name == skipTag {
					skipDepth--
					if skipDepth == 0 {
						skipTag = ""
					}
				}
				continue
			}
			if name == "title" {
				inTitle = false
				continue
			}
			if name == "pre" && preDepth > 0 {
				preDepth--
			}
			if n, ok := htmlBlockBreaks[name]; ok && name != "br" {
				if liDepth > 0 {
					n = 1 // keep list items tight
				}
				brk(n)
				if name == "li" && liDepth > 0 {
					liDepth--
				}
				// </li> is optional, so a list end clears any open items.
				if name == "ul" || name == "ol" {
					liDepth = 0
				}
			}
		case html.TextToken:
			if skipTag != "" {
				continue
			}
			s := string(z.Text())
			if inTitle {
				titleB.WriteString(s)
				continue
			}
			if preDepth > 0 {
				write(s)
				continue
			}
			collapsed := collapseSpaces(s)
			if collapsed == "" {
				continue
			}
			if pending > 0 || atLineStart() {
				collapsed = strings.TrimLeft(collapsed, " ")
				if collapsed == "" {
					continue
				}
			}
			write(collapsed)
		}
	}

	title = strings.Join(strings.Fields(titleB.String()), " ")
	text = string(out)
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	text = strings.TrimRight(strings.Trim(text, "\n"), " \t")
	return title, text, err
}

// collapseSpaces replaces each run of whitespace with a single space.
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
