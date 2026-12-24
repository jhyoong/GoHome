package tui

import (
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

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

type cluster struct {
	runes int
	width int
	space bool
}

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
