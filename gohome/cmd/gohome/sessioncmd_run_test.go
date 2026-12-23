//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// run runs the real main with args to its end, with an empty stdin.
func (w *ptyWorld) run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := w.command(args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	timer := time.AfterFunc(ptyWait, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	_ = cmd.Wait()
	return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
}

// printed runs a session command that must work, and returns the object it
// prints.
func (w *ptyWorld) printed(t *testing.T, args ...string) map[string]any {
	t.Helper()
	code, stdout, stderr := w.run(t, args...)
	var out map[string]any
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != exitOK {
		t.Fatalf("%v: code %d, %v, stdout %q, stderr %q", args, code, err, stdout, stderr)
	}
	return out
}

// The commands need no settings and no model, create no session and write no
// log.
func TestSessionCommands_NoSettings(t *testing.T) {
	t.Parallel()
	for _, settings := range []string{"", "{", "{}"} {
		w := newPTYWorld(t)
		if settings == "" {
			if err := os.RemoveAll(w.home); err != nil {
				t.Fatal(err)
			}
		} else {
			writeGlobalSettings(t, w.userHome, settings)
		}
		if code, stdout, stderr := w.run(t, "--list-sessions"); code != exitOK || stdout != "" || stderr != "" {
			t.Errorf("settings %q: list of nothing: code %d, stdout %q, stderr %q", settings, code, stdout, stderr)
		}
		if _, err := os.Stat(w.home); settings == "" && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("--list-sessions made %s (stat err %v)", w.home, err)
		}
		savedSession(t, w.home, w.cwd)
		if line := w.printed(t, "--list-sessions"); line["id"] != "old1" {
			t.Errorf("settings %q: list = %v", settings, line)
		}
		if out := w.printed(t, "--cwd", w.cwd, "--show-session", "old1"); out["state"] != "lost" {
			t.Errorf("settings %q: show = %v", settings, out)
		}
		for _, args := range [][]string{{"--stop-session", "old1"}, {"--delete-session", "old1"}} {
			if code, stdout, stderr := w.run(t, args...); code != exitOK || stdout != "" {
				t.Errorf("settings %q: %v: code %d, stdout %q, stderr %q", settings, args, code, stdout, stderr)
			}
		}
		if code, stdout, stderr := w.run(t, "--list-sessions"); code != exitOK || stdout != "" {
			t.Errorf("settings %q: list after delete: code %d, stdout %q, stderr %q", settings, code, stdout, stderr)
		}
		if _, err := os.Stat(filepath.Join(w.home, "logs")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("settings %q: a log was written (stat err %v)", settings, err)
		}
	}
}

func TestSessionCommands_Usage(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	for _, args := range []string{
		"--list-sessions --show-session old1",
		"--list-sessions --model main",
		"--list-sessions --version",
		"--delete-session old1 --yolo",
		"--control --list-sessions",
		"--stop-session old1 extra",
	} {
		code, stdout, stderr := w.run(t, strings.Fields(args)...)
		if code != exitUsage || stdout != "" || stderr == "" {
			t.Errorf("%s: code %d, stdout %q, stderr %q; want a usage error", args, code, stdout, stderr)
		}
	}
}

func TestSessionCommands_RunningSession(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	p := w.control(t)
	id, _ := p.ready["session_id"].(string)
	p.message("work")
	p.waitRequest(1) // the run is at work

	// The caller is there: the session is in the foreground.
	if out := w.printed(t, "--show-session", id); out["state"] != "open" || out["lockMode"] != "foreground" {
		t.Errorf("show = %v, want open", out)
	}
	if line := w.printed(t, "--list-sessions"); line["live"] != true || line["lockMode"] != "foreground" {
		t.Errorf("list = %v, want a live session", line)
	}
	for _, name := range []string{"--stop-session", "--delete-session"} {
		if code, stdout, stderr := w.run(t, name, id); code != exitError || stdout != "" || !strings.Contains(stderr, "open in another gohome") {
			t.Errorf("%s: code %d, stdout %q, stderr %q; want a refusal", name, code, stdout, stderr)
		}
	}

	// Without the caller the run goes on in the background, and can be stopped.
	p.crash()
	p.waitBackground(t, "park")
	if out := w.printed(t, "--show-session", id); out["state"] != "running" || out["lockMode"] != "background" {
		t.Errorf("show = %v, want running", out)
	}
	if code, stdout, stderr := w.run(t, "--delete-session", id); code != exitError || stdout != "" {
		t.Errorf("delete: code %d, stdout %q, stderr %q; want a refusal", code, stdout, stderr)
	}
	if code, stdout, stderr := w.run(t, "--stop-session", id); code != exitOK || stdout != "" || stderr != "" {
		t.Errorf("stop: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	p.waitExit(exitInterrupted)
	if out := w.printed(t, "--show-session", id); out["state"] != "finished" || out["live"] != false {
		t.Errorf("show = %v, want finished", out)
	}
}
