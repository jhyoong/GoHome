package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func TestCheckArgs(t *testing.T) {
	if err := checkArgs(nil); err != nil {
		t.Errorf("no arguments: err = %v", err)
	}
	err := checkArgs([]string{"fix", "it"})
	if err == nil || !strings.Contains(err.Error(), `"fix"`) {
		t.Errorf("err = %v, want it to name the first extra argument", err)
	}
}

func TestEnterDir(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir()) // restores the folder after the test
	if err := enterDir(dir); err != nil {
		t.Fatalf("enterDir: %v", err)
	}
	got, _ := os.Getwd()
	if want := dir; got != want {
		t.Errorf("cwd = %s, want %s", got, want)
	}
	if err := enterDir(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing folder: err = nil")
	}
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := enterDir(file); err == nil {
		t.Error("file instead of folder: err = nil")
	}
}

// TestEnterDir_KeepsSymlinkPath checks that --cwd gives the same working
// folder as a shell's cd, so sessions are keyed under the same folder.
func TestEnterDir_KeepsSymlinkPath(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	link := filepath.Join(root, "link")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot make a symlink: %v", err)
	}
	t.Chdir(link)
	want, _ := os.Getwd() // what "cd link && gohome" sees

	t.Chdir(root)
	if err := enterDir(link); err != nil {
		t.Fatalf("enterDir: %v", err)
	}
	if got, _ := os.Getwd(); got != want {
		t.Errorf("cwd = %s, want %s", got, want)
	}
	t.Chdir(root)
	if err := enterDir("link"); err != nil { // a relative path
		t.Fatalf("enterDir relative: %v", err)
	}
	if got, _ := os.Getwd(); got != want {
		t.Errorf("relative: cwd = %s, want %s", got, want)
	}
}

func TestInitLogging_FailureWarnsOnceUnlessSilent(t *testing.T) {
	// A file where the home folder should be makes setupLogging fail.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, silent := range []bool{false, true} {
		var stderr bytes.Buffer
		if f := initLogging(filepath.Join(blocker, ".gohome"), silent, &stderr); f != nil {
			t.Errorf("silent=%v: log file = %v, want nil", silent, f)
		}
		got := stderr.String()
		if silent && got != "" {
			t.Errorf("silent: stderr = %q, want nothing", got)
		}
		if !silent && strings.Count(got, "logging setup failed") != 1 {
			t.Errorf("stderr = %q, want one warning", got)
		}
	}
}

// writeTestSessions writes two top-level sessions and a child for cwd.
func writeTestSessions(t *testing.T, home, cwd string) {
	t.Helper()
	now := time.Now().UTC()
	writeSession(t, home, cwd, session.SessionStart{ID: "old1", CWD: cwd, StartedAt: now.Add(-time.Hour)}, "first")
	writeSession(t, home, cwd, session.SessionStart{ID: "new2", CWD: cwd, StartedAt: now.Add(-time.Minute)}, "second")
	writeSession(t, home, cwd, session.SessionStart{ID: "old1-sub-1", ParentID: "old1", CWD: cwd, Depth: 1, StartedAt: now}, "child")
}

// closeStartupSession closes the writer of a and frees its lock when the test
// ends.
func closeStartupSession(t *testing.T, a *app) {
	t.Helper()
	t.Cleanup(func() {
		_ = a.writer.Close()
		_ = a.lock.Release()
	})
}

func TestOpenSession_ByID(t *testing.T) {
	home, cwd := t.TempDir(), "/home/user/proj"
	writeTestSessions(t, home, cwd)
	a := &app{home: home, cwd: cwd, created: &createdFiles{}}

	if err := a.openSession(openOptions{id: "old1", silent: true}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	closeStartupSession(t, a)
	if a.sess.ID != "old1" || !a.resumed {
		t.Errorf("session = %s, resumed = %v, want old1 resumed", a.sess.ID, a.resumed)
	}
}

func TestOpenSession_ByFileName(t *testing.T) {
	home, cwd := t.TempDir(), "/home/user/proj"
	writeTestSessions(t, home, cwd)
	listings, err := session.List(home, cwd)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	for _, l := range listings {
		if l.ID == "old1" {
			name = strings.TrimSuffix(filepath.Base(l.Path), ".jsonl")
		}
	}
	if name == "" || name == "old1" {
		t.Fatalf("file name = %q, want date and ID", name)
	}
	a := &app{home: home, cwd: cwd, created: &createdFiles{}}
	if err := a.openSession(openOptions{id: name, silent: true}, io.Discard); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	closeStartupSession(t, a)
	if a.sess.ID != "old1" || !a.resumed {
		t.Errorf("session = %s, resumed = %v, want old1 resumed", a.sess.ID, a.resumed)
	}
}

func TestOpenSession_UnknownIDIsAnError(t *testing.T) {
	home, cwd := t.TempDir(), "/home/user/proj"
	writeTestSessions(t, home, cwd)
	for _, id := range []string{"nope", "old1-sub-1"} {
		a := &app{home: home, cwd: cwd, created: &createdFiles{}}
		err := a.openSession(openOptions{id: id, silent: true}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), id) {
			t.Errorf("id %q: err = %v, want an error naming it", id, err)
		}
		if a.sess != nil || len(a.created.paths) != 0 {
			t.Errorf("id %q: a new session was started", id)
		}
	}
}

func TestOpenSession_ResumeLoadErrorIsAnError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that cannot be read")
	}
	home, cwd := t.TempDir(), "/home/user/proj"
	writeTestSessions(t, home, cwd)
	dir := filepath.Dir(session.SessionPath(home, cwd, "old1", time.Now()))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	a := &app{home: home, cwd: cwd, created: &createdFiles{}}
	if err := a.openSession(openOptions{resume: true, silent: true}, io.Discard); err == nil {
		t.Error("err = nil, want the list error")
	}
	if a.sess != nil || len(a.created.paths) != 0 {
		t.Error("a new session was started after a failed --resume")
	}
}

func TestOpenSession_ResumeLineHiddenUnderSilent(t *testing.T) {
	home, cwd := t.TempDir(), "/home/user/proj"
	writeTestSessions(t, home, cwd)
	for _, silent := range []bool{false, true} {
		var stderr bytes.Buffer
		a := &app{home: home, cwd: cwd, created: &createdFiles{}}
		if err := a.openSession(openOptions{resume: true, silent: silent}, &stderr); err != nil {
			t.Fatalf("openSession: %v", err)
		}
		_ = a.writer.Close()
		_ = a.lock.Release()
		if a.sess.ID != "new2" {
			t.Errorf("resumed %s, want the newest (new2)", a.sess.ID)
		}
		if got := strings.Contains(stderr.String(), "resuming session new2"); got == silent {
			t.Errorf("silent=%v: stderr = %q", silent, stderr.String())
		}
	}
}

// TestVersionNeedsNoHome runs the real main with no HOME: --version must
// still work.
func TestVersionNeedsNoHome(t *testing.T) {
	if os.Getenv("GOHOME_TEST_RUN_MAIN") == "1" {
		os.Args = []string{"gohome", "--version"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestVersionNeedsNoHome$")
	cmd.Env = []string{"GOHOME_TEST_RUN_MAIN=1"} // no HOME, no USERPROFILE
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("--version failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "gohome") {
		t.Errorf("output = %q, want the version text", out)
	}
}

// writeGlobalSettings writes body as the global settings file under userHome.
func writeGlobalSettings(t *testing.T, userHome, body string) {
	t.Helper()
	global := config.DefaultGlobalPath(userHome)
	if err := os.MkdirAll(filepath.Dir(global), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(global, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestRunTUI_ClassifierFailureEndsSession checks that a startup error in the
// TUI path still ends the session and removes its blank file.
func TestRunTUI_ClassifierFailureEndsSession(t *testing.T) {
	t.Setenv("GOHOME_TEST_UNSET_KEY", "")
	userHome, cwd := t.TempDir(), t.TempDir()
	writeGlobalSettings(t, userHome, `{"defaultModel": "main",
	  "modelConfig": {
	    "main": {"wire": "openai", "baseURL": "http://127.0.0.1:1", "modelName": "m", "contextWindow": 1000},
	    "cls": {"wire": "openai", "baseURL": "http://127.0.0.1:1", "modelName": "c", "contextWindow": 1000, "apiKeyEnv": "GOHOME_TEST_UNSET_KEY"}},
	  "autoMode": {"model": "cls"}}`)
	a, err := newApp(appOptions{userHome: userHome, cwd: cwd})
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	if code := runTUI(a, false, false); code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	listings, err := session.List(a.home, cwd)
	if err != nil || len(listings) != 0 {
		t.Errorf("sessions left = %v (err %v), want none", listings, err)
	}
}
