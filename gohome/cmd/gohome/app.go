package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

// app is what the TUI and headless mode both start from: the settings, the
// model client, the guard lists, the tools and the session.
type app struct {
	home     string // ~/.gohome
	userHome string
	cwd      string
	logPath  string // the log file; "" when there is none

	// settings has its defaults applied (config.Settings.WithDefaults).
	settings config.Settings
	// globalPath and projectPath are the settings files. projectPath is ""
	// when the project file was skipped; projectErr then says why.
	globalPath  string
	projectPath string
	projectErr  error

	// cfgName is the model config to start with, mc its settings and client
	// its LLM client. client is nil when needsWizard is set.
	cfgName string
	mc      config.ModelConfig
	client  common.Client
	// needsWizard means the setup wizard runs before the first turn: there
	// is no model config yet, or repair is set.
	needsWizard bool
	// repair is set when the global settings file is broken: it was backed
	// up, and the wizard repairs it.
	repair *tui.WizardRepair

	// skills holds the skills found at startup; nil when skills.enabled is
	// false.
	skills *skills.Set

	wl       *guard.Whitelist
	dl       *guard.Denylist
	registry *tools.Registry

	// sess, writer and lock are the startup session, its file and the lock of
	// that file. runTUI sets them to nil once the TUI starts; use state after
	// that.
	sess    *session.Session
	writer  *session.Writer
	lock    *session.Lock
	resumed bool
	// viewerPath is the file of the chosen session when it runs in the
	// background in another process, else "". When set, there is no sess,
	// writer, lock or state.
	viewerPath string
	// state owns sess, writer and lock once startState has run; after a /new
	// or /resume swap its session, writer and lock are the current ones.
	state *agent.SessionState
	// created lists the session files this process created, so blank ones
	// are removed on exit.
	created *createdFiles
}

// appOptions are the flags newApp needs.
type appOptions struct {
	userHome, cwd string
	modelFlag     string
	open          openOptions
	headless      bool // no TUI: --prompt or --control
}

// newApp loads the settings and builds everything both frontends need, in
// this order: settings, model client, whitelist, denylist, tools, session.
// A returned error is printed after "gohome: " and ends the process.
func newApp(o appOptions) (*app, error) {
	a := &app{
		home:     filepath.Join(o.userHome, ".gohome"),
		userHome: o.userHome,
		cwd:      o.cwd,
		created:  &createdFiles{},
	}

	globalPath := config.DefaultGlobalPath(o.userHome)
	plan, err := startupPlan(globalPath, config.DefaultProjectPath(o.cwd), o.modelFlag, o.headless)
	if err != nil {
		return nil, fmt.Errorf("config error: %w", err)
	}
	a.globalPath = globalPath
	// A skipped project file is left out of every later load.
	a.projectPath = plan.ProjectPath
	a.projectErr = plan.ProjectErr
	if plan.ProjectErr != nil {
		slog.Warn("project settings skipped", "err", plan.ProjectErr)
	}
	a.settings = plan.Settings.WithDefaults()
	a.skills = scanSkills(a.settings, o.cwd, o.userHome)
	if plan.Repair {
		backup, err := config.Backup(globalPath, time.Now())
		if err != nil {
			return nil, fmt.Errorf("config error: %v\ngohome: could not back up %s: %v", plan.LoadErr, globalPath, err)
		}
		a.repair = &tui.WizardRepair{LoadErr: plan.LoadErr, BackupPath: backup}
		slog.Warn("settings failed to load; running the setup wizard", "err", plan.LoadErr, "backup", backup)
	}

	if err := a.pickModel(o.modelFlag, o.headless, plan.Repair); err != nil {
		return nil, err
	}

	a.wl, err = guard.LoadWhitelist(
		filepath.Join(a.home, "whitelist.json"),
		filepath.Join(o.cwd, ".gohome", "whitelist.json"),
	)
	if err != nil {
		return nil, fmt.Errorf("whitelist error: %w", err)
	}
	a.dl, err = guard.LoadDenylist(
		filepath.Join(a.home, "denylist.json"),
		filepath.Join(o.cwd, ".gohome", "denylist.json"),
	)
	if err != nil {
		return nil, fmt.Errorf("denylist error: %w", err)
	}

	a.registry, err = buildRegistry(a.settings, a.skills)
	if err != nil {
		return nil, err
	}

	o.open.headless = o.headless
	if err := a.open(o.open, os.Stderr); err != nil {
		return nil, err
	}
	return a, nil
}

// open opens the session chosen by o and makes the agent state for it. When
// openSession sets a.viewerPath, there is no state.
func (a *app) open(o openOptions, stderr io.Writer) error {
	if err := a.openSession(o, stderr); err != nil || a.viewerPath != "" {
		return err
	}
	if err := a.startState(); err != nil {
		a.finish("error", stderr)
		return err
	}
	return nil
}

// pickModel picks the model config to start with (--model, else
// defaultModel) and builds its client. With no model configs in interactive
// mode, or with repair set, the wizard runs first and no client is built.
// startupPlan has already checked the model's thinking and maxTokensField.
func (a *app) pickModel(modelFlag string, headless, repair bool) error {
	a.cfgName = modelFlag
	if a.cfgName == "" {
		a.cfgName = a.settings.DefaultModel
	}
	a.needsWizard = repair
	mc, ok := a.settings.ModelConfig[a.cfgName]
	if !ok && !a.needsWizard {
		switch {
		case len(a.settings.ModelConfig) == 0 && !headless:
			a.needsWizard = true
		case a.cfgName == "":
			return errors.New("no model configured. Set defaultModel in ~/.gohome/settings.json or use --model")
		}
	}
	a.mc = mc
	if a.needsWizard {
		return nil
	}
	client, _, err := newClient(a.settings, a.cfgName)
	if err != nil {
		if errors.Is(err, config.ErrAPIKeyEnvNotSet) {
			return fmt.Errorf("%w\n  Set the variable, or remove apiKeyEnv if the server needs no key", err)
		}
		return err
	}
	a.client = client
	return nil
}

// openOptions say which session to open: the newest one of this folder
// (resume), the one with this ID, or a new one.
type openOptions struct {
	resume   bool
	id       string
	silent   bool // do not print the resume line
	headless bool // refuse a session that runs in the background or is parked
	control  bool // with headless: open a parked session after all
}

// openSession loads the session chosen by o, or starts a new one, and opens
// its file with the session lock held. A session that cannot be loaded, or
// that another process has open, is an error, not a new session. With
// --resume and no sessions in this folder it starts a new one. A fresh
// session's file gets session_start; a resumed one is appended to. The resume
// line goes to stderr.
//
// In the TUI a session that runs in the background only sets a.viewerPath.
//
// Headless mode refuses a session that is parked at a tool call, before it
// opens the file for writing. Control mode opens it: its caller can answer.
func (a *app) openSession(o openOptions, stderr io.Writer) error {
	if !o.resume && o.id == "" {
		return a.openNew()
	}
	path, err := findSaved(a.home, a.cwd, o.id)
	if err != nil {
		return fmt.Errorf("cannot resume: %w", err)
	}
	if path == "" {
		slog.Info("resume: no previous sessions found, starting fresh")
		return a.openNew()
	}
	if info, live, _ := session.ReadLock(path); live && info.Mode == session.LockBackground && !o.headless {
		a.viewerPath = path
		return nil
	}
	err = a.openSaved(path, o, stderr)
	if o.resume && errors.Is(err, errSessionInUse) {
		err = fmt.Errorf("%w; --resume picks the newest session, use --session <id> to open another one", err)
	}
	return err
}

// openSaved resumes the session at path, which o chose.
func (a *app) openSaved(path string, o openOptions, stderr io.Writer) error {
	sess, lock, err := loadLocked(path)
	if err != nil {
		return fmt.Errorf("cannot resume: %w", err)
	}
	if o.headless && !o.control && sess.Parked != nil {
		lock.ReleaseOrLog()
		return fmt.Errorf("session %s has a tool call waiting for you; open it in the TUI (gohome --session %[1]s)", sess.ID)
	}
	if !o.silent {
		_, _ = fmt.Fprintf(stderr, "gohome: resuming session %s (%s)\n", sess.ID, path)
	}
	slog.Info("resuming session", "id", sess.ID, "path", path)
	a.resumed = true
	return a.openWriter(sess, path, lock)
}

// openNew starts a new session.
func (a *app) openNew() error {
	sess, path := session.Create(a.home, session.NewID(), a.cwd, a.mc.ModelName, a.cfgName)
	lock, err := lockSession(path)
	if err != nil {
		return fmt.Errorf("cannot lock the session: %w", err)
	}
	a.created.add(path)
	if err := a.openWriter(sess, path, lock); err != nil {
		return err
	}
	a.writer.Emit(sess.StartEvent())
	return nil
}

// openWriter opens the file of the startup session sess. It takes over lock
// and releases it on an error.
func (a *app) openWriter(sess *session.Session, path string, lock *session.Lock) error {
	// OpenWriter uses O_APPEND, so a resumed session appends to its file.
	w, err := session.OpenWriter(path)
	if err != nil {
		lock.ReleaseOrLog()
		return fmt.Errorf("cannot open session writer: %w", err)
	}
	a.sess, a.writer, a.lock = sess, w, lock
	return nil
}

// findSaved returns the file of a top-level session of cwd: the newest one
// when id is "", else the one with this ID or file name without ".jsonl"
// (YYYY-MM-DD-<id>). With id "" and no sessions it returns "". The newest one
// is not a blank session that another gohome has open: that one was just
// started and has nothing to resume.
func findSaved(home, cwd, id string) (string, error) {
	if id == "" {
		listings, err := session.List(home, cwd) // newest first
		for _, l := range listings {
			if l.Live {
				if blank, err := session.IsBlank(l.Path); err == nil && blank {
					continue
				}
			}
			return l.Path, nil
		}
		return "", err
	}
	path, err := session.Find(home, cwd, id)
	if err == nil && path == "" {
		err = noSessionError(id)
	}
	return path, err
}

func noSessionError(id string) error {
	return fmt.Errorf("no session %q for this folder (use the session ID or the file name in the sessions folder)", id)
}

// startState makes the agent state that owns the session, its writer and its
// lock, and applies the model. With the wizard pending there is no model yet;
// its save callback applies the saved model.
func (a *app) startState() error {
	a.state = agent.NewSessionState(a.sess, a.writer, nil)
	a.state.SetSessionLock(a.lock)
	if a.needsWizard {
		return nil
	}
	return applyModelConfig(a.state, a.cfgName, a.mc, a.client)
}

// finish writes session_end with reason to the current session, closes its
// writer and removes the session files this process left blank. The session
// lock is released last, when nothing writes the file any more.
func (a *app) finish(reason string, stderr io.Writer) {
	w := a.state.Writer()
	w.Emit(session.SessionEnd{Reason: reason})
	closeWriter(w, stderr)
	lock := a.state.SessionLock()
	a.created.removeBlank(lock)
	lock.ReleaseOrLog()
}

// buildRegistry registers the tools for settings s. web_search and
// web_fetch are registered only when webSearch is configured, and skill only
// when set has an enabled skill.
func buildRegistry(s config.Settings, set *skills.Set) (*tools.Registry, error) {
	registry := tools.NewRegistry()
	registry.Register(tools.ReadTool{})
	registry.Register(tools.WriteTool{})
	registry.Register(tools.EditTool{})
	if len(set.Enabled()) > 0 {
		registry.Register(tools.SkillTool{Set: set})
	}
	registry.Register(tools.ShellTool{
		DefaultTimeoutMs: s.ShellTimeoutMs,
		MaxTimeoutMs:     s.MaxShellTimeoutMs,

		AllowCdOutsideProject: s.ShellAllowCdOutsideProject,
	})
	if ws := s.WebSearch; ws != nil {
		if err := ws.Validate(); err != nil {
			return nil, fmt.Errorf("webSearch config error: %w", err)
		}
		ua := "gohome/" + version
		registry.Register(tools.WebSearchTool{
			Backend:    tools.NewSearXNG(ws.BaseURL, ua, config.DefaultWebTimeout),
			MaxResults: ws.MaxResults,
		})
		registry.Register(tools.WebFetchTool{MaxBytes: ws.FetchMaxBytes, UserAgent: ua, Timeout: config.DefaultWebTimeout})
	}
	return registry, nil
}

// newClient builds the LLM client for model config name in s. It is the
// only place a client is built: at startup, for /model, after the setup
// wizard, and for autoMode.model.
func newClient(s config.Settings, name string) (common.Client, config.ModelConfig, error) {
	mc, ok := s.ModelConfig[name]
	if !ok {
		return nil, mc, fmt.Errorf("model config %q not found", name)
	}
	key, err := config.ResolveAPIKey(mc)
	if err != nil {
		return nil, mc, fmt.Errorf("model config %q: %w", name, err)
	}
	client, err := llm.New(mc, key, s.Retry)
	if err != nil {
		return nil, mc, fmt.Errorf("model config %q: cannot create LLM client: %w", name, err)
	}
	return client, mc, nil
}

// activateModel builds the client for model config name in s and makes it
// the active model in state (/model, and after the setup wizard). It returns
// the model config.
func activateModel(state *agent.SessionState, s config.Settings, name string) (config.ModelConfig, error) {
	client, mc, err := newClient(s, name)
	if err != nil {
		return mc, err
	}
	return mc, applyModelConfig(state, name, mc, client)
}

// applyModelConfig makes cfg (named name) the active model: it sets the
// client and the model settings on state, with the values from
// config.ResolveModel. On an invalid config it returns an error and leaves
// state unchanged. config.Load has already checked contextWindow.
func applyModelConfig(state *agent.SessionState, name string, cfg config.ModelConfig, client common.Client) error {
	r, err := config.ResolveModel(name, cfg)
	if err != nil {
		return err
	}
	state.SetClientAndModel(client, agent.ModelSettings{
		Name:            cfg.ModelName,
		ConfigName:      name,
		MaxTokens:       r.MaxTokens,
		Thinking:        r.Thinking,
		ThinkingBudget:  r.ThinkingBudget,
		ReasoningEffort: cfg.ReasoningEffort,
		ContextWindow:   cfg.ContextWindow,
	})
	return nil
}

// systemPrompt returns the system prompt for settings s with the
// environment block for cwd and the skills list of set, and its display text
// (/systemprompt and --show-system-prompt). A nil set means skills are off.
func systemPrompt(s config.Settings, cwd string, set *skills.Set) (sysprompt.Prompt, string) {
	env := agent.EnvBlock(cwd)
	sk := sysprompt.Skills{State: "off"}
	if set != nil {
		sk.Text = set.ListText()
		sk.State = "none found"
		if n := len(set.Enabled()); n > 0 {
			sk.State = fmt.Sprintf("%d found", n)
		}
	}
	return sysprompt.Build(s.SystemPrompt, env, sk), sysprompt.Describe(s.SystemPrompt, env, sk)
}

// scanSkills finds the skills in the project and user .agents/skills
// folders. It returns nil when skills.enabled is false.
func scanSkills(s config.Settings, cwd, userHome string) *skills.Set {
	if !s.SkillsEnabled() {
		return nil
	}
	return skills.Scan(filepath.Join(cwd, ".agents", "skills"), filepath.Join(userHome, ".agents", "skills"), s.SkillsDisabled())
}

// compactConfig builds the agent's auto-compaction settings from s, which
// has its defaults applied (config.Settings.WithDefaults). The context
// window is not part of it: the agent reads it from the active model
// settings, so /model updates it.
func compactConfig(s config.Settings) agent.CompactConfig {
	return agent.CompactConfig{
		Enabled:        s.AutoCompact,
		Mode:           s.AutoCompactMode,
		TriggerPct:     s.AutoCompactPct,
		Leftover:       s.AutoCompactLeftover,
		Prompt:         s.AutoCompactPrompt,
		ReattachSkills: s.SkillsReattach(),
	}
}

// newAgent builds the agent for frontend fe and guard g, with the subagent
// tool registered, and the question tool when there is an asker (nil: no user
// to ask). state holds the session and the active model.
func (a *app) newAgent(fe agent.Frontend, g *guard.Guard, state *agent.SessionState, asker tools.Asker) *agent.Agent {
	prompt, _ := systemPrompt(a.settings, a.cwd, a.skills)
	ag := &agent.Agent{
		Tools:      a.registry,
		Guard:      g,
		Frontend:   fe,
		State:      state,
		Prompt:     prompt,
		CompactCfg: compactConfig(a.settings),
		Home:       a.home,
		Skills:     a.skills,
	}
	ag.Tools.Register(tools.NewSubagentTool(ag))
	if asker != nil {
		ag.Tools.Register(tools.QuestionTool{Asker: asker})
	}
	return ag
}

// startWarnings returns the warnings about the whitelist and the skills, for
// the frontends without a TUI.
func (a *app) startWarnings() []string {
	out := slices.Clone(a.wl.Warnings())
	if a.skills != nil {
		out = append(out, a.skills.Warnings...)
	}
	return out
}

// newGuard builds the guard for frontend fe, with the config and skill
// folders that writes may not touch without a prompt. The folder of each skill
// found is added too, so a skill symlinked into .agents/skills is protected at
// its target.
func (a *app) newGuard(fe guard.Frontend) *guard.Guard {
	g := guard.NewGuard(a.wl, fe, a.dl)
	dirs := []string{a.home, filepath.Join(a.cwd, ".gohome"),
		filepath.Join(a.cwd, ".agents", "skills"), filepath.Join(a.userHome, ".agents", "skills")}
	if a.skills != nil {
		for _, sk := range a.skills.Skills {
			dirs = append(dirs, sk.Dir)
		}
	}
	g.SetConfigDirs(dirs...)
	return g
}

// repairHint is added to a broken-settings error in headless mode.
const repairHint = "run gohome in a terminal to repair it with the setup wizard"

// startupDecision is what newApp does with the settings at start.
type startupDecision struct {
	Settings config.Settings
	// Repair is set when the global settings file is broken: newApp backs it
	// up and runs the setup wizard. Settings then holds the defaults plus
	// the project file.
	Repair  bool
	LoadErr error // the error that made the global file count as broken
	// ProjectPath is the project settings file in use. It is empty when
	// the project file was skipped, and ProjectErr then holds the reason.
	ProjectPath string
	ProjectErr  error
}

// startupPlan loads the settings and decides how to start. A broken global
// file means repair in interactive mode, and an error with a hint in
// headless mode. In interactive mode a broken project file is skipped
// (never changed) when the global file works, or can be repaired, without
// it. Any other failure is returned as an error.
func startupPlan(globalPath, projectPath, modelFlag string, headless bool) (startupDecision, error) {
	s, broken, err := config.DiagnoseStartup(globalPath, projectPath, modelFlag)
	if err == nil {
		return startupDecision{Settings: s, ProjectPath: projectPath}, nil
	}
	if !broken && !headless && projectPath != "" {
		if d, gerr := startupPlan(globalPath, "", modelFlag, false); gerr == nil {
			d.ProjectErr = err
			return d, nil
		}
	}
	if !broken {
		return startupDecision{}, err
	}
	if headless {
		return startupDecision{}, fmt.Errorf("%w\n  %s", err, repairHint)
	}
	ps, perr := config.Load("", projectPath)
	if perr != nil {
		return startupDecision{}, err
	}
	return startupDecision{Settings: ps, Repair: true, LoadErr: err, ProjectPath: projectPath}, nil
}
