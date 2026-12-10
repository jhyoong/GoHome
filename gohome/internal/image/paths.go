package image

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// FindPaths returns the absolute paths of existing image files named in text,
// in order and without duplicates. Relative paths are resolved against
// baseDir and a leading ~/ against home.
func FindPaths(text, baseDir, home string) []string {
	var out []string
	seen := map[string]bool{}
	for _, tok := range tokenize(text) {
		p := resolve(tok, baseDir, home)
		if p == "" {
			// Retry without sentence punctuation at the end.
			trimmed := strings.TrimLeft(strings.TrimRight(tok, ".,;:!?)]"), "([")
			if trimmed == tok || trimmed == "" {
				continue
			}
			if p = resolve(trimmed, baseDir, home); p == "" {
				continue
			}
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// resolve returns the absolute path when tok names an existing image file,
// otherwise "".
func resolve(tok, baseDir, home string) string {
	if strings.HasPrefix(tok, "file://") {
		u, err := url.Parse(tok)
		if err != nil {
			return ""
		}
		tok = u.Path
		if runtime.GOOS == "windows" {
			tok = strings.TrimPrefix(tok, "/")
		}
	}
	if tok == "~" || strings.HasPrefix(tok, "~/") || strings.HasPrefix(tok, `~\`) {
		tok = filepath.Join(home, tok[1:])
	}
	if !imageExts[strings.ToLower(filepath.Ext(tok))] {
		return ""
	}
	if !filepath.IsAbs(tok) {
		tok = filepath.Join(baseDir, tok)
	}
	tok = filepath.Clean(tok)
	info, err := os.Stat(tok)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return tok
}

// tokenize splits text like a shell: whitespace separates tokens, quotes group
// and a backslash escapes the next character (not on Windows).
func tokenize(text string) []string {
	var toks []string
	var cur strings.Builder
	inTok := false
	var quote rune
	escape := runtime.GOOS != "windows"
	runes := []rune(text)
	flush := func() {
		if inTok {
			toks = append(toks, cur.String())
			cur.Reset()
			inTok = false
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' && escape && i+1 < len(runes) &&
				(runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				cur.WriteRune(runes[i])
			} else {
				cur.WriteRune(r)
			}
		case (r == '\'' || r == '"') && !inTok && closes(runes[i+1:], r):
			quote = r
			inTok = true
		case r == '\\' && escape && i+1 < len(runes):
			i++
			cur.WriteRune(runes[i])
			inTok = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		default:
			cur.WriteRune(r)
			inTok = true
		}
	}
	flush()
	return toks
}

// closes reports whether q appears in rest, so a quote that never closes is
// treated as a plain character.
func closes(rest []rune, q rune) bool {
	for _, r := range rest {
		if r == q {
			return true
		}
	}
	return false
}
