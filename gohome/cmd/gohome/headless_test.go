package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestResolveApprove(t *testing.T) {
	cases := []struct {
		name       string
		approve    string
		approveSet bool
		yolo, auto bool
		prompt     string
		want       headless.Policy
		wantErr    string
	}{
		{"default deny", "", false, false, false, "x", headless.PolicyDeny, ""},
		{"yolo shorthand", "", false, true, false, "x", headless.PolicyYolo, ""},
		{"approve auto", "auto", true, false, false, "x", headless.PolicyAuto, ""},
		{"approve deny with yolo", "deny", true, true, false, "x", "", "--yolo"},
		{"approve yolo with yolo", "yolo", true, true, false, "x", headless.PolicyYolo, ""},
		{"approve without prompt", "deny", true, false, false, "", "", "--prompt"},
		{"ask one-shot", "ask", true, false, false, "x", "", "--prompt -"},
		{"approve yolo alone", "yolo", true, false, false, "x", headless.PolicyYolo, ""},
		{"ask jsonl", "ask", true, false, false, "-", headless.PolicyAsk, ""},
		{"auto with prompt", "", false, false, true, "x", "", "--approve=auto"},
		{"auto with yolo", "", false, true, true, "", "", "--auto and --yolo cannot be used together"},
		{"auto with yolo and prompt", "", false, true, true, "x", "", "--auto and --yolo cannot be used together"},
		{"auto without yolo", "", false, false, true, "", "", ""},
		{"unknown policy", "maybe", true, false, false, "x", "", "maybe"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolveApprove(c.approve, c.approveSet, c.yolo, c.auto, c.prompt)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("got (%q, %v), want error containing %q", got, err, c.wantErr)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got (%q, %v), want %q", got, err, c.want)
			}
		})
	}
}

func TestTakeSudoPasswordEnv(t *testing.T) {
	t.Setenv("GOHOME_SUDO_PASSWORD", "pw")
	if got := takeSudoPasswordEnv(); got != "pw" {
		t.Fatalf("got %q, want pw", got)
	}
	if _, ok := os.LookupEnv("GOHOME_SUDO_PASSWORD"); ok {
		t.Fatal("GOHOME_SUDO_PASSWORD still set")
	}
}

func TestHeadlessExitCode(t *testing.T) {
	cases := []struct {
		interrupted, hadErr bool
		refused             int
		want                int
	}{
		{false, false, 0, 0},
		{false, false, 2, 3},
		{false, true, 0, 1},
		{false, true, 2, 1},
		{true, true, 2, 130},
		{true, false, 0, 130},
	}
	for _, c := range cases {
		if got := headlessExitCode(c.interrupted, c.hadErr, c.refused); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
}

// headlessApp builds the app that runHeadless needs, with a fake client, no
// whitelist or denylist rules and a real session writer in dir.
func headlessApp(t *testing.T, dir string, client common.Client) *app {
	t.Helper()
	wl, err := guard.LoadWhitelist(filepath.Join(dir, "none1.json"), filepath.Join(dir, "none2.json"))
	if err != nil {
		t.Fatal(err)
	}
	dl, err := guard.LoadDenylist(filepath.Join(dir, "none3.json"), filepath.Join(dir, "none4.json"))
	if err != nil {
		t.Fatal(err)
	}
	writer := sessiontest.OpenWriter(t, filepath.Join(dir, "s.jsonl"))
	a := &app{
		home:     dir,
		cwd:      dir,
		cfgName:  "m",
		mc:       config.ModelConfig{ModelName: "m", ContextWindow: 32000},
		client:   client,
		wl:       wl,
		dl:       dl,
		registry: tools.NewRegistry(),
		sess:     session.NewSession("s1", dir, "m", "m"),
		writer:   writer,
		created:  &createdFiles{},
	}
	if err := a.startState(); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRunHeadlessJSONLOneErrorEventPerFailedRun(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runHeadless(headlessRun{
		prompt:  "-",
		verbose: true,
		policy:  headless.PolicyDeny,
		app:     headlessApp(t, t.TempDir(), &llmtest.Client{Err: errors.New("boom")}),
		stdin:   strings.NewReader(`{"type":"user_message","content":"hi"}` + "\n"),
		stdout:  &stdout,
		stderr:  &stderr,
	})
	if code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	errorLines := 0
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		var ev struct {
			Kind       string `json:"kind"`
			ErrMessage string `json:"errMessage"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
		if ev.Kind == "error" {
			errorLines++
			if !strings.Contains(ev.ErrMessage, "boom") {
				t.Errorf("errMessage = %q, want boom", ev.ErrMessage)
			}
		}
	}
	if errorLines != 1 {
		t.Errorf("got %d error lines, want 1; stdout:\n%s", errorLines, stdout.String())
	}
}

// TestRunHeadlessPromptNotices checks that a plain --prompt run prints
// notices to stderr, and that --silent hides them. The model reply hits the
// output token limit, which makes the agent emit a notice.
func TestRunHeadlessPromptNotices(t *testing.T) {
	const notice = "gohome: Response cut off: the model reached its output token limit (max_tokens).\n"
	for _, silent := range []bool{false, true} {
		var stdout, stderr bytes.Buffer
		client := &llmtest.Client{Events: []common.StreamEvent{
			{Kind: common.EventTextDelta, TextDelta: "partial"}, turnEnd("max_tokens"),
		}}
		code := runHeadless(headlessRun{
			prompt: "hi",
			silent: silent,
			policy: headless.PolicyDeny,
			app:    headlessApp(t, t.TempDir(), client),
			stdout: &stdout,
			stderr: &stderr,
		})
		if code != 0 {
			t.Errorf("silent=%v: exit code = %d, want 0; stderr %q", silent, code, stderr.String())
		}
		if stdout.String() != "partial\n" {
			t.Errorf("silent=%v: stdout = %q", silent, stdout.String())
		}
		want := notice
		if silent {
			want = ""
		}
		if stderr.String() != want {
			t.Errorf("silent=%v: stderr = %q, want %q", silent, stderr.String(), want)
		}
	}
}

func TestImageFlag_Errors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		file   string // file to create in the working directory, if any
		body   []byte
		image  string
		prompt string
		want   string
		prefix bool // want is a prefix, not the whole message
	}{
		{name: "requires prompt", image: "a.png", prompt: "", want: "--image requires --prompt"},
		{
			name: "not with JSONL", image: "a.png", prompt: "-",
			want: "--image cannot be used with --prompt -; use the images field",
		},
		{
			name: "bad image exits before send", file: "notes.txt", body: []byte("hello"),
			image: "notes.txt", prompt: "hi", want: "--image notes.txt: ", prefix: true,
		},
		{
			// A valid header with no pixel data passes a header-only check.
			name: "corrupt body exits before send", file: "bad.png", body: imagetest.HugePNG(4, 4),
			image: "bad.png", prompt: "hi", want: "--image bad.png: ", prefix: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tc.file != "" {
				if err := os.WriteFile(tc.file, tc.body, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := checkImageFlags([]string{tc.image}, tc.prompt)
			switch {
			case err == nil:
				t.Errorf("err = nil, want %q", tc.want)
			case tc.prefix && !strings.HasPrefix(err.Error(), tc.want):
				t.Errorf("err = %v, want prefix %q", err, tc.want)
			case !tc.prefix && err.Error() != tc.want:
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestImageFlag_Attaches(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	imagetest.WritePNG(t, "a.png", 4, 4)
	paths, err := checkImageFlags([]string{"a.png"}, "hi")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs("a.png")
	if len(paths) != 1 || paths[0].Source() != want {
		t.Fatalf("got %d images, want one from %s", len(paths), want)
	}

	a := headlessApp(t, dir, &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}})
	a.sess.SetImageDir(filepath.Join(dir, "imgs"))
	var stdout, stderr bytes.Buffer
	code := runHeadless(headlessRun{
		prompt: "hi", images: paths, policy: headless.PolicyDeny,
		app: a, stdout: &stdout, stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, stderr.String())
	}
	found := false
	for _, m := range a.sess.History {
		for _, b := range m.Content {
			if b.Kind == common.BlockImage && len(b.Images) == 1 && b.Images[0].Source == want {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("no image block in history: %+v", a.sess.History)
	}
}

// --image can be given more than once; each value is kept in order.
func TestImageFlagRepeats(t *testing.T) {
	old := images
	t.Cleanup(func() { images = old })
	images = nil
	f := flag.Lookup("image")
	for _, v := range []string{"a.png", "b.png"} {
		if err := f.Value.Set(v); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(images, []string{"a.png", "b.png"}) {
		t.Errorf("images = %q, want [a.png b.png]", images)
	}
	if f.DefValue != "" {
		t.Errorf("default = %q, want none shown in -h", f.DefValue)
	}
}

// TestRunHeadlessSkillWarnings checks that skill scan warnings go to stderr.
func TestRunHeadlessSkillWarnings(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "skills", "broken")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: broken\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := headlessApp(t, dir, &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}})
	a.skills = skills.Scan(filepath.Join(dir, "skills"), "", nil)
	var stdout, stderr bytes.Buffer
	runHeadless(headlessRun{prompt: "hi", app: a, stdin: strings.NewReader(""), stdout: &stdout, stderr: &stderr})
	if want := "gohome: skill " + filepath.Join(skillDir, "SKILL.md") + ": no description, skipped\n"; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
}

// parkedSession writes the session "old1" for cwd under home, parked at a
// tool call, and returns its file path.
func parkedSession(t *testing.T, home, cwd string) string {
	t.Helper()
	start := session.SessionStart{ID: "old1", CWD: cwd, StartedAt: time.Now().UTC().Add(-time.Hour)}
	path := session.SessionPath(home, cwd, start.ID, start.StartedAt)
	w := sessiontest.OpenWriter(t, path)
	w.Emit(start)
	w.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "go"}}})
	w.Emit(session.AssistantMessage{Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "shell", InputJSON: `{}`}}})
	w.Emit(session.Parked{ToolUseID: "t1"})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return path
}

// Headless mode cannot answer the call a parked session waits at, so it
// refuses the session before anything is written, and frees the lock.
func TestHeadless_RefusesParkedSession(t *testing.T) {
	userHome, cwd := t.TempDir(), t.TempDir()
	writeGlobalSettings(t, userHome, testSettings)
	path := parkedSession(t, filepath.Join(userHome, ".gohome"), cwd)
	before := readText(t, path)

	var stderr bytes.Buffer
	a, err := newApp(appOptions{userHome: userHome, cwd: cwd, headless: true, open: openOptions{id: "old1", silent: true}})
	want := "session old1 has a tool call waiting for approval; open it in the TUI (gohome --session old1)"
	if err == nil || err.Error() != want {
		t.Fatalf("app %v, err = %v, want %q", a, err, want)
	}
	if readText(t, path) != before {
		t.Error("the session file was changed")
	}
	checkLive(t, path, false)

	// The same session opens in the TUI (not headless).
	tui := &app{home: filepath.Join(userHome, ".gohome"), cwd: cwd, created: &createdFiles{}}
	if err := tui.openSession(openOptions{id: "old1", silent: true}, &stderr); err != nil {
		t.Fatalf("openSession without headless: %v", err)
	}
	if tui.sess.Parked == nil {
		t.Error("Parked = nil, want the parked call")
	}
	_ = tui.writer.Close()
	_ = tui.lock.Release()
}

// TestHeadlessRefusalsExitCode runs the real main with --prompt and checks
// the exit code and stderr of both refusals. The model endpoint is closed,
// so any request would fail with a different message.
func TestHeadlessRefusalsExitCode(t *testing.T) {
	if os.Getenv("GOHOME_TEST_RUN_MAIN") == "1" {
		os.Args = []string{"gohome", "--prompt", "hi", "--session", "old1"}
		main()
		return
	}
	for _, c := range []struct {
		name, want string
		setup      func(t *testing.T, home, cwd string)
	}{
		{"locked by another process", "open in another gohome", func(t *testing.T, home, cwd string) {
			holdLock(t, savedSession(t, home, cwd), session.LockForeground)
		}},
		{"parked", "waiting for approval", func(t *testing.T, home, cwd string) {
			parkedSession(t, home, cwd)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			userHome, cwd := t.TempDir(), t.TempDir()
			writeGlobalSettings(t, userHome, testSettings)
			c.setup(t, filepath.Join(userHome, ".gohome"), cwd)

			cmd := exec.Command(os.Args[0], "-test.run=^TestHeadlessRefusalsExitCode$")
			cmd.Dir = cwd
			cmd.Env = []string{"GOHOME_TEST_RUN_MAIN=1", "HOME=" + userHome, "USERPROFILE=" + userHome}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			err := cmd.Run()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != exitError {
				t.Fatalf("err = %v, want exit code %d\n%s", err, exitError, stderr.String())
			}
			out := stderr.String()
			if !strings.Contains(out, "gohome: ") || !strings.Contains(out, c.want) {
				t.Errorf("stderr = %q, want it to contain %q", out, c.want)
			}
			if strings.Contains(out, "resuming session") {
				t.Errorf("stderr = %q, want no resume line", out)
			}
		})
	}
}
