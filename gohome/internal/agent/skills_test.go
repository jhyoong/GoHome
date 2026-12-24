package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// testSkills returns a set with one skill named x, and the skill's folder.
func testSkills(t *testing.T) (*skills.Set, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n---\nDo x.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return skills.Scan(root, "", nil), dir
}

// checkSkillBlocks fails unless blocks start with a /x skill block followed
// by a text block holding text.
func checkSkillBlocks(t *testing.T, blocks []common.Block, text string) {
	t.Helper()
	if len(blocks) < 2 {
		t.Fatalf("blocks = %+v, want a skill block and a text block", blocks)
	}
	name, loaded, ok := skills.ParseBlock(blocks[0].Text)
	if blocks[0].Kind != common.BlockText || !ok || name != "x" || !strings.Contains(loaded, "Do x.") {
		t.Errorf("block 0 = %+v, want the x skill block", blocks[0])
	}
	if !strings.HasPrefix(blocks[0].Text, skills.UserMarker) {
		t.Errorf("block 0 starts %q, want the user marker", blocks[0].Text[:min(40, len(blocks[0].Text))])
	}
	if blocks[1].Kind != common.BlockText || blocks[1].Text != text {
		t.Errorf("block 1 = %+v, want text %q", blocks[1], text)
	}
}

func TestAddUserMessage_ExpandsSkill(t *testing.T) {
	a, sess, w := newTestAgent(t, &llmtest.Client{}, &fakeRecorder{})
	a.Skills, _ = testSkills(t)

	a.AddUserMessage(sess, UserInput{Text: "/x fix it"})

	last := sess.History[len(sess.History)-1]
	if len(last.Content) != 2 {
		t.Fatalf("content = %+v, want 2 blocks", last.Content)
	}
	checkSkillBlocks(t, last.Content, "/x fix it")
	saved := savedUserMessages(t, w, sess)
	if len(saved) != 1 || len(saved[0]) != 2 {
		t.Fatalf("saved = %+v", saved)
	}
	checkSkillBlocks(t, saved[0], "/x fix it")
}

func TestAddUserMessage_NoSkill(t *testing.T) {
	set, _ := testSkills(t)
	for _, c := range []struct {
		name string
		set  *skills.Set
		text string
	}{
		{"unknown name", set, "/unknown hi"},
		{"not first word", set, "please /x"},
		{"nil set", nil, "/x hi"},
	} {
		a, sess, _ := newTestAgent(t, &llmtest.Client{}, &fakeRecorder{})
		a.Skills = c.set
		a.AddUserMessage(sess, UserInput{Text: c.text})
		last := sess.History[len(sess.History)-1]
		if len(last.Content) != 1 || last.Content[0].Text != c.text {
			t.Errorf("%s: content = %+v", c.name, last.Content)
		}
	}
}

func TestAddUserMessage_SkillLoadFails(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &llmtest.Client{}, fe)
	set, dir := testSkills(t)
	a.Skills = set
	if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}

	a.AddUserMessage(sess, UserInput{Text: "/x go"})

	last := sess.History[len(sess.History)-1]
	if len(last.Content) != 1 || last.Content[0].Text != "/x go" {
		t.Errorf("content = %+v, want the typed text only", last.Content)
	}
	ev, ok := fe.first(EventNotice)
	if !ok || !strings.Contains(ev.Notice, "Skill x could not be loaded") || !strings.Contains(ev.Notice, "The message was sent without it.") {
		t.Errorf("notice = %+v (found %v)", ev, ok)
	}
}

func TestSteer_ExpandsSkill(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &llmtest.Client{}, fe)
	a.Skills, _ = testSkills(t)

	a.deliverSteer(sess, "/x")

	checkSkillBlocks(t, sess.History[0].Content, "/x")
	if ev, ok := fe.first(EventSteerDelivered); !ok || ev.SteerText != "/x" {
		t.Errorf("EventSteerDelivered = %+v (found %v)", ev, ok)
	}
}

func TestAddUserMessage_WithImages(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _, tmp := newImageAgent(t, fe)
	a.Skills, _ = testSkills(t)
	src := filepath.Join(tmp, "shot.png")
	imagetest.WritePNG(t, src, 10, 10)
	text := "/x see " + src

	a.AddUserMessage(sess, UserInput{Text: text})

	blocks := sess.History[len(sess.History)-1].Content
	if len(blocks) != 3 || blocks[2].Kind != common.BlockImage {
		t.Fatalf("blocks = %+v, want skill, text, image", blocks)
	}
	checkSkillBlocks(t, blocks, text)
}

// TestSpawn_ChildGetsSkills checks that a subagent gets the skills list in
// its prompt, the skill tool, and /<skill-name> in a steer.
func TestSpawn_ChildGetsSkills(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		{{Kind: common.EventTextDelta, TextDelta: "first"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
		{{Kind: common.EventTextDelta, TextDelta: "steered"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
	}}
	a := buildSpawnParent(t, client, home)
	set, _ := testSkills(t)
	a.Skills = set
	a.Prompt.Skills = set.ListText()
	a.Tools.Register(tools.SkillTool{Set: set})
	fe := &childSteerRecorder{childSteer: make(chan string, 1)}
	fe.childSteer <- "/x"
	a.Frontend = fe

	if _, isErr, err := a.Spawn(context.Background(), "do thing", "", ""); err != nil || isErr {
		t.Fatalf("Spawn: isErr=%v err=%v", isErr, err)
	}
	reqs := client.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	if !strings.Contains(reqs[0].System, "<name>x</name>") {
		t.Errorf("child system prompt has no skills list:\n%s", reqs[0].System)
	}
	if !slices.ContainsFunc(reqs[0].Tools, func(d common.ToolDef) bool { return d.Name == "skill" }) {
		t.Errorf("child tools %+v have no skill tool", reqs[0].Tools)
	}
	msgs := reqs[1].Messages
	steer := msgs[len(msgs)-1].Content
	checkSkillBlocks(t, steer[len(steer)-2:], "/x")
}

// The chat shows that the skill loaded, as a resumed session does.
func TestAddUserMessage_SkillLoadedNotice(t *testing.T) {
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, &llmtest.Client{}, fe)
	a.Skills, _ = testSkills(t)

	a.AddUserMessage(sess, UserInput{Text: "/x go"})

	if n := countNotice(fe, "Loaded skill: x"); n != 1 {
		t.Errorf("notices = %q, want Loaded skill: x once", fe.notices())
	}
}
