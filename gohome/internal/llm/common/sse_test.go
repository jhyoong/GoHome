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

func TestSSEFrames_CommentsAndTrailingEventDropped(t *testing.T) {
	for _, tail := range []string{"data: tail", "data: tail\n", "event: a\ndata: tail\r\n"} {
		got := collect(": hi\n\ndata: x\n\n" + tail)
		if len(got) != 1 || got[0].Data != "x" {
			t.Errorf("tail %q: got %+v, want only the x frame", tail, got)
		}
	}
}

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

func TestSSEFrames_UnexpectedEOFIsEndedEarly(t *testing.T) {
	r := io.MultiReader(strings.NewReader("data: a\n\ndata: part"), iotest.ErrReader(io.ErrUnexpectedEOF))
	got := slices.Collect(SSEFrames(r))
	if len(got) != 2 || got[0].Data != "a" {
		t.Fatalf("got %+v, want the a frame and an error frame", got)
	}
	if err := got[1].Err; !errors.Is(err, ErrStreamEndedEarly) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("error = %v, want ErrStreamEndedEarly wrapping io.ErrUnexpectedEOF", err)
	}
	if !RetryableStreamError(got[1].Err) {
		t.Errorf("RetryableStreamError(%v) = false, want true", got[1].Err)
	}
}

func TestSSEFrames_LongLines(t *testing.T) {
	long := strings.Repeat("x", 3<<20)
	got := collect("data: " + long + "\n\n")
	if len(got) != 1 || got[0].Err != nil || got[0].Data != long {
		t.Fatalf("got %d frames, want the long one", len(got))
	}
	got = collect("data: " + strings.Repeat("x", maxSSELine) + "\n\n")
	if len(got) != 1 || got[0].Err == nil || !strings.Contains(got[0].Err.Error(), "a line of the reply is longer than 16 MB") {
		t.Fatalf("got %d frames, want one error that names the limit", len(got))
	}
	if RetryableStreamError(got[0].Err) {
		t.Error("a line that is too long would be asked for again")
	}
}
