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
	"github.com/jhyoong/GoHome/gohome/internal/autoclass"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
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
	prompt      = flag.String("prompt", "", "run headless with this prompt (requires --yolo); use - for interactive JSONL mode (requires --verbose)")
	verbose     = flag.Bool("verbose", false, "emit all events as JSON lines (requires --prompt)")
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

		turnCtx, cancel := context.WithCancel(ctx)
		turnMu.Lock()
		*turnCancel = cancel
		turnMu.Unlock()

		runErr := a.Run(turnCtx, sess)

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

// drainPendingSwap applies a session swap queued while the agent was busy
// and tells the frontend about the new session.
func drainPendingSwap(a *agent.Agent, fe agent.Frontend) {
	tag, drainErr := a.State.DrainPending()
	if tag == "" {
		return
	}
	if drainErr != nil {
		slog.Error("session swap failed", "tag", tag, "err", drainErr)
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
// invalid config it returns an error and leaves state unchanged. It returns
// the context window to show.
func applyModelConfig(state *agent.SessionState, name string, cfg config.ModelConfig, client common.Client) (int, error) {
	thinking, thinkingBudget, err := config.ResolveThinking(name, cfg)
	if err != nil {
		return 0, err
	}
	if err := config.ValidateMaxTokensField(name, cfg); err != nil {
		return 0, err
	}
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = config.DefaultMaxTokens
	}
	state.SetClient(client)
	state.SetModelSettings(agent.ModelSettings{
		Name:            cfg.ModelName,
		ConfigName:      name,
		MaxTokens:       maxTokens,
		Thinking:        thinking,
		ThinkingBudget:  thinkingBudget,
		ReasoningEffort: cfg.ReasoningEffort,
	})
	ctxWin := cfg.ContextWindow
	if ctxWin <= 0 {
		ctxWin = config.DefaultContextWindow
	}
	return ctxWin, nil
}

// defaultSystemPrompt is used when settings.systemPrompt is empty. What it
// says about subagents must match the subagent tool description.
const defaultSystemPrompt = `You are gohome, an AI coding assistant. You help users with software development tasks.
You have access to tools for reading and writing files, running shell commands, and spawning subagents.
A subagent runs a well-scoped task in a clean context. Subagents run one at a time, not in parallel: several subagent calls in one message run one after another.
Be concise and precise. Ask for clarification when requirements are ambiguous.`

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

	if err := validateModeFlags(*auto, *yolo, *prompt); err != nil {
		fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
		os.Exit(1)
	}
	if *prompt != "" && !*yolo {
		fmt.Fprintf(os.Stderr, "gohome: --prompt (non-interactive mode) requires --yolo\n")
		os.Exit(1)
	}
	if *verbose && *prompt == "" {
		fmt.Fprintf(os.Stderr, "gohome: --verbose requires --prompt\n")
		os.Exit(1)
	}
	if *prompt == "-" && !*verbose {
		fmt.Fprintf(os.Stderr, "gohome: --prompt - (interactive mode) requires --verbose\n")
		os.Exit(1)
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
	settings, err := config.Load(globalCfgPath, config.DefaultProjectPath(cwd))
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: config load error: %v\n", err)
		os.Exit(1)
	}

	// Resolve model config.
	// When no configs exist and we're in interactive mode, defer resolution
	// so the setup wizard can run first.
	cfgName := *modelFlag
	if cfgName == "" {
		cfgName = settings.DefaultModel
	}
	needsWizard := false
	var mc config.ModelConfig
	var client common.Client
	mc, ok := settings.ModelConfig[cfgName]
	if !ok {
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
			fmt.Fprintf(os.Stderr, "gohome: no API key for model config %q.\n", cfgName)
			fmt.Fprintf(os.Stderr, "  Set apiKey in settings.json or the environment variable named by apiKeyEnv.\n")
			os.Exit(1)
		}

		// Build LLM client.
		client, err = llm.New(mc, apiKey, settings.RetryBackoffMs)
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
		var hfe *headless.Frontend
		if *prompt == "-" {
			hfe = headless.NewInteractiveFrontend(os.Stdin, true, os.Stdout)
		} else {
			hfe = headless.NewFrontend(*prompt, *verbose, os.Stdout)
		}
		hfe.SetMainSession(sess.ID)

		g := guard.NewGuard(wl, hfe, dl)
		g.SetYolo(*yolo)

		systemPrompt := defaultSystemPrompt
		if settings.SystemPrompt != "" {
			systemPrompt = settings.SystemPrompt
		}

		state := agent.NewSessionState(sess, writer, nil)
		contextWindow, err := applyModelConfig(state, cfgName, mc, client)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
			os.Exit(1)
		}
		compactCfg := agent.CompactConfig{
			Enabled:       settings.AutoCompact,
			Mode:          settings.AutoCompactMode,
			TriggerPct:    settings.AutoCompactPct,
			Leftover:      settings.AutoCompactLeftover,
			ContextWindow: contextWindow,
		}
		if compactCfg.Mode == "" {
			compactCfg.Mode = "percentage"
		}
		if compactCfg.TriggerPct <= 0 {
			compactCfg.TriggerPct = config.DefaultAutoCompactPct
		}
		if compactCfg.Leftover <= 0 {
			compactCfg.Leftover = config.DefaultAutoCompactLeftover
		}

		a := &agent.Agent{
			Tools:         registry,
			Guard:         g,
			Frontend:      hfe,
			State:         state,
			System:        systemPrompt,
			CompactCfg:    compactCfg,
			CompactPrompt: settings.AutoCompactPrompt,
			RetryBackoff:  llm.Backoff(settings.RetryBackoffMs),
			Home:          home,
		}
		a.RegisterSubagentTool()

		ctx, cancel := context.WithCancel(context.Background())
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			<-sigCh
			cancel()
		}()

		if *prompt == "-" {
			// Interactive multi-turn loop.
			for {
				text, err := hfe.AwaitUserInput(ctx)
				if err != nil {
					break
				}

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

				runErr := a.Run(ctx, sess)
				writer.Emit(session.TurnDone{SessionID: sess.ID})

				if runErr != nil && !errors.Is(runErr, context.Canceled) {
					if errors.Is(runErr, agent.ErrToolDenied) {
						continue
					}
					fmt.Fprintf(os.Stderr, "gohome: agent error: %v\n", runErr)
					break
				}
				if ctx.Err() != nil {
					break
				}
			}

			writer.Emit(session.SessionEnd{Reason: "exit"})
		} else {
			// One-shot: inject prompt as user message and run once.
			sess.History = append(sess.History, common.Message{
				Role: common.RoleUser,
				Content: []common.Block{
					{Kind: common.BlockText, Text: *prompt},
				},
			})
			writer.Emit(session.UserMessage{
				Content: []common.Block{
					{Kind: common.BlockText, Text: *prompt},
				},
			})

			runErr := a.Run(ctx, sess)
			signal.Stop(sigCh)
			cancel()

			if !*verbose {
				text := strings.TrimLeft(hfe.FinalText(), "\n")
				if text != "" {
					fmt.Print(text)
					if !strings.HasSuffix(text, "\n") {
						fmt.Println()
					}
				}
			}

			writer.Emit(session.SessionEnd{Reason: "prompt_done"})
			_ = closeWriter(writer, os.Stderr)
			if logFile != nil {
				_ = logFile.Close()
			}

			if runErr != nil && !errors.Is(runErr, context.Canceled) {
				fmt.Fprintf(os.Stderr, "gohome: agent error: %v\n", runErr)
				os.Exit(1)
			}
			return
		}

		signal.Stop(sigCh)
		cancel()
		_ = closeWriter(writer, os.Stderr)
		if logFile != nil {
			_ = logFile.Close()
		}
		return
	}

	// Build frontend and guard (TUI path).
	fe := tui.NewFrontend()
	g := guard.NewGuard(wl, fe, dl)
	g.SetYolo(*yolo)

	// Build TUI model.
	m := tui.New(fe, sess.ID)
	m.SetYoloCallback(g.SetYolo)
	m.SetModelName(mc.ModelName)
	// A resumed session also takes the current model config.
	state := agent.NewSessionState(sess, writer, nil)
	contextWindow, err := applyModelConfig(state, cfgName, mc, client)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
		os.Exit(1)
	}
	m.SetContextWindow(contextWindow)
	m.SetYolo(*yolo)

	// Auto mode classifier. Set even when --auto is off, so /auto works.
	classifierFn, err := classifierClient(settings, state)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: %v\n", err)
		os.Exit(1)
	}
	g.SetClassifier(autoclass.New(classifierFn, cwd))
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
	}

	// Build tea program and wire frontend.
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	fe.SetProgram(p)

	// Build agent.
	systemPrompt := defaultSystemPrompt
	if settings.SystemPrompt != "" {
		systemPrompt = settings.SystemPrompt
	}

	compactCfg := agent.CompactConfig{
		Enabled:       settings.AutoCompact,
		Mode:          settings.AutoCompactMode,
		TriggerPct:    settings.AutoCompactPct,
		Leftover:      settings.AutoCompactLeftover,
		ContextWindow: contextWindow,
	}
	if compactCfg.Mode == "" {
		compactCfg.Mode = "percentage"
	}
	if compactCfg.TriggerPct <= 0 {
		compactCfg.TriggerPct = config.DefaultAutoCompactPct
	}
	if compactCfg.Leftover <= 0 {
		compactCfg.Leftover = config.DefaultAutoCompactLeftover
	}

	a := &agent.Agent{
		Tools:         registry,
		Guard:         g,
		Frontend:      fe,
		State:         state,
		System:        systemPrompt,
		CompactCfg:    compactCfg,
		CompactPrompt: settings.AutoCompactPrompt,
		RetryBackoff:  llm.Backoff(settings.RetryBackoffMs),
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
		ResumeSession: func(id string) (string, []common.Message, []*session.Session, error) {
			listings, err := session.List(home, cwd)
			if err != nil {
				return "", nil, nil, err
			}
			var path string
			for _, l := range listings {
				if l.ID == id {
					path = l.Path
					break
				}
			}
			if path == "" {
				return "", nil, nil, fmt.Errorf("session %q not found", id)
			}
			loaded, history, err := session.Load(path)
			if err != nil {
				return "", nil, nil, err
			}

			resolvedID := loaded.ID

			err = state.Swap("resume "+id, func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
				oldWriter.Emit(session.SessionEnd{Reason: "switch"})
				_ = oldWriter.Close()

				newWriter, err := session.OpenWriter(path)
				if err != nil {
					return nil, nil, fmt.Errorf("open writer: %w", err)
				}
				return loaded, newWriter, nil
			})
			if err != nil {
				return "", nil, nil, err
			}
			return resolvedID, history, loadChildren(home, cwd, resolvedID), nil
		},
		NewSession: func() (string, error) {
			id := session.NewID()
			currentModel := state.Model()
			currentCfg := state.ModelConfig()
			newSess := session.NewSession(id, cwd, currentModel, currentCfg)
			wrPath := session.SessionPath(home, cwd, id, time.Now().UTC())

			err := state.Swap("new "+id, func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
				oldWriter.Emit(session.SessionEnd{Reason: "switch"})
				_ = oldWriter.Close()

				newWriter, err := session.OpenWriter(wrPath)
				if err != nil {
					return nil, nil, fmt.Errorf("open writer: %w", err)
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
				return "", 0, fmt.Errorf("no API key for model config %q", name)
			}
			newClient, err := llm.New(cfg, apiKey, settings.RetryBackoffMs)
			if err != nil {
				return "", 0, fmt.Errorf("create client for %q: %w", name, err)
			}
			ctxWin, err := applyModelConfig(state, name, cfg, newClient)
			if err != nil {
				return "", 0, err
			}
			return cfg.ModelName, ctxWin, nil
		},
		OpenConfig: func() (config.AnnotatedSettings, error) {
			return config.LoadAnnotated(globalCfgPath, config.DefaultProjectPath(cwd))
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

	// If no model configs exist, show the setup wizard before starting the agent loop.
	if needsWizard {
		m.ShowStartupWizard(func(path string) {
			fail := func(msg string, err error) {
				slog.Error("setup wizard apply failed", "msg", msg, "err", err)
				m.ShowNotice(fmt.Sprintf("%s: %v", msg, err))
			}
			reloaded, err := config.Load(globalCfgPath, config.DefaultProjectPath(cwd))
			if err != nil {
				fail("Could not load saved config", err)
				return
			}
			settings = reloaded
			m.SetSettings(reloaded)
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
			newClient, err := llm.New(cfg, key, settings.RetryBackoffMs)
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
		})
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
}
