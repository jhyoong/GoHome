// Package control serves a session over JSON.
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
	"sync/atomic"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

var (
	_ agent.Frontend     = (*Frontend)(nil)
	_ guard.Frontend     = (*Frontend)(nil)
	_ agent.ChildSteerer = (*Frontend)(nil)
	_ tools.Asker        = (*Frontend)(nil)
)

var ErrDone = errors.New("control: no more input")

type Mode string

const (
	ModeAsk  Mode = "ask"
	ModeAuto Mode = "auto"
	ModeYolo Mode = "yolo"
)

type Hooks struct {
	Cancel   func()
	SetMode  func(Mode)
	Detached func()
}

type Frontend struct {
	in     io.Reader
	mainID string
	sudo   *headless.SudoPassword
	hooks  Hooks

	input chan agent.UserInput
	gone  chan struct{}

	mu         sync.Mutex
	running    bool
	cancelled  *atomic.Bool
	prompt     *prompt
	parking    bool
	child      string
	mainSteer  steerSlot
	childSteer steerSlot

	// Lock order: mu, then outMu.
	outMu sync.Mutex
	out   io.Writer
}

type steerSlot struct {
	ch   chan string
	text string
}

func newSteerSlot() steerSlot { return steerSlot{ch: make(chan string, 1)} }

func New(in io.Reader, out io.Writer, mainID, sudoPassword string) *Frontend {
	return &Frontend{
		in:         in,
		out:        out,
		mainID:     mainID,
		sudo:       headless.NewSudoPassword(sudoPassword),
		input:      make(chan agent.UserInput, 1),
		gone:       make(chan struct{}),
		mainSteer:  newSteerSlot(),
		childSteer: newSteerSlot(),
	}
}

func (f *Frontend) Start(h Hooks, parked bool) {
	f.hooks = h
	if parked {
		f.mu.Lock()
		f.sendLocked(agent.UserInput{ResumeParked: true})
		f.mu.Unlock()
	}
	go f.read()
}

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

func (f *Frontend) callerGone() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isGone() {
		return
	}
	close(f.gone)
	switch {
	case f.prompt != nil:
		f.parkPromptLocked()
	case f.running:
		f.hooks.Detached()
	}
}

func (f *Frontend) Terminate() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prompt != nil {
		close(f.gone)
		f.parkPromptLocked()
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

type inputLine struct {
	Ref          string         `json:"ref"`
	Type         string         `json:"type"`
	Content      string         `json:"content"`
	Images       []string       `json:"images"`
	SessionID    string         `json:"session_id"`
	Mode         Mode           `json:"mode"`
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

const (
	codeRunning = "running"
	codeIdle    = "idle"
	codeWaiting = "waiting"
	codeStale   = "stale"
	codeBroad   = "broad_pattern"
	codeInvalid = "invalid"
)

type refusal struct{ code, text string }

func invalid(text string) *refusal { return &refusal{codeInvalid, text} }

func reply(ref string, r *refusal) replyLine {
	if r == nil {
		return replyLine{Type: "reply", Ref: ref, OK: true}
	}
	return replyLine{Type: "reply", Ref: ref, Code: r.code, Error: r.text}
}

func (f *Frontend) handle(raw []byte) (exit bool) {
	var msg inputLine
	if err := json.Unmarshal(raw, &msg); err != nil {
		f.Line(reply(msg.Ref, malformed(err)))
		return false
	}
	var images []imgpkg.Prepared
	if msg.Type == "user_message" {
		var err error
		if images, err = imgpkg.PreparePaths(msg.Images); err != nil {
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
	act, refused := f.decideLocked(msg, images)
	f.Line(reply(msg.Ref, refused))
	if refused == nil {
		act()
	}
	return msg.Type == "exit"
}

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

func (f *Frontend) decideLocked(msg inputLine, images []imgpkg.Prepared) (act func(), refused *refusal) {
	switch msg.Type {
	case "user_message":
		if len(images) == 0 && strings.TrimSpace(msg.Content) == "" {
			return nil, invalid("the message is empty")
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
		return func() {
			f.cancelled.Store(true)
			f.hooks.Cancel()
		}, nil
	case "approval_response", "question_response":
		return f.answerPrompt(msg)
	case "exit":
		return func() {}, nil
	}
	return nil, invalid("unknown type of line")
}

func (f *Frontend) startRun(in agent.UserInput) (func(), *refusal) {
	if f.running {
		return nil, &refusal{codeRunning, "a run is active"}
	}
	if f.isGone() {
		return nil, &refusal{codeRunning, "gohome is about to exit"}
	}
	return func() { f.sendLocked(in) }, nil
}

func (f *Frontend) sendLocked(in agent.UserInput) {
	f.running = true
	f.cancelled = new(atomic.Bool)
	in.Cancel = f.cancelled
	f.input <- in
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
		slot.ch <- msg.Content
	}, nil
}

func (f *Frontend) steerOf(id string) *steerSlot {
	switch id {
	case f.mainID:
		return &f.mainSteer
	case f.child:
		return &f.childSteer
	}
	return nil
}

func (f *Frontend) setMode(msg inputLine) {
	switch msg.Mode {
	case ModeAsk, ModeAuto, ModeYolo:
	default:
		f.Line(reply(msg.Ref, invalid("mode must be ask, auto or yolo")))
		return
	}
	f.outMu.Lock()
	defer f.outMu.Unlock()
	f.hooks.SetMode(msg.Mode)
	f.writeLocked(reply(msg.Ref, nil))
}

func (f *Frontend) Line(v any) {
	f.outMu.Lock()
	defer f.outMu.Unlock()
	f.writeLocked(v)
}

func (f *Frontend) writeLocked(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		slog.Error("control: encode line", "err", err)
		return
	}
	_, _ = f.out.Write(append(data, '\n'))
}

func (f *Frontend) Emit(sessionID string, ev agent.Event) {
	ev.SessionID = sessionID
	f.sudo.DropRejected(ev)
	switch ev.Kind {
	case agent.EventSteerDelivered, agent.EventSessionStarted, agent.EventSessionEnded:
		f.mu.Lock()
		defer f.mu.Unlock()
		f.trackLocked(ev)
	}
	f.Line(ev)
}

func (f *Frontend) trackLocked(ev agent.Event) {
	switch ev.Kind {
	case agent.EventSteerDelivered:
		if slot := f.steerOf(ev.SessionID); slot != nil {
			slot.text = ""
		}
	case agent.EventSessionStarted:
		f.endChildLocked()
		f.child = ev.SessionID
	case agent.EventSessionEnded:
		f.endChildLocked()
	}
}

func (f *Frontend) endChildLocked() {
	f.returnSteerLocked(f.child, &f.childSteer)
	f.child = ""
}

type steerReturnedLine struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	Content   string `json:"content"`
}

func (f *Frontend) returnSteerLocked(id string, slot *steerSlot) {
	if slot.text == "" {
		return
	}
	select {
	case <-slot.ch:
	default:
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

func (f *Frontend) RunEnded(outcome, errText string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = false
	f.endChildLocked()
	f.returnSteerLocked(f.mainID, &f.mainSteer)
	f.Line(runEndLine{Type: "run_end", SessionID: f.mainID, Outcome: outcome, Error: errText})
}

func (f *Frontend) SteerCh() <-chan string { return f.mainSteer.ch }

func (f *Frontend) ChildSteerCh() <-chan string { return f.childSteer.ch }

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
