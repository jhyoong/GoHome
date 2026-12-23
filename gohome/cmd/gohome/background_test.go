package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

func TestHangupPolicy(t *testing.T) {
	if got := hangupPolicy(true); got != tui.BackgroundYolo {
		t.Errorf("yolo on: %q, want yolo", got)
	}
	if got := hangupPolicy(false); got != tui.BackgroundPark {
		t.Errorf("yolo off: %q, want park", got)
	}
}

// backgroundParts returns a guard, a held session lock with its session path,
// and a frontend.
func backgroundParts(t *testing.T) (*guard.Guard, *session.Lock, string, *tui.Frontend) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "2026-12-23-bg.jsonl")
	lock, err := lockSession(path)
	if err != nil {
		t.Fatalf("lockSession: %v", err)
	}
	t.Cleanup(func() { _ = lock.Release() })
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatal(err)
	}
	fe := tui.NewFrontend()
	return guard.NewGuard(wl, fe, nil), lock, path, fe
}

// checkBackground checks the lock text and the policy of the frontend.
func checkBackground(t *testing.T, path string, fe *tui.Frontend, want tui.BackgroundPolicy) {
	t.Helper()
	info, live, err := session.ReadLock(path)
	if err != nil || !live || info.Mode != session.LockBackground || info.Policy != string(want) || info.PID == 0 {
		t.Errorf("lock = %+v, live %v, err %v; want background with policy %s", info, live, err, want)
	}
	if p, on := fe.Background(); !on || p != want {
		t.Errorf("frontend = %q, %v; want background with policy %s", p, on, want)
	}
}

func TestEnterBackground_ParkUnderYoloIsYolo(t *testing.T) {
	g, lock, path, fe := backgroundParts(t)
	g.SetYolo(true)
	p, err := enterBackground(g, lock, fe, tui.BackgroundPark, nil, "")
	if err != nil || p != tui.BackgroundYolo {
		t.Fatalf("enterBackground = %q, %v; want yolo", p, err)
	}
	checkBackground(t, path, fe, tui.BackgroundYolo)
	if !g.Yolo() {
		t.Error("yolo is off")
	}
}

func TestEnterBackground_SetsGuardAndLock(t *testing.T) {
	for _, c := range []struct {
		p                  tui.BackgroundPolicy
		wantAuto, wantYolo bool
	}{
		{tui.BackgroundPark, false, false},
		{tui.BackgroundDeny, false, false},
		{tui.BackgroundAuto, true, false},
		{tui.BackgroundYolo, false, true},
	} {
		t.Run(string(c.p), func(t *testing.T) {
			g, lock, path, fe := backgroundParts(t)
			p, err := enterBackground(g, lock, fe, c.p, nil, "")
			if err != nil || p != c.p {
				t.Fatalf("enterBackground = %q, %v", p, err)
			}
			checkBackground(t, path, fe, c.p)
			if g.Auto() != c.wantAuto || g.Yolo() != c.wantYolo {
				t.Errorf("auto %v, yolo %v; want %v, %v", g.Auto(), g.Yolo(), c.wantAuto, c.wantYolo)
			}
		})
	}
}

// Auto mode stays on under park: the classifier still runs, and only what it
// does not allow parks.
func TestEnterBackground_ParkKeepsAuto(t *testing.T) {
	g, lock, path, fe := backgroundParts(t)
	g.SetAuto(true)
	if _, err := enterBackground(g, lock, fe, tui.BackgroundPark, nil, ""); err != nil {
		t.Fatal(err)
	}
	checkBackground(t, path, fe, tui.BackgroundPark)
	if !g.Auto() {
		t.Error("auto is off")
	}
}

// The queue and the known sudo password reach the background run.
func TestEnterBackground_PassesQueueAndPassword(t *testing.T) {
	g, lock, _, fe := backgroundParts(t)
	if _, err := enterBackground(g, lock, fe, tui.BackgroundPark, []agent.UserInput{{Text: "a"}, {Text: "b"}}, "pw"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	dec, err := fe.RequestApproval(ctx, guard.ApprovalRequest{Tool: "shell", NeedsSudoPassword: true, PasswordOnly: true})
	if err != nil || dec.Outcome != guard.AllowOnce || dec.SudoPassword != "pw" {
		t.Errorf("password request = %+v, %v; want allowed with the password", dec, err)
	}
	for _, want := range []string{"a", "b"} {
		if in, err := fe.AwaitUserInput(ctx); err != nil || in.Text != want {
			t.Errorf("input = %+v, %v; want %s", in, err, want)
		}
	}
	if _, err := fe.AwaitUserInput(ctx); !errors.Is(err, tui.ErrBackgroundDone) {
		t.Errorf("err = %v, want ErrBackgroundDone", err)
	}
}

// When the lock cannot be updated, a menu detach changes nothing.
func TestEnterBackground_LockErrorChangesNothing(t *testing.T) {
	g, lock, _, fe := backgroundParts(t)
	_ = lock.Release()
	if _, err := enterBackground(g, lock, fe, tui.BackgroundYolo, nil, ""); err == nil {
		t.Fatal("err = nil, want the lock error")
	}
	if _, on := fe.Background(); on {
		t.Error("the frontend was detached")
	}
	if g.Yolo() {
		t.Error("yolo was turned on")
	}
}

// A lost terminal cannot come back, so the run goes on also without the lock
// text.
func TestHangUp_GoesOnAfterLockError(t *testing.T) {
	for _, yolo := range []bool{false, true} {
		g, lock, _, fe := backgroundParts(t)
		g.SetYolo(yolo)
		_ = lock.Release()
		hangUp(g, lock, fe, []agent.UserInput{{Text: "a"}}, "")
		if p, on := fe.Background(); !on || p != hangupPolicy(yolo) {
			t.Errorf("yolo %v: frontend = %q, %v; want background", yolo, p, on)
		}
		if in, err := fe.AwaitUserInput(context.Background()); err != nil || in.Text != "a" {
			t.Errorf("input = %+v, %v", in, err)
		}
	}
}

func TestTerminalLost(t *testing.T) {
	killed := func(err error) error { return fmt.Errorf("%w: %w", tea.ErrProgramKilled, err) }
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"clean quit", nil, false},
		{"read error", killed(errors.New("read /dev/tty: input/output error")), backgroundSupported},
		{"write error", errors.New("error writing to output"), false},
		{"SIGINT", killed(tea.ErrInterrupted), false},
		{"panic", killed(tea.ErrProgramPanic), false},
	} {
		if got := terminalLost(c.err); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// quitModel is a program that quits at once when quit is set.
type quitModel struct{ quit bool }

func (m quitModel) Init() tea.Cmd {
	if m.quit {
		return tea.Quit
	}
	return nil
}
func (m quitModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m quitModel) View() tea.View                      { return tea.NewView("x") }

// failing is a terminal that can be neither read nor written.
type failing struct{}

func (failing) Read([]byte) (int, error)  { return 0, errors.New("input/output error") }
func (failing) Write([]byte) (int, error) { return 0, errors.New("input/output error") }

// The two errors as Bubble Tea really returns them. It keeps a write error
// until the program ends, so after a quit it says nothing about the terminal.
func TestTerminalLost_RealProgram(t *testing.T) {
	run := func(m tea.Model, opts ...tea.ProgramOption) error {
		_, err := tea.NewProgram(m, append(opts, tea.WithoutSignalHandler())...).Run()
		return err
	}
	err := run(quitModel{quit: true}, tea.WithInput(nil), tea.WithOutput(failing{}))
	if err == nil || terminalLost(err) {
		t.Errorf("quit after a write error: %v, lost %v; want an error that is not a lost terminal", err, terminalLost(err))
	}
	err = run(quitModel{}, tea.WithInput(failing{}), tea.WithOutput(io.Discard))
	if err == nil || terminalLost(err) != backgroundSupported {
		t.Errorf("read error: %v, lost %v; want lost %v", err, terminalLost(err), backgroundSupported)
	}
}

func TestDetachMessage(t *testing.T) {
	const text = `gohome is now running in the background (pid 48213, policy: park).
You can close this terminal or disconnect.
Ctrl+C here stops the run.
Watch or take over from another terminal with: gohome --session 7f3a91`
	const log = "/home/u/.gohome/logs/2026-12-23.log"
	if got := detachMessage(48213, tui.BackgroundPark, "7f3a91", log); got != text+"\nLog: "+log {
		t.Errorf("message =\n%s", got)
	}
	if got := detachMessage(48213, tui.BackgroundPark, "7f3a91", ""); got != text {
		t.Errorf("message without a log file =\n%s", got)
	}
}

// A parked session file makes the Model send one ResumeParked input at
// startup, and no user message.
func TestShowResumed_ParkedSession(t *testing.T) {
	for _, parked := range []bool{true, false} {
		userHome, cwd := t.TempDir(), t.TempDir()
		writeGlobalSettings(t, userHome, testSettings)
		home := filepath.Join(userHome, ".gohome")
		if parked {
			parkedSession(t, home, cwd)
		} else {
			savedSession(t, home, cwd)
		}
		a, err := newApp(appOptions{userHome: userHome, cwd: cwd, open: openOptions{id: "old1", silent: true}})
		if err != nil {
			t.Fatalf("newApp: %v", err)
		}
		fe := tui.NewFrontend()
		m := tui.New(fe, a.sess.ID)
		showResumed(m, a)
		if cmd := m.Init(); cmd != nil {
			msg := cmd()
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, c := range batch {
					go c()
				}
			}
		}
		var got []agent.UserInput
		for {
			wait := 100 * time.Millisecond
			if parked && len(got) == 0 {
				wait = 5 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			in, err := fe.AwaitUserInput(ctx)
			cancel()
			if err != nil {
				break
			}
			got = append(got, in)
		}
		switch {
		case parked && (len(got) != 1 || !got[0].ResumeParked || got[0].Text != ""):
			t.Errorf("parked session: inputs = %+v, want one ResumeParked", got)
		case !parked && len(got) != 0:
			t.Errorf("session that is not parked: inputs = %+v, want none", got)
		}
		a.finish("exit", &strings.Builder{})
	}
}
