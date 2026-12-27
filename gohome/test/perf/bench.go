package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

const (
	sampleEvery    = 500 * time.Millisecond
	largeFile      = 20 << 10
	smallFile      = 4 << 10
	stopBelowSpare = 3000
	maxNoGrowth    = 3
)

type usage struct {
	cpu          time.Duration
	rss, written int64
}

type step struct {
	phase      string
	tokens     int
	took       time.Duration
	cpu        time.Duration
	rss        int64
	compaction bool
}

type phaseResult struct {
	name    string
	took    time.Duration
	cpu     time.Duration
	peakRSS int64
	endRSS  int64
	written int64
}

func (p phaseResult) cpuPercent() float64 { return percent(p.cpu, p.took) }

type tuiResult struct {
	load, loadCPU   time.Duration
	idleCPU         float64
	scrollKeys      int
	scrollCPU       time.Duration
	reply, replyCPU time.Duration
}

type bench struct {
	opt              options
	dir, home, work  string
	version, host    string
	modelName        string
	model            config.ModelConfig
	env              []string
	text             []byte
	textUsed, fileNo int
	csv              *os.File
	started          time.Time

	sessionID   string
	tokens      atomic.Int64
	maxRequest  int
	compactions int
	retries     int
	refused     int
	steps       []step
	phases      []phaseResult
	tuiRun      *tuiResult
	problems    []string
	notices     []string
}

func (b *bench) problem(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	b.problems = append(b.problems, msg)
	fmt.Println("PROBLEM:", msg)
}

// close removes the settings: headers can hold secrets.
func (b *bench) close() error {
	err := os.Remove(b.settingsPath())
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return errors.Join(err, b.csv.Close())
}

func (b *bench) settingsPath() string { return filepath.Join(b.home, ".gohome", "settings.json") }

func (b *bench) writeSettings(autoCompact bool) error {
	settings, err := json.MarshalIndent(map[string]any{
		"modelConfig":  map[string]any{b.modelName: b.model},
		"defaultModel": b.modelName,
		"autoCompact":  autoCompact,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(b.settingsPath(), settings, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(b.home, ".gohome", "whitelist.json"), []byte(`{"tools":["read"]}`), 0o600)
}

func (b *bench) command(args ...string) *exec.Cmd {
	cmd := exec.Command(b.opt.binary, args...)
	cmd.Dir, cmd.Env = b.work, b.env
	return cmd
}

type monitor struct {
	b       *bench
	phase   string
	pid     int
	started time.Time
	stop    chan struct{}
	done    chan struct{}

	mu   sync.Mutex
	last usage
	peak int64
}

func (b *bench) watch(phase string, pid int) *monitor {
	m := &monitor{b: b, phase: phase, pid: pid, started: time.Now(), stop: make(chan struct{}), done: make(chan struct{})}
	m.sample()
	go func() {
		defer close(m.done)
		tick := time.NewTicker(sampleEvery)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				m.sample()
			case <-m.stop:
				return
			}
		}
	}()
	return m
}

func (m *monitor) sample() usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, err := readUsage(m.pid)
	if err != nil {
		return m.last
	}
	cpuPercent := percent(u.cpu-m.last.cpu, sampleEvery)
	m.last, m.peak = u, max(m.peak, u.rss)
	_, _ = fmt.Fprintf(m.b.csv, "%.1f,%s,%d,%.2f,%.1f,%.1f,%.2f\n", time.Since(m.b.started).Seconds(),
		m.phase, m.b.tokens.Load(), u.cpu.Seconds(), cpuPercent, mb(u.rss), mb(u.written))
	return u
}

func (m *monitor) finish() phaseResult {
	close(m.stop)
	<-m.done
	u := m.sample()
	r := phaseResult{name: m.phase, took: time.Since(m.started), cpu: u.cpu, peakRSS: m.peak, endRSS: u.rss, written: u.written}
	m.b.phases = append(m.b.phases, r)
	return r
}

type headlessRun struct {
	b      *bench
	mon    *monitor
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr bytes.Buffer
	events chan agent.Event
}

func (b *bench) startHeadless(phase string, args ...string) (*headlessRun, error) {
	h := &headlessRun{b: b, events: make(chan agent.Event, 64)}
	h.cmd = b.command(append([]string{"--prompt", "-", "--verbose", "--approve=deny"}, args...)...)
	h.cmd.Stderr = &h.stderr
	var err error
	if h.stdin, err = h.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := h.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := h.cmd.Start(); err != nil {
		return nil, err
	}
	h.mon = b.watch(phase, h.cmd.Process.Pid)
	go func() {
		defer close(h.events)
		r := bufio.NewReader(stdout)
		for {
			line, err := r.ReadBytes('\n')
			var ev agent.Event
			if json.Unmarshal(line, &ev) == nil && ev.Kind != "" {
				h.events <- ev
			}
			if err != nil {
				return
			}
		}
	}()
	return h, nil
}

func (h *headlessRun) end() {
	h.mon.finish()
	_, _ = fmt.Fprintln(h.stdin, `{"type":"exit"}`)
	_ = h.stdin.Close()
	kill := time.AfterFunc(10*time.Second, func() { _ = h.cmd.Process.Kill() })
	defer kill.Stop()
	for range h.events {
	}
	const refusedCalls = 3
	if err := h.cmd.Wait(); err != nil && h.cmd.ProcessState.ExitCode() != refusedCalls {
		h.b.problem("gohome ended the %s phase with %v: %s", h.mon.phase, err, lastLine(h.stderr.String()))
	}
}

func (h *headlessRun) ask(ctx context.Context, text string) (step, error) {
	line, err := json.Marshal(map[string]string{"type": "user_message", "content": text})
	if err != nil {
		return step{}, err
	}
	before, start := h.mon.sample(), time.Now()
	if _, err := h.stdin.Write(append(line, '\n')); err != nil {
		return step{}, fmt.Errorf("gohome stopped: %s", lastLine(h.stderr.String()))
	}
	ctx, cancel := context.WithTimeout(ctx, h.b.opt.stepTimeout)
	defer cancel()

	st := step{phase: h.mon.phase}
	var runErr error
	for {
		select {
		case <-ctx.Done():
			_ = h.cmd.Process.Kill()
			return st, fmt.Errorf("the step did not finish: %w", context.Cause(ctx))
		case ev, ok := <-h.events:
			if !ok {
				return st, fmt.Errorf("gohome stopped: %s", lastLine(h.stderr.String()))
			}
			h.b.sessionID = ev.SessionID
			switch ev.Kind {
			case agent.EventTurnDone:
				if s := ev.TurnStats; s != nil {
					request := s.InputTokens + s.CacheReadTokens + s.CacheWriteTokens
					h.b.maxRequest = max(h.b.maxRequest, request)
					h.b.tokens.Store(int64(request + s.OutputTokens))
				}
			case agent.EventNotice:
				h.b.notices = append(h.b.notices, fmt.Sprintf("%s, %d tokens: %s", st.phase, h.b.tokens.Load(), ev.Notice))
				fmt.Println("gohome says:", ev.Notice)
			case agent.EventCompacting:
				fmt.Printf("%-8s compacting...\n", st.phase)
			case agent.EventCompacted:
				h.b.compactions++
				st.compaction = true
			case agent.EventToolRefused:
				h.b.refused++
			case agent.EventRetrying:
				h.b.retries++
			case agent.EventError:
				runErr = errors.New(ev.ErrMessage)
			case agent.EventRunDone:
				after := h.mon.sample()
				st.tokens, st.took = int(h.b.tokens.Load()), time.Since(start)
				st.cpu, st.rss = after.cpu-before.cpu, after.rss
				h.b.steps = append(h.b.steps, st)
				fmt.Printf("%-8s %7d tokens  %7.1fs  gohome CPU %5dms  memory %5.1f MB\n",
					st.phase, st.tokens, st.took.Seconds(), st.cpu.Milliseconds(), mb(st.rss))
				return st, runErr
			}
		}
	}
}

func (b *bench) nextFile(size int) (string, error) {
	if b.textUsed+size > len(b.text) {
		b.textUsed = 0
	}
	chunk := b.text[b.textUsed:min(b.textUsed+size, len(b.text))]
	if i := bytes.LastIndexByte(chunk, '\n'); i > 0 {
		chunk = chunk[:i+1]
	}
	b.textUsed += len(chunk)
	b.fileNo++
	name := fmt.Sprintf("part-%03d.txt", b.fileNo)
	return name, os.WriteFile(filepath.Join(b.work, name), chunk, 0o600)
}

func (b *bench) readNext(ctx context.Context, h *headlessRun, size int) (step, error) {
	name, err := b.nextFile(size)
	if err != nil {
		return step{}, err
	}
	return h.ask(ctx, fmt.Sprintf("Read the file %s with one call of the read tool. Then say in one short sentence what is in it. Use no other tool.", name))
}

func (b *bench) fill(ctx context.Context) error {
	if err := b.writeSettings(false); err != nil {
		return err
	}
	h, err := b.startHeadless("fill")
	if err != nil {
		return err
	}
	defer h.end()

	size, growth, noGrowth := largeFile, 0, 0
	for {
		before := int(b.tokens.Load())
		spare := b.opt.context - maxTokens - before
		if size == largeFile && spare < 2*growth {
			size, growth = smallFile, growth*smallFile/largeFile
		}
		if spare < max(stopBelowSpare, growth+growth/2) {
			return nil
		}
		st, err := b.readNext(ctx, h, size)
		if err != nil {
			return err
		}
		if st.tokens == 0 {
			return errors.New("the server sends no token counts, so the context size is unknown")
		}
		if d := st.tokens - before; before > 0 {
			growth = max(growth, d)
			if d < size/20 {
				noGrowth++
			} else {
				noGrowth = 0
			}
		}
		if noGrowth == maxNoGrowth {
			return fmt.Errorf("the context stopped growing at %d tokens: the model does not read the files", st.tokens)
		}
	}
}

func (b *bench) compact(ctx context.Context) error {
	if b.opt.compactions <= 0 {
		return nil
	}
	if err := b.writeSettings(true); err != nil {
		return err
	}
	h, err := b.startHeadless("compact", "--session", b.sessionID)
	if err != nil {
		return err
	}
	defer h.end()

	maxSteps := b.opt.compactions * b.opt.context * 4 / largeFile
	for range maxSteps {
		if _, err := b.readNext(ctx, h, largeFile); err != nil {
			return err
		}
		if b.compactions >= b.opt.compactions {
			return nil
		}
	}
	return fmt.Errorf("only %d of %d compactions after %d steps", b.compactions, b.opt.compactions, maxSteps)
}

var textExtensions = []string{".go", ".md", ".txt", ".py", ".js", ".ts", ".rs", ".c", ".h", ".cpp", ".java", ".sh"}

func collectText(root string, limit int) ([]byte, error) {
	var out []byte
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "gohome-perf-")):
			return fs.SkipDir
		case !d.Type().IsRegular() || !slices.Contains(textExtensions, filepath.Ext(path)):
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if out = append(out, data...); len(out) >= limit {
			return fs.SkipAll
		}
		return nil
	})
	return out, err
}

func trimLine(b []byte) []byte { return bytes.TrimSpace(b) }

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndexByte(s, '\n')+1:]
}

func mb(n int64) float64 { return float64(n) / (1 << 20) }

func percent(part, whole time.Duration) float64 {
	if whole <= 0 {
		return 0
	}
	return 100 * part.Seconds() / whole.Seconds()
}
