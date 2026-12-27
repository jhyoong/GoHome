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

func loadEvents(t *testing.T, events ...any) *Session {
	t.Helper()
	sess, err := Load(writeEvents(t, events...))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return sess
}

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

func skipped(id string) common.Block { return toolResult(id, "skipped: no result recorded", true) }

func mayHaveRun(id string) common.Block {
	return toolResult(id, "no result recorded: this call may or may not have run. Check before you repeat it.", true)
}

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
		Approval{ToolUseID: "tu1", Outcome: "allow"},
		SessionEnd{Reason: "done"},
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
		userEv("more"),
		AssistantMessage{Content: text("cut"), StopReason: "max_tokens"},
	)
	assertHistory(t, sess.History, []common.Message{
		userMsg("hi"),
		{Role: common.RoleAssistant, Content: blocks, StopReason: "end_turn"},
		userMsg("more"),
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
		buf.WriteString("\n\n")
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
	cut = cut[:len(cut)/2]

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

func parkedEvents(after ...any) []any {
	evs := []any{
		start("s"),
		userEv("hi"),
		calls("t1", "t2", "t3"),
		ToolResult{ToolUseID: "t1", Content: "one"},
		Parked{ToolUseID: "t2"},
	}
	return append(evs, after...)
}

func TestLoad_Parked(t *testing.T) {
	history := func(ids []string, results ...common.Block) []common.Message {
		msgs := []common.Message{userMsg("hi"), callsMsg(ids...)}
		if len(results) > 0 {
			msgs = append(msgs, toolMsg(results...))
		}
		return msgs
	}
	three, one := []string{"t1", "t2", "t3"}, toolResult("t1", "one", false)
	parkedT2 := &Parked{ToolUseID: "t2"}
	for _, c := range []struct {
		name   string
		events []any
		want   *Parked
		hist   []common.Message
	}{
		{"keeps calls open", parkedEvents(SessionEnd{Reason: "parked"}), parkedT2, history(three, one)},
		{"first call, no tool message",
			[]any{start("s"), userEv("hi"), calls("t1", "t2"), Parked{ToolUseID: "t1"}},
			&Parked{ToolUseID: "t1"}, history([]string{"t1", "t2"})},
		{"cleared by a result", parkedEvents(ToolResult{ToolUseID: "t2", Content: "two"}),
			nil, history(three, one, toolResult("t2", "two", false), skipped("t3"))},
		{"cleared by an approval", parkedEvents(Approval{ToolUseID: "t2", Outcome: "allow"}),
			nil, history(three, one, mayHaveRun("t2"), skipped("t3"))},
		{"approved, then more messages", parkedEvents(allowT2, userEv("next")),
			nil, append(history(three, one, mayHaveRun("t2"), skipped("t3")), userMsg("next"))},
		{"approved, then parked again and never answered", parkedEvents(allowT2, Parked{ToolUseID: "t2"}, userEv("next")),
			nil, append(history(three, one, skipped("t2"), skipped("t3")), userMsg("next"))},
		{"approved, with its result", parkedEvents(allowT2, ToolResult{ToolUseID: "t2", Content: "two"}),
			nil, history(three, one, toolResult("t2", "two", false), skipped("t3"))},
		{"never answered", parkedEvents(userEv("next")),
			nil, append(history(three, one, skipped("t2"), skipped("t3")), userMsg("next"))},
		{"cleared by a user message", parkedEvents(userEv("next")), nil, nil},
		{"cleared by an assistant message", parkedEvents(asstEv("next")), nil, nil},
		{"cleared by a compaction", parkedEvents(Compaction{Summary: "s"}), nil, nil},
		{"after the approval of an earlier call",
			[]any{start("s"), userEv("hi"), calls("t1", "t2"), Approval{ToolUseID: "t1", Outcome: "allow"},
				ToolResult{ToolUseID: "t1", Content: "one"}, Parked{ToolUseID: "t2"}},
			parkedT2, nil},
		{"last one wins", parkedEvents(SessionEnd{Reason: "parked"}, Parked{ToolUseID: "t3"}),
			&Parked{ToolUseID: "t3"}, history(three, one, skipped("t2"))},
		{"kept by other events",
			parkedEvents(SessionEnd{Reason: "parked"}, Warning{Message: "w"}, ModelChange{Model: "m2", ModelConfig: "c"},
				SubagentResumed{ParentToolUseID: "x"}, SubagentSpawn{ChildID: "s-sub-1", Task: "t"}, SubagentDone{ChildID: "s-sub-1"}),
			parkedT2, nil},
		{"unknown call is not parked",
			[]any{start("s"), userEv("hi"), calls("t1"), Parked{ToolUseID: "nope"}},
			nil, history([]string{"t1"}, skipped("t1"))},
		{"with a child ID",
			[]any{start("s"), userEv("hi"), calls("t1"), Parked{ToolUseID: "t1", ChildID: "s-sub-1"}},
			&Parked{ToolUseID: "t1", ChildID: "s-sub-1"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess := loadEvents(t, c.events...)
			if !reflect.DeepEqual(sess.Parked, c.want) {
				t.Errorf("Parked = %+v, want %+v", sess.Parked, c.want)
			}
			if c.hist != nil {
				assertHistory(t, sess.History, c.hist)
			}
		})
	}
}

func TestLoad_DamagedLineAndPark(t *testing.T) {
	line := func(ev any) string { return encodedLine(t, ev) }
	approval := line(allowT2)
	cut := approval[:len(approval)/2]
	head := line(start("s")) + line(userEv("hi")) + line(calls("t1", "t2")) + line(ToolResult{ToolUseID: "t1", Content: "one"})
	parked := head + line(Parked{ToolUseID: "t2"})
	end := line(SessionEnd{Reason: "parked"})
	for _, c := range []struct {
		name       string
		lines      string
		load, live bool
	}{
		{"no approval", parked + end, true, true},
		{"whole approval", parked + end + approval, false, false},
		{"approval without its newline", parked + strings.TrimSuffix(approval, "\n"), false, false},
		{"cut-off last line", parked + cut, false, true},
		{"cut-off line, then another", parked + cut + "\n" + end, false, false},
		{"zeros after a power loss", parked + strings.Repeat("\x00", 40), false, true},
		{"wrong type in a line", parked + `{"type":"session_end","reason":3}` + "\n" + end, false, false},
		{"damaged line before the park", head + cut + "\n" + line(Parked{ToolUseID: "t2"}), true, true},
		{"parked again after a damaged line", parked + cut + "\n" + line(Parked{ToolUseID: "t2"}), true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := writeLines(t, c.lines)
			for name, l := range map[string]struct {
				load func(string) (*Session, error)
				want bool
			}{"Load": {Load, c.load}, "LoadLive": {LoadLive, c.live}} {
				sess, err := l.load(path)
				if err != nil {
					t.Fatal(err)
				}
				if got := sess.Parked != nil; got != l.want {
					t.Errorf("%s: parked = %v, want %v", name, got, l.want)
				}
			}
			want := []common.Message{userMsg("hi"), callsMsg("t1", "t2"), toolMsg(toolResult("t1", "one", false))}
			if !c.load {
				want[2] = toolMsg(toolResult("t1", "one", false), mayHaveRun("t2"))
			}
			assertHistory(t, loadHistory(t, path), want)
		})
	}
}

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

func TestLoad_DropsResultsWithNoCall(t *testing.T) {
	line := func(ev any) string { return encodedLine(t, ev) }
	res := func(id, s string) ToolResult { return ToolResult{ToolUseID: id, Content: s} }
	cutCall := func(id string) string {
		l := line(calls(id))
		return l[:len(l)/2] + "\n"
	}
	for _, c := range []struct {
		name  string
		lines []string
		want  []common.Message
		drops bool
	}{
		{"the call was the first reply",
			[]string{line(userEv("hi")), cutCall("t1"), line(res("t1", "one")), line(asstEv("done"))},
			[]common.Message{userMsg("hi"), asstMsg("done")}, true},
		{"after a reply with no calls",
			[]string{line(userEv("hi")), line(asstEv("text")), cutCall("t1"), line(res("t1", "one"))},
			[]common.Message{userMsg("hi"), asstMsg("text")}, true},
		{"next to a result that has its call",
			[]string{line(userEv("hi")), line(calls("t1")), line(res("t1", "one")), cutCall("t2"), line(res("t2", "two"))},
			[]common.Message{userMsg("hi"), callsMsg("t1"), toolMsg(toolResult("t1", "one", false))}, true},
		{"the lost call had the same ID",
			[]string{line(userEv("hi")), line(calls("t1")), line(res("t1", "one")), cutCall("t1"), line(res("t1", "two"))},
			[]common.Message{userMsg("hi"), callsMsg("t1"), toolMsg(toolResult("t1", "one", false))}, true},
		{"two calls with one ID keep both results",
			[]string{line(userEv("hi")), line(calls("t1", "t1")), line(res("t1", "one")), line(res("t1", "two"))},
			[]common.Message{userMsg("hi"), callsMsg("t1", "t1"), toolMsg(toolResult("t1", "one", false), toolResult("t1", "two", false))}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := writeLines(t, line(start("s"))+strings.Join(c.lines, ""))
			log := captureLog(t)
			assertHistory(t, loadHistory(t, path), c.want)
			if dropped := strings.Contains(log.String(), "tool result without a call"); dropped != c.drops {
				t.Errorf("logged a dropped result = %v, want %v: %s", dropped, c.drops, log)
			}
		})
	}
}

func TestLoad_ParkedKeepsRecordedResults(t *testing.T) {
	t.Run("results of the calls kept open", func(t *testing.T) {
		sess := loadEvents(t, start("s"), userEv("hi"), calls("t1", "t2", "t3"),
			ToolResult{ToolUseID: "t1", Content: "one"}, ToolResult{ToolUseID: "t3", Content: "three"},
			ToolResult{ToolUseID: "lost", Content: "no call"}, Parked{ToolUseID: "t2"})
		assertHistory(t, sess.History, []common.Message{userMsg("hi"), callsMsg("t1", "t2", "t3"),
			toolMsg(toolResult("t1", "one", false), toolResult("t3", "three", false))})
	})
	t.Run("an earlier call with the same ID", func(t *testing.T) {
		sess := loadEvents(t, start("s"), userEv("hi"), calls("t1"), ToolResult{ToolUseID: "t1", Content: "one"},
			calls("t1"), Parked{ToolUseID: "t1"})
		if sess.Parked == nil {
			t.Error("Parked = nil, want the call kept open")
		}
		assertHistory(t, sess.History, []common.Message{userMsg("hi"), callsMsg("t1"),
			toolMsg(toolResult("t1", "one", false)), callsMsg("t1")})
	})
}

func TestLoad_LogsLinesThatDoNotDecode(t *testing.T) {
	const secret = "SECRETTEXT"
	good := encodedLine(t, userEv(secret))
	head := encodedLine(t, start("s"))
	const msg = "skipping a line that does not decode"
	for _, c := range []struct {
		name  string
		lines string
		want  int
	}{
		{"no bad line", head + good, 0},
		{"cut-off line in the middle", head + good[:len(good)-4] + "\n" + good, 1},
		{"cut-off last line", head + good[:len(good)-4], 1},
		{"wrong type for the content", head + `{"type":"user_message","content":"x"}` + "\n" + good, 1},
		{"cut-off compaction", head + `{"type":"compaction","summ` + "\n" + good, 1},
		{"two lines", head + "{\n" + good + `{"type":"tool_result","toolUseId":3}` + "\n", 2},
		{"unknown event type", head + `{"type":"later_version"}` + "\n", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := writeLines(t, c.lines)
			log := captureLog(t)
			if _, err := Load(path); err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(log.String(), msg); got != c.want {
				t.Errorf("logged %d bad lines, want %d: %s", got, c.want, log)
			}
			if c.want > 0 && !strings.Contains(log.String(), filepath.Base(path)) {
				t.Errorf("log does not name the file: %s", log)
			}
			if strings.Contains(log.String(), secret) {
				t.Errorf("log holds message text: %s", log)
			}
			log.Reset()
			if _, err := LoadLive(path); err != nil {
				t.Fatal(err)
			}
			if log.Len() != 0 {
				t.Errorf("LoadLive logged %s", log)
			}
		})
	}
}

func TestLoad_LostUserMessageGetsAPlaceholder(t *testing.T) {
	line := func(ev any) string { return encodedLine(t, ev) }
	lost := `{"type":"user_message","content":[{"kind":"te` + "\n"
	placeholder := userMsg(lostUserText)
	for _, c := range []struct {
		name   string
		file   string
		want   []common.Message
		parked bool
	}{
		{"between two replies", line(userEv("one")) + line(asstEv("1")) + lost + line(asstEv("2")),
			[]common.Message{userMsg("one"), asstMsg("1"), placeholder, asstMsg("2")}, false},
		{"first message", lost + line(asstEv("1")) + line(userEv("two")),
			[]common.Message{placeholder, asstMsg("1"), userMsg("two")}, false},
		{"reply after a tool result", line(userEv("one")) + line(AssistantMessage{Content: []common.Block{toolUse("t1")}}) +
			line(ToolResult{ToolUseID: "t1", Content: "ok"}) + line(asstEv("2")),
			[]common.Message{userMsg("one"), {Role: common.RoleAssistant, Content: []common.Block{toolUse("t1")}}, toolMsg(toolResult("t1", "ok", false)), asstMsg("2")}, false},
		{"before a parked call", line(userEv("one")) + line(asstEv("1")) + lost +
			line(AssistantMessage{Content: []common.Block{toolUse("t1")}}) + line(Parked{ToolUseID: "t1"}),
			[]common.Message{userMsg("one"), asstMsg("1"), placeholder, {Role: common.RoleAssistant, Content: []common.Block{toolUse("t1")}}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess, err := Load(writeLines(t, line(start("s"))+c.file))
			if err != nil {
				t.Fatal(err)
			}
			assertHistory(t, sess.History, c.want)
			if call := sess.ParkedCall(nil); (call != nil) != c.parked {
				t.Errorf("ParkedCall = %+v, want one: %v", call, c.parked)
			}
			sess.DropPark()
			if n := len(sess.History); n > len(c.want)+1 {
				t.Errorf("%d messages after a second repair, want no second placeholder", n)
			}
		})
	}
}
