package tui

import (
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// prevGrapheme returns the rune offset of the start of the last grapheme
// cluster that starts before col. It returns 0 when col is 0.
func prevGrapheme(line string, col int) int {
	prev, pos := 0, 0
	rest := line
	for rest != "" && pos < col {
		cluster, r, _, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
		prev = pos
		pos += utf8.RuneCountInString(cluster)
		rest = r
	}
	return prev
}

// nextGrapheme returns the rune offset of the end of the grapheme cluster
// that contains col. It returns the line's rune count when col is at or
// past the end.
func nextGrapheme(line string, col int) int {
	pos := 0
	rest := line
	for rest != "" {
		cluster, r, _, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
		pos += utf8.RuneCountInString(cluster)
		if pos > col {
			return pos
		}
		rest = r
	}
	return pos
}

// cluster is one grapheme cluster with its rune count and terminal width.
type cluster struct {
	runes int
	width int
	space bool // the cluster is a single space
}

// graphemeClusters splits line into grapheme clusters.
func graphemeClusters(line string) []cluster {
	var out []cluster
	rest := line
	for rest != "" {
		c, r, w, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
		out = append(out, cluster{runes: utf8.RuneCountInString(c), width: w, space: c == " "})
		rest = r
	}
	return out
}
