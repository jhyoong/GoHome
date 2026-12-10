package tui

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestUserImagesEvent_AttachesToLastUserEntry(t *testing.T) {
	m := sizedModel(80, 24)
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindUser, Text: "first"})
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindAssistant, Text: "ok"})
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindUser, Text: "second"})
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:   agent.EventUserImages,
		Images: []common.ImageRef{{Source: "/x/a.png", Width: 10, Height: 10}},
	}})
	tl := m.sessions["main"].Timeline
	for i, e := range tl {
		want := 0
		if i == 2 {
			want = 1
		}
		if len(e.Images) != want {
			t.Errorf("entry %d Images = %q, want %d", i, e.Images, want)
		}
	}
	if tl[2].Images[0] != "[image: a.png 10x10]" {
		t.Errorf("label = %q", tl[2].Images[0])
	}
}

func TestSteerDelivered_WithImages(t *testing.T) {
	m := sizedModel(80, 24)
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventSteerDelivered, SteerText: "see this",
		Images: []common.ImageRef{{Source: "/x/b.jpg", Width: 4, Height: 3, OrigWidth: 8, OrigHeight: 6}},
	}})
	tl := m.sessions["main"].Timeline
	last := tl[len(tl)-1]
	if last.Kind != KindUser || len(last.Images) != 1 || last.Images[0] != "[image: b.jpg 4x3] (resized from 8x6)" {
		t.Errorf("last = %+v", last)
	}
}

func TestLoadResumedSession_WarnsAboutMissingImages(t *testing.T) {
	m := sizedModel(80, 24)
	hist := []common.Message{{Role: common.RoleUser, Content: []common.Block{
		{Kind: common.BlockText, Text: "hi"},
		{Kind: common.BlockImage, Images: []common.ImageRef{{Source: "a.png", Path: "/nope/1.png", Width: 1, Height: 1}}},
		{Kind: common.BlockImage, Images: []common.ImageRef{{Source: "b.png", Path: "/nope/2.png", Width: 1, Height: 1}}},
	}}}
	m.LoadResumedSession("p1", hist, nil)
	tl := m.sessions["p1"].Timeline
	last := tl[len(tl)-1]
	want := "Saved images missing from this session (sent as text): /nope/1.png, /nope/2.png"
	if last.Kind != KindNotice || last.Text != want {
		t.Errorf("last = %+v, want notice %q", last, want)
	}
}

func TestUserImagesEvent_ShowsOnAlreadyRenderedEntry(t *testing.T) {
	m := sizedModel(80, 24)
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindUser, Text: "look"})
	if strings.Contains(m.View().Content, "a.png") {
		t.Fatal("label shown before the event")
	}
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:   agent.EventUserImages,
		Images: []common.ImageRef{{Source: "/x/a.png", Width: 10, Height: 10}},
	}})
	if !strings.Contains(m.View().Content, "[image: a.png 10x10]") {
		t.Error("label missing after EventUserImages on a rendered entry")
	}
}

func TestUserImagesEvent_NoUserEntry(t *testing.T) {
	m := sizedModel(80, 24)
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindAssistant, Text: "hi"})
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:   agent.EventUserImages,
		Images: []common.ImageRef{{Source: "/x/a.png", Width: 1, Height: 1}},
	}})
	tl := m.sessions["main"].Timeline
	if len(tl) != 1 || len(tl[0].Images) != 0 {
		t.Errorf("timeline changed: %+v", tl)
	}
}
