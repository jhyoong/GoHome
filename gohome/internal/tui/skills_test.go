package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

func TestSlashSkills_NotConfigured(t *testing.T) {
	m := New(nil, "")
	m.handleSlashCommand("/skills")
	if m.activeModal != nil || m.statusMsg != "/skills: not configured" {
		t.Errorf("activeModal %T, statusMsg %q", m.activeModal, m.statusMsg)
	}
}

func TestSlashSkills_Overlay(t *testing.T) {
	m := New(nil, "")
	m.SetSlashCallbacks(SlashCallbacks{Skills: func() string { return "x  project  /p/x/SKILL.md  listed" }})
	if !isSlashCommand("/skills") {
		t.Fatal("/skills is not a slash command")
	}
	m.handleSlashCommand("/skills")
	ho, ok := m.activeModal.(*HelpOverlay)
	if !ok {
		t.Fatalf("activeModal = %T, want *HelpOverlay", m.activeModal)
	}
	ho.SetMaxH(40)
	if joined := strings.Join(ho.Render(80), "\n"); !strings.Contains(joined, "x  project  /p/x/SKILL.md  listed") {
		t.Errorf("overlay text:\n%s", joined)
	}
}

func TestSlashComplete_SkillNames(t *testing.T) {
	if got := slashComplete("/re", []string{"release-notes"}); !slices.Equal(got, []string{"/resume", "/release-notes"}) {
		t.Errorf("slashComplete = %v", got)
	}
	if got := slashComplete("/sk", []string{"skim"}); !slices.Equal(got, []string{"/skills", "/skim"}) {
		t.Errorf("slashComplete = %v", got)
	}
}

func TestSlashComplete_BuiltinNameNotDuplicated(t *testing.T) {
	if got := slashComplete("/mod", []string{"model"}); !slices.Equal(got, []string{"/model"}) {
		t.Errorf("slashComplete = %v", got)
	}
}

func TestCompleteSlash_SkillName(t *testing.T) {
	m := New(nil, "")
	m.SetSkillNames([]string{"release-notes"})
	m.editor.SetValue("/rel")
	if !m.completeSlash() || m.editor.Value() != "/release-notes " {
		t.Errorf("editor = %q", m.editor.Value())
	}
}

func TestIsBuiltinCommand(t *testing.T) {
	if !IsBuiltinCommand("/model") || !IsBuiltinCommand("/skills") || IsBuiltinCommand("/release-notes") || IsBuiltinCommand("model") {
		t.Error("IsBuiltinCommand gave a wrong answer")
	}
}

func TestHistoryToTimeline_SkillBlock(t *testing.T) {
	msgs := []common.Message{{Role: common.RoleUser, Content: []common.Block{
		{Kind: common.BlockText, Text: skills.MarkBlock(skills.UserMarker, "x", "<skill name=\"x\">secret body</skill>")},
		{Kind: common.BlockText, Text: "/x fix"},
	}}}
	entries := historyToTimeline(msgs)
	if len(entries) != 2 || entries[0].Kind != KindUser || entries[0].Text != "/x fix" ||
		entries[1].Kind != KindNotice || entries[1].Text != "Loaded skill: x" {
		t.Errorf("entries = %+v", entries)
	}
}

func TestHistoryToTimeline_ReattachBlock(t *testing.T) {
	msgs := []common.Message{{Role: common.RoleUser, Content: []common.Block{
		{Kind: common.BlockText, Text: session.CompactSummaryPrefix + "the summary"},
		{Kind: common.BlockText, Text: skills.MarkBlock(skills.ReattachMarker, "x", "secret body")},
	}}}
	entries := historyToTimeline(msgs)
	if len(entries) != 2 || entries[0].Kind != KindUser || strings.Contains(entries[0].Text, "secret body") ||
		!strings.Contains(entries[0].Text, "the summary") ||
		entries[1].Kind != KindNotice || entries[1].Text != "Skill re-attached: x" {
		t.Errorf("entries = %+v", entries)
	}
}
