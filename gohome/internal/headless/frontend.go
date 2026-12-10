package headless

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

var ErrExit = errors.New("headless: exit requested")

type Frontend struct {
	verbose bool
	output  io.Writer
	buf     strings.Builder
	mu      sync.Mutex
	reader  *bufio.Reader
	// pending holds an in-flight stdin read abandoned by a cancelled ctx, so
	// the next call waits on it instead of starting a second reader.
	pending chan lineResult
	mainID  string

	opts Options
	// queued holds user_message lines read while waiting for an approval
	// response; AwaitUserInput returns them first.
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
	}
}

func NewInteractiveFrontend(input io.Reader, verbose bool, output io.Writer, opts Options) *Frontend {
	f := NewFrontend(verbose, output, opts)
	f.reader = bufio.NewReader(input)
	return f
}

// SetCancel sets the func that cancels the current run. It is called when
// the caller sends exit while an approval request is waiting.
func (f *Frontend) SetCancel(cancel context.CancelFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancel = cancel
}

// RefusedCount returns the number of tool calls refused by policy.
func (f *Frontend) RefusedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refused
}

// AwaitUserInput implements agent.Frontend. In JSONL mode it reads the next
// user_message from stdin. A one-shot frontend has no input: the prompt is
// added by the caller, so it returns ErrExit.
func (f *Frontend) AwaitUserInput(ctx context.Context) (agent.UserInput, error) {
	if f.reader == nil {
		return agent.UserInput{}, ErrExit
	}
	return f.readStdin(ctx)
}

// SetMainSession sets the depth-0 session whose reply is printed. If it is
// never set, the first session to emit is taken as the main one.
func (f *Frontend) SetMainSession(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mainID = id
}

func (f *Frontend) Emit(sessionID string, ev agent.Event) {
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
	// Notices (retries, compaction, token limits) go to stderr, so a long
	// retry loop does not look like a hang.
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

	// Each request starts a new reply, so only the final one is kept.
	switch ev.Kind {
	case agent.EventSending:
		f.buf.Reset()
	case agent.EventTokenDelta:
		f.buf.WriteString(ev.TextDelta)
	}
}

// readLine reads one line from stdin in a goroutine so ctx can interrupt the
// wait. A read abandoned by cancellation is picked up by the next call.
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
	Type         string   `json:"type"`
	Content      string   `json:"content"`
	Images       []string `json:"images"`
	ID           string   `json:"id"`
	Decision     string   `json:"decision"`
	SudoPassword string   `json:"sudo_password"`
}

// nextMessage reads the next valid JSONL message from stdin. Blank and
// malformed lines are skipped (malformed ones with a warning). It returns
// ErrExit for an exit message or end of input.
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

// userInput turns a user_message into input for the agent. A bad image path
// emits a warning and returns false, so the message is skipped.
func (f *Frontend) userInput(msg inputMessage) (agent.UserInput, bool) {
	images, err := f.checkImages(msg.Images)
	if err != nil {
		f.emitWarning(fmt.Sprintf("user_message skipped: %v", err))
		return agent.UserInput{}, false
	}
	return agent.UserInput{Text: msg.Content, Images: images}, true
}

// checkImages resolves the image paths of a user_message against the working
// directory and checks each one. The error names the first bad path.
func (f *Frontend) checkImages(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("image %s: %w", p, err)
		}
		if err := imgpkg.Check(abs); err != nil {
			return nil, fmt.Errorf("image %s: %w", p, err)
		}
		out = append(out, abs)
	}
	return out, nil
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

// SteerCh implements agent.Frontend. The headless frontend does not support
// mid-turn steering, so it returns nil.
func (f *Frontend) SteerCh() <-chan string {
	return nil
}

func (f *Frontend) FinalText() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.buf.String()
}

// oneLine escapes line breaks so a stderr message stays on one line.
func oneLine(s string) string {
	return strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(s)
}
