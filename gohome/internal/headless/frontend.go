// Package headless runs prompts without a TUI.
package headless

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

var ErrExit = errors.New("headless: exit requested")

type Frontend struct {
	verbose bool
	output  io.Writer
	buf     strings.Builder
	mu      sync.Mutex
	reader  *bufio.Reader
	pending chan lineResult
	mainID  string

	opts          Options
	sudo          *SudoPassword
	queued        []agent.UserInput
	exitRequested bool
	cancel        context.CancelFunc
	refused       int
}

type lineResult struct {
	line []byte
	err  error
}

func NewFrontend(verbose bool, output io.Writer, opts Options) *Frontend {
	return &Frontend{
		verbose: verbose,
		output:  output,
		opts:    opts,
		sudo:    NewSudoPassword(opts.SudoPassword),
	}
}

func NewInteractiveFrontend(input io.Reader, output io.Writer, opts Options) *Frontend {
	f := NewFrontend(true, output, opts)
	f.reader = bufio.NewReader(input)
	return f
}

func (f *Frontend) SetCancel(cancel context.CancelFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancel = cancel
}

func (f *Frontend) RefusedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refused
}

func (f *Frontend) AwaitUserInput(ctx context.Context) (agent.UserInput, error) {
	if f.reader == nil {
		return agent.UserInput{}, ErrExit
	}
	return f.readStdin(ctx)
}

func (f *Frontend) SetMainSession(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mainID = id
}

func (f *Frontend) Emit(sessionID string, ev agent.Event) {
	ev.SessionID = sessionID
	f.sudo.DropRejected(ev)
	f.mu.Lock()
	defer f.mu.Unlock()

	if ev.Kind == agent.EventToolRefused {
		f.refused++
		if !f.verbose && f.opts.Stderr != nil {
			_, _ = fmt.Fprintf(f.opts.Stderr, "gohome: denied %s: %s\n", ev.ToolName, oneLine(ev.Summary))
		}
	}

	if f.verbose {
		data, err := json.Marshal(ev)
		if err == nil {
			_, _ = f.output.Write(data)
			_, _ = f.output.Write([]byte("\n"))
		}
		return
	}

	if f.mainID == "" {
		f.mainID = sessionID
	}
	if ev.Kind == agent.EventNotice && f.opts.Stderr != nil {
		prefix := "gohome: "
		if sessionID != f.mainID {
			prefix += "subagent " + sessionID + ": "
		}
		_, _ = fmt.Fprintf(f.opts.Stderr, "%s%s\n", prefix, oneLine(ev.Notice))
	}
	if sessionID != f.mainID {
		return
	}

	switch ev.Kind {
	case agent.EventSending:
		f.buf.Reset()
	case agent.EventTokenDelta:
		f.buf.WriteString(ev.TextDelta)
	}
}

func (f *Frontend) readLine(ctx context.Context) ([]byte, error) {
	if f.pending == nil {
		ch := make(chan lineResult, 1)
		f.pending = ch
		go func() {
			line, err := f.reader.ReadBytes('\n')
			ch <- lineResult{line: line, err: err}
		}()
	}
	select {
	case r := <-f.pending:
		f.pending = nil
		return r.line, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type inputMessage struct {
	Type         string         `json:"type"`
	Content      string         `json:"content"`
	Images       []string       `json:"images"`
	ID           string         `json:"id"`
	Decision     string         `json:"decision"`
	SudoPassword string         `json:"sudo_password"`
	Answers      []tools.Answer `json:"answers"`
}

func (f *Frontend) nextMessage(ctx context.Context) (inputMessage, error) {
	for {
		raw, rerr := f.readLine(ctx)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			if errors.Is(rerr, context.Canceled) || errors.Is(rerr, context.DeadlineExceeded) {
				return inputMessage{}, rerr
			}
			return inputMessage{}, fmt.Errorf("reading stdin: %w", rerr)
		}
		line := strings.TrimRight(string(raw), "\r\n")
		if line == "" {
			if rerr != nil {
				return inputMessage{}, ErrExit
			}
			continue
		}

		var msg inputMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			f.emitWarning(fmt.Sprintf("invalid input: %v", err))
			continue
		}
		if msg.Type == "exit" {
			return inputMessage{}, ErrExit
		}
		return msg, nil
	}
}

func (f *Frontend) readStdin(ctx context.Context) (agent.UserInput, error) {
	f.mu.Lock()
	if f.exitRequested {
		f.mu.Unlock()
		return agent.UserInput{}, ErrExit
	}
	if len(f.queued) > 0 {
		msg := f.queued[0]
		f.queued = f.queued[1:]
		f.mu.Unlock()
		return msg, nil
	}
	f.mu.Unlock()

	for {
		msg, err := f.nextMessage(ctx)
		if err != nil {
			return agent.UserInput{}, err
		}
		if msg.Type == "user_message" {
			if in, ok := f.userInput(msg); ok {
				return in, nil
			}
			continue
		}
		f.emitWarning(fmt.Sprintf("unknown input type: %q", msg.Type))
	}
}

func (f *Frontend) userInput(msg inputMessage) (agent.UserInput, bool) {
	images, err := imgpkg.PreparePaths(msg.Images)
	if err != nil {
		f.emitWarning(fmt.Sprintf("user_message skipped: image %v", err))
		return agent.UserInput{}, false
	}
	if len(images) == 0 && strings.TrimSpace(msg.Content) == "" {
		f.emitWarning("user_message skipped: the message is empty")
		return agent.UserInput{}, false
	}
	return agent.UserInput{Text: msg.Content, Images: images}, true
}

func (f *Frontend) writeLine(data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, _ = f.output.Write(data)
	_, _ = f.output.Write([]byte("\n"))
}

func (f *Frontend) emitWarning(msg string) {
	data, err := session.EncodeEvent(session.Warning{Message: msg})
	if err != nil {
		return
	}
	f.writeLine(data)
}

func (f *Frontend) SteerCh() <-chan string {
	return nil
}

func (f *Frontend) FinalText() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.buf.String()
}

func oneLine(s string) string {
	return strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(s)
}
