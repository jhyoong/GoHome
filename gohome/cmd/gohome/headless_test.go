package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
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

func headlessApp(t *testing.T, dir string, client common.Client) *app {
	t.Helper()
	wl := guard.LoadWhitelist(filepath.Join(dir, "none1.json"), filepath.Join(dir, "none2.json"))
	dl := guard.LoadDenylist(filepath.Join(dir, "none3.json"), filepath.Join(dir, "none4.json"))
	writer := sessiontest.OpenWriter(t, filepath.Join(dir, "s.jsonl"))
	a := &app{
		home:     dir,
		cwd:      dir,
		cfgName:  "m",
		mc:       config.ModelConfig{Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "m", ContextWindow: 32000},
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
		file   string
		body   []byte
		image  string
		prompt string
		want   string
		prefix bool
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

func TestRunHeadlessGuardWarnings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "denylist.json")
	if err := os.WriteFile(path, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := headlessApp(t, dir, &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}})
	a.dl = guard.LoadDenylist(path, "")
	var stdout, stderr bytes.Buffer
	runHeadless(headlessRun{prompt: "hi", app: a, stdin: strings.NewReader(""), stdout: &stdout, stderr: &stderr})
	if want := "gohome: denylist file skipped, the built-in patterns are used: " + path; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
}

func parkedSession(t *testing.T, home, cwd string) string {
	t.Helper()
	start := session.SessionStart{ID: "old1", CWD: cwd, StartedAt: time.Now().UTC().Add(-time.Hour)}
	return writeSession(t, home, cwd, start, "go",
		session.AssistantMessage{Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "shell", InputJSON: `{}`}}},
		session.Parked{ToolUseID: "t1"})
}

func TestHeadless_RefusesSession(t *testing.T) {
	for _, c := range []struct {
		name string
		lock session.LockMode
		want string
	}{
		{"open in the foreground", session.LockForeground, "open in another gohome"},
		{"open in the background", session.LockBackground, "open in another gohome"},
		{"parked", "", "session old1 has a tool call waiting for you; open it in the TUI (gohome --session old1)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			userHome, cwd := t.TempDir(), t.TempDir()
			writeGlobalSettings(t, userHome, testSettings)
			path := parkedSession(t, filepath.Join(userHome, ".gohome"), cwd)
			if c.lock != "" {
				holdLock(t, path, c.lock)
			}
			before := readText(t, path)

			a, err := newApp(appOptions{userHome: userHome, cwd: cwd, headless: true, open: openOptions{id: "old1", silent: true}})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("app %v, err = %v, want %q", a, err, c.want)
			}
			if readText(t, path) != before {
				t.Error("the session file was changed")
			}
			sessiontest.CheckLive(t, path, c.lock != "")
		})
	}
}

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
		{"parked", "waiting for you", func(t *testing.T, home, cwd string) {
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

func TestRunHeadlessCleansTerminalText(t *testing.T) {
	const evil = "\x1b]0;title\x07\u009b2J\u202e\r"
	run := func(client common.Client) (stdout, stderr string) {
		var o, e bytes.Buffer
		runHeadless(headlessRun{
			prompt: "hi", policy: headless.PolicyDeny,
			app:    headlessApp(t, t.TempDir(), client),
			stdout: &o, stderr: &e,
		})
		return o.String(), e.String()
	}

	_, stderr := run(&llmtest.Client{Err: errors.New("bad " + evil + "\nline 2")})
	if want := "gohome: agent error: bad \\x1b]0;title\\a\\u009b2J\\u202e\\r\nline 2\n"; stderr != want {
		t.Errorf("error = %q, want %q", stderr, want)
	}

	stdout, _ := run(&llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "reply " + evil}, turnEnd("end_turn"),
	}})
	if stdout != "reply "+evil+"\n" {
		t.Errorf("stdout = %q, want the reply unchanged", stdout)
	}
}

func TestMainEscapesStartErrors(t *testing.T) {
	if args := os.Getenv("GOHOME_TEST_MAIN_ARGS"); args != "" {
		os.Args = append([]string{"gohome"}, strings.Split(args, "\n")...)
		main()
		return
	}
	const badKeyEnv = `{"defaultModel":"m","modelConfig":{"m":{"wire":"openai","baseURL":"http://127.0.0.1:1","modelName":"m","contextWindow":1000,"apiKeyEnv":"KEY\u001b[2J\u202e"}}}`
	for _, c := range []struct {
		name, args, want string
		code             int
	}{
		{"apiKeyEnv of the project", "--prompt\nhi", `not set: "KEY\x1b[2J\u202e" (named by apiKeyEnv)`, exitError},
		{"unknown flag", "--bad\x1b[2J", `-bad\x1b[2J`, exitUsage},
		{"folder", "--cwd\nno\x1b[2J", `no\x1b[2J`, exitUsage},
	} {
		t.Run(c.name, func(t *testing.T) {
			userHome, cwd := t.TempDir(), t.TempDir()
			writeGlobalSettings(t, userHome, testSettings)
			writeGlobalSettings(t, cwd, badKeyEnv)

			cmd := exec.Command(os.Args[0], "-test.run=^TestMainEscapesStartErrors$")
			cmd.Dir = cwd
			cmd.Env = []string{"GOHOME_TEST_MAIN_ARGS=" + c.args, "HOME=" + userHome, "USERPROFILE=" + userHome}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			err := cmd.Run()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != c.code {
				t.Errorf("err = %v, want exit code %d", err, c.code)
			}
			out := stderr.String()
			if !strings.Contains(out, c.want) || strings.ContainsAny(out, "\x1b\u202e") {
				t.Errorf("stderr = %q, want it to contain %q and no control characters", out, c.want)
			}
		})
	}
}

func TestRunHeadless_ResumedDirOutsideProject(t *testing.T) {
	for _, allow := range []bool{false, true} {
		dir, outside := t.TempDir(), t.TempDir()
		a := headlessApp(t, dir, &llmtest.Client{Events: []common.StreamEvent{
			{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
		}})
		a.settings.ShellAllowCdOutsideProject = allow
		a.sess.SetDir(outside)
		want, notice := outside, ""
		if !allow {
			want = dir
			notice = "gohome: Working directory reset to " + dir + ": " + outside + " is outside the project\n"
		}
		var stdout, stderr bytes.Buffer
		runHeadless(headlessRun{prompt: "hi", app: a, stdout: &stdout, stderr: &stderr})
		if got := a.sess.Dir(); got != want {
			t.Errorf("allow=%v: Dir = %q, want %q", allow, got, want)
		}
		if stderr.String() != notice {
			t.Errorf("allow=%v: stderr = %q, want %q", allow, stderr.String(), notice)
		}
	}
}

func TestRunHeadlessNoClassifierEndsWithError(t *testing.T) {
	a := headlessApp(t, t.TempDir(), &llmtest.Client{})
	a.settings.AutoMode = &config.AutoModeConfig{Model: "missing"}
	a.writer.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "earlier"}}})

	if code := runHeadless(headlessRun{app: a, prompt: "hi", policy: headless.PolicyAuto, stdout: io.Discard, stderr: io.Discard}); code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}

	if file := readText(t, filepath.Join(a.home, "s.jsonl")); !strings.Contains(file, `"reason":"error"`) {
		t.Errorf("no end reason error in:\n%s", file)
	}
}
