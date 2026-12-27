package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/control"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

const controlProtocol = 1

var controlFlags = []string{"control", "cwd", "session", "resume", "model", "auto", "yolo"}

func checkControl(goos string, set []string) (int, error) {
	for _, name := range set {
		if !slices.Contains(controlFlags, name) {
			return exitUsage, fmt.Errorf("--%s cannot be used with --control", name)
		}
	}
	if goos == "windows" {
		return exitError, errors.New("--control is not supported on Windows")
	}
	return exitOK, nil
}

type readyLine struct {
	Type          string       `json:"type"`
	Protocol      int          `json:"protocol"`
	Version       string       `json:"version"`
	PID           int          `json:"pid"`
	SessionID     string       `json:"session_id"`
	CWD           string       `json:"cwd"`
	Model         string       `json:"model"`
	ContextWindow int          `json:"context_window"`
	Mode          control.Mode `json:"mode"`
	Resumed       bool         `json:"resumed"`
	Parked        bool         `json:"parked"`
	Skills        []readySkill `json:"skills"`
}

type readySkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type warningLine struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func controlMode(yolo, auto bool) control.Mode {
	switch {
	case yolo:
		return control.ModeYolo
	case auto:
		return control.ModeAuto
	}
	return control.ModeAsk
}

func setMode(g *guard.Guard, mode control.Mode) {
	switch mode {
	case control.ModeYolo:
		g.SetYolo(true)
	case control.ModeAuto:
		g.SetAuto(true)
	case control.ModeAsk:
		g.SetYolo(false)
		g.SetAuto(false)
	}
}

func runControl(a *app, mode control.Mode, sudoPassword string, stdin io.Reader, stdout, stderr io.Writer) int {
	// Caught and dropped, not ignored: child programs would inherit an
	// ignored signal (ADR-032).
	dropped := make(chan os.Signal, 1)
	signal.Notify(dropped, syscall.SIGPIPE)
	notifyHangup(dropped)

	fe := control.New(stdin, stdout, a.sess.ID, sudoPassword)
	g := a.newGuard(fe)
	if err := setupClassifier(g, a.settings, a.state, a.cwd); err != nil {
		_, _ = fmt.Fprintf(stderr, "gohome: %v\n", err)
		a.finish(session.EndError, stderr)
		return exitError
	}
	setMode(g, mode)
	ag := a.newAgent(fe, g, a.state, fe)

	interrupt, stopInterrupt := signal.NotifyContext(context.Background(), syscall.SIGINT)
	defer stopInterrupt()
	ctx, cancel := context.WithCancelCause(interrupt)
	defer cancel(nil)
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	ended := make(chan struct{})
	defer close(ended)
	go func() {
		select {
		case <-term:
			if !fe.Terminate() {
				cancel(agent.ErrStopAndPark)
			}
		case <-ended:
		}
	}()
	defer func() { a.finish(endReason(a.state, session.EndExit), stderr) }()

	loop := &inputLoop{a: ag, fe: fe, onRunEnd: func(err error) { fe.RunEnded(runOutcome(err)) }}
	parked := a.sess.Parked != nil
	fe.Line(a.ready(mode, parked))
	for _, w := range a.startWarnings() {
		fe.Line(warningLine{Type: "warning", Message: w})
	}
	fe.Start(control.Hooks{
		Cancel:   loop.cancelRun,
		SetMode:  func(mode control.Mode) { setMode(g, mode) },
		Detached: func() { a.callerLeft(g) },
	}, parked)
	loop.run(ctx)
	stillParked := a.state.Session().Parked != nil && errors.Is(context.Cause(ctx), agent.ErrStopAndPark)
	if ctx.Err() != nil && !stillParked {
		return exitInterrupted
	}
	return exitOK
}

func (a *app) callerLeft(g *guard.Guard) {
	policy := tui.BackgroundPark
	if g.Yolo() {
		policy = tui.BackgroundYolo
	}
	info := session.LockInfo{PID: os.Getpid(), Mode: session.LockBackground, Policy: string(policy)}
	if err := a.state.SessionLock().Update(info); err != nil {
		slog.Error("cannot update the session lock", "err", err)
	}
	slog.Info("the caller is gone, running in the background", "policy", policy)
}

func (a *app) ready(mode control.Mode, parked bool) readyLine {
	r := readyLine{
		Type:          "ready",
		Protocol:      controlProtocol,
		Version:       version,
		PID:           os.Getpid(),
		SessionID:     a.sess.ID,
		CWD:           a.cwd,
		Model:         a.cfgName,
		ContextWindow: a.mc.ContextWindow,
		Mode:          mode,
		Resumed:       a.resumed,
		Parked:        parked,
		Skills:        []readySkill{},
	}
	for _, sk := range a.skills.Enabled() {
		r.Skills = append(r.Skills, readySkill{Name: sk.Name, Description: sk.Description})
	}
	return r
}
