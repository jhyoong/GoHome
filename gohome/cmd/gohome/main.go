package main

//go:generate goversioninfo -o resource_windows.syso

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

var version = "dev"

var (
	modelFlag   = flag.String("model", "", "model config name override")
	yolo        = flag.Bool("yolo", false, "disable all approval prompts")
	auto        = flag.Bool("auto", false, "start in auto mode: an LLM classifier approves safe tool calls")
	resume      = flag.Bool("resume", false, "resume a past session")
	showVersion = flag.Bool("version", false, "print version and exit")
	showConfig  = flag.Bool("config", false, "print merged configuration and exit")
	showPrompt  = flag.Bool("show-system-prompt", false, "print the final system prompt and exit")
	prompt      = flag.String("prompt", "", "run headless with this prompt; use - for interactive JSONL mode (requires --verbose)")
	approve     = flag.String("approve", "", "headless approval policy: deny (default), auto, ask or yolo (requires --prompt)")
	verbose     = flag.Bool("verbose", false, "emit all events as JSON lines (requires --prompt)")
	silent      = flag.Bool("silent", false, "do not print notices (retries, compaction) or denied calls to stderr (requires --prompt)")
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

// setupLogging configures the global slog logger to write JSON to
// <home>/.gohome/logs/<YYYY-MM-DD>.log. Returns the open log file so the
// caller can close it on shutdown. If GOHOME_DEBUG=1 the level is Debug.
func setupLogging(home string) (*os.File, error) {
	logDir := filepath.Join(home, "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, fmt.Errorf("setupLogging: mkdir %s: %w", logDir, err)
	}

	today := time.Now().UTC().Format("2006-01-02")
	logPath := filepath.Join(logDir, today+".log")

	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("setupLogging: open %s: %w", logPath, err)
	}

	level := slog.LevelInfo
	if os.Getenv("GOHOME_DEBUG") == "1" {
		level = slog.LevelDebug
	}

	h := slog.NewJSONHandler(f, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(h))
	return f, nil
}

// pickResume finds the most-recent session for (home, cwd) and loads it.
// Returns nil session when no sessions exist (caller should start fresh).
// The returned path is the JSONL file path so the caller can open the writer
// in append mode to the same file.
func pickResume(home, cwd string) (*session.Session, []common.Message, string, error) {
	listings, err := session.List(home, cwd)
	if err != nil {
		return nil, nil, "", fmt.Errorf("pickResume: list: %w", err)
	}
	if len(listings) == 0 {
		return nil, nil, "", nil
	}
	// List returns sorted descending by StartedAt; index 0 is most recent.
	listing := listings[0]
	sess, history, err := session.Load(listing.Path)
	if err != nil {
		return nil, nil, "", fmt.Errorf("pickResume: load %s: %w", listing.Path, err)
	}
	return sess, history, listing.Path, nil
}

// loadChildren loads the subagent sessions of parentID for display. A failure
// is logged and treated as no children, so resume still works.
func loadChildren(home, cwd, parentID string) []*session.Session {
	children, err := session.LoadChildren(home, cwd, parentID)
	if err != nil {
		slog.Warn("resume: failed to load subagent sessions", "parent", parentID, "err", err)
		return nil
	}
	return children
}

// runLoop is the agent's REPL: it waits for user input, appends it to the
// session history, persists it, and runs the agent. It returns when ctx is
// cancelled.
func runLoop(
	ctx context.Context,
	a *agent.Agent,
	fe agent.Frontend,
	turnMu *sync.Mutex,
	turnCancel *context.CancelFunc,
) {
	// warnedWriter is the last writer we reported a failure for, so the
	// "session not saved" notice shows once per session, not once per run.
	var warnedWriter *session.Writer
	for {
		text, err := fe.AwaitUserInput(ctx)
		if err != nil {
			return
		}

		// Re-fetch after blocking: the session and writer may have been
		// swapped (via /resume or /new) while we waited for input.
		sess := a.State.Session()
		writer := a.State.Writer()

		compactOnly := text == agent.CompactRequest
		if !compactOnly {
			sess.History = append(sess.History, common.Message{
				Role: common.RoleUser,
				Content: []common.Block{
					{Kind: common.BlockText, Text: text},
				},
			})
			writer.Emit(session.UserMessage{
				Content: []common.Block{
					{Kind: common.BlockText, Text: text},
				},
			})
		}

		turnCtx, cancel := context.WithCancel(ctx)
		turnMu.Lock()
		*turnCancel = cancel
		turnMu.Unlock()

		var runErr error
		if compactOnly {
			runErr = a.CompactNow(turnCtx, sess)
		} else {
			runErr = a.Run(turnCtx, sess)
		}

		turnMu.Lock()
		*turnCancel = nil
		turnMu.Unlock()
		cancel()

		if werr := writer.Err(); werr != nil && writer != warnedWriter {
			warnedWriter = writer
			slog.Error("session write failed", "session", sess.ID, "err", werr)
			// A notice, not EventError: EventError ends the TUI's in-flight
			// state and could drop a queued next run.
			fe.Emit(sess.ID, agent.Event{
				Kind:      agent.EventNotice,
				SessionID: sess.ID,
				Notice:    "session not saved: " + werr.Error(),
			})
		}

		if errors.Is(runErr, agent.ErrToolDenied) {
			// Safety net: a swap queued during the run still applies.
			drainPendingSwap(a, fe)
			continue
		}

		if runErr != nil {
			slog.Error("agent run failed", "err", runErr)
			if ctx.Err() != nil {
				return
			}
		}

		drainPendingSwap(a, fe)
	}
}

// closeWriter flushes and closes w at shutdown and reports a write or close
// error on stderr. runLoop checks Err before the write queue drains, so a
// failure on the last turn is only seen here.
func closeWriter(w *session.Writer, stderr io.Writer) error {
	err := w.Close()
	if werr := w.Err(); werr != nil {
		err = werr
	}
	if err != nil {
		slog.Error("session write failed", "err", err)
		_, _ = fmt.Fprintf(stderr, "gohome: session not saved: %v\n", err)
	}
	return err
}

// switchWriter opens the writer at path, then ends and closes old. If the
// open fails, old stays open so the current session keeps being saved.
func switchWriter(old *session.Writer, path string) (*session.Writer, error) {
	w, err := session.OpenWriter(path)
	if err != nil {
		return nil, fmt.Errorf("open writer: %w", err)
	}
	old.Emit(session.SessionEnd{Reason: "switch"})
	_ = old.Close()
	return w, nil
}

// drainPendingSwap applies a session swap queued while the agent was busy
// and tells the frontend about the new session.
func drainPendingSwap(a *agent.Agent, fe agent.Frontend) {
	tag, drainErr := a.State.DrainPending()
	if tag == "" {
		return
	}
	if drainErr != nil {
		slog.Error("session swap failed", "tag", tag, "err", drainErr)
		// The TUI already shows the new session. Send it back to the
		// session that is still in use, and say why.
		cur := a.State.Session()
		fe.Emit(cur.ID, agent.Event{
			Kind:      agent.EventSessionSwapped,
			SessionID: cur.ID,
		})
		fe.Emit(cur.ID, agent.Event{
			Kind:      agent.EventNotice,
			SessionID: cur.ID,
			Notice:    "session switch (" + tag + ") failed: " + drainErr.Error() + "; still in session " + cur.ID,
		})
		return
	}
	newSess := a.State.Session()
	fe.Emit(newSess.ID, agent.Event{
		Kind:      agent.EventSessionSwapped,
		SessionID: newSess.ID,
	})
}

// applyModelConfig makes cfg (named name) the active model: it sets the
// client and the model settings on state. Unset maxTokens gets the startup
// default; thinking is resolved and checked by config.ResolveThinking. On an
// invalid config (including a missing contextWindow) it returns an error and
// leaves state unchanged. It returns the context window.
func applyModelConfig(state *agent.SessionState, name string, cfg config.ModelConfig, client common.Client) (int, error) {
	thinking, thinkingBudget, err := config.ResolveThinking(name, cfg)
	if err != nil {
		return 0, err
	}
	if err := config.ValidateMaxTokensField(name, cfg); err != nil {
		return 0, err
	}
	if cfg.ContextWindow <= 0 {
		return 0, fmt.Errorf("model config %q: contextWindow is required (the model's context window in tokens)", name)
	}
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = config.DefaultMaxTokens
	}
	state.SetClientAndModel(client, agent.ModelSettings{
		Name:            cfg.ModelName,
		ConfigName:      name,
		MaxTokens:       maxTokens,
		Thinking:        thinking,
		ThinkingBudget:  thinkingBudget,
		ReasoningEffort: cfg.ReasoningEffort,
		ContextWindow:   cfg.ContextWindow,
	})
	return cfg.ContextWindow, nil
}

// compactConfig builds the agent's auto-compaction settings. The context
// window is not part of it: the agent reads it from the active model
// settings, so /model updates it.
func compactConfig(settings config.Settings) agent.CompactConfig {
	c := settings.Compaction()
	return agent.CompactConfig{
		Enabled:    c.Enabled,
		Mode:       c.Mode,
		TriggerPct: c.TriggerPct,
		Leftover:   c.Leftover,
	}
}

// repairHint is added to a broken-settings error in headless mode.
const repairHint = "run gohome without --prompt to repair it with the setup wizard"

// startupDecision is what main does with the settings at start.
type startupDecision struct {
	Settings config.Settings
	// Repair is set when the global settings file is broken: main backs it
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

// buildPrompt returns the system prompt for settings s, with the
// environment block for cwd.
func buildPrompt(s config.Settings, cwd string) sysprompt.Prompt {
	return sysprompt.Build(s.SystemPrompt, agent.EnvBlock(cwd))
}

// maskedAPIKey replaces a literal apiKey in --config output.
const maskedAPIKey = "********"

// maskAPIKeys returns a copy of s with every literal apiKey replaced by
// maskedAPIKey, so --config output can be shared without leaking keys.
func maskAPIKeys(s config.Settings) config.Settings {
	if len(s.ModelConfig) == 0 {
		return s
	}
	mcs := make(map[string]config.ModelConfig, len(s.ModelConfig))
	for name, mc := range s.ModelConfig {
		if mc.APIKey != "" {
			mc.APIKey = maskedAPIKey
		}
		mcs[name] = mc
	}
	s.ModelConfig = mcs
	return s
}

func main() {
	// Take the sudo password before anything starts a process. Only the
	// headless frontend uses it.
	sudoPassword := takeSudoPasswordEnv()

	flag.Parse()

	// Resolve home and cwd before any flag checks so they are available for
	// both --version (trivial) and --config (needs cwd for project settings).
	userHome, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: cannot determine home directory: %v\n", err)
		os.Exit(1)
	}
	home := filepath.Join(userHome, ".gohome")

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: cannot determine working directory: %v\n", err)
		os.Exit(1)
	}

	if *showVersion {
		fmt.Println(versionString(version, buildSettings()))
		return
	}

	if *showConfig {
		globalPath, _ := config.DefaultGlobalPath()
		projectPath := config.DefaultProjectPath(cwd)
		cfgSettings, err := config.Load(globalPath, projectPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(maskAPIKeys(cfgSettings))
		os.Exit(0)
	}

	if *showPrompt {
		globalPath, _ := config.DefaultGlobalPath()
		cfgSettings, err := config.Load(globalPath, config.DefaultProjectPath(cwd))
		if err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(sysprompt.Describe(cfgSettings.SystemPrompt, agent.EnvBlock(cwd)))
		os.Exit(0)
	}

	usageErr := func(msg string) {
		fmt.Fprintf(os.Stderr, "gohome: %s\n", msg)
		os.Exit(exitUsage)
	}
	if err := validateModeFlags(*auto, *yolo); err != nil {
		usageErr(err.Error())
	}
	approveSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "approve" {
			approveSet = true
		}
	})
	policy, err := resolveApprove(*approve, approveSet, *yolo, *auto, *prompt)
	if err != nil {
		usageErr(err.Error())
	}
	if *verbose && *prompt == "" {
		usageErr("--verbose requires --prompt")
	}
	if *prompt == "-" && !*verbose {
		usageErr("--prompt - (interactive mode) requires --verbose")
	}
	if *silent && *prompt == "" {
		usageErr("--silent requires --prompt")
	}
	if *silent && *verbose {
		usageErr("--silent cannot be used with --verbose")
	}

	// Structured logging (Task 12.4).
	logFile, err := setupLogging(home)
	if err != nil {
		// Non-fatal: fall back to stderr and continue.
		fmt.Fprintf(os.Stderr, "gohome: logging setup failed: %v (continuing without file log)\n", err)
	}
	slog.Info("gohome started", "cwd", cwd, "home", home, "yolo", *yolo, "auto", *auto, "resume", *resume)

	// Load config.
	globalCfgPath, err := config.DefaultGlobalPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: cannot determine global config path: %v\n", err)
		os.Exit(1)
	}
	projectCfgPath := config.DefaultProjectPath(cwd)
	plan, err := startupPlan(globalCfgPath, projectCfgPath, *modelFlag, *prompt != "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: config error: %v\n", err)
		os.Exit(1)
	}
	// A skipped project file is left out of every later load.
	projectCfgPath = plan.ProjectPath
	if plan.ProjectErr != nil {
		slog.Warn("project settings skipped", "err", plan.ProjectErr)
	}
	settings := plan.Settings
	var repair *tui.WizardRepair
	var repairCurrent map[string]json.RawMessage
	if plan.Repair {
		backup, err := config.Backup(globalCfgPath, time.Now())
		if err != nil {
			fmt.Fprintf(os.Stderr, "gohome: config error: %v\n", plan.LoadErr)
			fmt.Fprintf(os.Stderr, "gohome: could not back up %s: %v\n", globalCfgPath, err)
			os.Exit(1)
		}
		repair = &tui.WizardRepair{LoadErr: plan.LoadErr, BackupPath: backup}
		repairCurrent, _ = config.ReadObject(globalCfgPath) // nil when not a JSON object
		slog.Warn("settings failed to load; running the setup wizard", "err", plan.LoadErr, "backup", backup)
	}

	// Resolve model config.
	// When no configs exist and we're in interactive mode, defer resolution
	// so the setup wizard can run first.
	cfgName := *modelFlag
	if cfgName == "" {
		cfgName = settings.DefaultModel
	}
	needsWizard := plan.Repair
	var mc config.ModelConfig
	var client common.Client
	mc, ok := settings.ModelConfig[cfgName]
	if !ok && !needsWizard {
		if len(settings.ModelConfig) == 0 && *prompt == "" {
			needsWizard = true
		} else if cfgName == "" {
			fmt.Fprintf(os.Stderr, "gohome: no model configured. Set defaultModel in ~/.gohome/settings.json or use --model.\n")
			os.Exit(1)
		} else {
			fmt.Fprintf(os.Stderr, "gohome: model config %q not found. Check ~/.gohome/settings.json.\n", cfgName)
			os.Exit(1)
		}
	}

	if !needsWizard {
		if _, _, err := config.ResolveThinking(cfgName, mc); err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			os.Exit(1)
		}
		if err := config.ValidateMaxTokensField(cfgName, mc); err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			os.Exit(1)
		}
		apiKey, err := config.ResolveAPIKey(mc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gohome: model config %q: %v\n", cfgName, err)
			fmt.Fprintf(os.Stderr, "  Set the variable, or remove apiKeyEnv if the server needs no key.\n")
			os.Exit(1)
		}

		// Build LLM client.
		client, err = llm.New(mc, apiKey, settings.Retry)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gohome: cannot create LLM client: %v\n", err)
			os.Exit(1)
		}
	}

	// Build whitelist.
	wl, err := guard.LoadWhitelist(
		filepath.Join(home, "whitelist.json"),
		filepath.Join(cwd, ".gohome", "whitelist.json"),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: whitelist error: %v\n", err)
		os.Exit(1)
	}

	// Build denylist.
	dl, err := guard.LoadDenylist(
		filepath.Join(home, "denylist.json"),
		filepath.Join(cwd, ".gohome", "denylist.json"),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: denylist error: %v\n", err)
		os.Exit(1)
	}

	// Build tools registry.
	registry := tools.NewRegistry()
	registry.Register(tools.ReadTool{})
	registry.Register(tools.WriteTool{})
	registry.Register(tools.EditTool{})
	registry.Register(tools.ShellTool{
		DefaultTimeoutMs: settings.ShellTimeoutMs,
		MaxTimeoutMs:     settings.MaxShellTimeoutMs,

		AllowCdOutsideProject: settings.ShellAllowCdOutsideProject,
	})
	if ws := settings.WebSearch; ws != nil {
		if err := ws.Validate(); err != nil {
			fmt.Fprintf(os.Stderr, "gohome: webSearch config error: %v\n", err)
			os.Exit(1)
		}
		eff := ws.Effective()
		ua := "gohome/" + version
		registry.Register(tools.WebSearchTool{
			Backend:    tools.NewSearXNG(eff.BaseURL, ua, config.DefaultWebTimeout),
			MaxResults: eff.MaxResults,
		})
		registry.Register(tools.WebFetchTool{MaxBytes: eff.FetchMaxBytes, UserAgent: ua, Timeout: config.DefaultWebTimeout})
	}

	// Build or resume session.
	// When --resume is set, load the most-recent session for this cwd.
	// OpenWriter uses O_APPEND so resuming appends to the existing JSONL file.
	var (
		sess       *session.Session
		writerPath string
		isResumed  bool
	)

	if *resume {
		loadedSess, _, resumePath, rerr := pickResume(home, cwd)
		if rerr != nil {
			slog.Warn("resume: failed to load sessions, starting fresh", "err", rerr)
		} else if loadedSess == nil {
			slog.Info("resume: no previous sessions found, starting fresh")
		} else {
			sess = loadedSess
			writerPath = resumePath
			isResumed = true
			fmt.Fprintf(os.Stderr, "gohome: resuming session %s (%s)\n", sess.ID, resumePath)
			slog.Info("resuming session", "id", sess.ID, "path", resumePath)
		}
	}

	if sess == nil {
		// Fresh session.
		sess = session.NewSession(session.NewID(), cwd, mc.ModelName, cfgName)
		writerPath = session.SessionPath(home, cwd, sess.ID, time.Now().UTC())
	}

	// createdPaths lists the session files this process created. On exit,
	// the blank ones are removed. Files from other instances are not touched.
	var (
		createdMu    sync.Mutex
		createdPaths []string
	)
	if !isResumed {
		createdPaths = append(createdPaths, writerPath)
	}

	writer, err := session.OpenWriter(writerPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: cannot open session writer: %v\n", err)
		os.Exit(1)
	}

	// Emit session_start only for fresh sessions (resume appends to existing file).
	if !isResumed {
		writer.Emit(session.SessionStart{
			ID:          sess.ID,
			ParentID:    sess.ParentID,
			CWD:         cwd,
			Model:       mc.ModelName,
			ModelConfig: cfgName,
			Depth:       sess.Depth,
			StartedAt:   sess.StartedAt,
		})
	}

	// Headless execution path: run agent non-interactively when --prompt is set.
	if *prompt != "" {
		os.Exit(runHeadless(headlessRun{
			prompt:       *prompt,
			verbose:      *verbose,
			silent:       *silent,
			policy:       policy,
			sudoPassword: sudoPassword,
			home:         home,
			cwd:          cwd,
			settings:     settings,
			cfgName:      cfgName,
			mc:           mc,
			client:       client,
			wl:           wl,
			dl:           dl,
			registry:     registry,
			sess:         sess,
			writer:       writer,
			logFile:      logFile,
			stdin:        os.Stdin,
			stdout:       os.Stdout,
			stderr:       os.Stderr,
		}))
	}

	// Build frontend and guard (TUI path).
	fe := tui.NewFrontend()
	g := guard.NewGuard(wl, fe, dl)
	g.SetConfigDirs(home, filepath.Join(cwd, ".gohome"))
	g.SetYolo(*yolo)

	// Build TUI model.
	m := tui.New(fe, sess.ID)
	m.SetYoloCallback(g.SetYolo)
	for _, w := range wl.Warnings() {
		m.AddTimelineEntry(sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: w})
	}
	if plan.ProjectErr != nil {
		m.AddTimelineEntry(sess.ID, tui.TimelineEntry{Kind: tui.KindNotice, Text: fmt.Sprintf("Project settings skipped for this run: %v. The file was not changed. Fix it and restart gohome.", plan.ProjectErr)})
	}
	m.SetModelName(mc.ModelName)
	// A resumed session also takes the current model config.
	state := agent.NewSessionState(sess, writer, nil)
	// With the wizard pending there is no model yet; its save callback
	// applies the saved model.
	if !needsWizard {
		contextWindow, err := applyModelConfig(state, cfgName, mc, client)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			os.Exit(1)
		}
		m.SetContextWindow(contextWindow)
	}
	m.SetYolo(*yolo)

	// Auto mode classifier. Set even when --auto is off, so /auto works.
	if err := setupClassifier(g, settings, state, cwd); err != nil {
		fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
		os.Exit(1)
	}
	g.SetAuto(*auto)
	m.SetAuto(*auto)
	m.SetAutoCallback(g.SetAuto)

	warnPct := settings.ContextWarnPct
	if warnPct <= 0 {
		warnPct = config.DefaultContextWarnPct
	}
	critPct := settings.ContextCritPct
	if critPct <= 0 {
		critPct = config.DefaultContextCritPct
	}
	if warnPct >= critPct {
		warnPct = config.DefaultContextWarnPct
		critPct = config.DefaultContextCritPct
	}
	m.SetContextThresholds(warnPct, critPct)
	m.SetRenderThrottleMs(config.EffectiveRenderThrottleMs(settings.RenderThrottleMs))
	m.SetSettings(settings)
	m.SetTheme(settings.Theme)
	m.SetGitBranch(gitBranch(cwd))
	m.SetProjectDir(filepath.Base(cwd))
	m.SetCWD(cwd)
	m.SetHomeDir(userHome)
	m.SetConfigName(cfgName)
	if isResumed {
		m.LoadResumedSession(sess.ID, sess.History, loadChildren(home, cwd, sess.ID))
		m.SetSessionUsage(sess.ID, sess.LastUsage, sess.TotalTokens)
	}

	// Build tea program and wire frontend.
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	fe.SetProgram(p)

	// Build agent.
	promptView := sysprompt.Describe(settings.SystemPrompt, agent.EnvBlock(cwd))
	a := &agent.Agent{
		Tools:         registry,
		Guard:         g,
		Frontend:      fe,
		State:         state,
		Prompt:        buildPrompt(settings, cwd),
		CompactCfg:    compactConfig(settings),
		CompactPrompt: settings.AutoCompactPrompt,
		Home:          home,
	}
	a.RegisterSubagentTool()

	var (
		turnMu     sync.Mutex
		turnCancel context.CancelFunc
	)

	m.SetSlashCallbacks(tui.SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return session.List(home, cwd)
		},
		ResumeSession: func(id string) (*session.Session, []*session.Session, error) {
			listings, err := session.List(home, cwd)
			if err != nil {
				return nil, nil, err
			}
			var path string
			for _, l := range listings {
				if l.ID == id {
					path = l.Path
					break
				}
			}
			if path == "" {
				return nil, nil, fmt.Errorf("session %q not found", id)
			}
			loaded, _, err := session.Load(path)
			if err != nil {
				return nil, nil, err
			}

			err = state.Swap("resume "+id, func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
				newWriter, err := switchWriter(oldWriter, path)
				if err != nil {
					return nil, nil, err
				}
				return loaded, newWriter, nil
			})
			if err != nil {
				return nil, nil, err
			}
			return loaded, loadChildren(home, cwd, loaded.ID), nil
		},
		NewSession: func() (string, error) {
			id := session.NewID()
			currentModel := state.Model()
			currentCfg := state.ModelConfig()
			newSess := session.NewSession(id, cwd, currentModel, currentCfg)
			wrPath := session.SessionPath(home, cwd, id, time.Now().UTC())

			err := state.Swap("new "+id, func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
				newWriter, err := switchWriter(oldWriter, wrPath)
				if err != nil {
					return nil, nil, err
				}
				createdMu.Lock()
				createdPaths = append(createdPaths, wrPath)
				createdMu.Unlock()
				newWriter.Emit(session.SessionStart{
					ID:          newSess.ID,
					CWD:         cwd,
					Model:       currentModel,
					ModelConfig: currentCfg,
					StartedAt:   newSess.StartedAt,
				})
				return newSess, newWriter, nil
			})
			if err != nil {
				return "", err
			}
			return id, nil
		},
		SetModel: func(name string) (string, int, error) {
			cfg, ok := settings.ModelConfig[name]
			if !ok {
				return "", 0, fmt.Errorf("model config %q not found", name)
			}
			apiKey, err := config.ResolveAPIKey(cfg)
			if err != nil {
				return "", 0, fmt.Errorf("model config %q: %w", name, err)
			}
			newClient, err := llm.New(cfg, apiKey, settings.Retry)
			if err != nil {
				return "", 0, fmt.Errorf("create client for %q: %w", name, err)
			}
			ctxWin, err := applyModelConfig(state, name, cfg, newClient)
			if err != nil {
				return "", 0, err
			}
			return cfg.ModelName, ctxWin, nil
		},
		// The agent prompt is built once at startup, so /systemprompt shows
		// the same settings.
		SystemPrompt: func() string { return promptView },
		OpenConfig: func() (config.AnnotatedSettings, error) {
			ann, err := config.LoadAnnotated(globalCfgPath, projectCfgPath)
			// A skipped project file is still offered for editing.
			ann.ProjectPath = config.DefaultProjectPath(cwd)
			return ann, err
		},
		// CancelSession cancels the main run. Subagents run inside its
		// context, so they stop with it. A queued session swap is kept:
		// the TUI already shows the new session, and runLoop applies it
		// when the run ends.
		CancelSession: func(string) {
			turnMu.Lock()
			defer turnMu.Unlock()
			if turnCancel != nil {
				turnCancel()
				turnCancel = nil
			}
		},
	})

	// Shutdown ordering (Task 12.5):
	//   1. p.Run() returns when the user quits the TUI (Ctrl+C / /quit).
	//      OR a SIGINT/SIGTERM arrives and calls cancel() + p.Quit().
	//   2. cancel() unblocks AwaitUserInput and any in-flight a.Run call.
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
	if needsWizard {
		opts := tui.WizardOptions{Path: globalCfgPath, ProjectPath: projectCfgPath, Current: repairCurrent, Repair: repair}
		if repair == nil {
			opts.Current, _ = config.ReadObject(globalCfgPath)
		}
		var onCancel func()
		if repair != nil {
			// Cancelling a repair exits with the load error, as before.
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
			reloaded, err := config.Load(globalCfgPath, projectCfgPath)
			if err != nil {
				fail("Could not load saved config", err)
				return
			}
			settings = reloaded
			m.SetSettings(reloaded)
			// No turn has run yet, so the new prompt and theme apply now.
			a.Prompt = buildPrompt(reloaded, cwd)
			promptView = sysprompt.Describe(reloaded.SystemPrompt, agent.EnvBlock(cwd))
			m.SetTheme(reloaded.Theme)
			if repair != nil {
				repairSaved = true
				if len(dropped) > 0 {
					m.ShowNotice(fmt.Sprintf("Dropped settings that did not load: %s (see %s)", strings.Join(dropped, ", "), repair.BackupPath))
				}
				m.ShowNotice("Settings repaired. The model, system prompt and theme apply now; other settings (shell, web search, auto mode, compaction) apply after a restart.")
			}
			name := reloaded.DefaultModel
			cfg, ok := reloaded.ModelConfig[name]
			if !ok {
				fail("Saved config is unusable", fmt.Errorf("model %q not found; run /config, then restart gohome", name))
				return
			}
			key, err := config.ResolveAPIKey(cfg)
			if err != nil {
				fail("Could not resolve API key", err)
				return
			}
			newClient, err := llm.New(cfg, key, settings.Retry)
			if err != nil {
				fail("Could not create model client", err)
				return
			}
			ctxWin, err := applyModelConfig(state, name, cfg, newClient)
			if err != nil {
				fail("Saved config is unusable", err)
				return
			}
			m.SetModelName(cfg.ModelName)
			m.SetConfigName(name)
			m.SetContextWindow(ctxWin)
		}, onCancel)
	}

	// Agent driver goroutine: REPL loop awaiting user input.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		runLoop(ctx, a, fe, &turnMu, &turnCancel)
	}()

	// Run TUI in the main goroutine (blocks until user quits or signal).
	if _, err := p.Run(); err != nil {
		slog.Error("tui error", "err", err)
	}

	// Shutdown sequence: stop signal delivery so the goroutine can exit, cancel
	// the context, then wait for the agent goroutine before flushing JSONL.
	signal.Stop(sigCh)
	cancel()
	wg.Wait()

	state.Writer().Emit(session.SessionEnd{Reason: "user_quit"})
	_ = closeWriter(state.Writer(), os.Stderr)

	createdMu.Lock()
	for _, path := range createdPaths {
		if removed, err := session.RemoveIfBlank(path); err != nil {
			slog.Warn("blank session cleanup failed", "path", path, "err", err)
		} else if removed {
			slog.Info("removed blank session", "path", path)
		}
	}
	createdMu.Unlock()

	if logFile != nil {
		slog.Info("gohome exiting")
		_ = logFile.Close()
	}
	// Leaving a repair without saving (Esc, Cancel or Ctrl+C) exits with the
	// load error.
	if repair != nil && !repairSaved {
		fmt.Fprintf(os.Stderr, "gohome: config error: %v\n", repair.LoadErr)
		fmt.Fprintf(os.Stderr, "gohome: backup kept at %s\n", repair.BackupPath)
		os.Exit(1)
	}
}
