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
	"github.com/jhyoong/GoHome/gohome/internal/guard"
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

type tuiRun struct {
	*app

	m      *tui.Model
	fe     *tui.Frontend
	g      *guard.Guard
	ag     *agent.Agent
	vision *visionNotices
	sigs   *signalWatch

	current     config.Settings
	promptView  string
	detachMsg   string
	repairSaved bool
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
		a.finish(session.EndError, errOut())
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

	ag := a.newAgent(fe, g, state, fe)
	loop := &inputLoop{a: ag, fe: fe}
	ctx, cancel := context.WithCancel(context.Background())
	sigs := watchSignals(cancel, p.Quit)
	defer sigs.close()

	r := &tuiRun{app: a, m: m, fe: fe, g: g, ag: ag, vision: vision, sigs: sigs, current: settings}
	_, r.promptView = systemPrompt(settings, a.cwd, a.skills)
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
			mc, err := r.activate(r.current, name)
			return mc.ModelName, mc.ContextWindow, err
		},
		SystemPrompt: func() string { return r.promptView },
		Skills:       func() string { return a.skills.Describe(a.settings.SkillsEnabled()) },
		OpenConfig: func() (tui.ConfigFiles, error) {
			return configFiles(a), nil
		},
		ReloadSettings: func() (tui.Reloaded, error) {
			rel, s, err := reloadSettings(state, a.settings, r.current, a.globalPath, a.projectPath, r.activate)
			if err == nil {
				notice := reloadClassifier(g, state, a.cwd, a.settings, r.current, s)
				rel.Notice = strings.TrimSpace(rel.Notice + " " + notice)
			}
			r.current = s
			return rel, err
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
			r.detachMsg = detachMessage(os.Getpid(), used, state.Session().ID, a.logPath) + unreadNote(m.UnreadSubagentMessage())
			return nil
		},
		// Not enterBackground: it turns park into yolo in yolo mode, and this
		// call must stay parked (ADR-031).
		Park: func() {
			fe.Detach(tui.BackgroundPark, nil, "")
			r.detachMsg = "The call still waits for you. Open the session again with: gohome --session " + state.Session().ID
		},
	})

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
		m.ShowStartupWizard(opts, r.wizardSaved, onCancel)
	}

	var wg sync.WaitGroup
	wg.Go(func() { loop.run(ctx) })

	_, runErr := p.Run()
	if runErr != nil {
		slog.Error("tui error", "err", runErr)
	}
	signalled := ctx.Err() != nil || sigs.hungUp()
	r.leaveIfHungUp(ctx, runErr)

	stopVision()
	reason := r.shutdown(cancel, &wg, runErr, signalled)
	return r.exitCode(reason, runErr)
}

func (r *tuiRun) activate(s config.Settings, name string) (config.ModelConfig, error) {
	mc, err := activateModel(r.state, s, name)
	if err == nil {
		r.vision.check(name, mc)
	}
	return mc, err
}

func (r *tuiRun) wizardSaved(_ string, dropped []string) {
	fail := func(msg string, err error) {
		slog.Error("setup wizard apply failed", "msg", msg, "err", err)
		r.m.ShowNotice(fmt.Sprintf("%s: %v", msg, err))
	}
	reloaded, err := config.Load(r.globalPath, r.projectPath)
	if err != nil {
		fail("Could not load saved config", err)
		return
	}
	r.current = reloaded.WithDefaults()
	r.m.SetSettings(r.current)
	r.ag.Prompt, r.promptView = systemPrompt(r.current, r.cwd, r.skills)
	r.m.SetTheme(r.current.Theme)
	if r.repair != nil {
		r.repairSaved = true
		if len(dropped) > 0 {
			r.m.ShowNotice(fmt.Sprintf("Dropped settings that did not load: %s (see %s)", strings.Join(dropped, ", "), r.repair.BackupPath))
		}
		r.m.ShowNotice("Settings repaired. The model, system prompt and theme apply now; other settings (shell, web search, auto mode, compaction) apply after a restart.")
	}
	name := r.current.DefaultModel
	if _, ok := r.current.ModelConfig[name]; !ok {
		fail("Saved config is unusable", fmt.Errorf("model %q not found; run /config, then restart gohome", name))
		return
	}
	mc, err := r.activate(r.current, name)
	if err != nil {
		fail("Could not set up the model", err)
		return
	}
	r.m.SetActiveModel(name, mc.ModelName, mc.ContextWindow)
}

func (r *tuiRun) leaveIfHungUp(ctx context.Context, runErr error) {
	if _, detached := r.fe.Background(); detached || ctx.Err() != nil || !r.sigs.hungUp() && !terminalLost(runErr) {
		return
	}
	if queued, active := r.m.Handover(); active {
		if text := r.m.UnreadSubagentMessage(); text != "" {
			slog.Warn("a subagent has not read a message yet", "text", text)
		}
		r.sigs.catchStop()
		hangUp(r.g, r.state.SessionLock(), r.fe, queued, r.m.CachedSudoPassword())
	}
}

func (r *tuiRun) shutdown(cancel func(), loop *sync.WaitGroup, runErr error, signalled bool) (reason string) {
	reason = session.EndUserQuit
	if _, detached := r.fe.Background(); detached {
		reason = waitInBackground(r.detachMsg, r.logPath, loop, r.state)
	} else {
		if runErr != nil && !signalled && !terminalLost(runErr) && !errors.Is(runErr, tea.ErrInterrupted) {
			reason = session.EndError
		}
		r.sigs.releaseInterrupts()
		cancel()
		loop.Wait()
	}
	r.finish(endReason(r.state, reason), errOut())
	slog.Info("gohome exiting")
	return reason
}

func (r *tuiRun) exitCode(reason string, runErr error) int {
	code := exitOK
	if reason == session.EndError {
		printErr("%v", runErr)
		code = exitError
	}
	if r.repair != nil && !r.repairSaved {
		printErr("config error: %v", r.repair.LoadErr)
		printErr("backup kept at %s", r.repair.BackupPath)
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
