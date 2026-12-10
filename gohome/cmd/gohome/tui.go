package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

// gitBranch returns the current git branch for the given directory, or "" on error.
func gitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// runTUI runs the interactive TUI until the user quits and returns the
// process exit code. yolo and auto are the --yolo and --auto flags.
func runTUI(a *app, yolo, auto bool) int {
	fe := tui.NewFrontend()
	g := a.newGuard(fe)
	g.SetYolo(yolo)

	m := tui.New(fe, a.sess.ID)
	m.SetYoloCallback(g.SetYolo)
	for _, w := range a.wl.Warnings() {
		m.AddTimelineEntry(a.sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: w})
	}
	if a.projectErr != nil {
		m.AddTimelineEntry(a.sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: fmt.Sprintf("Project settings skipped for this run: %v. The file was not changed. Fix it and restart gohome.", a.projectErr)})
	}
	m.SetModelName(a.mc.ModelName)
	// A resumed session also takes the current model config.
	state := agent.NewSessionState(a.sess, a.writer, nil)
	// With the wizard pending there is no model yet; its save callback
	// applies the saved model.
	if !a.needsWizard {
		if err := applyModelConfig(state, a.cfgName, a.mc, a.client); err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			return exitError
		}
		m.SetContextWindow(a.mc.ContextWindow)
	}
	m.SetYolo(yolo)

	// Auto mode classifier. Set even when --auto is off, so /auto works.
	if err := setupClassifier(g, a.settings, state, a.cwd); err != nil {
		fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
		return exitError
	}
	g.SetAuto(auto)
	m.SetAuto(auto)
	m.SetAutoCallback(g.SetAuto)

	settings := a.settings
	m.SetContextThresholds(settings.ContextWarnPct, settings.ContextCritPct)
	m.SetRenderThrottleMs(settings.RenderThrottleMs)
	m.SetSettings(settings)
	m.SetTheme(settings.Theme)
	m.SetGitBranch(gitBranch(a.cwd))
	m.SetProjectDir(filepath.Base(a.cwd))
	m.SetCWD(a.cwd)
	m.SetHomeDir(a.userHome)
	clipDir := filepath.Join(a.home, clipboard.DirName)
	m.SetClipboardDir(clipDir)
	if err := clipboard.Clean(clipDir, 24*time.Hour, time.Now()); err != nil {
		slog.Debug("clipboard cleanup failed", "err", err)
	}
	m.SetConfigName(a.cfgName)
	if a.resumed {
		m.LoadResumedSession(a.sess.ID, a.sess.History, loadChildren(a.home, a.cwd, a.sess.ID))
		m.SetSessionUsage(a.sess.ID, a.sess.LastUsage)
	}

	p := tea.NewProgram(m)
	fe.SetProgram(p)

	// The vision check runs in the background and only shows a notice.
	// It starts after SetProgram, so its notice can reach the TUI.
	visionCtx, stopVision := context.WithCancel(context.Background())
	defer stopVision()
	vision := newVisionNotices(visionCtx, state, fe.Emit)
	if !a.needsWizard {
		vision.check(a.cfgName, a.mc)
	}

	ag := a.newAgent(fe, g, state)
	// The agent prompt is built once at startup (or after the setup
	// wizard), so /systemprompt shows the same settings.
	_, promptView := systemPrompt(settings, a.cwd)
	loop := &inputLoop{a: ag, fe: fe}

	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return session.List(a.home, a.cwd)
		},
		ResumeSession: func(id string) (*session.Session, []*session.Session, error) {
			return resumeSession(state, a.home, a.cwd, id)
		},
		NewSession: func() (string, error) {
			return newSession(state, a.home, a.cwd, a.created)
		},
		SetModel: func(name string) (string, int, error) {
			mc, err := activateModel(state, settings, name)
			if err != nil {
				return "", 0, err
			}
			vision.check(name, mc)
			return mc.ModelName, mc.ContextWindow, nil
		},
		SystemPrompt: func() string { return promptView },
		OpenConfig: func() (config.AnnotatedSettings, error) {
			ann, err := config.LoadAnnotated(a.globalPath, a.projectPath)
			// A skipped project file is still offered for editing.
			ann.ProjectPath = config.DefaultProjectPath(a.cwd)
			return ann, err
		},
		// CancelSession cancels the main run. A queued session swap is
		// kept: the TUI already shows the new session, and the input loop
		// applies it when the run ends.
		CancelSession: func(string) { loop.cancelRun() },
	})

	// Shutdown ordering:
	//   1. p.Run() returns when the user quits the TUI (Ctrl+C / /quit),
	//      or a SIGINT/SIGTERM arrives and calls cancel() + p.Quit().
	//   2. cancel() unblocks AwaitUserInput and any in-flight run.
	//   3. wg.Wait() ensures the agent goroutine has exited before we proceed.
	//   4. session_end is emitted, writer is closed (flushes all queued JSONL),
	//      then the log file is closed. How long this takes depends on how fast
	//      in-flight tool calls stop after cancel.
	ctx, cancel := context.WithCancel(context.Background())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
		p.Quit()
	}()

	// If no model configs exist, or the global settings file is broken, show
	// the setup wizard before starting the agent loop.
	repairSaved := false
	if a.needsWizard {
		current, _ := config.ReadObject(a.globalPath) // nil when not a JSON object
		opts := tui.WizardOptions{Path: a.globalPath, ProjectPath: a.projectPath, Current: current, Repair: a.repair}
		var onCancel func()
		if a.repair != nil {
			// Cancelling a repair exits with the load error.
			onCancel = func() {
				// This runs inside the update loop, and Quit sends to that
				// loop, so it must not block here.
				go p.Quit()
			}
		}
		m.ShowStartupWizard(opts, func(path string, dropped []string) {
			fail := func(msg string, err error) {
				slog.Error("setup wizard apply failed", "msg", msg, "err", err)
				m.ShowNotice(fmt.Sprintf("%s: %v", msg, err))
			}
			reloaded, err := config.Load(a.globalPath, a.projectPath)
			if err != nil {
				fail("Could not load saved config", err)
				return
			}
			settings = reloaded.WithDefaults()
			m.SetSettings(settings)
			// No turn has run yet, so the new prompt and theme apply now.
			ag.Prompt, promptView = systemPrompt(settings, a.cwd)
			m.SetTheme(settings.Theme)
			if a.repair != nil {
				repairSaved = true
				if len(dropped) > 0 {
					m.ShowNotice(fmt.Sprintf("Dropped settings that did not load: %s (see %s)", strings.Join(dropped, ", "), a.repair.BackupPath))
				}
				m.ShowNotice("Settings repaired. The model, system prompt and theme apply now; other settings (shell, web search, auto mode, compaction) apply after a restart.")
			}
			name := settings.DefaultModel
			if _, ok := settings.ModelConfig[name]; !ok {
				fail("Saved config is unusable", fmt.Errorf("model %q not found; run /config, then restart gohome", name))
				return
			}
			mc, err := activateModel(state, settings, name)
			if err != nil {
				fail("Could not set up the model", err)
				return
			}
			m.SetModelName(mc.ModelName)
			m.SetConfigName(name)
			m.SetContextWindow(mc.ContextWindow)
			vision.check(name, mc)
		}, onCancel)
	}

	// Agent driver goroutine: waits for user input and runs the agent.
	var wg sync.WaitGroup
	wg.Go(func() { loop.run(ctx) })

	// Run TUI in the main goroutine (blocks until user quits or signal).
	if _, err := p.Run(); err != nil {
		slog.Error("tui error", "err", err)
	}

	// Shutdown sequence: stop signal delivery so the goroutine can exit, cancel
	// the context, then wait for the agent goroutine before flushing JSONL.
	signal.Stop(sigCh)
	cancel()
	stopVision()
	wg.Wait()

	state.Writer().Emit(session.SessionEnd{Reason: "user_quit"})
	closeWriter(state.Writer(), os.Stderr)
	a.created.removeBlank()

	if a.logFile != nil {
		slog.Info("gohome exiting")
	}
	// Leaving a repair without saving (Esc, Cancel or Ctrl+C) exits with the
	// load error.
	if a.repair != nil && !repairSaved {
		fmt.Fprintf(os.Stderr, "gohome: config error: %v\n", a.repair.LoadErr)
		fmt.Fprintf(os.Stderr, "gohome: backup kept at %s\n", a.repair.BackupPath)
		return exitError
	}
	return exitOK
}
