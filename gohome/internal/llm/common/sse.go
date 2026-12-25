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

type notStreamError struct{ body string }

func (e *notStreamError) Error() string { return "the reply is not an event stream" }

func splitSSELines(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	i := bytes.IndexAny(data, "\r\n")
	if i < 0 {
		if atEOF {
			return len(data), data, nil
		}
		return 0, nil, nil
	}
	if data[i] == '\n' {
		return i + 1, data[:i], nil
	}
	if i+1 < len(data) {
		if data[i+1] == '\n' {
			return i + 2, data[:i], nil
		}
		return i + 1, data[:i], nil
	}
	if atEOF {
		return i + 1, data[:i], nil
	}
	return 0, nil, nil
}

func SSEFrames(r io.Reader) iter.Seq[SSEFrame] {
	return func(yield func(SSEFrame) bool) {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		scanner.Split(splitSSELines)

		var event string
		var dataParts []string
		var isStream bool
		var other strings.Builder

		emit := func() bool {
			if event == "" && len(dataParts) == 0 {
				return true
			}
			f := SSEFrame{Event: event, Data: strings.Join(dataParts, "\n")}
			event = ""
			dataParts = dataParts[:0]
			return yield(f)
		}

		for scanner.Scan() {
			line := scanner.Text()

			if line == "" {
				if !emit() {
					return
				}
				continue
			}
			if strings.HasPrefix(line, ":") {
				isStream = true
				continue
			}
			if v, ok := strings.CutPrefix(line, "event:"); ok {
				isStream = true
				event = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(line, "data:"); ok {
				isStream = true
				dataParts = append(dataParts, strings.TrimPrefix(v, " "))
			} else if other.Len() < maxNotStreamText {
				other.WriteString(line + "\n")
			}
		}

		if err := scanner.Err(); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				err = fmt.Errorf("%w: %w", ErrStreamEndedEarly, err)
			}
			yield(SSEFrame{Err: fmt.Errorf("sse: %w", err)})
			return
		}
		if !isStream && other.Len() > 0 {
			yield(SSEFrame{Err: &notStreamError{body: other.String()}})
		}
	}
}
