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
	fe := &fakeRecorder{}
	a, sess, w := newTestAgent(t, &llmtest.Client{}, fe)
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
	if n := countNotice(fe, "Loaded skill: x"); n != 1 {
		t.Errorf("notices = %q, want Loaded skill: x once", fe.notices())
	}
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

func TestSpawn_ChildGetsSkills(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		finalTurn("first"),
		finalTurn("steered"),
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

func TestRun_SkillTextIsNotRepeated(t *testing.T) {
	set, dir := testSkills(t)
	full, err := set.Load("x")
	if err != nil {
		t.Fatal(err)
	}
	marked := func(marker, text string) []common.Message {
		return []common.Message{textMsg(common.RoleUser, skills.MarkBlock(marker, "x", text))}
	}
	note := tools.SkillAlreadyLoaded("x")
	for name, c := range map[string]struct {
		history []common.Message
		edit    bool
		want    string
	}{
		"not loaded":                {chat("hi", "ok", "go"), false, full},
		"loaded by the user":        {marked(skills.UserMarker, full), false, note},
		"loaded by the model":       {slices.Concat(chat("hi"), skillLoad("s0", "x", full, false)), false, note},
		"re-attached whole":         {marked(skills.ReattachMarker, full), false, note},
		"re-attached and cut":       {marked(skills.ReattachMarker, full[:10]+reattachCutNote), false, full},
		"only the note is left":     {slices.Concat(chat("hi"), skillLoad("s0", "x", note, false)), false, full},
		"changed since it was read": {marked(skills.UserMarker, full), true, strings.Replace(full, "Do x.", "Do y.", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			body := "---\ndescription: d\n---\nDo x.\n"
			if c.edit {
				body = strings.Replace(body, "Do x.", "Do y.", 1)
			}
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			client := &llmtest.Client{Turns: [][]common.StreamEvent{toolUseTurn("s1", "skill", `{"name":"x"}`), finalTurn("done")}}
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), tools.SkillTool{Set: set})
			sess.History = c.history
			mustRun(t, a, sess)
			if got := toolResultText(sess.History, "s1"); got != c.want {
				t.Errorf("result = %q, want %q", got, c.want)
			}
		})
	}
}

func TestRun_SkillCalledTwiceInOneReply(t *testing.T) {
	set, _ := testSkills(t)
	full, err := set.Load("x")
	if err != nil {
		t.Fatal(err)
	}
	reply := slices.Concat(toolUseTurn("s1", "skill", `{"name":"x"}`)[:1], toolUseTurn("s2", "skill", `{"name":"x"}`))
	client := &llmtest.Client{Turns: [][]common.StreamEvent{reply, finalTurn("done")}}
	a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), tools.SkillTool{Set: set})
	sess.History = chat("hi", "ok", "go")
	mustRun(t, a, sess)
	if got := toolResultText(sess.History, "s1"); got != full {
		t.Errorf("first result = %q, want the full text", got)
	}
	if got, want := toolResultText(sess.History, "s2"), tools.SkillAlreadyLoaded("x"); got != want {
		t.Errorf("second result = %q, want %q", got, want)
	}
}

func TestReattach_IgnoresTheAlreadyLoadedNote(t *testing.T) {
	note := tools.SkillAlreadyLoaded("x")
	old := slices.Concat(chat("hi"), skillLoad("s0", "x", "full text", false), skillLoad("s1", "x", note, false))
	kept := skillLoad("s2", "x", note, false)
	blocks := reattachBlocks(old, kept)
	if len(blocks) != 1 || !strings.HasSuffix(blocks[0].Text, "full text") {
		t.Errorf("blocks = %+v, want the full text once", blocks)
	}
}
