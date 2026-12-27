// Command gohome is a terminal coding agent.
package main

//go:generate goversioninfo -o resource_windows.syso

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
)

var version = "dev"

var (
	modelFlag   = flag.String("model", "", "model config name override")
	yolo        = flag.Bool("yolo", false, "disable all approval prompts")
	auto        = flag.Bool("auto", false, "start in auto mode: an LLM classifier approves safe tool calls")
	resume      = flag.Bool("resume", false, "resume the most recent session of this folder")
	sessionID   = flag.String("session", "", "resume the session with this `id` (see /resume)")
	cwdFlag     = flag.String("cwd", "", "run as if started in this `dir`")
	showVersion = flag.Bool("version", false, "print version and exit")
	showConfig  = flag.Bool("config", false, "print merged configuration and exit")
	showPrompt  = flag.Bool("show-system-prompt", false, "print the final system prompt and exit")
	_           = flag.Bool("list-sessions", false, "print the sessions of all folders as JSON lines and exit")
	_           = flag.String("show-session", "", "print the session with this `id` as JSON and exit")
	_           = flag.String("stop-session", "", "stop the background run of the session with this `id` and exit")
	_           = flag.String("delete-session", "", "delete the session with this `id` and exit")
	prompt      = flag.String("prompt", "", "run headless with this prompt; use - for interactive JSONL mode (requires --verbose)")
	approve     = flag.String("approve", "", "headless approval policy: deny (default), auto, ask or yolo (requires --prompt)")
	verbose     = flag.Bool("verbose", false, "emit all events as JSON lines (requires --prompt)")
	controlFlag = flag.Bool("control", false, "run one session for another program, over JSON lines on stdin and stdout (not on Windows)")
	images      []string
	silent      = flag.Bool("silent", false, "do not print notices (retries, compaction) or denied calls to stderr (requires --prompt)")
)

func init() {
	flag.Func("image", "attach an image to the --prompt message; repeatable (requires --prompt)", func(v string) error {
		images = append(images, v)
		return nil
	})
}

func errOut() io.Writer { return headless.TerminalWriter(os.Stderr) }

func printErr(format string, args ...any) {
	_, _ = fmt.Fprintf(errOut(), "gohome: %s\n", fmt.Sprintf(format, args...))
}

func main() {
	sudoPassword := takeSudoPasswordEnv()

	flag.CommandLine.SetOutput(errOut())
	flag.Parse()

	var set []string
	flag.Visit(func(f *flag.Flag) { set = append(set, f.Name) })
	if *controlFlag {
		if code, err := checkControl(runtime.GOOS, set); err != nil {
			printErr("%s", err)
			os.Exit(code)
		}
	}
	command, err := sessionCommand(set)
	if err != nil {
		printErr("%s", err)
		os.Exit(exitUsage)
	}
	if *showVersion {
		fmt.Println(versionString(version, buildSettings()))
		return
	}
	if err := checkArgs(flag.Args()); err != nil {
		printErr("%s", err)
		flag.Usage()
		os.Exit(exitUsage)
	}
	if err := checkValues(set); err != nil {
		printErr("%s", err)
		os.Exit(exitUsage)
	}
	missingDir := ""
	if *cwdFlag != "" {
		err := enterDir(*cwdFlag)
		if command != "" && errors.Is(err, os.ErrNotExist) {
			missingDir, err = filepath.Abs(*cwdFlag)
		}
		if err != nil {
			printErr("--cwd: %s", err)
			os.Exit(exitUsage)
		}
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		printErr("cannot determine home directory: %v", err)
		os.Exit(exitError)
	}
	cwd, err := os.Getwd()
	if err != nil {
		printErr("cannot determine working directory: %v", err)
		os.Exit(exitError)
	}

	if command != "" {
		if missingDir != "" {
			cwd = resolveMissing(missingDir)
		}
		slog.SetDefault(slog.New(slog.DiscardHandler))
		os.Exit(runSessionCommand(command, flag.Lookup(command).Value.String(), filepath.Join(userHome, ".gohome"), cwd, os.Stdout, errOut()))
	}

	switch {
	case *showConfig:
		os.Exit(printConfig(userHome, cwd))
	case *showPrompt:
		os.Exit(printSystemPrompt(userHome, cwd))
	}

	policy, err := checkFlags(set)
	if err != nil {
		printErr("%s", err)
		os.Exit(exitUsage)
	}
	imagePaths, err := checkImageFlags(images, *prompt)
	if err != nil {
		printErr("%s", err)
		os.Exit(exitUsage)
	}

	home := filepath.Join(userHome, ".gohome")
	logFile := initLogging(home, *silent, errOut())
	slog.Info("gohome started", "cwd", cwd, "home", home, "yolo", *yolo, "auto", *auto, "resume", *resume, "session", *sessionID, "control", *controlFlag)

	a, err := newApp(appOptions{
		userHome:  userHome,
		cwd:       cwd,
		modelFlag: *modelFlag,
		open:      openOptions{resume: *resume, id: *sessionID, silent: *silent, control: *controlFlag},
		headless:  *prompt != "" || *controlFlag,
	})
	if err != nil {
		printErr("%v", err)
		os.Exit(exitError)
	}

	var code int
	switch {
	case *controlFlag:
		code = runControl(a, controlMode(*yolo, *auto), sudoPassword, os.Stdin, os.Stdout, errOut())
	case *prompt != "":
		code = runHeadless(headlessRun{
			app:          a,
			prompt:       *prompt,
			images:       imagePaths,
			verbose:      *verbose,
			silent:       *silent,
			policy:       policy,
			sudoPassword: sudoPassword,
			stdin:        os.Stdin,
			stdout:       os.Stdout,
			stderr:       os.Stderr,
		})
	default:
		if logFile != nil {
			a.logPath = logFile.Name()
		}
		code = runTUI(a, *yolo, *auto)
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	os.Exit(code)
}

func checkArgs(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected argument %q (gohome takes flags only; use --prompt for a prompt)", args[0])
	}
	return nil
}

var flagsWithValue = []string{"cwd", "delete-session", "model", "prompt", "session", "show-session", "stop-session"}

func checkValues(set []string) error {
	for _, name := range set {
		if slices.Contains(flagsWithValue, name) && flag.Lookup(name).Value.String() == "" {
			return fmt.Errorf("--%s needs a value, but the one given is empty", name)
		}
	}
	return nil
}

func resolveMissing(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolveMissing(parent), filepath.Base(path))
}

func enterDir(dir string) error {
	st, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.Chdir(abs); err != nil {
		return err
	}
	return os.Setenv("PWD", abs)
}

func initLogging(home string, silent bool, stderr io.Writer) *os.File {
	f, err := setupLogging(home)
	if err != nil {
		slog.SetDefault(slog.New(slog.DiscardHandler))
		if !silent {
			_, _ = fmt.Fprintf(stderr, "gohome: logging setup failed: %v (continuing without file log)\n", err)
		}
		return nil
	}
	return f
}

func checkFlags(set []string) (headless.Policy, error) {
	policy, err := resolveApprove(*approve, slices.Contains(set, "approve"), *yolo, *auto, *prompt)
	if err != nil {
		return "", err
	}
	switch {
	case *resume && *sessionID != "":
		return "", errors.New("--resume and --session cannot be used together")
	case *verbose && *prompt == "":
		return "", errors.New("--verbose requires --prompt")
	case *prompt == "-" && !*verbose:
		return "", errors.New("--prompt - (interactive mode) requires --verbose")
	case *silent && *prompt == "":
		return "", errors.New("--silent requires --prompt")
	case *silent && *verbose:
		return "", errors.New("--silent cannot be used with --verbose")
	}
	return policy, nil
}

func loadMerged(userHome, cwd string) (config.Settings, error) {
	return config.Load(config.DefaultGlobalPath(userHome), config.DefaultProjectPath(cwd))
}

func printConfig(userHome, cwd string) int {
	s, err := loadMerged(userHome, cwd)
	if err != nil {
		printErr("%v", err)
		return exitError
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(maskAPIKeys(s))
	return exitOK
}

func printSystemPrompt(userHome, cwd string) int {
	s, err := loadMerged(userHome, cwd)
	if err != nil {
		printErr("%v", err)
		return exitError
	}
	_, view := systemPrompt(s, cwd, scanSkills(s, cwd, userHome))
	fmt.Println(view)
	return exitOK
}

const maskedAPIKey = "********"

func maskAPIKeys(s config.Settings) config.Settings {
	if len(s.ModelConfig) == 0 {
		return s
	}
	mcs := make(map[string]config.ModelConfig, len(s.ModelConfig))
	for name, mc := range s.ModelConfig {
		if mc.APIKey != "" {
			mc.APIKey = maskedAPIKey
		}
		if len(mc.Headers) > 0 {
			masked := make(map[string]string, len(mc.Headers))
			for k := range mc.Headers {
				masked[k] = maskedAPIKey
			}
			mc.Headers = masked
		}
		mcs[name] = mc
	}
	s.ModelConfig = mcs
	return s
}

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
