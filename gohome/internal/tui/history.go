package tui

import (
	"slices"
	"strings"
)

type History struct {
	entries []string
	maxSize int
	pos     int
	draft   string
}

func NewHistory(maxSize int) *History {
	return &History{
		maxSize: maxSize,
		pos:     -1,
	}
}

func (h *History) Add(text string) {
	if text == "" {
		return
	}
	h.entries = slices.DeleteFunc(h.entries, func(e string) bool { return e == text })
	h.entries = append(h.entries, text)
	if len(h.entries) > h.maxSize {
		h.entries = h.entries[1:]
	}
	h.pos = -1
}

func (h *History) StartBrowsing(draft string) {
	h.draft = draft
	h.pos = len(h.entries)
}

func (h *History) Browsing() bool {
	return h.pos >= 0
}

func (h *History) Prev() string {
	if len(h.entries) == 0 || h.pos < 0 {
		return h.draft
	}
	if h.pos > 0 {
		h.pos--
	}
	return h.entries[h.pos]
}

func (h *History) Next() string {
	if len(h.entries) == 0 {
		return h.draft
	}
	h.pos++
	if h.pos >= len(h.entries) {
		h.pos = len(h.entries)
		return h.draft
	}
	return h.entries[h.pos]
}

func (h *History) StopBrowsing() {
	recalled := h.Browsing() && h.pos < len(h.entries)
	if recalled && strings.TrimSpace(h.draft) != "" {
		h.Add(h.draft)
	}
	h.pos = -1
}
