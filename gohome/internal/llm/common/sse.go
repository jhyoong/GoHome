package common

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"iter"
	"mime"
	"net/http"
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

func htmlReply(resp *http.Response) error {
	contentType := resp.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if resp.StatusCode >= 400 || mediaType != "text/html" {
		return nil
	}
	body := string(readErrorBody(resp.Body))
	return fmt.Errorf("%w (content type %q): %s", &notStreamError{body: body}, replyExcerpt(contentType), replyExcerpt(body))
}

func isSSEField(line []byte) bool {
	name, _, found := bytes.Cut(line, []byte(":"))
	switch string(name) {
	case "", "event", "data", "id", "retry":
		return found
	}
	return false
}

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
		scanner.Buffer(make([]byte, 0, 64*1024), maxSSELine)

		var event string
		var dataParts []string
		var isStream bool
		var other strings.Builder

		scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
			n, line, err := splitSSELines(data, atEOF)
			if n == 0 && err == nil && !isStream && len(bytes.TrimSpace(data)) >= maxNotStreamText && !isSSEField(data) {
				return len(data), data, nil
			}
			return n, line, err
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

		for scanner.Scan() {
			line := scanner.Text()

			if line == "" {
				if !emit() {
					return
				}
				continue
			}
			if other.Len() == 0 && isSSEField(scanner.Bytes()) {
				isStream = true
			}
			if v, ok := strings.CutPrefix(line, "event:"); ok {
				isStream = true
				event = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(line, "data:"); ok {
				isStream = true
				dataParts = append(dataParts, strings.TrimPrefix(v, " "))
			} else if text := strings.TrimSpace(line); !isStream && text != "" {
				other.WriteString(text + "\n")
				if other.Len() >= maxNotStreamText {
					yield(SSEFrame{Err: &notStreamError{body: other.String()}})
					return
				}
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
