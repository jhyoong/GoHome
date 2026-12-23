// Package control is the frontend of --control: another program runs one
// session over JSON lines on stdin and stdout (ADR-032).
package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

var (
	_ agent.Frontend     = (*Frontend)(nil)
	_ guard.Frontend     = (*Frontend)(nil)
	_ agent.ChildSteerer = (*Frontend)(nil)
	_ tools.Asker        = (*Frontend)(nil)
)

// ErrDone is returned by AwaitUserInput when there is no more input.
var ErrDone = errors.New("control: no more input")

// Hooks are the calls the frontend makes. They run while it holds its locks,
// so they must return soon and must not call back into the frontend.
type Hooks struct {
	Cancel   func()                  // cancels the run at work, or the one about to start
	SetMode  func(mode string) error // mode is ask, auto or yolo
	Detached func()                  // the caller left during a run
	Ended    func()                  // a run ended: forget a cancel that came too late
}

// Frontend serves one session to the program at the other end of in and out.
type Frontend struct {
	in           io.Reader
	mainID       string
	sudoPassword string // known from the start, or ""
	hooks        Hooks  // set by Start, before the first line is read

	// input holds the one accepted input that the agent has not taken yet.
	input chan agent.UserInput
	// gone is closed, under mu, when no more input can come.
	gone chan struct{}

	// mu guards the fields below. It is held while a line is answered and
	// carried out, so the lines on stdout keep their order. Lock it before
	// outMu.
	mu         sync.Mutex
	running    bool    // a run is active, or accepted and about to start
	prompt     *prompt // the open prompt, or nil
	parking    bool    // a call was parked, so the run ends and no other starts
	child      string  // the running subagent, or ""
	mainSteer  steerSlot
	childSteer steerSlot

	outMu sync.Mutex // guards out
	out   io.Writer
}

// steerSlot holds the one steer that can wait for a session.
type steerSlot struct {
	ch chan string // read by the agent
	// text is the steer until the model has it, which is later than when the
	// agent takes it from ch. The run can end in between.
	text string
}

func newSteerSlot() steerSlot { return steerSlot{ch: make(chan string, 1)} }

// New creates a Frontend for the session mainID. sudoPassword is the password
// gohome already has, or "". Nothing is read before Start.
func New(in io.Reader, out io.Writer, mainID, sudoPassword string) *Frontend {
	return &Frontend{
		in:           in,
		out:          out,
		mainID:       mainID,
		sudoPassword: sudoPassword,
		input:        make(chan agent.UserInput, 1),
		gone:         make(chan struct{}),
		mainSteer:    newSteerSlot(),
		childSteer:   newSteerSlot(),
	}
}

// Start begins to read lines. With parked set, the first input is the one that
// carries on from the parked call. Call it once.
func (f *Frontend) Start(h Hooks, parked bool) {
	f.hooks = h
	if parked {
		f.running = true
		f.input <- agent.UserInput{ResumeParked: true}
	}
	go f.read()
}

// read handles each line until stdin ends or the caller sends exit. A line can
// have any length.
func (f *Frontend) read() {
	defer f.callerGone()
	r := bufio.NewReader(f.in)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && f.handle(line) {
			return
		}
		if err != nil {
			return
		}
	}
}

// callerGone parks an open prompt, or tells the hook that the active run goes
// on without a caller.
func (f *Frontend) callerGone() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isGone() { // Terminate was first
		return
	}
	close(f.gone)
	switch {
	case f.prompt != nil:
		f.parkPrompt()
	case f.running:
		f.hooks.Detached()
	}
}

// Terminate parks the open prompt and reports true. The run then ends, and no
// new one starts. It also reports true when a call was parked before, because
// the caller had left: that run must not be cancelled. Otherwise it does
// nothing and reports false.
func (f *Frontend) Terminate() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prompt != nil {
		close(f.gone) // open until now: a prompt never outlives the caller
		f.parkPrompt()
	}
	return f.parking
}

func (f *Frontend) isGone() bool {
	select {
	case <-f.gone:
		return true
	default:
		return false
	}
}

// inputLine is a line from the caller, of any type.
type inputLine struct {
	Ref          string         `json:"ref"`
	Type         string         `json:"type"`
	Content      string         `json:"content"`
	Images       []string       `json:"images"`
	SessionID    string         `json:"session_id"`
	Mode         string         `json:"mode"`
	ID           string         `json:"id"`
	Decision     string         `json:"decision"`
	Pattern      string         `json:"pattern"`
	AllowBroad   bool           `json:"allow_broad"`
	SudoPassword string         `json:"sudo_password"`
	Answers      []tools.Answer `json:"answers"`
}

type replyLine struct {
	Type  string `json:"type"`
	Ref   string `json:"ref,omitempty"`
	OK    bool   `json:"ok"`
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

// Codes of a refused line.
const (
	codeRunning = "running"
	codeIdle    = "idle"
	codeWaiting = "waiting"
	codeStale   = "stale"
	codeBroad   = "broad_pattern"
	codeInvalid = "invalid"
)

// refusal is why a line is not carried out. Its text goes to stdout, so it
// must never hold a value from a field that can be a password.
type refusal struct{ code, text string }

func invalid(text string) *refusal { return &refusal{codeInvalid, text} }

// reply returns the reply to the line ref. r is nil when it was accepted.
func reply(ref string, r *refusal) replyLine {
	if r == nil {
		return replyLine{Type: "reply", Ref: ref, OK: true}
	}
	return replyLine{Type: "reply", Ref: ref, Code: r.code, Error: r.text}
}

// handle answers one line and carries it out. It reports whether the line was
// an exit.
func (f *Frontend) handle(raw []byte) (exit bool) {
	var msg inputLine
	if err := json.Unmarshal(raw, &msg); err != nil {
		f.Line(reply(msg.Ref, malformed(err)))
		return false
	}
	var images []imgpkg.Prepared
	if msg.Type == "user_message" {
		var err error
		if images, err = imgpkg.PreparePaths(msg.Images); err != nil { // slow, so before mu
			f.Line(reply(msg.Ref, invalid("image "+err.Error())))
			return false
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if msg.Type == "set_mode" {
		f.setMode(msg)
		return false
	}
	act, refused := f.decide(msg, images)
	// The reply first: what act starts can write lines at once.
	f.Line(reply(msg.Ref, refused))
	if refused == nil {
		act()
	}
	return msg.Type == "exit"
}

// malformed describes a line that could not be decoded. The text of err is not
// used, because it can quote the line, and with it a password.
func malformed(err error) *refusal {
	var te *json.UnmarshalTypeError
	switch {
	case !errors.As(err, &te):
		return invalid("the line is not valid JSON")
	case te.Field == "":
		return invalid("the line is not a JSON object")
	}
	return invalid("field " + te.Field + " has the wrong type")
}

// decide checks a line against the state. It returns what to do after the
// reply, or why the line is refused. The caller holds mu until that is done.
func (f *Frontend) decide(msg inputLine, images []imgpkg.Prepared) (act func(), refused *refusal) {
	switch msg.Type {
	case "user_message":
		if strings.TrimSpace(msg.Content) == "" {
			if len(images) == 0 {
				return nil, invalid("the message is empty")
			}
			msg.Content = "" // the Anthropic API refuses a blank text block
		}
		return f.startRun(agent.UserInput{Text: msg.Content, Images: images})
	case "compact":
		return f.startRun(agent.UserInput{Compact: true})
	case "steer":
		return f.steer(msg)
	case "cancel":
		if !f.running {
			return nil, &refusal{codeIdle, "no run is active"}
		}
		return f.hooks.Cancel, nil
	case "approval_response", "question_response":
		return f.answerPrompt(msg)
	case "exit":
		return func() {}, nil
	}
	return nil, invalid("unknown type of line")
}

// startRun hands in to the agent, unless a run is active.
func (f *Frontend) startRun(in agent.UserInput) (func(), *refusal) {
	if f.running {
		return nil, &refusal{codeRunning, "a run is active"}
	}
	if f.isGone() { // after Terminate
		return nil, &refusal{codeRunning, "gohome is about to exit"}
	}
	return func() {
		f.running = true
		f.input <- in // never blocks: the last run took its input
	}, nil
}

func (f *Frontend) steer(msg inputLine) (func(), *refusal) {
	if strings.TrimSpace(msg.Content) == "" {
		return nil, invalid("the message is empty")
	}
	if !f.running {
		return nil, &refusal{codeIdle, "no run is active"}
	}
	id := msg.SessionID
	if id == "" {
		id = f.mainID
	}
	slot := f.steerOf(id)
	if slot == nil {
		return nil, &refusal{codeIdle, "that session is not running"}
	}
	if slot.text != "" {
		return nil, &refusal{codeWaiting, "a steer is already waiting for that session"}
	}
	return func() {
		slot.text = msg.Content
		slot.ch <- msg.Content // never blocks: ch is empty when text is
	}, nil
}

// steerOf returns the steer slot of a running session, or nil.
func (f *Frontend) steerOf(id string) *steerSlot {
	switch id {
	case f.mainID:
		return &f.mainSteer
	case f.child: // never "": the session id of a line is not empty here
		return &f.childSteer
	}
	return nil
}

// setMode changes the mode and writes the reply. The reply needs the result of
// the hook, so stdout is held from before the change: a call that the new mode
// allows cannot write its events first.
func (f *Frontend) setMode(msg inputLine) {
	switch msg.Mode {
	case "ask", "auto", "yolo":
	default:
		f.Line(reply(msg.Ref, invalid("mode must be ask, auto or yolo")))
		return
	}
	f.outMu.Lock()
	defer f.outMu.Unlock()
	var refused *refusal
	if err := f.hooks.SetMode(msg.Mode); err != nil {
		refused = invalid(err.Error())
	}
	f.writeLocked(reply(msg.Ref, refused))
}

// Line writes v as one protocol line.
func (f *Frontend) Line(v any) {
	f.outMu.Lock()
	defer f.outMu.Unlock()
	f.writeLocked(v)
}

// writeLocked writes v as one line. A failed write is ignored: the caller is
// gone, and the run goes on without it. The caller holds outMu.
func (f *Frontend) writeLocked(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		slog.Error("control: encode line", "err", err)
		return
	}
	_, _ = f.out.Write(append(data, '\n'))
}

// Emit implements agent.Frontend.
func (f *Frontend) Emit(sessionID string, ev agent.Event) {
	ev.SessionID = sessionID
	switch ev.Kind {
	case agent.EventSteerDelivered, agent.EventSessionStarted, agent.EventSessionEnded:
		// Held until the line is written, so the state fits what the caller
		// has read.
		f.mu.Lock()
		defer f.mu.Unlock()
		f.track(ev)
	}
	f.Line(ev)
}

// track follows which subagent runs and which steers were read. The caller
// holds mu.
func (f *Frontend) track(ev agent.Event) {
	switch ev.Kind {
	case agent.EventSteerDelivered:
		if slot := f.steerOf(ev.SessionID); slot != nil {
			slot.text = ""
		}
	case agent.EventSessionStarted:
		f.endChild() // one that panicked sent no session_ended
		f.child = ev.SessionID
	case agent.EventSessionEnded:
		f.endChild()
	}
}

// endChild gives back the unread steer of the subagent, so the next one does
// not read it. The caller holds mu.
func (f *Frontend) endChild() {
	f.returnSteer(f.child, &f.childSteer)
	f.child = ""
}

type steerReturnedLine struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	Content   string `json:"content"`
}

// returnSteer empties slot and tells the caller when the model never read the
// steer in it. The caller holds mu, and the agent of session id has ended.
func (f *Frontend) returnSteer(id string, slot *steerSlot) {
	if slot.text == "" {
		return
	}
	select {
	case <-slot.ch:
	default: // the agent took it and ended before it reached the model
	}
	f.Line(steerReturnedLine{Type: "steer_returned", SessionID: id, Content: slot.text})
	slot.text = ""
}

type runEndLine struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	Outcome   string `json:"outcome"`
	Error     string `json:"error,omitempty"`
}

// RunEnded gives back the steers the run did not read and writes run_end. The
// lock is held to the end, so a cancel comes either before Ended or finds no
// run, and a message sent after run_end was read is accepted.
func (f *Frontend) RunEnded(outcome, errText string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = false
	f.hooks.Ended()
	f.endChild()
	f.returnSteer(f.mainID, &f.mainSteer)
	f.Line(runEndLine{Type: "run_end", SessionID: f.mainID, Outcome: outcome, Error: errText})
}

// SteerCh implements agent.Frontend.
func (f *Frontend) SteerCh() <-chan string { return f.mainSteer.ch }

// ChildSteerCh implements agent.ChildSteerer.
func (f *Frontend) ChildSteerCh() <-chan string { return f.childSteer.ch }

// AwaitUserInput implements agent.Frontend. After the caller left it returns
// an input that was already accepted, then ErrDone.
func (f *Frontend) AwaitUserInput(ctx context.Context) (agent.UserInput, error) {
	if err := ctx.Err(); err != nil {
		return agent.UserInput{}, err
	}
	select {
	case in := <-f.input:
		return in, nil
	case <-ctx.Done():
		return agent.UserInput{}, ctx.Err()
	case <-f.gone:
	}
	select {
	case in := <-f.input:
		return in, nil
	default:
		return agent.UserInput{}, ErrDone
	}
}
