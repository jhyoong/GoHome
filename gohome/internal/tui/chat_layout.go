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

	kinds []string // separator kinds (sepKind) the layout was built from
	// from is the first entry recounted by the last revalidation. Only tests
	// read it (a test hook to check how much was recounted).
	from int
}

// layout revalidates and returns the cached line layout for width. It walks
// the entries once to find the first one that changed, then recounts from
// there. A width change rebuilds everything.
func (c *ChatComponent) layout(width int) *chatLayout {
	l := c.lay
	if l != nil && l.width != width && !c.autoScroll && c.pending == nil {
		// Width changed: remember the top entry so it stays on top.
		st := c.ScrollState()
		c.pending = &st
		c.pendingAdj = 0
	}
	if l == nil || l.width != width {
		l = &chatLayout{width: width}
		c.lay = l
	}
	if c.timeline == nil {
		*l = chatLayout{width: width}
		return l
	}
	tl := *c.timeline
	defer c.resolvePending(l)

	from := 0
	for from < len(l.counts) && from < len(tl) {
		e := &tl[from]
		if !e.cacheValid(width) || len(e.cachedLines) != l.counts[from] || sepKind(e) != l.kinds[from] {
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
		if n > 0 && hasOutput && needsSeparator(sepKind(e), last) {
			sep = true
			line++
		}
		l.starts = append(l.starts, line)
		l.counts = append(l.counts, n)
		l.sepBefore = append(l.sepBefore, sep)
		l.kinds = append(l.kinds, sepKind(e))
		line += n
		if n > 0 {
			hasOutput = true
			last = sepKind(e)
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

// chatScroll is a width-independent reading position. When Auto is false the
// top visible line is line Line of entry Entry.
type chatScroll struct {
	Auto        bool
	Entry, Line int
}

// ScrollState returns the current reading position, measured against the most
// recent layout.
func (c *ChatComponent) ScrollState() chatScroll {
	if c.autoScroll {
		return chatScroll{Auto: true}
	}
	if c.pending != nil {
		return *c.pending
	}
	if c.lay == nil {
		return chatScroll{}
	}
	idx, off := c.lay.entryAt(c.scrollTop)
	if idx < 0 {
		return chatScroll{}
	}
	if off >= c.lay.counts[idx] {
		off = c.lay.counts[idx] - 1
	}
	return chatScroll{Entry: idx, Line: off}
}

// scrollGap returns how far the top visible line is below the position that
// ScrollState gives: 1 when it is the blank line after an entry, else 0.
func (c *ChatComponent) scrollGap() int {
	if c.autoScroll || c.pending != nil || c.lay == nil {
		return 0
	}
	return max(c.scrollTop-c.lay.lineOf(c.ScrollState()), 0)
}

// SetScrollState restores a reading position. It takes effect on the next
// Render, at whatever width that render uses.
func (c *ChatComponent) SetScrollState(s chatScroll) {
	c.autoScroll = s.Auto
	if s.Auto {
		c.pending = nil
		return
	}
	c.pending = &s
	c.pendingAdj = 0
	if c.lay != nil && c.timeline != nil {
		c.layout(c.lay.width) // resolves the position now
	}
}

// resolvePending turns a saved position into scrollTop against l.
func (c *ChatComponent) resolvePending(l *chatLayout) {
	if c.pending == nil {
		return
	}
	if !c.autoScroll {
		c.scrollTop = max(l.lineOf(*c.pending)+c.pendingAdj, 0)
	}
	c.pending = nil
	c.pendingAdj = 0
}

// lineOf returns the line for a saved position, clamping Entry to the last
// entry and Line to the entry's last line.
func (l *chatLayout) lineOf(s chatScroll) int {
	i := min(s.Entry, len(l.counts)-1)
	for i >= 0 && l.counts[i] == 0 {
		i--
	}
	if i < 0 {
		return 0
	}
	line := min(s.Line, l.counts[i]-1)
	line = max(line, 0)
	return l.starts[i] + line
}
