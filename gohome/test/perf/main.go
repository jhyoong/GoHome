// Command perf measures the CPU, memory and disk use of gohome in long sessions.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

type options struct {
	binary      string
	settings    string
	model       string
	files       string
	context     int
	compactions int
	idle        time.Duration
	stepTimeout time.Duration
	maxRSSMB    float64
	maxIdleCPU  float64
}

func main() {
	var o options
	flag.StringVar(&o.binary, "gohome", defaultBinary(), "the gohome `binary` to test")
	flag.StringVar(&o.settings, "settings", defaultSettings(), "settings `file` with the model configs")
	flag.StringVar(&o.model, "model", "", "model config `name` (default: defaultModel of the settings file)")
	flag.StringVar(&o.files, "files", ".", "`folder` with source code and text for the model to read")
	flag.IntVar(&o.context, "context", 131072, "context window to fill, in `tokens`")
	flag.IntVar(&o.compactions, "compactions", 2, "compactions to run after the context is full")
	flag.DurationVar(&o.idle, "idle", 30*time.Second, "how long to watch the idle TUI")
	flag.DurationVar(&o.stepTimeout, "step-timeout", 30*time.Minute, "longest wait for one step")
	flag.Float64Var(&o.maxRSSMB, "max-rss", 100, "memory limit in `MB`")
	flag.Float64Var(&o.maxIdleCPU, "max-idle-cpu", 2, "CPU limit of the idle TUI, in `percent` of one core")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	passed, err := run(ctx, o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "perf:", err)
		os.Exit(2)
	}
	if !passed {
		os.Exit(1)
	}
}

func defaultBinary() string {
	name := "gohome"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join("bin", name)
}

func defaultSettings() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gohome", "settings.json")
}

func run(ctx context.Context, o options) (passed bool, err error) {
	b, err := newBench(o)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, b.close()) }()

	fmt.Printf("Testing %s with model config %q, context window %d.\nResults go to %s\n\n", b.version, b.modelName, o.context, b.dir)
	for _, phase := range []func(context.Context) error{b.fill, b.tui, b.compact} {
		if err := phase(ctx); err != nil {
			b.problem("%v", err)
			break
		}
	}
	return b.report()
}

const (
	maxTokens    = 8192
	apiKeyEnv    = "GOHOME_PERF_API_KEY"
	maxThinking  = maxTokens / 2
	minTextBytes = 100 << 10
)

func loadModel(o options) (string, config.ModelConfig, error) {
	raw, err := os.ReadFile(o.settings)
	if err != nil {
		return "", config.ModelConfig{}, err
	}
	var s config.Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", config.ModelConfig{}, fmt.Errorf("%s: %w", o.settings, err)
	}
	name := o.model
	if name == "" {
		name = s.DefaultModel
	}
	m, ok := s.ModelConfig[name]
	if !ok {
		return "", config.ModelConfig{}, fmt.Errorf("%s has no model config %q", o.settings, name)
	}
	m.ContextWindow = o.context
	m.MaxTokens = maxTokens
	if m.ThinkingBudget > maxThinking || m.Wire == config.WireAnthropic && m.ThinkingBudget == 0 {
		m.ThinkingBudget = maxThinking
	}
	return name, m, nil
}

func newBench(o options) (*bench, error) {
	binary, err := exec.LookPath(o.binary)
	if err != nil {
		return nil, fmt.Errorf("%w (build it first, or use -gohome)", err)
	}
	if o.binary, err = filepath.Abs(binary); err != nil {
		return nil, err
	}
	version, err := exec.Command(o.binary, "--version").Output()
	if err != nil {
		return nil, fmt.Errorf("%s --version: %w", o.binary, err)
	}
	name, model, err := loadModel(o)
	if err != nil {
		return nil, err
	}
	text, err := collectText(o.files, 4*o.context)
	if err != nil {
		return nil, err
	}
	if len(text) < minTextBytes {
		return nil, fmt.Errorf("%s has only %d KB of source code and text, use -files with a larger folder", o.files, len(text)>>10)
	}

	host, _ := os.Hostname()
	dir, err := filepath.Abs(fmt.Sprintf("gohome-perf-%s-%s", host, time.Now().Format("20060102-150405")))
	if err != nil {
		return nil, err
	}
	b := &bench{
		opt: o, dir: dir, home: filepath.Join(dir, "home"), work: filepath.Join(dir, "work"),
		version: string(trimLine(version)), host: host, modelName: name, model: model, text: text, started: time.Now(),
	}
	for _, d := range []string{filepath.Join(b.home, ".gohome"), b.work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	b.env = append(os.Environ(), "HOME="+b.home, "USERPROFILE="+b.home, "TERM=xterm-256color")
	if model.APIKey != "" {
		b.env = append(b.env, apiKeyEnv+"="+model.APIKey)
		b.model.APIKey, b.model.APIKeyEnv = "", apiKeyEnv
	}
	if b.csv, err = os.Create(filepath.Join(dir, "samples.csv")); err != nil {
		return nil, err
	}
	_, err = fmt.Fprintln(b.csv, "seconds,phase,context_tokens,cpu_seconds,cpu_percent,rss_mb,written_mb")
	return b, err
}
