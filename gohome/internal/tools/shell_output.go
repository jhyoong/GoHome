package tools

import (
	"fmt"
	"unicode/utf8"
)

const shellOutputKeep = 32 * 1024

type cappedBuffer struct {
	headMax, tailMax int
	head             []byte
	tail             []byte
	total            int64
}

func newCappedBuffer(headMax, tailMax int) *cappedBuffer {
	return &cappedBuffer{headMax: headMax, tailMax: tailMax}
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	b.total += int64(n)
	if room := b.headMax - len(b.head); room > 0 {
		k := min(room, len(p))
		b.head = append(b.head, p[:k]...)
		p = p[k:]
	}
	if len(p) == 0 {
		return n, nil
	}
	b.tail = append(b.tail, p...)
	if len(b.tail) > 2*b.tailMax {
		b.tail = append(b.tail[:0], b.tail[len(b.tail)-b.tailMax:]...)
	}
	return n, nil
}

func (b *cappedBuffer) String() string {
	if b.total <= int64(b.headMax+b.tailMax) {
		return string(b.head) + string(b.tail)
	}
	head := b.head
	tail := b.tail[len(b.tail)-b.tailMax:]

	for i := 1; i <= utf8.UTFMax-1 && i <= len(head); i++ {
		c := head[len(head)-i]
		if utf8.RuneStart(c) {
			if !utf8.FullRune(head[len(head)-i:]) {
				head = head[:len(head)-i]
			}
			break
		}
	}
	for i := 0; i < utf8.UTFMax-1 && len(tail) > 0 && !utf8.RuneStart(tail[0]); i++ {
		tail = tail[1:]
	}

	omitted := b.total - int64(len(head)) - int64(len(tail))
	return fmt.Sprintf("%s\n[... %d bytes omitted ...]\n%s", head, omitted, tail)
}
