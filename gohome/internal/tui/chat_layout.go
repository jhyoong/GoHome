package tui

import "sort"

// chatLayout is the cached line layout of a timeline at one width.
// starts[i] is the first line of entry i, after its separator.
type chatLayout struct {
	width     int
	starts    []int
	counts    []int
	sepBefore []bool
	total     int

	kinds []string // entry kinds the layout was built from
	from  int      // first entry recounted by the last revalidation
}

// layout revalidates and returns the cached line layout for width. It walks
// the entries once to find the first one that changed, then recounts from
// there. A width change rebuilds everything.
func (c *ChatComponent) layout(width int) *chatLayout {
	l := c.lay
	if l == nil || l.width != width {
		l = &chatLayout{width: width}
		c.lay = l
	}
	if c.timeline == nil {
		*l = chatLayout{width: width}
		return l
	}
	tl := *c.timeline

	from := 0
	for from < len(l.counts) && from < len(tl) {
		e := &tl[from]
		if !e.cacheValid(width) || len(e.cachedLines) != l.counts[from] || e.Kind != l.kinds[from] {
			break
		}
		from++
	}
	if from == len(tl) && len(l.counts) == len(tl) {
		l.from = len(tl)
		return l
	}
	l.from = from

	l.starts = l.starts[:from]
	l.counts = l.counts[:from]
	l.sepBefore = l.sepBefore[:from]
	l.kinds = l.kinds[:from]

	// Recover the running state at the start of the recount.
	line := 0
	hasOutput := false
	last := ""
	for i := from - 1; i >= 0; i-- {
		if l.counts[i] > 0 {
			line = l.starts[i] + l.counts[i]
			hasOutput = true
			last = l.kinds[i]
			break
		}
	}

	for i := from; i < len(tl); i++ {
		e := &tl[i]
		n := c.entryLineCount(e, width)
		sep := false
		if n > 0 && hasOutput && needsSeparator(e.Kind, last) {
			sep = true
			line++
		}
		l.starts = append(l.starts, line)
		l.counts = append(l.counts, n)
		l.sepBefore = append(l.sepBefore, sep)
		l.kinds = append(l.kinds, e.Kind)
		line += n
		if n > 0 {
			hasOutput = true
			last = e.Kind
		}
	}
	l.total = line
	return l
}

// entryAt returns the entry that holds the given line and the line's offset
// inside it. A separator line maps to the end of the entry before it. Lines
// past the end map to the last visible entry. Entries with no lines are
// skipped. It returns -1, 0 for an empty layout.
func (l *chatLayout) entryAt(line int) (idx, offset int) {
	i := sort.Search(len(l.starts), func(i int) bool { return l.starts[i] > line }) - 1
	for i >= 0 && l.counts[i] == 0 {
		i--
	}
	if i < 0 {
		for i = 0; i < len(l.counts) && l.counts[i] == 0; i++ {
		}
		if i == len(l.counts) {
			return -1, 0
		}
		return i, 0
	}
	return i, line - l.starts[i]
}
