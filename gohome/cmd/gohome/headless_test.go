package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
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

// failingClient fails every request when the stream is opened.
type failingClient struct{}

func (failingClient) Stream(context.Context, common.Request) (<-chan common.StreamEvent, error) {
	return nil, errors.New("boom")
}

func TestRunHeadlessJSONLOneErrorEventPerFailedRun(t *testing.T) {
	dir := t.TempDir()
	wl, err := guard.LoadWhitelist(filepath.Join(dir, "none1.json"), filepath.Join(dir, "none2.json"))
	if err != nil {
		t.Fatal(err)
	}
	dl, err := guard.LoadDenylist(filepath.Join(dir, "none3.json"), filepath.Join(dir, "none4.json"))
	if err != nil {
		t.Fatal(err)
	}
	writer, err := session.OpenWriter(filepath.Join(dir, "s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runHeadless(headlessRun{
		prompt:  "-",
		verbose: true,
		policy:  headless.PolicyDeny,
		app: &app{
			home:     dir,
			cwd:      dir,
			cfgName:  "m",
			mc:       config.ModelConfig{ModelName: "m", ContextWindow: 32000},
			client:   failingClient{},
			wl:       wl,
			dl:       dl,
			registry: tools.NewRegistry(),
			sess:     session.NewSession("s1", dir, "m", "m"),
			writer:   writer,
			created:  &createdFiles{},
		},
		stdin:  strings.NewReader(`{"type":"user_message","content":"hi"}` + "\n"),
		stdout: &stdout,
		stderr: &stderr,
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

// cutOffClient replies with text that hits the output token limit, which
// makes the agent emit a notice.
type cutOffClient struct{}

func (cutOffClient) Stream(context.Context, common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent, 2)
	ch <- common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "partial"}
	ch <- common.StreamEvent{Kind: common.EventTurnDone, StopReason: "max_tokens"}
	close(ch)
	return ch, nil
}

// TestRunHeadlessPromptNotices checks that a plain --prompt run prints
// notices to stderr, and that --silent hides them.
func TestRunHeadlessPromptNotices(t *testing.T) {
	const notice = "gohome: Response cut off: the model reached its output token limit (max_tokens).\n"
	for _, silent := range []bool{false, true} {
		dir := t.TempDir()
		wl, err := guard.LoadWhitelist(filepath.Join(dir, "none1.json"), filepath.Join(dir, "none2.json"))
		if err != nil {
			t.Fatal(err)
		}
		dl, err := guard.LoadDenylist(filepath.Join(dir, "none3.json"), filepath.Join(dir, "none4.json"))
		if err != nil {
			t.Fatal(err)
		}
		writer, err := session.OpenWriter(filepath.Join(dir, "s.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := runHeadless(headlessRun{
			prompt: "hi",
			silent: silent,
			policy: headless.PolicyDeny,
			app: &app{
				home:     dir,
				cwd:      dir,
				cfgName:  "m",
				mc:       config.ModelConfig{ModelName: "m", ContextWindow: 32000},
				client:   cutOffClient{},
				wl:       wl,
				dl:       dl,
				registry: tools.NewRegistry(),
				sess:     session.NewSession("s1", dir, "m", "m"),
				writer:   writer,
				created:  &createdFiles{},
			},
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
