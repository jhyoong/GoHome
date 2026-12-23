package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// writeEvents writes the given events to a new JSONL file and returns its path.
func writeEvents(t *testing.T, events ...any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	for _, ev := range events {
		w.Emit(ev)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return path
}

// loadEvents writes the events to a session file and loads it back.
func loadEvents(t *testing.T, events ...any) *Session {
	t.Helper()
	sess, err := Load(writeEvents(t, events...))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return sess
}

// writeLines writes raw JSONL text to a new file and returns its path.
func writeLines(t *testing.T, lines string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func start(id string) SessionStart {
	return SessionStart{ID: id, CWD: "/tmp", Model: "m", ModelConfig: "e", StartedAt: time.Now().UTC()}
}

func text(s string) []common.Block { return []common.Block{{Kind: common.BlockText, Text: s}} }

func userEv(s string) UserMessage { return UserMessage{Content: text(s)} }

func asstEv(s string) AssistantMessage { return AssistantMessage{Content: text(s)} }

func userMsg(s string) common.Message { return common.Message{Role: common.RoleUser, Content: text(s)} }

func asstMsg(s string) common.Message {
	return common.Message{Role: common.RoleAssistant, Content: text(s)}
}

func toolUse(id string) common.Block {
	return common.Block{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "shell", InputJSON: `{}`}
}

func toolResult(id, result string, isError bool) common.Block {
	return common.Block{Kind: common.BlockToolResult, ToolUseID: id, ResultText: result, IsError: isError}
}

// skipped is the result Load adds for a tool_use that has none.
func skipped(id string) common.Block { return toolResult(id, "skipped: no result recorded", true) }

func toolMsg(blocks ...common.Block) common.Message {
	return common.Message{Role: common.RoleTool, Content: blocks}
}

func assertHistory(t *testing.T, got, want []common.Message) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("history differs:\n got %+v\nwant %+v", got, want)
	}
}

func TestLoad(t *testing.T) {
	startedAt := time.Now().UTC().Add(-time.Hour)
	sess := loadEvents(t,
		SessionStart{
			ID:          "sess-load",
			ParentID:    "parent-1",
			CWD:         "/tmp/proj",
			Model:       "gpt-4o",
			ModelConfig: "https://api.example.com",
			Depth:       1,
			StartedAt:   startedAt,
		},
		userEv("Hello agent"),
		AssistantMessage{
			Content: []common.Block{
				{Kind: common.BlockText, Text: "I will call a tool"},
				{Kind: common.BlockToolUse, ToolUseID: "tu1", ToolName: "shell", InputJSON: `{"cmd":"ls"}`},
			},
			StopReason: "tool_use",
			Usage:      &common.Usage{InputTokens: 10, OutputTokens: 5},
		},
		ToolResult{ToolUseID: "tu1", Content: "file1.go\nfile2.go"},
		Approval{ToolUseID: "tu1", Outcome: "allow"}, // not part of the history
		SessionEnd{Reason: "done"},                   // not part of the history
	)

	if sess.ID != "sess-load" || sess.ParentID != "parent-1" || sess.CWD() != "/tmp/proj" ||
		sess.Model != "gpt-4o" || sess.ModelConfig != "https://api.example.com" || sess.Depth != 1 {
		t.Errorf("session metadata = %q %q %q %q %q %d", sess.ID, sess.ParentID, sess.CWD(), sess.Model, sess.ModelConfig, sess.Depth)
	}
	if !sess.StartedAt.Equal(startedAt) {
		t.Errorf("StartedAt = %v, want %v", sess.StartedAt, startedAt)
	}
	assertHistory(t, sess.History, []common.Message{
		userMsg("Hello agent"),
		{Role: common.RoleAssistant, StopReason: "tool_use", Content: []common.Block{
			{Kind: common.BlockText, Text: "I will call a tool"},
			{Kind: common.BlockToolUse, ToolUseID: "tu1", ToolName: "shell", InputJSON: `{"cmd":"ls"}`},
		}},
		toolMsg(toolResult("tu1", "file1.go\nfile2.go", false)),
	})
}

func TestLoad_ModelChangeUpdatesModel(t *testing.T) {
	sess := loadEvents(t,
		SessionStart{ID: "s1", CWD: "/tmp", Model: "old", ModelConfig: "old-cfg", StartedAt: time.Now()},
		ModelChange{Model: "new", ModelConfig: "new-cfg"},
	)
	if sess.Model != "new" || sess.ModelConfig != "new-cfg" {
		t.Errorf("model = %q/%q, want new/new-cfg", sess.Model, sess.ModelConfig)
	}
}

func TestLoad_Compaction(t *testing.T) {
	summary := func(s string) common.Message { return userMsg(CompactSummaryPrefix + s) }
	snapshot := []common.Message{
		userMsg("first prompt"),
		asstMsg("first reply"),
		summary("conversation summary"),
		userMsg("recent q"),
		asstMsg("recent a"),
	}
	cases := []struct {
		name   string
		events []any
		want   []common.Message
	}{
		{"summary replaces earlier history",
			[]any{userEv("old message 1"), asstEv("old reply 1"), userEv("old message 2"), asstEv("old reply 2"),
				Compaction{BeforeTokens: 50000, AfterTokens: 10000, Summary: "Summary of conversation so far."},
				userEv("new message"), asstEv("new reply")},
			[]common.Message{summary("Summary of conversation so far."), userMsg("new message"), asstMsg("new reply")}},
		{"the last compaction wins",
			[]any{userEv("old"), Compaction{Summary: "first summary"}, userEv("middle"),
				Compaction{Summary: "second summary"}, userEv("final")},
			[]common.Message{summary("second summary"), userMsg("final")}},
		{"a compaction snapshot is the full history",
			[]any{userEv("old"), asstEv("old reply"),
				Compaction{BeforeTokens: 50000, AfterTokens: 10000, Summary: "conversation summary", History: snapshot},
				userEv("new"), asstEv("new reply")},
			append(append([]common.Message{}, snapshot...), userMsg("new"), asstMsg("new reply"))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sess := loadEvents(t, append([]any{start("s")}, c.events...)...)
			assertHistory(t, sess.History, c.want)
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load("/nonexistent/path/session.jsonl")
	if err == nil {
		t.Error("expected error for missing file, got nil")
	}
}

func TestLoad_LongLine(t *testing.T) {
	big := strings.Repeat("x", 70*1024)
	sess := loadEvents(t,
		start("long"),
		userEv("hi"),
		AssistantMessage{Content: []common.Block{toolUse("tu1")}},
		ToolResult{ToolUseID: "tu1", Content: big},
	)
	history := sess.History
	if len(history) != 3 {
		t.Fatalf("len(history) = %d, want 3", len(history))
	}
	if got := history[2].Content[0].ResultText; got != big {
		t.Errorf("result text length = %d, want %d", len(got), len(big))
	}
}

func TestLoad_ToolResults(t *testing.T) {
	tools := func(ids ...string) AssistantMessage {
		var blocks []common.Block
		for _, id := range ids {
			blocks = append(blocks, toolUse(id))
		}
		return AssistantMessage{Content: blocks}
	}
	asst := func(ids ...string) common.Message {
		m := common.Message{Role: common.RoleAssistant}
		for _, id := range ids {
			m.Content = append(m.Content, toolUse(id))
		}
		return m
	}
	cases := []struct {
		name   string
		events []any
		want   []common.Message
	}{
		{"parallel results are grouped in one message",
			[]any{userEv("hi"), tools("tu1", "tu2"),
				ToolResult{ToolUseID: "tu1", Content: "one"}, ToolResult{ToolUseID: "tu2", Content: "two"},
				userEv("next")},
			[]common.Message{userMsg("hi"), asst("tu1", "tu2"),
				toolMsg(toolResult("tu1", "one", false), toolResult("tu2", "two", false)), userMsg("next")}},
		{"missing results are repaired in tool_use order",
			[]any{userEv("hi"), tools("tu1", "tu2", "tu3"), ToolResult{ToolUseID: "tu2", Content: "two"},
				userEv("steer"), tools("tu4")},
			[]common.Message{userMsg("hi"), asst("tu1", "tu2", "tu3"),
				toolMsg(skipped("tu1"), toolResult("tu2", "two", false), skipped("tu3")),
				userMsg("steer"), asst("tu4"), toolMsg(skipped("tu4"))}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sess := loadEvents(t, append([]any{start("s")}, c.events...)...)
			assertHistory(t, sess.History, c.want)
		})
	}
}

// Repair only needs to look at the message right after each assistant turn:
// the agent writes an assistant turn, then only non-history events (approval,
// subagent) before its results, and any steer user_message after them.
// Non-history events create no messages, so the results stay next to their
// tool_use. repairToolResults refers to this test by name.
func TestLoad_NonHistoryEventsBetweenToolUseAndResults(t *testing.T) {
	sess := loadEvents(t,
		start("s"),
		userEv("hi"),
		AssistantMessage{Content: []common.Block{toolUse("tu1"), toolUse("tu2")}},
		Approval{ToolUseID: "tu1", Outcome: "allow"},
		ToolResult{ToolUseID: "tu1", Content: "one"},
		SubagentSpawn{ChildID: "c1", Task: "t"},
		SubagentDone{ChildID: "c1"},
		ToolResult{ToolUseID: "tu2", Content: "two"},
		userEv("steer"),
	)
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: []common.Block{toolUse("tu1"), toolUse("tu2")}},
		toolMsg(toolResult("tu1", "one", false), toolResult("tu2", "two", false)),
		userMsg("steer"),
	})
}

func TestLoad_SubagentNumbering(t *testing.T) {
	cases := []struct {
		name   string
		events []any
		want   string
	}{
		{"continues after recorded spawns",
			[]any{userEv("hi"),
				SubagentSpawn{ChildID: "p1-sub-1", Task: "a"}, SubagentDone{ChildID: "p1-sub-1"},
				SubagentSpawn{ChildID: "p1-sub-2", Task: "b"}, SubagentDone{ChildID: "p1-sub-2"}},
			"p1-sub-3"},
		{"a resumed spawn is not counted",
			[]any{SubagentSpawn{ChildID: "p1-sub-1", Task: "a"},
				SubagentSpawn{ChildID: "p1-sub-1", Task: "again", Resumed: true}},
			"p1-sub-2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sess := loadEvents(t, append([]any{start("p1")}, c.events...)...)
			if got := sess.NextSubagentID(); got != c.want {
				t.Errorf("NextSubagentID = %q, want %q", got, c.want)
			}
		})
	}
}

// Thinking, redacted thinking and the stop reason survive a save and load.
func TestLoad_AssistantBlocksRoundTrip(t *testing.T) {
	blocks := []common.Block{
		{Kind: common.BlockThinking, Text: "a", Signature: "sig-1"},
		{Kind: common.BlockRedactedThinking, Data: "opaque=="},
		{Kind: common.BlockThinking, Signature: "sig-2"},
		{Kind: common.BlockText, Text: "hello"},
	}
	sess := loadEvents(t,
		start("s1"),
		userEv("hi"),
		AssistantMessage{Content: blocks, StopReason: "end_turn"},
		AssistantMessage{Content: text("cut"), StopReason: "max_tokens"},
	)
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: blocks, StopReason: "end_turn"},
		{Role: common.RoleAssistant, Content: text("cut"), StopReason: "max_tokens"},
	})
}

func TestLoad_ChildSystemPromptAndResumes(t *testing.T) {
	sess := loadEvents(t,
		SessionStart{ID: "c1", CWD: "/tmp", Model: "m", ModelConfig: "e", Depth: 1,
			SystemPrompt: "be brief", ParentToolUseID: "tu1", StartedAt: time.Now().UTC()},
		userEv("one"),
		SubagentResumed{ParentToolUseID: "tu2"},
		userEv("two"),
		SubagentResumed{ParentToolUseID: "tu3"},
		userEv("three"),
	)
	if sess.SystemPrompt != "be brief" {
		t.Errorf("SystemPrompt = %q, want %q", sess.SystemPrompt, "be brief")
	}
	if want := []string{"tu1", "tu2", "tu3"}; !reflect.DeepEqual(sess.ParentToolUseIDs, want) {
		t.Errorf("ParentToolUseIDs = %v, want %v", sess.ParentToolUseIDs, want)
	}
	if sess.ParentToolUseID != "tu1" {
		t.Errorf("ParentToolUseID = %q, want tu1", sess.ParentToolUseID)
	}
	if len(sess.History) != 3 {
		t.Errorf("history length = %d, want 3", len(sess.History))
	}
}

// Load restores the shell folder from the last tool result, so a resumed
// session runs in the folder its history shows.
func TestLoad_RestoresShellDir(t *testing.T) {
	cases := []struct {
		name string
		dirs []string
		want string
	}{
		{"no cd", []string{""}, "/tmp/proj"},
		{"cd sub", []string{"", "/tmp/proj/sub"}, "/tmp/proj/sub"},
		{"cd back", []string{"/tmp/proj/sub", ""}, "/tmp/proj"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := []any{SessionStart{ID: "s", CWD: "/tmp/proj", StartedAt: time.Now().UTC()}}
			for i, d := range tc.dirs {
				id := "t" + string(rune('0'+i))
				events = append(events,
					AssistantMessage{Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "shell"}}},
					ToolResult{ToolUseID: id, Content: "ok", Dir: d})
			}
			if got := loadEvents(t, events...).Dir(); got != tc.want {
				t.Errorf("Dir = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoadReadsUsageAndEndReason(t *testing.T) {
	first := common.Usage{InputTokens: 100, OutputTokens: 50, CacheReadTokens: 1000, CacheWriteTokens: 10}
	second := common.Usage{InputTokens: 200, OutputTokens: 20}
	sess := loadEvents(t,
		start("s"),
		AssistantMessage{Content: text("x"), Usage: &first},
		AssistantMessage{Content: text("x"), Usage: &second},
		SessionEnd{Reason: "stopped"},
	)
	if sess.LastUsage != second || sess.EndReason != "stopped" {
		t.Fatalf("%+v %q", sess.LastUsage, sess.EndReason)
	}
}

func TestLoad_EndedAt(t *testing.T) {
	startLine := `{"type":"session_start","ts":"2026-12-06T10:00:00Z","id":"s","cwd":"/tmp","model":"m","startedAt":"2026-12-06T10:00:00Z"}` + "\n"
	cases := []struct {
		name  string
		lines string
		want  time.Time
	}{
		{"last session_end wins", startLine + `{"type":"session_end","ts":"2026-12-06T10:01:30Z","reason":"done"}
{"type":"subagent_resumed","ts":"2026-12-06T10:05:00Z","parentToolUseId":"tu2"}
{"type":"session_end","ts":"2026-12-06T10:06:10Z","reason":"done"}
`, time.Date(2026, 12, 6, 10, 6, 10, 0, time.UTC)},
		{"zero without session_end", startLine, time.Time{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sess, err := Load(writeLines(t, c.lines))
			if err != nil {
				t.Fatal(err)
			}
			if !sess.EndedAt.Equal(c.want) {
				t.Fatalf("EndedAt = %v, want %v", sess.EndedAt, c.want)
			}
		})
	}
}

// Messages before the last compaction are not decoded in full, but their
// usage is still read and their shell folder is still restored.
func TestLoad_BeforeCompactionKeepsUsageAndDir(t *testing.T) {
	sess := loadEvents(t,
		start("s"),
		userEv("old"),
		AssistantMessage{
			Content: []common.Block{toolUse("t1")},
			Usage:   &common.Usage{InputTokens: 100, OutputTokens: 10},
		},
		ToolResult{ToolUseID: "t1", Content: "ok", Dir: "/tmp/sub"},
		Compaction{Summary: "sum"},
		userEv("new"),
		AssistantMessage{
			Content: text("reply"),
			Usage:   &common.Usage{InputTokens: 20, OutputTokens: 5},
		},
	)
	assertHistory(t, sess.History, []common.Message{userMsg(CompactSummaryPrefix + "sum"), userMsg("new"), asstMsg("reply")})
	if sess.LastUsage.InputTokens != 20 {
		t.Errorf("LastUsage.InputTokens = %d, want 20", sess.LastUsage.InputTokens)
	}
	if sess.Dir() != "/tmp/sub" {
		t.Errorf("Dir = %q, want /tmp/sub", sess.Dir())
	}
}

// lastCompactionLine finds compaction lines as the encoder writes them.
func TestLastCompactionLine(t *testing.T) {
	var buf strings.Builder
	for _, ev := range []any{
		SessionStart{ID: "s", StartedAt: time.Now().UTC()},
		Compaction{Summary: "a"},
		UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: `{"type":"compaction"`}}},
		Compaction{Summary: "b"},
		UserMessage{},
	} {
		raw, err := EncodeEvent(ev)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(raw)
		buf.WriteString("\n\n") // blank lines are not counted
	}
	got, err := lastCompactionLine(strings.NewReader(buf.String()))
	if err != nil {
		t.Fatal(err)
	}
	if got != 3 {
		t.Errorf("lastCompactionLine = %d, want 3", got)
	}

	got, _ = lastCompactionLine(strings.NewReader("{\"type\":\"user_message\"}\n"))
	if got != -1 {
		t.Errorf("no compaction: got %d, want -1", got)
	}
}

func TestLoad_CutShortLastCompaction(t *testing.T) {
	line := func(ev any) string {
		raw, err := EncodeEvent(ev)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw) + "\n"
	}
	cut := line(Compaction{Summary: "cut summary"})
	cut = cut[:len(cut)/2] // a compaction line cut short, as by a full disk

	t.Run("earlier valid compaction is used", func(t *testing.T) {
		path := writeLines(t, line(start("s"))+line(userEv("old"))+line(Compaction{Summary: "first"})+
			line(userEv("middle"))+line(asstEv("middle reply"))+cut)
		sess, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		assertHistory(t, sess.History, []common.Message{
			userMsg(CompactSummaryPrefix + "first"), userMsg("middle"), asstMsg("middle reply")})
	})

	t.Run("no valid compaction loads the full history", func(t *testing.T) {
		path := writeLines(t, line(start("s"))+line(userEv("old"))+line(asstEv("old reply"))+cut)
		sess, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		assertHistory(t, sess.History, []common.Message{userMsg("old"), asstMsg("old reply")})
	})
}

func TestLoadRejectsOldVersionFile(t *testing.T) {
	path := writeLines(t, `{"type":"session_start","ts":"2026-12-06T10:00:00Z","id":"s","cwd":"/tmp","model":"m"}`+"\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "older gohome version") {
		t.Fatalf("Load error = %v, want one about an older gohome version", err)
	}
}

func TestLoad_ImagesRoundTrip(t *testing.T) {
	userRef := common.ImageRef{Path: "/x/a.png", MediaType: "image/png", Width: 10, Height: 20, OrigWidth: 30, OrigHeight: 40, Source: "/src/a.png"}
	toolRef := common.ImageRef{Path: "/x/b.jpg", MediaType: "image/jpeg", Width: 5, Height: 6, OrigWidth: 5, OrigHeight: 6, Source: "/src/b.jpg"}
	path := writeEvents(t,
		SessionStart{ID: "s1", CWD: "/p", StartedAt: time.Now().UTC()},
		UserMessage{Content: []common.Block{
			{Kind: common.BlockText, Text: "look"},
			{Kind: common.BlockImage, Images: []common.ImageRef{userRef}},
		}},
		AssistantMessage{Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "read"}}},
		ToolResult{ToolUseID: "t1", Content: "Image: /x/b.jpg", Images: []common.ImageRef{toolRef}},
	)
	sess, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(sess.History) != 3 {
		t.Fatalf("history len = %d, want 3", len(sess.History))
	}
	img := sess.History[0].Content[1].Images
	if len(img) != 1 || img[0] != userRef {
		t.Errorf("user images = %+v, want [%+v]", img, userRef)
	}
	imgs := sess.History[2].Content[0].Images
	if len(imgs) != 1 || imgs[0] != toolRef {
		t.Errorf("tool images = %+v, want [%+v]", imgs, toolRef)
	}
	if got, want := sess.ImageDir(), ImageDirFor(path); got != want {
		t.Errorf("ImageDir = %q, want %q", got, want)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "base64") {
		t.Error("session file contains base64")
	}
}

func TestMissingImages(t *testing.T) {
	dir := t.TempDir()
	exists := filepath.Join(dir, "here.png")
	if err := os.WriteFile(exists, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone.png")
	gone2 := filepath.Join(dir, "gone2.png")
	history := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockImage, Images: []common.ImageRef{{Path: exists}}},
			{Kind: common.BlockImage, Images: []common.ImageRef{{Path: gone}}},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, Images: []common.ImageRef{{Path: gone}, {Path: gone2}}},
		}},
	}
	got := MissingImages(history)
	if want := []string{gone, gone2}; !reflect.DeepEqual(got, want) {
		t.Errorf("MissingImages = %v, want %v", got, want)
	}
}

// parkedEvents is a session with three calls in one message, the first
// answered, and a park on the second.
func parkedEvents(after ...any) []any {
	evs := []any{
		start("s"),
		userEv("hi"),
		AssistantMessage{Content: []common.Block{toolUse("t1"), toolUse("t2"), toolUse("t3")}},
		ToolResult{ToolUseID: "t1", Content: "one"},
		Parked{ToolUseID: "t2"},
	}
	return append(evs, after...)
}

func TestLoad_ParkedKeepsCallsOpen(t *testing.T) {
	sess := loadEvents(t, parkedEvents(SessionEnd{Reason: "parked"})...)
	if !reflect.DeepEqual(sess.Parked, &Parked{ToolUseID: "t2"}) {
		t.Fatalf("Parked = %+v, want t2", sess.Parked)
	}
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: []common.Block{toolUse("t1"), toolUse("t2"), toolUse("t3")}},
		toolMsg(toolResult("t1", "one", false)),
	})
}

func TestLoad_ParkedFirstCallNoToolMessage(t *testing.T) {
	sess := loadEvents(t,
		start("s"),
		userEv("hi"),
		AssistantMessage{Content: []common.Block{toolUse("t1"), toolUse("t2")}},
		Parked{ToolUseID: "t1"},
	)
	if sess.Parked == nil || sess.Parked.ToolUseID != "t1" {
		t.Fatalf("Parked = %+v, want t1", sess.Parked)
	}
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: []common.Block{toolUse("t1"), toolUse("t2")}},
	})
}

func TestLoad_ParkedClearedByLaterActivity(t *testing.T) {
	want := []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: []common.Block{toolUse("t1"), toolUse("t2"), toolUse("t3")}},
		toolMsg(toolResult("t1", "one", false), toolResult("t2", "two", false), skipped("t3")),
	}
	sess := loadEvents(t, parkedEvents(ToolResult{ToolUseID: "t2", Content: "two"})...)
	if sess.Parked != nil {
		t.Errorf("Parked = %+v, want nil", sess.Parked)
	}
	assertHistory(t, sess.History, want)
}

// After an allow, the call may have run before the process died, so it must
// not be offered again.
func TestLoad_ParkedClearedByApproval(t *testing.T) {
	sess := loadEvents(t, parkedEvents(Approval{ToolUseID: "t2", Outcome: "allow"})...)
	if sess.Parked != nil {
		t.Errorf("Parked = %+v, want nil", sess.Parked)
	}
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: []common.Block{toolUse("t1"), toolUse("t2"), toolUse("t3")}},
		toolMsg(toolResult("t1", "one", false), skipped("t2"), skipped("t3")),
	})
}

func TestLoad_ParkedClearedByMessagesAndCompaction(t *testing.T) {
	for name, ev := range map[string]any{
		"user_message":      userEv("next"),
		"assistant_message": asstEv("next"),
		"compaction":        Compaction{Summary: "s"},
	} {
		t.Run(name, func(t *testing.T) {
			sess := loadEvents(t, parkedEvents(ev)...)
			if sess.Parked != nil {
				t.Errorf("Parked = %+v, want nil", sess.Parked)
			}
		})
	}
}

// An approval for an earlier call of the message comes before the parked
// line and has no effect.
func TestLoad_ParkedAfterEarlierApproval(t *testing.T) {
	sess := loadEvents(t,
		start("s"),
		userEv("hi"),
		AssistantMessage{Content: []common.Block{toolUse("t1"), toolUse("t2")}},
		Approval{ToolUseID: "t1", Outcome: "allow"},
		ToolResult{ToolUseID: "t1", Content: "one"},
		Parked{ToolUseID: "t2"},
	)
	if sess.Parked == nil || sess.Parked.ToolUseID != "t2" {
		t.Errorf("Parked = %+v, want t2", sess.Parked)
	}
}

func TestLoad_ParkedLastOneWins(t *testing.T) {
	sess := loadEvents(t, parkedEvents(
		SessionEnd{Reason: "parked"},
		Parked{ToolUseID: "t3"},
	)...)
	if sess.Parked == nil || sess.Parked.ToolUseID != "t3" {
		t.Fatalf("Parked = %+v, want t3", sess.Parked)
	}
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: []common.Block{toolUse("t1"), toolUse("t2"), toolUse("t3")}},
		toolMsg(toolResult("t1", "one", false), skipped("t2")),
	})
}

func TestLoad_ParkedKeptByOtherEvents(t *testing.T) {
	sess := loadEvents(t, parkedEvents(
		SessionEnd{Reason: "parked"},
		Warning{Message: "w"},
		ModelChange{Model: "m2", ModelConfig: "c"},
		SubagentResumed{ParentToolUseID: "x"},
		SubagentSpawn{ChildID: "s-sub-1", Task: "t"},
		SubagentDone{ChildID: "s-sub-1"},
	)...)
	if sess.Parked == nil || sess.Parked.ToolUseID != "t2" {
		t.Errorf("Parked = %+v, want t2", sess.Parked)
	}
}

func TestLoad_ParkedUnknownCallIsNotParked(t *testing.T) {
	sess := loadEvents(t,
		start("s"),
		userEv("hi"),
		AssistantMessage{Content: []common.Block{toolUse("t1")}},
		Parked{ToolUseID: "nope"},
	)
	if sess.Parked != nil {
		t.Errorf("Parked = %+v, want nil", sess.Parked)
	}
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: []common.Block{toolUse("t1")}},
		toolMsg(skipped("t1")),
	})
}

func TestLoad_ParkedChildID(t *testing.T) {
	sess := loadEvents(t,
		start("s"),
		userEv("hi"),
		AssistantMessage{Content: []common.Block{toolUse("t1")}},
		Parked{ToolUseID: "t1", ChildID: "s-sub-1"},
	)
	if !reflect.DeepEqual(sess.Parked, &Parked{ToolUseID: "t1", ChildID: "s-sub-1"}) {
		t.Errorf("Parked = %+v, want t1 with child s-sub-1", sess.Parked)
	}
}

// TestLoad_KeepsInvalidInput checks that a tool call whose input was not valid
// JSON is still marked after a load: a resumed parked run must not run it.
func TestLoad_KeepsInvalidInput(t *testing.T) {
	sess := loadEvents(t, start("s"), userEv("go"), AssistantMessage{Content: []common.Block{
		{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "read", InputJSON: `{"path":"a"}`},
		{Kind: common.BlockToolUse, ToolUseID: "t2", ToolName: "read", InputJSON: `{}`, InvalidInput: true},
	}}, Parked{ToolUseID: "t1"})
	calls := sess.History[1].Content
	if calls[0].InvalidInput || !calls[1].InvalidInput {
		t.Errorf("InvalidInput = %v, %v, want false, true", calls[0].InvalidInput, calls[1].InvalidInput)
	}
}
