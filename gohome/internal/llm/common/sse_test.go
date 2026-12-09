package common

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func collect(in string) []SSEFrame {
	return slices.Collect(SSEFrames(strings.NewReader(in)))
}

func TestSSEFrames_LineEndings(t *testing.T) {
	want := []SSEFrame{{Event: "a", Data: "1"}, {Event: "b", Data: "2"}}
	for name, in := range map[string]string{
		"LF":    "event: a\ndata: 1\n\nevent: b\ndata: 2\n\n",
		"CRLF":  "event: a\r\ndata: 1\r\n\r\nevent: b\r\ndata: 2\r\n\r\n",
		"CR":    "event: a\rdata: 1\r\revent: b\rdata: 2\r\r",
		"mixed": "event: a\r\ndata: 1\n\revent: b\ndata: 2\r\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := collect(in)
			if len(got) != len(want) {
				t.Fatalf("got %d frames, want %d: %+v", len(got), len(want), got)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("frame %d: got %+v, want %+v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestSSEFrames_MultiLineData(t *testing.T) {
	got := collect("data: line1\ndata: line2\n\n")
	if len(got) != 1 || got[0].Data != "line1\nline2" {
		t.Fatalf("got %+v", got)
	}
}

func TestSSEFrames_CommentsAndTrailingEvent(t *testing.T) {
	got := collect(": hi\n\ndata: x\n\ndata: tail")
	if len(got) != 2 || got[0].Data != "x" || got[1].Data != "tail" {
		t.Fatalf("got %+v", got)
	}
}

// A caller that stops early stops the reading: the reader fails after the
// first frame, and that error is never read.
func TestSSEFrames_StopEarly(t *testing.T) {
	r := io.MultiReader(strings.NewReader("data: a\n\n"), iotest.ErrReader(errors.New("read too far")))
	var got []SSEFrame
	for f := range SSEFrames(r) {
		got = append(got, f)
		break
	}
	if len(got) != 1 || got[0].Data != "a" {
		t.Fatalf("got %+v", got)
	}
}

func TestSSEFrames_CRLFSplitAcrossReads(t *testing.T) {
	in := "event: a\r\ndata: 1\r\n\r\nevent: b\r\ndata: 2\r\n\r\n"
	want := collect(in)
	var got []SSEFrame
	for f := range SSEFrames(iotest.OneByteReader(strings.NewReader(in))) {
		got = append(got, f)
	}
	if len(want) != 2 || len(got) != len(want) {
		t.Fatalf("got %d frames, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("frame %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSSEFrames_BlankLinesAndComments(t *testing.T) {
	got := collect(": comment\n\n\n\ndata: {\"choices\":[]}\n\ndata: [DONE]\n\n")
	if len(got) != 2 || got[0].Data != `{"choices":[]}` || got[1].Data != "[DONE]" {
		t.Fatalf("got %+v", got)
	}
}

func TestSSEFrames_ReadError(t *testing.T) {
	boom := errors.New("boom")
	r := io.MultiReader(strings.NewReader("data: partial"), iotest.ErrReader(boom))
	got := slices.Collect(SSEFrames(r))
	if len(got) != 1 || !errors.Is(got[0].Err, boom) {
		t.Fatalf("got %+v", got)
	}
}
