package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

func gitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runTUI(a *app, yolo, auto bool) int {
	for a.viewerPath != "" {
		takeOver, code := runViewer(a)
		if !takeOver {
			return code
		}
		id := session.IDOf(a.viewerPath)
		a.viewerPath = ""
		if err := a.open(openOptions{id: id}, errOut()); err != nil {
			printErr("%v", err)
			return exitError
		}
	}
	fe := tui.NewFrontend()
	g := a.newGuard(fe)
	g.SetYolo(yolo)

	m := tui.New(fe, a.sess.ID)
	for _, w := range a.guardWarnings() {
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
	m.SetActiveModel(a.cfgName, a.mc.ModelName, a.mc.ContextWindow)
	state := a.state
	m.SetYolo(yolo)

	if err := setupClassifier(g, a.settings, state, a.cwd); err != nil {
		printErr("%v", err)
		a.finish("error", errOut())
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
	a.sess, a.writer, a.lock = nil, nil, nil

	p := tea.NewProgram(m)
	fe.SetProgram(p)

	visionCtx, stopVision := context.WithCancel(context.Background())
	defer stopVision()
	vision := newVisionNotices(visionCtx, state, fe.Emit)
	if !a.needsWizard {
		vision.check(a.cfgName, a.mc)
	}

	activateIn := func(s config.Settings, name string) (config.ModelConfig, error) {
		mc, err := activateModel(state, s, name)
		if err == nil {
			vision.check(name, mc)
		}
		return mc, err
	}
	activate := func(name string) (config.ModelConfig, error) { return activateIn(settings, name) }

	ag := a.newAgent(fe, g, state, fe)
	_, promptView := systemPrompt(settings, a.cwd, a.skills)
	loop := &inputLoop{a: ag, fe: fe}
	ctx, cancel := context.WithCancel(context.Background())
	sigs := watchSignals(cancel, p.Quit)
	defer sigs.close()

	detachMsg := ""
	swapNotice := func(text string) {
		// Emit blocks inside the update loop.
		go fe.Emit(state.Session().ID, agent.Event{Kind: agent.EventNotice, Notice: text})
	}
	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return session.List(a.home, a.cwd)
		},
		ResumeSession: func(l session.Listing) (*session.Session, []*session.Session, error) {
			defer reportUnsaved(state, swapNotice)()
			return resumeSession(state, a.home, a.cwd, l)
		},
		NewSession: func() (string, error) {
			defer reportUnsaved(state, swapNotice)()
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
			if err == nil {
				notice := reloadClassifier(g, state, a.cwd, a.settings, settings, s)
				r.Notice = strings.TrimSpace(r.Notice + " " + notice)
			}
			settings = s
			return r, err
		},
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
			detachMsg = detachMessage(os.Getpid(), used, state.Session().ID, a.logPath) + unreadNote(m.UnreadSubagentMessage())
			return nil
		},
		// Not enterBackground: it turns park into yolo in yolo mode, and this
		// call must stay parked (ADR-031).
		Park: func() {
			fe.Detach(tui.BackgroundPark, nil, "")
			detachMsg = "The call still waits for you. Open the session again with: gohome --session " + state.Session().ID
		},
	})

	repairSaved := false
	if a.needsWizard {
		current, _ := config.ReadObject(a.globalPath)
		opts := tui.WizardOptions{Path: a.globalPath, ProjectPath: a.projectPath, Current: current, Repair: a.repair}
		var onCancel func()
		if a.repair != nil {
			onCancel = func() {
				// Quit blocks inside the update loop.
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

	var wg sync.WaitGroup
	wg.Go(func() { loop.run(ctx) })

	_, runErr := p.Run()
	if runErr != nil {
		slog.Error("tui error", "err", runErr)
	}
	signalled := ctx.Err() != nil || sigs.hungUp()

	if _, detached := fe.Background(); !detached && ctx.Err() == nil && (sigs.hungUp() || terminalLost(runErr)) {
		if queued, active := m.Handover(); active {
			if text := m.UnreadSubagentMessage(); text != "" {
				slog.Warn("a subagent has not read a message yet", "text", text)
			}
			sigs.catchStop()
			hangUp(g, state.SessionLock(), fe, queued, m.CachedSudoPassword())
		}
	}

	stopVision()
	reason := "user_quit"
	if _, detached := fe.Background(); detached {
		reason = waitInBackground(detachMsg, a.logPath, &wg, state)
	} else {
		if runErr != nil && !signalled && !terminalLost(runErr) && !errors.Is(runErr, tea.ErrInterrupted) {
			reason = "error"
		}
		sigs.releaseInterrupts()
		cancel()
		wg.Wait()
	}

	a.finish(endReason(state, reason), errOut())

	slog.Info("gohome exiting")
	code := exitOK
	if reason == "error" {
		printErr("%v", runErr)
		code = exitError
	}
	if a.repair != nil && !repairSaved {
		printErr("config error: %v", a.repair.LoadErr)
		printErr("backup kept at %s", a.repair.BackupPath)
		code = exitError
	}
	return code
}

func configFiles(a *app) tui.ConfigFiles {
	f := tui.ReadConfigFiles(a.globalPath, config.DefaultProjectPath(a.cwd))
	f.ProjectSkipped = a.projectErr
	return f
}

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
	if sameClient(old, s, name) {
		return r, s, nil
	}
	if _, err := activate(s, name); err != nil {
		r.Notice = fmt.Sprintf("Model %q keeps its old settings: %v.", name, err)
		return r, s, nil
	}
	r.Model = &tui.ActiveModel{ConfigName: name, ModelName: mc.ModelName, ContextWindow: mc.ContextWindow}
	return r, s, nil
}

func sameJSON(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

func tuiSkillWarnings(set *skills.Set) []string {
	if set == nil {
		return nil
	}
	set.Warnings = append(set.Warnings, skillCommandWarnings(set)...)
	return set.Warnings
}

func skillCommandWarnings(set *skills.Set) []string {
	var out []string
	for _, sk := range set.Enabled() {
		if tui.IsBuiltinCommand("/" + sk.Name) {
			out = append(out, "Skill "+sk.Name+" has the name of a built-in command: /"+sk.Name+" runs the built-in. The model can still load the skill.")
		}
	}
	return out
}

func skillNames(set *skills.Set) []string {
	var out []string
	for _, sk := range set.Enabled() {
		out = append(out, sk.Name)
	}
	return out
}
