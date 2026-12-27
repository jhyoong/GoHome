package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitRefused     = 3
	exitInterrupted = 130
)

const sudoPasswordEnv = "GOHOME_SUDO_PASSWORD"

const signalGrace = 500 * time.Millisecond

func takeSudoPasswordEnv() string {
	pw := os.Getenv(sudoPasswordEnv)
	_ = os.Unsetenv(sudoPasswordEnv)
	return pw
}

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

func checkImageFlags(images []string, prompt string) ([]imgpkg.Prepared, error) {
	if len(images) == 0 {
		return nil, nil
	}
	switch prompt {
	case "":
		return nil, errors.New("--image requires --prompt")
	case "-":
		return nil, errors.New("--image cannot be used with --prompt -; use the images field")
	}
	out, err := imgpkg.PreparePaths(images)
	if err != nil {
		return nil, fmt.Errorf("--image %w", err)
	}
	return out, nil
}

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

type headlessRun struct {
	*app

	prompt       string
	images       []imgpkg.Prepared
	verbose      bool
	silent       bool
	policy       headless.Policy
	sudoPassword string

	stdin          io.Reader
	stdout, stderr io.Writer
}

func runHeadless(r headlessRun) int {
	r.stderr = headless.TerminalWriter(r.stderr)
	jsonl := r.prompt == "-"
	endReason := session.EndExit
	if !jsonl {
		endReason = session.EndPromptDone
	}
	defer func() { r.finish(endReason, r.stderr) }()

	for _, w := range r.startWarnings() {
		_, _ = fmt.Fprintf(r.stderr, "gohome: %s\n", w)
	}

	opts := headless.Options{Policy: r.policy, SudoPassword: r.sudoPassword, Stderr: r.stderr}
	if r.silent {
		opts.Stderr = nil
	}
	var hfe *headless.Frontend
	if jsonl {
		hfe = headless.NewInteractiveFrontend(r.stdin, r.stdout, opts)
	} else {
		hfe = headless.NewFrontend(r.verbose, r.stdout, opts)
	}
	hfe.SetMainSession(r.sess.ID)

	g := r.newGuard(hfe)

	state := r.state

	switch r.policy {
	case headless.PolicyYolo:
		g.SetYolo(true)
	case headless.PolicyAuto:
		if err := setupClassifier(g, r.settings, state, r.cwd); err != nil {
			_, _ = fmt.Fprintf(r.stderr, "gohome: %v\n", err)
			endReason = session.EndError
			return exitError
		}
		g.SetAuto(true)
	}

	var asker tools.Asker
	if r.policy == headless.PolicyAsk {
		asker = hfe
	}
	a := r.newAgent(hfe, g, state, asker)

	ctx, cancel := context.WithCancel(context.Background())
	hfe.SetCancel(cancel)
	var interrupted atomic.Bool
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		if _, ok := <-sigCh; ok {
			interrupted.Store(true)
			cancel()
			time.Sleep(signalGrace)
			signal.Stop(sigCh)
		}
	}()

	hadErr := false
	if jsonl {
		loop := &inputLoop{a: a, fe: hfe, onRunEnd: func(err error) {
			if outcome, _ := runOutcome(err); outcome == outcomeError {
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
		if outcome, text := runOutcome(runErr); outcome == outcomeError {
			hadErr = true
			_, _ = fmt.Fprintf(r.stderr, "gohome: agent error: %s\n", text)
		}
	}

	if !interrupted.Load() {
		signal.Stop(sigCh)
		close(sigCh)
	}
	cancel()
	return headlessExitCode(interrupted.Load(), hadErr, hfe.RefusedCount())
}
