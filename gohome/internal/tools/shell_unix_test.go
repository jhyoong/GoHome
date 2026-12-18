//go:build !windows

package tools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// execBashGuarded runs the shell tool but fails instead of hanging if it does not
// return within guard.
func execBashGuarded(t *testing.T, guard time.Duration, input any) (Result, time.Duration) {
	t.Helper()
	type out struct {
		res Result
		dur time.Duration
	}
	ch := make(chan out, 1)
	go func() {
		start := time.Now()
		r := runTool(t, context.Background(), &ShellTool{}, input)
		ch <- out{r, time.Since(start)}
	}()
	select {
	case o := <-ch:
		return o.res, o.dur
	case <-time.After(guard):
		t.Fatalf("shell did not return within %v", guard)
		return Result{}, 0
	}
}

func TestBash_HugeSingleLineDoesNotHang(t *testing.T) {
	res, dur := execBashGuarded(t, 20*time.Second, map[string]any{
		"command":    "head -c 2000000 /dev/zero | tr '\\0' a; echo; echo after",
		"timeout_ms": 5000,
	})
	if dur > 5*time.Second {
		t.Errorf("took too long: %v", dur)
	}
	if !strings.Contains(res.Content, "bytes omitted ...]") || !strings.Contains(res.Content, "\nafter") {
		t.Errorf("expected omitted marker and later output, got %.200q", res.Content)
	}
}

func TestBash_Timeout(t *testing.T) {
	tests := []struct {
		name    string
		command string
		maxDur  time.Duration
		wantOut string
	}{
		{"keeps partial output", "echo partial-out; sleep 10", 0, "partial-out"},
		{"kills child process", "sleep 4; echo done", 2 * time.Second, ""},
		{"with background job", "sleep 30 & echo bg; sleep 30", 3 * time.Second, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, dur := execBashGuarded(t, 40*time.Second, map[string]any{
				"command":    tt.command,
				"timeout_ms": 300,
			})
			if !res.IsError || !strings.Contains(res.Content, "timed out") {
				t.Fatalf("expected timeout error, got %q", res.Content)
			}
			if tt.wantOut != "" && !strings.Contains(res.Content, tt.wantOut) {
				t.Errorf("expected %q kept in output, got %q", tt.wantOut, res.Content)
			}
			if tt.maxDur > 0 && dur > tt.maxDur {
				t.Errorf("expected return near timeout, took %v", dur)
			}
		})
	}
}

// TestBash_RunsWithoutControllingTerminal checks that the shell starts in its
// own session: it leads its own process group (Setsid implies this, while an
// inherited group would not) and cannot open /dev/tty, so programs like sudo
// cannot prompt over the TUI.
func TestBash_RunsWithoutControllingTerminal(t *testing.T) {
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{
		"command": `[ "$(ps -o pgid= -p $$ | tr -d ' ')" = "$$" ] && echo GROUP_LEADER; ( : < /dev/tty ) 2>/dev/null || echo NO_TTY`,
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	for _, want := range []string{"GROUP_LEADER", "NO_TTY"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("expected %q in output, got %q", want, res.Content)
		}
	}
}

// A command that exits on its own keeps its normal result, output and folder
// change even if the deadline passes while Execute waits for a background
// process that holds the output pipe.
func TestBash_BackgroundJobHoldingPipeKeepsOutput(t *testing.T) {
	_, sub, sess, ctx := dirFixture(t)
	// The shell has 500 ms to exit on its own; the deadline then passes
	// while Wait waits up to 1 s for the background sleep.
	orig := shellWaitDelay
	shellWaitDelay = time.Second
	t.Cleanup(func() { shellWaitDelay = orig })

	start := time.Now()
	res := runTool(t, ctx, &ShellTool{}, map[string]any{
		"command":    "(sleep 3 &); echo bg; cd sub",
		"timeout_ms": 500,
	})
	dur := time.Since(start)
	if res.IsError || strings.Contains(res.Content, "timed out") {
		t.Fatalf("command that finished on its own reported as failed: %q", res.Content)
	}
	for _, want := range []string{"[exit code 0]", "bg", "a background process still holds the output open"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("expected %q in output, got %q", want, res.Content)
		}
	}
	if sess.Dir() != sub {
		t.Errorf("folder = %q, want %q", sess.Dir(), sub)
	}
	if dur > 2500*time.Millisecond {
		t.Errorf("expected return near WaitDelay (1s), before the sleep ends; took %v", dur)
	}
}
