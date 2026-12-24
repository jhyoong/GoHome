//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"golang.org/x/sys/unix"
)

// ptyWait is the limit of every wait in the pty tests.
const ptyWait = 30 * time.Second

// ptyMaster is the master side of a pseudo-terminal. A goroutine collects what
// the program writes.
type ptyMaster struct {
	fd      int
	slave   *os.File
	stop    chan struct{}
	stopped chan struct{}
	once    sync.Once

	mu   sync.Mutex
	out  bytes.Buffer
	idle int  // reads that found nothing
	eof  bool // no process has the slave side open
}

// openPTY opens a pseudo-terminal of 100x40. The test keeps the slave side
// open, as a shell would. Both sides are closed when the test ends.
func openPTY(t *testing.T) *ptyMaster {
	t.Helper()
	// Non-blocking, so the reader never holds the fd open while it is closed.
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	m := &ptyMaster{fd: fd, stop: make(chan struct{}), stopped: make(chan struct{})}
	go m.read()
	t.Cleanup(m.close)
	name, err := unlockPTY(fd)
	if err != nil {
		t.Fatalf("unlock the pty: %v", err)
	}
	slave, err := os.OpenFile(name, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	t.Cleanup(func() { _ = slave.Close() })
	m.slave = slave
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 100}); err != nil {
		t.Fatalf("set the window size: %v", err)
	}
	return m
}

func (m *ptyMaster) read() {
	defer close(m.stopped)
	buf := make([]byte, 4096)
	for {
		select {
		case <-m.stop:
			return
		default:
		}
		n, err := unix.Read(m.fd, buf)
		if n > 0 {
			m.mu.Lock()
			m.out.Write(buf[:n])
			m.mu.Unlock()
			continue
		}
		m.mu.Lock()
		m.idle++
		m.eof = err == nil || errors.Is(err, unix.EIO)
		m.mu.Unlock()
		if err != nil && !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EINTR) && !errors.Is(err, unix.EIO) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// close closes the master side: the terminal is gone.
func (m *ptyMaster) close() {
	m.once.Do(func() {
		close(m.stop)
		<-m.stopped
		_ = unix.Close(m.fd)
	})
}

// drain waits until everything written so far is in out, or the master side is
// closed.
func (m *ptyMaster) drain() {
	idle := func() int {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.idle
	}
	for first := idle(); idle() < first+2; { // the first one may have started before the call
		select {
		case <-m.stopped:
			return
		case <-time.After(time.Millisecond):
		}
	}
}

// text returns what the program wrote, without escape sequences.
func (m *ptyMaster) text() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.ReplaceAll(ansi.Strip(m.out.String()), "\r\n", "\n")
}

func (m *ptyMaster) atEOF() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.eof
}

func (m *ptyMaster) raw() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.out.String()
}

func (m *ptyMaster) write(t *testing.T, s string) {
	t.Helper()
	if _, err := unix.Write(m.fd, []byte(s)); err != nil {
		t.Fatalf("write to the pty: %v", err)
	}
}

// fakeModel is an OpenAI-compatible model server on 127.0.0.1. Each chat
// request waits until the test sends its answer.
type fakeModel struct {
	url     string
	answers chan string // the data lines of one reply

	mu   sync.Mutex
	reqs []string
}

func startFakeModel(t *testing.T) *fakeModel {
	t.Helper()
	f := &fakeModel{answers: make(chan string)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r) // the vision check
			return
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, string(body))
		f.mu.Unlock()
		select {
		case a := <-f.answers:
			if a == modelError {
				http.Error(w, "broken", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, a+"data: [DONE]\n\n")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func (f *fakeModel) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reqs)
}

func (f *fakeModel) answer(t *testing.T, a string) {
	t.Helper()
	select {
	case f.answers <- a:
	case <-time.After(ptyWait):
		t.Fatal("no model request to answer")
	}
}

// modelError is an answer that makes the request fail.
const modelError = "error"

func sseText(text string) string {
	return fmt.Sprintf("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%q}}]}\n\n"+
		"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n", text)
}

// sseShell is a reply with one shell call of the given ID.
func sseShell(id, command string) string {
	args, _ := json.Marshal(map[string]string{"command": command})
	return sseCall(id, "shell", string(args))
}

// sseCall is a reply with one call of a tool. args is the JSON input.
func sseCall(id, tool, args string) string {
	call, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{
		"tool_calls": []any{map[string]any{"index": 0, "id": id, "type": "function",
			"function": map[string]string{"name": tool, "arguments": args}}},
	}}}})
	return "data: " + string(call) + "\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n"
}

// ptyWorld is a home folder with settings for a fake model, and a project
// folder, for one or more gohome processes.
type ptyWorld struct {
	userHome, home, cwd string
	model               *fakeModel
}

func newPTYWorld(t *testing.T) *ptyWorld {
	t.Helper()
	w := &ptyWorld{userHome: t.TempDir(), model: startFakeModel(t)}
	w.home = filepath.Join(w.userHome, ".gohome")
	cwd, err := filepath.EvalSymlinks(t.TempDir()) // as os.Getwd reports it
	if err != nil {
		t.Fatal(err)
	}
	w.cwd = cwd
	writeGlobalSettings(t, w.userHome, fmt.Sprintf(`{"defaultModel": "main", "retry": {"maxRetries": 0}, "modelConfig": {
	  "main": {"wire": "openai", "baseURL": %q, "modelName": "m", "contextWindow": 100000}}}`, w.model.url))
	return w
}

// marker is a file that the shell call of the tests creates.
func (w *ptyWorld) marker() string { return filepath.Join(w.cwd, "marker") }

// shellCall is a reply with a call that is on no whitelist.
func (w *ptyWorld) shellCall() string { return sseShell("t1", "touch marker && echo tool-output-42") }

// session returns the listing of the only session.
func (w *ptyWorld) session(t *testing.T) session.Listing {
	t.Helper()
	l, err := session.List(w.home, w.cwd)
	if err != nil || len(l) != 1 {
		t.Fatalf("sessions = %v (err %v), want one", l, err)
	}
	return l[0]
}

// printLog adds the log file of gohome to the test output.
func (w *ptyWorld) printLog(t *testing.T) {
	t.Helper()
	if logs, _ := filepath.Glob(filepath.Join(w.home, "logs", "*.log")); len(logs) > 0 {
		t.Logf("log:\n%s", readText(t, logs[len(logs)-1]))
	}
}

type sessionLine struct {
	Type      string `json:"type"`
	ToolUseID string `json:"toolUseId"`
	Reason    string `json:"reason"`
}

// saveLongSession writes the session "old1", long enough for /compact.
func (w *ptyWorld) saveLongSession(t *testing.T) {
	t.Helper()
	start := session.SessionStart{ID: "old1", CWD: w.cwd, StartedAt: time.Now().UTC().Add(-time.Hour)}
	text := strings.Repeat("old words ", 100)
	blocks := []common.Block{{Kind: common.BlockText, Text: text}}
	reply := session.AssistantMessage{Content: blocks, StopReason: "end_turn"}
	events := []any{reply}
	for range 5 {
		events = append(events, session.UserMessage{Content: blocks}, reply)
	}
	writeSession(t, w.home, w.cwd, start, text, events...)
}

// lines returns the complete lines of the session file.
func (w *ptyWorld) lines(t *testing.T) []sessionLine {
	t.Helper()
	text := readText(t, w.session(t).Path)
	var out []sessionLine
	for l := range strings.Lines(text) {
		var sl sessionLine
		if err := json.Unmarshal([]byte(l), &sl); err == nil {
			out = append(out, sl)
		}
	}
	return out
}

// requireParked checks that the session file ends with a park at call t1 and
// session_end, that t1 has no result and did not run, and that the lock is
// free.
func (w *ptyWorld) requireParked(t *testing.T) {
	t.Helper()
	lines := w.lines(t)
	n := len(lines)
	if n < 2 || lines[n-2].Type != "parked" || lines[n-2].ToolUseID != "t1" ||
		lines[n-1].Type != "session_end" || lines[n-1].Reason != "parked" {
		t.Errorf("session file = %+v, want parked t1 and session_end parked at the end", lines)
	}
	for _, l := range lines {
		if l.Type == "tool_result" {
			t.Errorf("the parked call has a result: %+v", l)
		}
	}
	if _, err := os.Stat(w.marker()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the call ran without approval (stat err %v)", err)
	}
	path := w.session(t).Path
	sessiontest.CheckLive(t, path, false)
	if s, err := session.Load(path); err != nil || s.Parked == nil || s.Parked.ToolUseID != "t1" {
		t.Errorf("loaded session: %+v, err %v; want it parked at t1", s, err)
	}
}

// requireEnd checks the reason of the last line, session_end.
func (w *ptyWorld) requireEnd(t *testing.T, reason string) {
	t.Helper()
	lines := w.lines(t)
	if last := lines[len(lines)-1]; last.Type != "session_end" || last.Reason != reason {
		t.Errorf("last line = %+v, want session_end %s", last, reason)
	}
	sessiontest.CheckLive(t, w.session(t).Path, false)
}

// mainProc is a gohome process: the real main in the folders of w.
type mainProc struct {
	w    *ptyWorld
	cmd  *exec.Cmd
	done chan struct{} // closed when the process has ended
	err  error         // from Wait, valid after done
}

// ptyProc is a gohome process in its own session, with a pseudo-terminal as
// its controlling terminal.
type ptyProc struct {
	mainProc
	tty *ptyMaster
}

// command is the real main with args, in the folders of w.
func (w *ptyWorld) command(args ...string) *exec.Cmd {
	list, _ := json.Marshal(args)
	cmd := exec.Command(os.Args[0], "-test.run=^TestPTY$")
	cmd.Dir = w.cwd
	cmd.Env = []string{
		"GOHOME_TEST_RUN_MAIN=1", "GOHOME_TEST_ARGS=" + string(list), "GOHOME_DEBUG=1",
		"HOME=" + w.userHome, "PATH=" + os.Getenv("PATH"), "TERM=xterm-256color",
		"SSH_TTY=/dev/pts/0", // no terminal queries, which nobody would answer here
	}
	return cmd
}

// start runs the real main with args. The process is killed when the test
// ends. It returns when the TUI is on the screen.
func (w *ptyWorld) start(t *testing.T, args ...string) *ptyProc {
	t.Helper()
	tty := openPTY(t)
	cmd := w.command(args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty.slave, tty.slave, tty.slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	p := &ptyProc{mainProc: mainProc{w: w, cmd: cmd, done: make(chan struct{})}, tty: tty}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill() // does nothing when it has ended
		<-p.done
		if t.Failed() {
			t.Logf("terminal of %v:\n%s", args, tty.text())
			w.printLog(t)
		}
	})
	p.waitUntil(t, "the TUI", func() bool { return strings.Contains(tty.raw(), "\x1b[?1049h") })
	return p
}

// waitUntil waits for cond while the process runs.
func (p *mainProc) waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(ptyWait)
	for !cond() {
		select {
		case <-p.done:
			if cond() {
				return
			}
			t.Fatalf("the process ended (%v) before %s", p.err, what)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitText waits until text was written to the terminal. Spaces do not count:
// the TUI can move the cursor over a space instead of writing it.
func (p *ptyProc) waitText(t *testing.T, text string) {
	t.Helper()
	noSpace := func(s string) string { return strings.Join(strings.Fields(s), "") }
	want := noSpace(text)
	p.waitUntil(t, fmt.Sprintf("%q on the terminal", text), func() bool { return strings.Contains(noSpace(p.tty.text()), want) })
}

func (p *mainProc) waitRequests(t *testing.T, n int) {
	t.Helper()
	p.waitUntil(t, fmt.Sprintf("model request %d", n), func() bool { return len(p.w.model.requests()) >= n })
}

// waitExit waits until the process has ended by itself, with exit code 0.
func (p *ptyProc) waitExit(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(ptyWait):
		t.Fatal("the process did not end")
	}
	p.tty.drain()
	if p.err != nil {
		t.Errorf("process ended with %v, want exit code 0", p.err)
	}
}

// send types a message and Enter. The caller waits for what it leads to: the
// typed text itself is drawn in pieces.
func (p *ptyProc) send(t *testing.T, text string) {
	t.Helper()
	p.tty.write(t, text+"\r")
}

// waitBackground waits until the session lock says background with policy.
func (p *mainProc) waitBackground(t *testing.T, policy string) {
	t.Helper()
	path := p.w.session(t).Path
	var info session.LockInfo
	p.waitUntil(t, "the background lock", func() bool {
		i, live, err := session.ReadLock(path)
		info = i
		return err == nil && live && i.Mode == session.LockBackground
	})
	if info.Policy != policy || info.PID != p.cmd.Process.Pid {
		t.Errorf("lock = %+v, want policy %s and pid %d", info, policy, p.cmd.Process.Pid)
	}
}

// detach presses Ctrl+Z and picks Park.
func (p *ptyProc) detach(t *testing.T) {
	t.Helper()
	p.tty.write(t, "\x1a")
	p.waitText(t, "Send this session to the background")
	p.tty.write(t, "1")
	p.waitBackground(t, "park")
}

// startRun sends a first message and waits until the model has the request,
// which it does not answer yet.
func (w *ptyWorld) startRun(t *testing.T) *ptyProc {
	t.Helper()
	p := w.start(t)
	p.send(t, "please-go")
	p.waitRequests(t, 1)
	return p
}

// startHeldCall starts a run and opens the detach menu. Then the model asks for
// call t1, which needs approval and waits until the menu closes.
func (w *ptyWorld) startHeldCall(t *testing.T) *ptyProc {
	t.Helper()
	p := w.startRun(t)
	p.tty.write(t, "\x1a")
	p.waitText(t, "Send this session to the background")
	w.model.answer(t, w.shellCall())
	p.waitText(t, "1 tool call(s) waiting for you")
	return p
}

// requireEarlyKeysDropped waits for the prompt of the parked call t1, which is
// shown again, and types keys that come too late for the screen before it. The
// prompt drops them in its first second. It returns when that is over.
func (p *ptyProc) requireEarlyKeysDropped(t *testing.T) {
	t.Helper()
	w := p.w
	p.waitText(t, "Allow once")
	if n := len(w.model.requests()); n != 1 {
		t.Fatalf("%d model requests before the answer, want 1", n)
	}
	p.tty.write(t, "1\r")
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(w.marker()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an early key allowed the parked call (stat err %v)", err)
	}
	if lines := w.lines(t); lines[len(lines)-1].Type != "session_end" {
		t.Fatalf("an early key answered the prompt: last line = %+v", lines[len(lines)-1])
	}
	time.Sleep(700 * time.Millisecond)
}

// approveAndFinish allows the parked call t1 at its open prompt, answers the
// next model request and quits. It checks that the run goes on from the call.
func (p *ptyProc) approveAndFinish(t *testing.T) {
	t.Helper()
	w := p.w
	p.tty.write(t, "1")
	p.waitRequests(t, 2)
	if req := w.model.requests()[1]; !strings.Contains(req, "tool-output-42") || strings.Count(req, "please-go") != 1 {
		t.Errorf("request 2 = %s, want the tool result and the message once", req)
	}
	w.model.answer(t, sseText("all-finished"))
	p.waitText(t, "all-finished")
	p.quit(t, "all-finished")
	if n := len(w.model.requests()); n != 2 {
		t.Errorf("%d model requests, want 2", n)
	}
	if _, err := os.Stat(w.marker()); err != nil {
		t.Errorf("the approved call did not run: %v", err)
	}
	w.requireEnd(t, "user_quit")
}

// quit waits until reply is saved, so that the run is over, and quits.
func (p *ptyProc) quit(t *testing.T, reply string) {
	t.Helper()
	p.waitUntil(t, "the saved reply", func() bool { return strings.Contains(readText(t, p.w.session(t).Path), reply) })
	time.Sleep(200 * time.Millisecond)
	p.tty.write(t, "\x03\x03")
	p.waitExit(t)
}

// watch detaches a new run with Park and opens its session with --resume in
// a second terminal, which shows the viewer.
func (w *ptyWorld) watch(t *testing.T) (run, viewer *ptyProc) {
	t.Helper()
	run = w.startRun(t)
	run.detach(t)
	viewer = w.start(t, "--resume")
	viewer.waitText(t, "Watching a background run · running")
	return run, viewer
}

// waitTakeOver waits until the TUI that follows the viewer is on the screen.
func (p *ptyProc) waitTakeOver(t *testing.T) {
	t.Helper()
	p.waitUntil(t, "the take-over", func() bool { return strings.Count(p.tty.raw(), "\x1b[?1049h") >= 2 })
}

// sendAndFinish sends a message after a take-over and quits after the reply.
func (p *ptyProc) sendAndFinish(t *testing.T) {
	t.Helper()
	p.waitTakeOver(t)
	p.send(t, "next-message")
	p.waitRequests(t, 2)
	if req := p.w.model.requests()[1]; !strings.Contains(req, "next-message") {
		t.Errorf("request 2 = %s, want the new message", req)
	}
	p.w.model.answer(t, sseText("all-finished"))
	p.quit(t, "all-finished")
	p.w.requireEnd(t, "user_quit")
}

// files returns the text of the session file and the lock file.
func (w *ptyWorld) files(t *testing.T) string {
	t.Helper()
	path := w.session(t).Path
	return readText(t, path) + readText(t, session.LockPath(path))
}

// dropTestFlags leaves only the flags of gohome, as in the real program. The
// ones of the test binary count as set, and --control refuses unknown flags.
func dropTestFlags() {
	flags := flag.NewFlagSet("gohome", flag.ExitOnError)
	flag.VisitAll(func(f *flag.Flag) {
		if !strings.HasPrefix(f.Name, "test.") {
			flags.Var(f.Value, f.Name, f.Usage)
		}
	})
	flag.CommandLine = flags
}

// TestPTY runs the real main in a pseudo-terminal, against a fake model.
func TestPTY(t *testing.T) {
	if os.Getenv("GOHOME_TEST_RUN_MAIN") == "1" {
		var args []string
		if err := json.Unmarshal([]byte(os.Getenv("GOHOME_TEST_ARGS")), &args); err != nil {
			fmt.Println(err)
			os.Exit(9)
		}
		os.Args = append([]string{"gohome"}, args...)
		dropTestFlags()
		main()
		return
	}

	// The terminal goes away while the model works. The call that needs
	// approval parks, and a new process takes it up.
	t.Run("hangup parks, then resume", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startRun(t)
		p.tty.close()
		p.waitBackground(t, "park")
		w.model.answer(t, w.shellCall())
		p.waitExit(t)
		w.requireParked(t)
		if n := len(w.model.requests()); n != 1 {
			t.Fatalf("%d model requests, want 1", n)
		}

		p = w.start(t, "--session", w.session(t).ID)
		p.requireEarlyKeysDropped(t)
		p.approveAndFinish(t)
	})

	// Ctrl+C at the parked call that is shown again leaves it parked.
	t.Run("Ctrl+C at a parked call parks it again", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startRun(t)
		w.model.answer(t, w.shellCall())
		p.waitText(t, "Allow once")
		p.tty.close()
		p.waitExit(t)
		w.requireParked(t)

		p = w.start(t, "--session", w.session(t).ID)
		p.waitText(t, "Ctrl+C: not now, quit")
		p.tty.write(t, "\x03")
		p.waitExit(t)
		w.requireParked(t)
		if out := p.tty.text(); !strings.Contains(out, "The call still waits for you.") {
			t.Errorf("no message after the quit:\n%s", out)
		}

		p = w.start(t, "--session", w.session(t).ID)
		p.requireEarlyKeysDropped(t)
		p.approveAndFinish(t)
	})

	// An open approval prompt parks. It is not denied.
	t.Run("hangup at an open prompt parks", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startRun(t)
		w.model.answer(t, w.shellCall())
		p.waitText(t, "Allow once")
		p.tty.close()
		p.waitExit(t)
		w.requireParked(t)
	})

	// So does an open question. It is asked again on resume, where an early key
	// does not answer it.
	t.Run("hangup at an open question parks, then resume", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startRun(t)
		w.model.answer(t, sseCall("t1", "question", askDatabase))
		p.waitText(t, "Type your own answer")
		p.tty.close()
		p.waitExit(t)
		w.requireParked(t)

		p = w.start(t, "--session", w.session(t).ID)
		p.waitText(t, "Type your own answer")
		p.tty.write(t, "1")
		time.Sleep(1200 * time.Millisecond)
		if n := len(w.model.requests()); n != 1 {
			t.Fatalf("an early key answered the question: %d model requests, want 1", n)
		}
		p.tty.write(t, "2")
		p.waitRequests(t, 2)
		if req := w.model.requests()[1]; !strings.Contains(req, "Database: postgres-pick") {
			t.Errorf("request 2 = %s, want the answer", req)
		}
		w.model.answer(t, sseText("all-finished"))
		p.quit(t, "all-finished")
		w.requireEnd(t, "user_quit")
	})

	// SIGHUP alone, while the terminal still works.
	t.Run("SIGHUP with the terminal open", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startRun(t)
		if err := p.cmd.Process.Signal(syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}
		p.waitBackground(t, "park")
		w.model.answer(t, w.shellCall())
		p.waitExit(t)
		w.requireParked(t)
		if out := p.tty.text(); strings.Contains(out, "running in the background") {
			t.Errorf("a hangup printed the detach message:\n%s", out)
		}
	})

	// Messages sent before the detach are delivered. The first one typed during
	// a run waits as a steer: a run that ends without reading it must not lose
	// it. The later ones are queued and go out as one.
	hangup := func(t *testing.T, p *ptyProc) {
		p.tty.close()
		p.waitBackground(t, "park")
	}
	detach := func(t *testing.T, p *ptyProc) { p.detach(t) }
	for _, c := range []struct {
		name    string
		compact bool
		answer  string // of the request that is active at the detach
		away    func(*testing.T, *ptyProc)
	}{
		{"hangup", false, sseText("one"), hangup},
		{"failed run, hangup", false, modelError, hangup},
		{"failed run, detach", false, modelError, detach},
		{"compact, hangup", true, sseText("short summary"), hangup},
	} {
		t.Run("sent messages are delivered: "+c.name, func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			var p *ptyProc
			if c.compact {
				w.saveLongSession(t)
				p = w.start(t, "--session", "old1")
				p.send(t, "/compact")
				p.waitRequests(t, 1)
			} else {
				p = w.startRun(t)
			}
			p.send(t, "steer-message")
			p.waitText(t, "Message pending")
			p.send(t, "queued-message")
			p.waitText(t, "Queued:")
			p.send(t, "correction-message")
			p.waitText(t, "correction-message")
			c.away(t, p)
			w.model.answer(t, c.answer)
			p.waitRequests(t, 2)
			if req := w.model.requests()[1]; !strings.Contains(req, "steer-message") || strings.Contains(req, "queued-message") {
				t.Errorf("request 2 = %s, want the steer only", req)
			}
			w.model.answer(t, sseText("two"))
			p.waitRequests(t, 3)
			if req := w.model.requests()[2]; !strings.Contains(req, `queued-message\ncorrection-message`) {
				t.Errorf("request 3 = %s, want the queued messages as one", req)
			}
			w.model.answer(t, sseText("three"))
			p.waitExit(t)
			w.requireEnd(t, "background_done")
			if n := len(w.model.requests()); n != 3 {
				t.Errorf("%d model requests, want 3", n)
			}
		})
	}

	// With nothing running the process shuts down, and the blank session goes.
	t.Run("hangup while idle", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.start(t)
		p.tty.close()
		p.waitExit(t)
		if l, err := session.List(w.home, w.cwd); err != nil || len(l) != 0 {
			t.Errorf("sessions left = %v (err %v), want none", l, err)
		}

		// A session with messages ends as after a normal quit.
		savedSession(t, w.home, w.cwd)
		p = w.start(t, "--session", "old1")
		p.tty.close()
		p.waitExit(t)
		w.requireEnd(t, "user_quit")
	})

	t.Run("detach parks", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startRun(t)
		p.detach(t)
		logs, _ := filepath.Glob(filepath.Join(w.home, "logs", "*.log"))
		if len(logs) != 1 {
			t.Fatalf("log files = %v, want one", logs)
		}
		msg := detachMessage(p.cmd.Process.Pid, tui.BackgroundPark, w.session(t).ID, logs[0]) + "\n"
		p.waitText(t, msg)
		// The process let go of the terminal while it is still running.
		_ = p.tty.slave.Close()
		p.waitUntil(t, "the terminal to be free", p.tty.atEOF)
		w.model.answer(t, w.shellCall())
		p.waitExit(t)
		w.requireParked(t)
		if out := p.tty.text(); !strings.HasSuffix(out, msg) {
			t.Errorf("terminal output after the detach message: %q", out[strings.LastIndex(out, msg):])
		}
	})

	// The call that needs approval arrives while the menu is open. The key for
	// the menu must reach the menu, not the prompt, where 1 allows the call.
	t.Run("detach with a call that waits parks", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startHeldCall(t)
		p.tty.write(t, "1")
		p.waitExit(t)
		w.requireParked(t)
		if out := p.tty.text(); !strings.Contains(out, "policy: park") {
			t.Errorf("no detach message:\n%s", out)
		}
	})

	t.Run("hangup with the menu open and a call that waits parks", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startHeldCall(t)
		p.tty.close()
		p.waitExit(t)
		w.requireParked(t)
	})

	t.Run("Ctrl+C in the menu with a call that waits", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startHeldCall(t)
		p.tty.write(t, "\x03")
		// No tool ran, so the cancel takes the whole run back (ADR-029). Wait
		// only for the part of the status line that changes: the rest is not redrawn.
		p.waitText(t, "Your message is back in the editor")
		time.Sleep(600 * time.Millisecond) // not a double press with the first Ctrl+C
		p.tty.write(t, "\x03\x03")
		p.waitExit(t)
		if _, err := os.Stat(w.marker()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the call ran without approval (stat err %v)", err)
		}
	})

	// Back in the session, the held prompt is shown and still works.
	t.Run("back from the menu with a call that waits", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		p := w.startHeldCall(t)
		p.tty.write(t, "5")
		p.waitText(t, "Allow once")
		p.tty.write(t, "\r")
		time.Sleep(1200 * time.Millisecond)
		if _, err := os.Stat(w.marker()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a key right after the menu allowed the call (stat err %v)", err)
		}
		p.approveAndFinish(t)
	})

	// A stop signal ends a background run. SIGINT is what the viewer sends.
	// With the TUI open the signals end the session.
	for _, c := range []struct {
		name string
		sig  syscall.Signal
		away func(*testing.T, *ptyProc) // nil: the TUI stays open
		end  string
	}{
		{"SIGINT after a detach", syscall.SIGINT, detach, "background_done"},
		{"SIGTERM after a hangup", syscall.SIGTERM, hangup, "background_done"},
		{"SIGINT with the TUI open", syscall.SIGINT, nil, "user_quit"},
		{"SIGTERM with the TUI open", syscall.SIGTERM, nil, "user_quit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			p := w.startRun(t)
			if c.away != nil {
				c.away(t, p)
			}
			if err := p.cmd.Process.Signal(c.sig); err != nil {
				t.Fatal(err)
			}
			p.waitExit(t)
			if text := readText(t, w.session(t).Path); !strings.Contains(text, "[Cancelled by the user]") {
				t.Errorf("no cancel marker in the session file:\n%s", text)
			}
			w.requireEnd(t, c.end)
			if n := len(w.model.requests()); n != 1 {
				t.Errorf("%d model requests, want 1", n)
			}
		})
	}

	t.Run("viewer: a run that parks is taken over", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		run, viewer := w.watch(t)
		w.model.answer(t, w.shellCall())
		run.waitExit(t)
		viewer.waitTakeOver(t)
		viewer.requireEarlyKeysDropped(t)
		viewer.approveAndFinish(t) // the prompt is still open
	})

	// A run whose --control caller has gone is watched like any other.
	watchControl := func(t *testing.T, w *ptyWorld) (run *controlProc, viewer *ptyProc) {
		t.Helper()
		run = w.control(t)
		run.message("please-go")
		run.waitRequests(t, 1)
		run.crash()
		run.waitBackground(t, "park")
		viewer = w.start(t, "--resume")
		viewer.waitText(t, "Watching a background run · running")
		return run, viewer
	}

	t.Run("viewer: a control run that ends is taken over", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		run, viewer := watchControl(t, w)
		w.model.answer(t, sseText("control-reply"))
		run.waitExit(exitOK)
		viewer.waitText(t, "control-reply")
		viewer.sendAndFinish(t)
	})

	t.Run("viewer: a control run that parks is taken over", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		run, viewer := watchControl(t, w)
		w.model.answer(t, w.shellCall())
		run.waitExit(exitOK)
		viewer.waitTakeOver(t)
		viewer.requireEarlyKeysDropped(t)
		viewer.approveAndFinish(t)
	})

	t.Run("viewer: stop the run", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		run, viewer := w.watch(t)
		viewer.tty.write(t, "s")
		viewer.waitText(t, "[1] Stop the run")
		viewer.tty.write(t, "1")
		run.waitExit(t)
		if text := readText(t, w.session(t).Path); !strings.Contains(text, "[Cancelled by the user]") {
			t.Errorf("no cancel marker in the session file:\n%s", text)
		}
		viewer.sendAndFinish(t)
	})

	// The viewer writes no file, and the run does not notice it.
	t.Run("viewer: quit", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		run := w.startRun(t)
		run.detach(t)
		before := w.files(t)
		viewer := w.start(t, "--resume")
		viewer.waitText(t, "Watching a background run · running")
		viewer.tty.write(t, "q")
		viewer.waitText(t, "[1] Quit the viewer")
		viewer.tty.write(t, "1")
		viewer.waitExit(t)
		if msg := "The run goes on in the background. Watch it again with: gohome --session " + w.session(t).ID + "\n"; !strings.HasSuffix(viewer.tty.text(), msg) {
			t.Errorf("the terminal does not end with %q", msg)
		}
		if after := w.files(t); after != before {
			t.Errorf("files after watching:\n%s\nwant:\n%s", after, before)
		}
		run.waitBackground(t, "park")
		w.model.answer(t, w.shellCall())
		run.waitExit(t)
		w.requireParked(t)
	})

	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM} {
		t.Run("viewer: "+sig.String(), func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			run, viewer := w.watch(t)
			before := w.files(t)
			if err := viewer.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			viewer.waitExit(t)
			if after := w.files(t); after != before {
				t.Errorf("files after watching:\n%s\nwant:\n%s", after, before)
			}
			run.waitBackground(t, "park")
			w.model.answer(t, sseText("done"))
			run.waitExit(t)
			w.requireEnd(t, "background_done")
		})
	}

	// The flags and the settings are those of the watching process. They count
	// only after the take-over, and so does a setup that is still to do.
	for _, c := range []struct{ name, settings, flag, want string }{
		{"yolo flag", "", "--yolo", "[YOLO]"},
		{"auto flag", "", "--auto", "[AUTO]"},
		{"setup wizard", "{}", "", "Setup Wizard"},
		{"broken settings", "{", "", "Setup Wizard"},
	} {
		t.Run("viewer first: "+c.name, func(t *testing.T) {
			t.Parallel()
			w := newPTYWorld(t)
			if c.settings != "" {
				writeGlobalSettings(t, w.userHome, c.settings)
			}
			path := savedSession(t, w.home, w.cwd)
			lock := sessiontest.HoldLock(t, path, session.LockInfo{PID: os.Getpid(), Mode: session.LockBackground, Policy: "park"})
			args := []string{"--resume"}
			if c.flag != "" {
				args = append(args, c.flag)
			}
			p := w.start(t, args...)
			p.waitText(t, "Watching a background run · running")
			time.Sleep(300 * time.Millisecond)
			if out := p.tty.text(); strings.Contains(out, c.want) {
				t.Errorf("%s is shown in the viewer:\n%s", c.want, out)
			}
			lock.ReleaseOrLog()
			p.waitTakeOver(t)
			p.waitText(t, c.want)
		})
	}

	// Without a terminal the viewer cannot start. That is an error, not a quit.
	t.Run("viewer: no terminal", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		holdLock(t, savedSession(t, w.home, w.cwd), session.LockBackground)
		cmd := w.command("--resume")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no /dev/tty either
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		timer := time.AfterFunc(ptyWait, func() { _ = cmd.Process.Kill() })
		defer timer.Stop()
		var exit *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != exitError {
			t.Errorf("process ended with %v, want exit code %d", err, exitError)
		}
		if !strings.HasPrefix(stderr.String(), "gohome: ") || strings.Contains(stdout.String(), "Watch it again") {
			t.Errorf("stderr = %q, stdout = %q; want the error and no quit message", &stderr, &stdout)
		}
	})

	// The open question holds back the take-over, so the lost state can be
	// seen when it closes.
	t.Run("viewer: the run is killed", func(t *testing.T) {
		t.Parallel()
		w := newPTYWorld(t)
		run, viewer := w.watch(t)
		viewer.tty.write(t, "s")
		viewer.waitText(t, "[1] Stop the run")
		if err := run.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		<-run.done
		viewer.waitText(t, "has parked or ended.") // the part of the line that changes
		viewer.tty.write(t, "\x1b")
		viewer.waitText(t, "ended without a clean stop")
		viewer.sendAndFinish(t)
	})
}
