package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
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
// policy is unused and "" is returned.
func resolveApprove(approve string, approveSet, yolo, auto bool, prompt string) (headless.Policy, error) {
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

// headlessRun holds what runHeadless needs from main.
type headlessRun struct {
	prompt       string
	verbose      bool
	silent       bool // no notices or denied lines on stderr
	policy       headless.Policy
	sudoPassword string

	home, cwd string
	settings  config.Settings
	cfgName   string
	mc        config.ModelConfig
	client    common.Client
	wl        *guard.Whitelist
	dl        *guard.Denylist
	registry  *tools.Registry
	sess      *session.Session
	writer    *session.Writer
	logFile   *os.File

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
		_ = closeWriter(r.writer, r.stderr)
		if r.logFile != nil {
			_ = r.logFile.Close()
		}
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
		hfe = headless.NewFrontend(r.prompt, r.verbose, r.stdout, opts)
	}
	hfe.SetMainSession(r.sess.ID)

	g := guard.NewGuard(r.wl, hfe, r.dl)
	g.SetConfigDirs(r.home, filepath.Join(r.cwd, ".gohome"))

	state := agent.NewSessionState(r.sess, r.writer, nil)
	if _, err := applyModelConfig(state, r.cfgName, r.mc, r.client); err != nil {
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

	systemPrompt := defaultSystemPrompt
	if r.settings.SystemPrompt != "" {
		systemPrompt = r.settings.SystemPrompt
	}
	a := &agent.Agent{
		Tools:         r.registry,
		Guard:         g,
		Frontend:      hfe,
		State:         state,
		System:        systemPrompt,
		Env:           agent.EnvBlock(r.cwd),
		CompactCfg:    compactConfig(r.settings),
		CompactPrompt: r.settings.AutoCompactPrompt,
		Home:          r.home,
	}
	a.RegisterSubagentTool()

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

	addUserMessage := func(text string) {
		content := []common.Block{{Kind: common.BlockText, Text: text}}
		r.sess.History = append(r.sess.History, common.Message{Role: common.RoleUser, Content: content})
		r.writer.Emit(session.UserMessage{Content: content})
	}

	hadErr := false
	if jsonl {
		for {
			text, err := hfe.AwaitUserInput(ctx)
			if err != nil {
				break
			}
			addUserMessage(text)
			runErr := a.Run(ctx, r.sess)
			r.writer.Emit(session.TurnDone{SessionID: r.sess.ID})
			if ctx.Err() != nil {
				break
			}
			// The agent has already emitted the error event; keep reading.
			if isRunError(runErr) {
				hadErr = true
				slog.Error("agent run failed", "err", runErr)
			}
		}
	} else {
		addUserMessage(r.prompt)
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
