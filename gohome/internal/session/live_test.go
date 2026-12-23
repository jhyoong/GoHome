package session

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// captureLog sends the default log to the returned buffer until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	return &buf
}

func calls(ids ...string) AssistantMessage {
	var blocks []common.Block
	for _, id := range ids {
		blocks = append(blocks, toolUse(id))
	}
	return AssistantMessage{Content: blocks}
}

func callsMsg(ids ...string) common.Message {
	return common.Message{Role: common.RoleAssistant, Content: calls(ids...).Content}
}

// LoadLive leaves the calls of the turn at work open. All others get a result
// as in Load, also when a crash left them open before the last user message.
func TestLoadLive_OpenCalls(t *testing.T) {
	cases := []struct {
		name       string
		events     []any
		live, load []common.Message
	}{
		{"a call at work",
			[]any{userEv("hi"), calls("t1", "t2"), ToolResult{ToolUseID: "t1", Content: "one"}},
			[]common.Message{userMsg("hi"), callsMsg("t1", "t2"), toolMsg(toolResult("t1", "one", false))},
			[]common.Message{userMsg("hi"), callsMsg("t1", "t2"), toolMsg(toolResult("t1", "one", false), skipped("t2"))}},
		{"no result yet",
			[]any{userEv("hi"), calls("t1")},
			[]common.Message{userMsg("hi"), callsMsg("t1")},
			[]common.Message{userMsg("hi"), callsMsg("t1"), toolMsg(skipped("t1"))}},
		{"an old open call, then the turn at work",
			[]any{userEv("hi"), calls("t1"), userEv("again"), calls("t2")},
			[]common.Message{userMsg("hi"), callsMsg("t1"), toolMsg(skipped("t1")), userMsg("again"), callsMsg("t2")},
			[]common.Message{userMsg("hi"), callsMsg("t1"), toolMsg(skipped("t1")), userMsg("again"), callsMsg("t2"), toolMsg(skipped("t2"))}},
		{"an old open call, then a message",
			[]any{userEv("hi"), calls("t1"), userEv("again")},
			[]common.Message{userMsg("hi"), callsMsg("t1"), toolMsg(skipped("t1")), userMsg("again")},
			[]common.Message{userMsg("hi"), callsMsg("t1"), toolMsg(skipped("t1")), userMsg("again")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writeEvents(t, append([]any{start("s")}, c.events...)...)
			log := captureLog(t)
			sess, err := LoadLive(path)
			if err != nil {
				t.Fatal(err)
			}
			assertHistory(t, sess.History, c.live)
			if log.Len() != 0 {
				t.Errorf("LoadLive logged %s", log)
			}
			if sess, err = Load(path); err != nil {
				t.Fatal(err)
			}
			assertHistory(t, sess.History, c.load)
			if log.Len() == 0 {
				t.Error("Load did not log the repair")
			}
		})
	}
}

// Only the subagent of an open call can still work. Another one without an
// end was killed, and its open calls are repaired.
func TestLoadChildrenLive(t *testing.T) {
	home, cwd, now := t.TempDir(), "/home/user/myproject", time.Now().UTC()
	path := writeSession(t, home, cwd, SessionStart{ID: "p1", StartedAt: now},
		userEv("go"), calls("s1"), userEv("again"), calls("s2"))
	child := func(id, call string) {
		writeSession(t, home, cwd, SessionStart{ID: id, ParentID: "p1", ParentToolUseID: call, Depth: 1, StartedAt: now},
			userEv("task"), calls("t1"))
	}
	child("p1-sub-1", "s1")
	child("p1-sub-2", "s2")
	parent, err := LoadLive(path)
	if err != nil {
		t.Fatal(err)
	}
	log := captureLog(t)
	children, err := LoadChildrenLive(home, cwd, parent)
	if err != nil || len(children) != 2 {
		t.Fatalf("children = %v, err %v; want 2", children, err)
	}
	assertHistory(t, children[0].History, []common.Message{userMsg("task"), callsMsg("t1"), toolMsg(skipped("t1"))})
	assertHistory(t, children[1].History, []common.Message{userMsg("task"), callsMsg("t1")})
	if log.Len() != 0 {
		t.Errorf("LoadChildrenLive logged %s", log)
	}
}

// A subagent file that cannot be read is left out. Only the normal load logs
// it: the viewer loads again and again.
func TestLoadChildrenLive_BadFilesAreSilent(t *testing.T) {
	home, cwd, now := t.TempDir(), "/home/user/myproject", time.Now().UTC()
	path := writeSession(t, home, cwd, SessionStart{ID: "p1", StartedAt: now}, userEv("go"), calls("s1"))
	bad := func(id, lines string) {
		t.Helper()
		if err := os.WriteFile(SessionPath(home, cwd, id, now), []byte(lines), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bad("p1-sub-1", "") // cannot be listed
	// Listed, but does not load: a later session_start has no startedAt.
	bad("p1-sub-2", `{"type":"session_start","id":"p1-sub-2","parentId":"p1","depth":1,"startedAt":"2026-12-06T10:00:00Z"}
{"type":"user_message","content":[{"kind":"text","text":"x"}]}
{"type":"session_start","id":"p1-sub-2"}
`)
	parent, err := LoadLive(path)
	if err != nil {
		t.Fatal(err)
	}
	log := captureLog(t)
	if children, err := LoadChildrenLive(home, cwd, parent); err != nil || len(children) != 0 {
		t.Errorf("children = %v, err %v; want none", children, err)
	}
	if log.Len() != 0 {
		t.Errorf("LoadChildrenLive logged %s", log)
	}
	if children, err := LoadChildren(home, cwd, "p1"); err != nil || len(children) != 0 {
		t.Errorf("children = %v, err %v; want none", children, err)
	}
	for _, want := range []string{"skipping unreadable file", "skipping unloadable subagent session"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("LoadChildren did not log %q: %s", want, log)
		}
	}
}

// A session that went on after session_end has not ended.
func TestLoad_EndClearedByLaterActivity(t *testing.T) {
	for _, c := range []struct {
		name  string
		after []any
		open  bool // the end is cleared
		ended bool // the file ends with session_end
	}{
		{"nothing", nil, false, true},
		{"user_message", []any{userEv("next")}, true, false},
		{"assistant_message", []any{asstEv("next")}, true, false},
		{"tool_result", []any{ToolResult{ToolUseID: "t1"}}, true, false},
		{"approval", []any{Approval{ToolUseID: "t1", Outcome: "allow"}}, true, false},
		{"other lines", []any{Warning{Message: "w"}, SubagentResumed{ParentToolUseID: "x"}}, false, false},
		{"a new end", []any{userEv("next"), SessionEnd{Reason: "done"}}, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess := loadEvents(t, append([]any{start("s"), userEv("hi"), calls("t1"), SessionEnd{Reason: "done"}}, c.after...)...)
			if got := sess.EndReason == "" && sess.EndedAt.IsZero(); got != c.open {
				t.Errorf("EndReason %q, EndedAt %v; want cleared: %v", sess.EndReason, sess.EndedAt, c.open)
			}
			if sess.Ended != c.ended {
				t.Errorf("Ended = %v, want %v", sess.Ended, c.ended)
			}
		})
	}
	t.Run("cut short line", func(t *testing.T) {
		sess, err := Load(writeLines(t, `{"type":"session_start","id":"s","startedAt":"2026-12-06T10:00:00Z"}
{"type":"session_end","ts":"2026-12-06T10:01:30Z","reason":"done"}
{"type":"user_mess`))
		if err != nil || sess.Ended {
			t.Errorf("Ended = %v (err %v), want false", sess.Ended, err)
		}
	})
}

func TestStampFiles(t *testing.T) {
	home, cwd, now := t.TempDir(), "/home/user/myproject", time.Now().UTC()
	path := writeSession(t, home, cwd, SessionStart{ID: "p1", StartedAt: now})
	other := writeSession(t, home, cwd, SessionStart{ID: "p2", StartedAt: now})
	at := now.Add(-time.Hour).Truncate(time.Second)
	touch := func(p string, at time.Time) {
		t.Helper()
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	stamp := func() FilesStamp {
		t.Helper()
		s, err := StampFiles(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	touch(path, at)
	first := stamp()
	if !first.Newest.Equal(at) || stamp() != first {
		t.Errorf("stamp = %+v, then %+v; want %v twice", first, stamp(), at)
	}
	touch(other, now)
	if stamp() != first {
		t.Error("another session changed the stamp")
	}

	// More bytes with the same time.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{}\n")
	_ = f.Close()
	touch(path, at)
	grown := stamp()
	if grown == first {
		t.Error("a larger file has the same stamp")
	}

	// A subagent file counts, also when it is the newest.
	child := writeSession(t, home, cwd, SessionStart{ID: "p1-sub-1", ParentID: "p1", Depth: 1, StartedAt: now})
	touch(child, at.Add(time.Minute))
	if s := stamp(); s == grown || !s.Newest.Equal(at.Add(time.Minute)) {
		t.Errorf("stamp = %+v, want the time of the subagent file", s)
	}

	if _, err := StampFiles(filepath.Join(t.TempDir(), "2026-12-23-gone.jsonl")); err == nil {
		t.Error("no error for a missing session file")
	}
}
