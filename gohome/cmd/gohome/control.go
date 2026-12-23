package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/control"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// controlProtocol is the version of the --control protocol.
const controlProtocol = 1

// controlFlags are the flags --control takes. A new flag is refused until it is
// added here.
var controlFlags = []string{"control", "cwd", "session", "resume", "model", "auto", "yolo"}

// checkControl checks a start with --control on the system goos, where set
// holds the names of the flags given. With an error it returns the exit code.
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

// readyLine is the first line of --control on stdout.
type readyLine struct {
	Type          string       `json:"type"`
	Protocol      int          `json:"protocol"`
	Version       string       `json:"version"`
	PID           int          `json:"pid"`
	SessionID     string       `json:"session_id"`
	CWD           string       `json:"cwd"`
	Model         string       `json:"model"` // the name --model takes
	ContextWindow int          `json:"context_window"`
	Mode          string       `json:"mode"`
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

// controlMode is the approval mode for the --yolo and --auto flags.
func controlMode(yolo, auto bool) string {
	switch {
	case yolo:
		return "yolo"
	case auto:
		return "auto"
	}
	return "ask"
}

// setMode puts g in mode: ask, auto or yolo.
func setMode(g *guard.Guard, mode string) {
	switch mode {
	case "yolo":
		g.SetYolo(true)
	case "auto":
		g.SetAuto(true)
	default:
		g.SetYolo(false)
		g.SetAuto(false)
	}
}

// runControl runs the session of a for the program at the other end of stdin
// and stdout (ADR-032), and returns the process exit code. Nothing is written
// to stdout when it cannot start.
func runControl(a *app, mode, sudoPassword string, stdin io.Reader, stdout, stderr io.Writer) int {
	fe := control.New(stdin, stdout, a.sess.ID, sudoPassword)
	g := a.newGuard(fe)
	// Set in every mode, so set_mode auto works.
	if err := setupClassifier(g, a.settings, a.state, a.cwd); err != nil {
		_, _ = fmt.Fprintf(stderr, "gohome: %v\n", err)
		a.finish("error", stderr)
		return exitError
	}
	setMode(g, mode)
	ag := a.newAgent(fe, g, a.state, fe)

	// ctx ends only with a signal. Both signals are caught until the session is
	// saved. SIGINT does not go through the frontend, which can be blocked by a
	// caller that does not read stdout.
	interrupt, stopInterrupt := signal.NotifyContext(context.Background(), syscall.SIGINT)
	defer stopInterrupt()
	ctx, cancel := context.WithCancel(interrupt)
	defer cancel()
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	defer func() {
		signal.Stop(term)
		close(term)
	}()
	go func() {
		// Only the first one counts: a second must not cancel a run that parks.
		if _, ok := <-term; ok && !fe.Terminate() {
			cancel()
		}
	}()
	defer a.finish("exit", stderr)

	loop := &inputLoop{a: ag, fe: fe, onRunEnd: func(err error) { fe.RunEnded(runOutcome(err)) }}
	parked := a.sess.Parked != nil
	fe.Line(a.ready(mode, parked))
	for _, w := range a.startWarnings() {
		fe.Line(warningLine{Type: "warning", Message: w})
	}
	fe.Start(control.Hooks{
		Cancel: loop.cancelRunOrNext,
		SetMode: func(mode string) error {
			setMode(g, mode)
			return nil
		},
		Detached: func() {}, // the run goes on without a caller
		Ended:    loop.dropCancel,
	}, parked)
	loop.run(ctx)
	if ctx.Err() != nil {
		return exitInterrupted
	}
	return exitOK
}

// ready describes the session of a for the caller.
func (a *app) ready(mode string, parked bool) readyLine {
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
		Skills:        []readySkill{}, // never null
	}
	for _, sk := range a.skills.Enabled() {
		r.Skills = append(r.Skills, readySkill{Name: sk.Name, Description: sk.Description})
	}
	return r
}

// runOutcome is the outcome and error text of run_end for the error of a run.
func runOutcome(err error) (outcome, text string) {
	switch {
	case err == nil:
		return "done", ""
	case errors.Is(err, tools.ErrParked):
		return "parked", ""
	case errors.Is(err, agent.ErrToolDenied):
		return "denied", ""
	case errors.Is(err, context.Canceled):
		return "cancelled", ""
	}
	return "error", err.Error()
}
