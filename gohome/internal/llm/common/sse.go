package common

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"
)

type SSEFrame struct {
	Event string
	Data  string
	Err   error
}

const maxNotStreamText = 4 << 10

const maxSSELine = 16 << 20

type notStreamError struct{ body string }

func (e *notStreamError) Error() string { return "the reply is not an event stream" }

func isSSEField(line []byte) bool {
	name, _, found := bytes.Cut(line, []byte(":"))
	switch string(name) {
	case "", "event", "data", "id", "retry":
		return found
	}
	return false
}

func cutSSELine(data []byte, atEOF bool) (int, []byte) {
	i := bytes.IndexAny(data, "\r\n")
	mayBeCRLF := i >= 0 && data[i] == '\r' && i+1 == len(data)
	switch {
	case atEOF && i < 0 && len(data) > 0:
		return len(data), data
	case i < 0, mayBeCRLF && !atEOF:
		return 0, nil
	case bytes.HasPrefix(data[i:], []byte("\r\n")):
		return i + 2, data[:i]
	}
	return i + 1, data[:i]
}

func SSEFrames(r io.Reader) iter.Seq[SSEFrame] {
	return func(yield func(SSEFrame) bool) {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 64*1024), maxSSELine)

		var event string
		var dataParts []string
		var isStream bool
		var other strings.Builder

		scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
			n, line := cutSSELine(data, atEOF)
			if n == 0 && !isStream && len(bytes.TrimSpace(data)) >= maxNotStreamText && !isSSEField(data) {
				return len(data), data, nil
			}
			return n, line, nil
		})

		emit := func() bool {
			if event == "" && len(dataParts) == 0 {
				return true
			}
			f := SSEFrame{Event: event, Data: strings.Join(dataParts, "\n")}
			event = ""
			dataParts = dataParts[:0]
			return yield(f)
		}

		startsStream := func(line string) bool {
			if strings.HasPrefix(strings.TrimSpace(line), "<") || strings.HasPrefix(other.String(), "<") {
				return false
			}
			return other.Len() == 0 && isSSEField([]byte(line)) ||
				strings.HasPrefix(line, "event:") || strings.HasPrefix(line, "data:")
		}

		addOther := func(line string) (goOn bool) {
			if text := strings.TrimSpace(line); text != "" {
				other.WriteString(text + "\n")
			}
			if other.Len() < maxNotStreamText {
				return true
			}
			yield(SSEFrame{Err: &notStreamError{body: other.String()}})
			return false
		}

		for scanner.Scan() {
			line := scanner.Text()

			if line == "" {
				if !emit() {
					return
				}
				continue
			}
			isStream = isStream || startsStream(line)
			if !isStream {
				if !addOther(line) {
					return
				}
				continue
			}
			if v, ok := strings.CutPrefix(line, "event:"); ok {
				event = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(line, "data:"); ok {
				dataParts = append(dataParts, strings.TrimPrefix(v, " "))
			}
		}

		if err := scanner.Err(); err != nil {
			switch {
			case errors.Is(err, io.ErrUnexpectedEOF):
				err = fmt.Errorf("%w: %w", ErrStreamEndedEarly, err)
			case errors.Is(err, bufio.ErrTooLong):
				err = fmt.Errorf("a line of the reply is longer than %d MB", maxSSELine>>20)
			}
			yield(SSEFrame{Err: fmt.Errorf("sse: %w", err)})
			return
		}
		if !isStream && other.Len() > 0 {
			yield(SSEFrame{Err: &notStreamError{body: other.String()}})
		}
	}
}
