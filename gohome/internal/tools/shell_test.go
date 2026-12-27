package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tools/toolstest"
)

func TestBash_EchoHello(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{"command": "echo hello"})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	if !strings.Contains(res.Content, "[exit code 0]") {
		t.Errorf("expected exit 0 in content, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "hello") {
		t.Errorf("expected 'hello' in content, got %q", res.Content)
	}
}

func TestBash_NonZeroExit(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{"command": "false"})
	if res.IsError {
		t.Fatalf("unexpected IsError for non-zero exit (should be normal result): %s", res.Content)
	}
	if !strings.Contains(res.Content, "[exit code 1]") {
		t.Errorf("expected exit 1 in content, got %q", res.Content)
	}
}

func TestBash_ContextCancelled(t *testing.T) {
	skipOnWindows(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := filepath.Join(t.TempDir(), "started")
	bt := &ShellTool{}
	raw, _ := json.Marshal(map[string]any{"command": "touch '" + started + "'; sleep 10"})

	type outcome struct {
		res Result
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		res, err := bt.Execute(ctx, raw)
		ch <- outcome{res, err}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("command did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()

	got := <-ch
	if got.err != nil {
		t.Fatalf("unexpected error: %v", got.err)
	}
	if !got.res.IsError {
		t.Fatal("expected IsError when context is cancelled")
	}
	if !strings.Contains(got.res.Content, "cancelled") {
		t.Errorf("expected 'cancelled' in content, got %q", got.res.Content)
	}
}

func TestBash_CancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "echo hi"})
	if !res.IsError || res.Content != "shell: cancelled" {
		t.Errorf("got %+v, want the cancelled error", res)
	}
}

func TestBash_FailedToStart(t *testing.T) {
	skipOnWindows(t)
	gone := filepath.Join(t.TempDir(), "gone")
	ctx := WithSession(context.Background(), toolstest.NewSession(gone, ""))

	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "echo hi"})
	if !res.IsError || !strings.Contains(res.Content, "shell: failed to start") {
		t.Errorf("expected a failed to start error, got %+v", res)
	}
}

func installFakeSudo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
if [ "$1" = "-S" ] && [ "$2" = "-v" ]; then
	read -r pw
	if [ "$pw" = "goodpass" ]; then exit 0; fi
	echo "Sorry, try again." >&2
	exit 1
fi
echo "fake-sudo: $*"
`
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake sudo: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestBash_SudoPreauth(t *testing.T) {
	skipOnWindows(t)
	installFakeSudo(t)
	for _, tt := range []struct {
		name, password, command string
		exit                    int
		want, wantNot           []string
	}{
		{"correct password runs the command unchanged", "goodpass", "sudo -n head -3 /etc/shadow", 0, []string{"fake-sudo: -n head -3 /etc/shadow"}, nil},
		{"wrong password skips the command", "badpass", "echo ran", 1, []string{SudoPreauthFailedMarker, "Sorry, try again."}, []string{"ran"}},
		{"fd 3 is closed before the command", "goodpass", "(exec 0<&3) 2>/dev/null && echo FD3_OPEN || echo FD3_CLOSED", 0, []string{"FD3_CLOSED"}, []string{"FD3_OPEN"}},
		{"pipe into sudo", "goodpass", "echo data | sudo tee /tmp/x", 0, []string{"fake-sudo: tee /tmp/x"}, nil},
		{"exit code is kept", "goodpass", "echo a\nsh -c 'exit 7'", 7, nil, nil},
		{"trailing backslash does not join the exit line", "goodpass", `echo a \`, 0, nil, []string{"a exit"}},
		{"no password", "", "sudo ls", 0, []string{"fake-sudo: ls"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := runTool(t, WithSudoPassword(context.Background(), tt.password), &ShellTool{}, map[string]any{"command": tt.command})
			if !strings.HasPrefix(res.Content, fmt.Sprintf("[exit code %d]\n", tt.exit)) {
				t.Errorf("want exit %d, got %q", tt.exit, res.Content)
			}
			for _, want := range tt.want {
				if !strings.Contains(res.Content, want) {
					t.Errorf("want %q, got %q", want, res.Content)
				}
			}
			for _, not := range tt.wantNot {
				if strings.Contains(res.Content, not) {
					t.Errorf("want no %q, got %q", not, res.Content)
				}
			}
		})
	}
}

func TestBash_SudoPreauth_LastCommandKeepsShellAsParent(t *testing.T) {
	skipOnWindows(t)
	installFakeSudo(t)
	res := runTool(t, WithSudoPassword(context.Background(), "goodpass"), &ShellTool{}, map[string]any{"command": "echo self=$$\nsh -c 'echo ppid=$PPID'"})
	var self, ppid string
	for _, line := range strings.Split(res.Content, "\n") {
		if v, ok := strings.CutPrefix(line, "self="); ok {
			self = v
		}
		if v, ok := strings.CutPrefix(line, "ppid="); ok {
			ppid = v
		}
	}
	if self == "" || self != ppid {
		t.Errorf("want ppid == shell pid, got self=%q ppid=%q in %q", self, ppid, res.Content)
	}
}

func TestBash_DefaultTimeoutCapApplied(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &ShellTool{MaxTimeoutMs: 200}, map[string]any{
		"command":    "sleep 5",
		"timeout_ms": 9999999,
	})
	if !res.IsError || !strings.Contains(res.Content, "timed out after 200ms") {
		t.Errorf("want timeout at the 200ms cap, got IsError=%v %q", res.IsError, res.Content)
	}
}

func TestBash_LargeOutputKeepsHeadAndTail(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{
		"command": "printf 'HEAD-MARK\\n'; yes x | head -c 200000; printf 'TAIL-MARK\\n'",
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	if !strings.Contains(res.Content, "HEAD-MARK") {
		t.Errorf("head missing")
	}
	if !strings.Contains(res.Content, "TAIL-MARK") {
		t.Errorf("tail missing")
	}
	if !strings.Contains(res.Content, "bytes omitted ...]") {
		t.Errorf("omitted marker missing")
	}
	if len(res.Content) > 2*shellOutputKeep+200 {
		t.Errorf("content not capped: %d bytes", len(res.Content))
	}
}

func TestBash_LongLineKeepsTailAndLaterOutput(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{
		"command":    "head -c 2000000 /dev/zero | tr '\\000' a; printf 'zzEND\\nAFTER-LINE\\n'",
		"timeout_ms": 5000,
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	if !strings.Contains(res.Content, "aaaazzEND\nAFTER-LINE") {
		t.Errorf("tail of long line or later output missing: ...%q", res.Content[max(0, len(res.Content)-100):])
	}
	if strings.Contains(res.Content, "cut off") {
		t.Errorf("unexpected cut-off note")
	}
	if !strings.Contains(res.Content, "bytes omitted ...]") {
		t.Errorf("omitted marker missing")
	}
}

func TestBash_SmallOutputNotMarked(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{"command": "yes x | head -c 60000"})
	if strings.Contains(res.Content, "omitted") {
		t.Errorf("output under the cap should not be marked")
	}
	if got := strings.Count(res.Content, "x\n"); got != 30000 {
		t.Errorf("want 30000 x, got %d", got)
	}
}

func TestCappedBuffer_ExactCounts(t *testing.T) {
	b := newCappedBuffer(4, 4)
	for _, s := range []string{"ab", "cdef", "ghij", "kl"} {
		_, _ = b.Write([]byte(s))
	}
	want := "abcd\n[... 4 bytes omitted ...]\nijkl"
	if got := b.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	b2 := newCappedBuffer(4, 4)
	_, _ = b2.Write([]byte("abcdefgh"))
	if got := b2.String(); got != "abcdefgh" {
		t.Errorf("got %q, want no marker", got)
	}
}

func TestCappedBuffer_DoesNotSplitRunes(t *testing.T) {
	b := newCappedBuffer(5, 5)
	_, _ = b.Write([]byte(strings.Repeat("é", 20)))
	got := b.String()
	if !utf8.ValidString(got) {
		t.Errorf("output has broken runes: %q", got)
	}
	if !strings.Contains(got, "[... 32 bytes omitted ...]") {
		t.Errorf("omitted count should include the moved bytes: %q", got)
	}
}

func TestBash_ZeroTimeoutUsesDefault(t *testing.T) {
	skipOnWindows(t)
	for _, ms := range []int{0, -5} {
		res := runTool(t, context.Background(), &ShellTool{}, map[string]any{"command": "sleep 0.05; echo ran", "timeout_ms": ms})
		if res.IsError {
			t.Fatalf("timeout_ms=%d: unexpected IsError: %s", ms, res.Content)
		}
		if !strings.Contains(res.Content, "ran") {
			t.Errorf("timeout_ms=%d: want 'ran', got %q", ms, res.Content)
		}
	}
}

func TestBash_DescriptionAndSchemaUseTimeouts(t *testing.T) {
	check := func(bt ShellTool, def, maxMs int) {
		t.Helper()
		d := bt.Description()
		if !strings.Contains(d, fmt.Sprintf("%d ms", def)) || !strings.Contains(d, fmt.Sprintf("%d ms", maxMs)) {
			t.Errorf("description missing %d/%d: %q", def, maxMs, d)
		}
		var schema struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(bt.InputSchema(), &schema); err != nil {
			t.Fatalf("InputSchema is not valid JSON: %v", err)
		}
		td := schema.Properties["timeout_ms"].Description
		if !strings.Contains(td, fmt.Sprintf("default %d", def)) || !strings.Contains(td, fmt.Sprintf("max %d", maxMs)) {
			t.Errorf("timeout_ms description missing %d/%d: %q", def, maxMs, td)
		}
		if strings.Contains(d+td, "120000") && def != 120000 {
			t.Errorf("hard-coded default left in: %q / %q", d, td)
		}
	}
	check(ShellTool{DefaultTimeoutMs: 5000, MaxTimeoutMs: 9000}, 5000, 9000)
	check(ShellTool{}, config.DefaultShellTimeoutMs, config.DefaultMaxShellTimeoutMs)
}

func TestBash_CwdFieldRejected(t *testing.T) {
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{"command": "echo hi", "cwd": t.TempDir()})
	if !res.IsError {
		t.Fatalf("expected IsError, got %q", res.Content)
	}
	want := "shell: the cwd field is not supported; run cd <dir> instead, and later calls start in that folder"
	if res.Content != want {
		t.Errorf("content = %q, want %q", res.Content, want)
	}
}

func TestBash_DescriptionDirRule(t *testing.T) {
	d := ShellTool{}.Description()
	for _, s := range []string{"new shell", "carries over to the next call if it is inside the working directory"} {
		if !strings.Contains(d, s) {
			t.Errorf("description missing %q: %q", s, d)
		}
	}
	d = ShellTool{AllowCdOutsideProject: true}.Description()
	if strings.Contains(d, "inside the working directory") || !strings.Contains(d, "carries over to the next call.") {
		t.Errorf("description with AllowCdOutsideProject: %q", d)
	}
	if strings.Contains(d, "&&") {
		t.Errorf("description shows a cd && pattern: %q", d)
	}
}
