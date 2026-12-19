package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

// reattachAgent returns an agent whose client answers each of n compactions
// with "summary", with skill re-attach set to on.
func reattachAgent(t *testing.T, on bool, n int) (*Agent, *session.Session, *session.Writer) {
	t.Helper()
	var turns [][]common.StreamEvent
	for range n {
		turns = append(turns, []common.StreamEvent{
			{Kind: common.EventTextDelta, TextDelta: "summary"},
			{Kind: common.EventTurnDone, StopReason: "end_turn"},
		})
	}
	a, sess, w := newTestAgent(t, &llmtest.Client{Turns: turns}, &fakeRecorder{})
	a.CompactCfg.ReattachSkills = on
	return a, sess, w
}

// skillLoad returns a skill tool call for name and its result text.
func skillLoad(id, name, text string, isErr bool) []common.Message {
	return []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "skill", InputJSON: `{"name":"` + name + `"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: id, ResultText: text, IsError: isErr},
		}},
	}
}

// userSkill returns a user message that loaded name with /<name>.
func userSkill(name, text string) common.Message {
	return common.Message{Role: common.RoleUser, Content: []common.Block{
		{Kind: common.BlockText, Text: skills.MarkBlock(skills.UserMarker, name, text)},
		{Kind: common.BlockText, Text: "/" + name},
	}}
}

// history returns 2 prefix messages, body, and 4 recent messages.
func history(body ...common.Message) []common.Message {
	h := chat("first", "reply")
	h = append(h, textMsg(common.RoleUser, "please do the long task now"))
	h = append(h, body...)
	return append(h, chat("r1", "r2", "r3", "r4")...)
}

// reattached returns the skills re-attached in the summary message: name to
// text, in order.
func reattached(t *testing.T, sess *session.Session) ([]string, map[string]string) {
	t.Helper()
	summary := sess.History[2]
	if !strings.HasPrefix(summary.Content[0].Text, session.CompactSummaryPrefix) {
		t.Fatalf("message 2 is not the summary: %+v", summary)
	}
	var names []string
	texts := map[string]string{}
	for _, b := range summary.Content[1:] {
		name, text, ok := skills.ParseBlock(b.Text)
		if !ok || !strings.HasPrefix(b.Text, skills.ReattachMarker) {
			t.Errorf("summary block is not a re-attach block: %q", b.Text)
			continue
		}
		names = append(names, name)
		texts[name] = text
	}
	return names, texts
}

func compactOnce(t *testing.T, a *Agent, sess *session.Session) {
	t.Helper()
	if err := a.compact(context.Background(), sess, false); err != nil {
		t.Fatalf("compact: %v", err)
	}
}

func TestReattach_Off(t *testing.T) {
	a, sess, _ := reattachAgent(t, false, 1)
	sess.History = history(skillLoad("t1", "x", "<skill>x text</skill>", false)...)
	compactOnce(t, a, sess)
	if n := len(sess.History[2].Content); n != 1 {
		t.Errorf("summary message has %d blocks, want 1", n)
	}
}

func TestReattach_ToolResult(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	sess.History = history(skillLoad("t1", "x", "<skill>x text</skill>", false)...)
	compactOnce(t, a, sess)
	names, texts := reattached(t, sess)
	if len(names) != 1 || texts["x"] != "<skill>x text</skill>" {
		t.Errorf("re-attached %v %q", names, texts)
	}
}

func TestReattach_ErrorResultSkipped(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	sess.History = history(skillLoad("t1", "x", "unknown skill \"x\"", true)...)
	compactOnce(t, a, sess)
	if names, _ := reattached(t, sess); len(names) != 0 {
		t.Errorf("re-attached %v, want none", names)
	}
}

func TestReattach_OtherToolSkipped(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	body := skillLoad("t1", "x", "<skill>x text</skill>", false)
	body[0].Content[0].ToolName = "read"
	sess.History = history(body...)
	compactOnce(t, a, sess)
	if names, _ := reattached(t, sess); len(names) != 0 {
		t.Errorf("re-attached %v, want none", names)
	}
}

func TestReattach_UserBlock(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	sess.History = history(userSkill("x", "<skill>x text</skill>"), textMsg(common.RoleAssistant, "done with x"))
	compactOnce(t, a, sess)
	names, texts := reattached(t, sess)
	if len(names) != 1 || texts["x"] != "<skill>x text</skill>" {
		t.Errorf("re-attached %v %q", names, texts)
	}
}

func TestReattach_LatestCopyWins(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	body := append(skillLoad("t1", "x", "old text", false), skillLoad("t2", "x", "new text", false)...)
	sess.History = history(body...)
	compactOnce(t, a, sess)
	names, texts := reattached(t, sess)
	if len(names) != 1 || texts["x"] != "new text" {
		t.Errorf("re-attached %v %q", names, texts)
	}
}

func TestReattach_MostRecentFirst(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	body := append(skillLoad("t1", "a", "a text", false), skillLoad("t2", "b", "b text", false)...)
	sess.History = history(body...)
	compactOnce(t, a, sess)
	if names, _ := reattached(t, sess); strings.Join(names, ",") != "b,a" {
		t.Errorf("order %v, want b,a", names)
	}
}

func TestReattach_SkipWhenKept(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	h := history(skillLoad("t1", "x", "x text", false)...)
	// The last 4 messages also load x.
	h = append(h[:len(h)-4], userSkill("x", "x text"), textMsg(common.RoleAssistant, "r2"), textMsg(common.RoleUser, "r3"), textMsg(common.RoleAssistant, "r4"))
	sess.History = h
	compactOnce(t, a, sess)
	if names, _ := reattached(t, sess); len(names) != 0 {
		t.Errorf("re-attached %v, want none (x is in the kept messages)", names)
	}
}

func TestReattach_SecondCompaction(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 2)
	sess.History = history(skillLoad("t1", "x", "x text", false)...)
	compactOnce(t, a, sess)
	// New messages push the summary into the summarized part again.
	sess.History = append(sess.History, chat("n1 with more detail", "n2 with more detail", "n3", "n4")...)
	compactOnce(t, a, sess)
	names, texts := reattached(t, sess)
	if len(names) != 1 || texts["x"] != "x text" {
		t.Errorf("second compaction re-attached %v %q", names, texts)
	}
}

func TestReattach_PerSkillCap(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	sess.History = history(skillLoad("t1", "x", strings.Repeat("y", 30000), false)...)
	compactOnce(t, a, sess)
	_, texts := reattached(t, sess)
	want := strings.Repeat("y", reattachSkillTokens*4) + "\n[Cut at 5,000 tokens. Call the skill tool for the full text.]"
	if texts["x"] != want {
		t.Errorf("text has %d characters, want %d ending in the cut note", len(texts["x"]), len(want))
	}
}

func TestReattach_TotalCap(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	var body []common.Message
	for i := range 6 {
		body = append(body, skillLoad(fmt.Sprintf("t%d", i), fmt.Sprintf("s%d", i), strings.Repeat("y", 18000), false)...)
	}
	sess.History = history(body...)
	compactOnce(t, a, sess)
	names, texts := reattached(t, sess)
	total := 0
	for _, text := range texts {
		total += len(text)
	}
	if total > reattachTotalTokens*4 {
		t.Errorf("re-attached %d characters, cap %d", total, reattachTotalTokens*4)
	}
	if strings.Join(names, ",") != "s5,s4,s3,s2,s1" {
		t.Errorf("re-attached %v, want the five most recent", names)
	}
}

func TestReattach_AfterTokensCountsSkills(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}}}, fe)
	a.CompactCfg.ReattachSkills = true
	sess.History = history(skillLoad("t1", "x", strings.Repeat("y", 4000), false)...)
	compactOnce(t, a, sess)
	ev, ok := fe.first(EventCompacted)
	if !ok || ev.CompactAfter < 1000 {
		t.Errorf("EventCompacted = %+v, want CompactAfter to count the re-attached text", ev)
	}
}

// TestReattach_RejectCheckUsesSummaryOnly checks that re-attached text does
// not count against the summary: the summary is shorter than the old
// messages, so it is applied even though the new summary message is longer.
func TestReattach_RejectCheckUsesSummaryOnly(t *testing.T) {
	a, sess, _ := reattachAgent(t, true, 1)
	sess.History = history(skillLoad("t1", "x", strings.Repeat("y", 3000), false)...)
	compactOnce(t, a, sess)
	if names, _ := reattached(t, sess); len(names) != 1 {
		t.Errorf("summary was not applied with the skill: %v", names)
	}
}

func TestReattach_ResumeKeepsBlocks(t *testing.T) {
	a, sess, w := reattachAgent(t, true, 1)
	w.Emit(session.SessionStart{ID: sess.ID, CWD: sess.CWD(), StartedAt: time.Now().UTC()})
	sess.History = history(skillLoad("t1", "x", "x text", false)...)
	compactOnce(t, a, sess)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	loaded, err := session.Load(filepath.Join(sess.CWD(), "session.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if names, _ := reattached(t, loaded); len(names) != 1 || names[0] != "x" {
		t.Errorf("resumed summary re-attached %v", names)
	}
}
