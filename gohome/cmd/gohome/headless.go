package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// Process exit codes.
const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitRefused     = 3
	exitInterrupted = 130
)

// sudoPasswordEnv names the env var that holds the sudo password for
// headless runs.
const sudoPasswordEnv = "GOHOME_SUDO_PASSWORD"

// takeSudoPasswordEnv returns GOHOME_SUDO_PASSWORD and removes it from the
// environment, so child processes do not inherit it. The value stays readable
// by other processes of the same user through gohome's initial process
// environment (ps eww, /proc/<pid>/environ).
func takeSudoPasswordEnv() string {
	pw := os.Getenv(sudoPasswordEnv)
	_ = os.Unsetenv(sudoPasswordEnv)
	return pw
}

// resolveApprove returns the headless approval policy for the flags.
// approveSet reports whether --approve was given. Without --prompt the
// policy is unused and "" is returned. It also rejects --auto with --yolo,
// before any other check.
func resolveApprove(approve string, approveSet, yolo, auto bool, prompt string) (headless.Policy, error) {
	if auto && yolo {
		return "", errors.New("--auto and --yolo cannot be used together")
	}
	if prompt == "" {
		if approveSet {
			return "", errors.New("--approve requires --prompt")
		}
		return "", nil
	}
	if auto {
		return "", errors.New("--auto cannot be used with --prompt; use --approve=auto")
	}
	policy := headless.PolicyDeny
	if yolo {
		policy = headless.PolicyYolo
	}
	if approveSet {
		p, err := headless.ParsePolicy(approve)
		if err != nil {
			return "", err
		}
		if yolo && p != headless.PolicyYolo {
			return "", fmt.Errorf("--yolo cannot be used with --approve=%s", p)
		}
		policy = p
	}
	if policy == headless.PolicyAsk && prompt != "-" {
		return "", errors.New("--approve=ask requires --prompt -")
	}
	return policy, nil
}

// checkImageFlags checks the --image flags against the --prompt value and
// returns the image paths as absolute paths. It runs before any session file
// or model request is made.
func checkImageFlags(images []string, prompt string) ([]string, error) {
	if len(images) == 0 {
		return nil, nil
	}
	switch prompt {
	case "":
		return nil, errors.New("--image requires --prompt")
	case "-":
		return nil, errors.New("--image cannot be used with --prompt -; use the images field")
	}
	out := make([]string, 0, len(images))
	for _, p := range images {
		abs, err := filepath.Abs(p)
		if err == nil {
			err = imgpkg.Check(abs)
		}
		if err != nil {
			return nil, fmt.Errorf("--image %s: %w", p, err)
		}
		out = append(out, abs)
	}
	return out, nil
}

// imageFlags is the repeatable --image flag.
type imageFlags []string

func (i *imageFlags) String() string { return strings.Join(*i, ",") }

func (i *imageFlags) Set(v string) error {
	*i = append(*i, v)
	return nil
}

// headlessExitCode picks the exit code at the end of a headless run.
func headlessExitCode(interrupted, hadErr bool, refused int) int {
	switch {
	case interrupted:
		return exitInterrupted
	case hadErr:
		return exitError
	case refused > 0:
		return exitRefused
	default:
		return exitOK
	}
}

// isRunError reports whether err from agent.Run is a failure. A cancel or a
// call the caller denied is not.
func isRunError(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, agent.ErrToolDenied)
}

// headlessRun holds what runHeadless needs: the app and the headless flags.
type headlessRun struct {
	*app

	prompt       string
	images       []string // absolute paths from --image, checked by checkImageFlags
	verbose      bool
	silent       bool // no notices or denied lines on stderr
	policy       headless.Policy
	sudoPassword string

	stdin          io.Reader
	stdout, stderr io.Writer
}

// runHeadless runs the agent without the TUI for --prompt and returns the
// process exit code.
func runHeadless(r headlessRun) int {
	jsonl := r.prompt == "-"
	endReason := "exit"
	if !jsonl {
		endReason = "prompt_done"
	}
	defer func() {
		r.writer.Emit(session.SessionEnd{Reason: endReason})
		closeWriter(r.writer, r.stderr)
		// A JSONL session that never got input is left blank.
		r.created.removeBlank()
	}()

	for _, w := range r.wl.Warnings() {
		_, _ = fmt.Fprintf(r.stderr, "gohome: %s\n", w)
	}

	opts := headless.Options{Policy: r.policy, SudoPassword: r.sudoPassword, Stderr: r.stderr}
	if r.silent {
		opts.Stderr = nil
	}
	var hfe *headless.Frontend
	if jsonl {
		hfe = headless.NewInteractiveFrontend(r.stdin, true, r.stdout, opts)
	} else {
		hfe = headless.NewFrontend(r.verbose, r.stdout, opts)
	}
	hfe.SetMainSession(r.sess.ID)

	g := r.newGuard(hfe)

	state := agent.NewSessionState(r.sess, r.writer, nil)
	if err := applyModelConfig(state, r.cfgName, r.mc, r.client); err != nil {
		_, _ = fmt.Fprintf(r.stderr, "gohome: %v\n", err)
		return exitError
	}

	switch r.policy {
	case headless.PolicyYolo:
		g.SetYolo(true)
	case headless.PolicyAuto:
		if err := setupClassifier(g, r.settings, state, r.cwd); err != nil {
			_, _ = fmt.Fprintf(r.stderr, "gohome: %v\n", err)
			return exitError
		}
		g.SetAuto(true)
	}

	a := r.newAgent(hfe, g, state)

	ctx, cancel := context.WithCancel(context.Background())
	hfe.SetCancel(cancel)
	var interrupted atomic.Bool
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		if _, ok := <-sigCh; ok {
			interrupted.Store(true)
			cancel()
		}
	}()

	hadErr := false
	if jsonl {
		// The same input loop as the TUI. After an error the agent has
		// already emitted the error event, so the loop keeps reading.
		loop := &inputLoop{a: a, fe: hfe, onRunEnd: func(err error) {
			if isRunError(err) {
				hadErr = true
			}
		}}
		loop.run(ctx)
	} else {
		a.AddUserMessage(r.sess, agent.UserInput{Text: r.prompt, Images: r.images})
		runErr := a.Run(ctx, r.sess)
		if !r.verbose {
			text := strings.TrimLeft(hfe.FinalText(), "\n")
			if text != "" {
				_, _ = fmt.Fprint(r.stdout, text)
				if !strings.HasSuffix(text, "\n") {
					_, _ = fmt.Fprintln(r.stdout)
				}
			}
		}
		if isRunError(runErr) {
			hadErr = true
			_, _ = fmt.Fprintf(r.stderr, "gohome: agent error: %v\n", runErr)
		}
	}

	signal.Stop(sigCh)
	close(sigCh)
	cancel()
	return headlessExitCode(interrupted.Load(), hadErr, hfe.RefusedCount())
}
