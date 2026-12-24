package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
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
// process exit code. When the session of a runs in the background in another
// process, it shows the viewer first. yolo and auto are the --yolo and --auto flags.
func runTUI(a *app, yolo, auto bool) int {
	// A run in the background is watched first. When it parks or ends, the
	// session is opened here as in a normal resume. In between, another process
	// can take it and send it to the background again: that run is watched too.
	for a.viewerPath != "" {
		takeOver, code := runViewer(a)
		if !takeOver {
			return code
		}
		id := session.IDOf(a.viewerPath)
		a.viewerPath = ""
		if err := a.open(openOptions{id: id}, os.Stderr); err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			return exitError
		}
	}
	fe := tui.NewFrontend()
	g := a.newGuard(fe)
	g.SetYolo(yolo)

	m := tui.New(fe, a.sess.ID)
	for _, w := range a.wl.Warnings() {
		m.AddTimelineEntry(a.sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: w})
	}
	for _, w := range tuiSkillWarnings(a.skills) {
		m.AddTimelineEntry(a.sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: w})
	}
	m.SetSkillNames(skillNames(a.skills))
	if a.projectErr != nil {
		m.AddTimelineEntry(a.sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: fmt.Sprintf("Project settings skipped for this run: %v. The file was not changed. Fix it and restart gohome.", a.projectErr)})
	}
	if msg := logindNotice(); msg != "" {
		m.AddTimelineEntry(a.sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: msg})
	}
	// With the wizard pending the model config is empty: the context window
	// stays the default until the wizard saves a model.
	m.SetActiveModel(a.cfgName, a.mc.ModelName, a.mc.ContextWindow)
	state := a.state
	m.SetYolo(yolo)

	// Auto mode classifier. Set even when --auto is off, so /auto works.
	if err := setupClassifier(g, a.settings, state, a.cwd); err != nil {
		fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
		a.finish("error", os.Stderr)
		return exitError
	}
	g.SetAuto(auto)
	m.SetAuto(auto)

	settings := a.settings
	m.SetSettings(settings)
	m.SetTheme(settings.Theme)
	m.SetGitBranch(gitBranch(a.cwd))
	m.SetCWD(a.cwd)
	m.SetHomeDir(a.userHome)
	clipDir := filepath.Join(a.home, clipboard.DirName)
	m.SetClipboardDir(clipDir)
	if err := clipboard.Clean(clipDir, 24*time.Hour, time.Now()); err != nil {
		slog.Debug("clipboard cleanup failed", "err", err)
	}
	if a.resumed {
		m.ShowResumed(a.sess, loadChildren(a.home, a.cwd, a.sess.ID))
	}
	// state owns the session from here. Drop the app's references, so the
	// startup session can be freed after a /new or /resume.
	a.sess, a.writer, a.lock = nil, nil, nil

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

	// activateIn makes model config name in s the active model and starts
	// its vision check (after a settings reload). activate does the same with
	// settings (/model and the setup wizard); it reads settings when called,
	// so it sees the settings the wizard or a reload saved.
	activateIn := func(s config.Settings, name string) (config.ModelConfig, error) {
		mc, err := activateModel(state, s, name)
		if err == nil {
			vision.check(name, mc)
		}
		return mc, err
	}
	activate := func(name string) (config.ModelConfig, error) { return activateIn(settings, name) }

	ag := a.newAgent(fe, g, state, fe)
	// The agent prompt is built once at startup (or after the setup
	// wizard), so /systemprompt shows the same settings.
	_, promptView := systemPrompt(settings, a.cwd, a.skills)
	loop := &inputLoop{a: ag, fe: fe}
	ctx, cancel := context.WithCancel(context.Background())
	sigs := watchSignals(cancel, p.Quit)
	defer sigs.close()

	// detachMsg is printed after the TUI has ended. The Background and Park
	// callbacks set it.
	detachMsg := ""
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return session.List(a.home, a.cwd)
		},
		ResumeSession: func(l session.Listing) (*session.Session, []*session.Session, error) {
			return resumeSession(state, a.home, a.cwd, l)
		},
		NewSession: func() (string, error) {
			return newSession(state, a.home, a.cwd, a.created)
		},
		SetModel: func(name string) (string, int, error) {
			mc, err := activate(name)
			return mc.ModelName, mc.ContextWindow, err
		},
		SystemPrompt: func() string { return promptView },
		Skills:       func() string { return a.skills.Describe(a.settings.SkillsEnabled()) },
		OpenConfig: func() (tui.ConfigFiles, error) {
			return configFiles(a), nil
		},
		ReloadSettings: func() (tui.Reloaded, error) {
			r, s, err := reloadSettings(state, a.settings, settings, a.globalPath, a.projectPath, activateIn)
			settings = s
			return r, err
		},
		// CancelSession cancels the main run. A queued session swap is
		// kept: the TUI already shows the new session, and the input loop
		// applies it when the run ends.
		CancelSession: loop.cancelRun,
		Yolo:          g.SetYolo,
		Auto:          g.SetAuto,
		Background: func(p tui.BackgroundPolicy, queued []agent.UserInput) error {
			if !backgroundSupported {
				return errNoBackground
			}
			used, err := enterBackground(g, state.SessionLock(), fe, p, queued, m.CachedSudoPassword())
			if err != nil {
				return err
			}
			sigs.catchStop()
			detachMsg = detachMessage(os.Getpid(), used, state.Session().ID, a.logPath)
			return nil
		},
		// The run ends at the call at once, so the lock stays as it is. Not
		// enterBackground: that turns park into yolo in yolo mode.
		Park: func() {
			fe.Detach(tui.BackgroundPark, nil, "")
			detachMsg = "The call still waits for you. Open the session again with: gohome --session " + state.Session().ID
		},
	})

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
			ag.Prompt, promptView = systemPrompt(settings, a.cwd, a.skills)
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
			mc, err := activate(name)
			if err != nil {
				fail("Could not set up the model", err)
				return
			}
			m.SetActiveModel(name, mc.ModelName, mc.ContextWindow)
		}, onCancel)
	}

	// Agent driver goroutine: waits for user input and runs the agent.
	var wg sync.WaitGroup
	wg.Go(func() { loop.run(ctx) })

	// Shutdown ordering:
	//   1. p.Run() returns when the user quits the TUI (Ctrl+C / /quit),
	//      a SIGINT/SIGTERM arrives and calls cancel() + p.Quit(), the
	//      session goes to the background (/background), or the terminal is
	//      lost.
	//   2. cancel() unblocks AwaitUserInput and any in-flight run. In the
	//      background it is not called: the run goes on without a screen, and
	//      the input loop ends when the run and the queued messages are done.
	//   3. wg.Wait() ensures the agent goroutine has exited before we proceed.
	//   4. session_end is emitted, writer is closed (flushes all queued JSONL),
	//      then the log file is closed. How long this takes depends on how fast
	//      in-flight tool calls stop after cancel.
	//
	// Run TUI in the main goroutine (blocks until user quits or signal).
	_, runErr := p.Run()
	if runErr != nil {
		slog.Error("tui error", "err", runErr)
	}

	// The terminal is gone: a run that is active goes on in the background.
	// After a SIGINT or SIGTERM (ctx is cancelled) it does not. The Model is
	// not in use any more, so it can be read here.
	if _, detached := fe.Background(); !detached && ctx.Err() == nil && (sigs.hungUp() || terminalLost(runErr)) {
		if queued, active := m.Handover(); active {
			sigs.catchStop()
			hangUp(g, state.SessionLock(), fe, queued, m.CachedSudoPassword())
		}
	}

	stopVision()
	reason := "user_quit"
	if _, detached := fe.Background(); detached {
		reason = waitInBackground(detachMsg, a.logPath, &wg, state)
	} else {
		// Shutdown sequence: cancel the context, then wait for the agent
		// goroutine before flushing JSONL.
		sigs.releaseInterrupts()
		cancel()
		wg.Wait()
	}

	a.finish(reason, os.Stderr)

	slog.Info("gohome exiting")
	// Leaving a repair without saving (Esc, Cancel or Ctrl+C) exits with the
	// load error.
	if a.repair != nil && !repairSaved {
		fmt.Fprintf(os.Stderr, "gohome: config error: %v\n", a.repair.LoadErr)
		fmt.Fprintf(os.Stderr, "gohome: backup kept at %s\n", a.repair.BackupPath)
		return exitError
	}
	return exitOK
}

// configFiles reads the settings files for /config. A project file skipped
// at startup is still offered for editing.
func configFiles(a *app) tui.ConfigFiles {
	f := tui.ConfigFiles{
		GlobalPath:     a.globalPath,
		ProjectPath:    config.DefaultProjectPath(a.cwd),
		ProjectSkipped: a.projectErr,
	}
	f.Global, f.GlobalErr = config.ReadObject(f.GlobalPath)
	f.Project, f.ProjectErr = config.ReadObject(f.ProjectPath)
	return f
}

// reloadSettings loads the settings files again (projectPath is "" when the
// project file was skipped at startup) and returns what changed, with the
// new settings. Restart-only changes are measured from base, the settings
// at startup; the rest from old, the last loaded settings. When the active
// model's config or the retry settings changed, it rebuilds the active client with activate, which gets
// the new settings; when that fails the old client stays and Notice says
// why. On a load error it returns old.
func reloadSettings(state *agent.SessionState, base, old config.Settings, globalPath, projectPath string, activate func(config.Settings, string) (config.ModelConfig, error)) (tui.Reloaded, config.Settings, error) {
	loaded, err := config.Load(globalPath, projectPath)
	if err != nil {
		return tui.Reloaded{}, old, err
	}
	s := loaded.WithDefaults()
	old = old.WithDefaults()
	r := tui.Reloaded{Settings: s, Restart: config.RestartChanges(base.WithDefaults(), s), Changed: !sameJSON(old, s)}
	name := state.ModelSettings().ConfigName
	if name == "" {
		return r, s, nil
	}
	mc, ok := s.ModelConfig[name]
	if !ok {
		r.Notice = fmt.Sprintf("Active model %q was removed from settings; pick another with /model.", name)
		return r, s, nil
	}
	if sameJSON(mc, old.ModelConfig[name]) && sameJSON(s.Retry, old.Retry) {
		return r, s, nil
	}
	if _, err := activate(s, name); err != nil {
		r.Notice = fmt.Sprintf("Model %q keeps its old settings: %v.", name, err)
		return r, s, nil
	}
	r.Model = &tui.ActiveModel{ConfigName: name, ModelName: mc.ModelName, ContextWindow: mc.ContextWindow}
	return r, s, nil
}

// sameJSON reports whether a and b marshal to the same JSON.
func sameJSON(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// tuiSkillWarnings adds the built-in name warnings to the warnings of set, so
// /skills shows them again, and returns all of them for the startup notices.
// It runs once, before the set is shared.
func tuiSkillWarnings(set *skills.Set) []string {
	if set == nil {
		return nil
	}
	set.Warnings = append(set.Warnings, skillCommandWarnings(set)...)
	return set.Warnings
}

// skillCommandWarnings returns a notice for each enabled skill whose name is
// a built-in slash command: typing /<name> runs the built-in.
func skillCommandWarnings(set *skills.Set) []string {
	var out []string
	for _, sk := range set.Enabled() {
		if tui.IsBuiltinCommand("/" + sk.Name) {
			out = append(out, "Skill "+sk.Name+" has the name of a built-in command: /"+sk.Name+" runs the built-in. The model can still load the skill.")
		}
	}
	return out
}

// skillNames returns the names of the enabled skills of set.
func skillNames(set *skills.Set) []string {
	var out []string
	for _, sk := range set.Enabled() {
		out = append(out, sk.Name)
	}
	return out
}
