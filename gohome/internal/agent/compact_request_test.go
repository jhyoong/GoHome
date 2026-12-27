package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

func userText(text string) common.Message {
	return common.Message{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

func toolSteps(n int) []common.Message {
	var out []common.Message
	for range n {
		out = append(out,
			common.Message{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t", ToolName: "shell", InputJSON: `{"command":"ls"}`}}},
			common.Message{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: "t", ResultText: strings.Repeat("some output ", 20)}}})
	}
	return out
}

func compactHistory(t *testing.T, hist []common.Message) ([]common.Message, *llmtest.Client, error) {
	t.Helper()
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "the summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}}}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = hist
	err := a.compact(context.Background(), sess, true)
	return sess.History, client, err
}

func blockTexts(msg common.Message) string {
	var out []string
	for _, b := range msg.Content {
		out = append(out, b.Text)
	}
	return strings.Join(out, "\n---\n")
}

func TestCompact_KeepsTheRequestOfTheRun(t *testing.T) {
	hist, client, err := compactHistory(t, append([]common.Message{userText("make notes1.txt, nothing else")}, toolSteps(5)...))
	if err != nil {
		t.Fatal(err)
	}
	if got := blockTexts(hist[0]); !strings.Contains(got, "the summary") || !strings.Contains(got, latestRequestMarker+"make notes1.txt, nothing else") {
		t.Errorf("summary message = %q, want the summary and the request", got)
	}
	if req := blockTexts(client.Requests()[0].Messages[0]); !strings.Contains(req, "newer messages") {
		t.Errorf("the summary request does not say that newer messages follow: %q", req)
	}

	again, _, err := compactHistory(t, append(hist, toolSteps(3)...))
	if err != nil {
		t.Fatal(err)
	}
	if got := blockTexts(again[0]); strings.Count(got, "make notes1.txt, nothing else") != 1 {
		t.Errorf("after a second compaction the summary message = %q, want the request once", got)
	}
}

func TestCompact_RequestOnlyWhenItIsReplaced(t *testing.T) {
	hist := append(chat("first", "reply", "second", strings.Repeat("a long reply ", 30)), userText("third"))
	hist, _, err := compactHistory(t, append(hist, toolSteps(1)...))
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range hist {
		if strings.Contains(blockTexts(msg), latestRequestMarker) {
			t.Errorf("the request is repeated, but it is still in the history: %q", blockTexts(msg))
		}
	}
}

func TestCompact_RequestAloneIsNotCompacted(t *testing.T) {
	_, client, err := compactHistory(t, append([]common.Message{userText("a request with some text")}, toolSteps(2)...))
	if !errors.Is(err, errNothingToCompact) || len(client.Requests()) != 0 {
		t.Errorf("err = %v with %d requests, want nothing to compact", err, len(client.Requests()))
	}
}

func TestCompact_LongRequestIsCut(t *testing.T) {
	long := "START " + strings.Repeat("x\u00e9", maxRequestBytes) + " END"
	hist, _, err := compactHistory(t, append([]common.Message{userText(long)}, toolSteps(5)...))
	if err != nil {
		t.Fatal(err)
	}
	last := hist[0].Content[len(hist[0].Content)-1].Text
	if len(last) > maxRequestBytes+len(latestRequestMarker)+10 || !strings.Contains(last, "START") || !strings.HasSuffix(last, "END") {
		t.Errorf("kept %d bytes, start %.30q", len(last), last)
	}
}

func TestCompact_RequestLeavesOutTheSkillText(t *testing.T) {
	msg := userText("/notes write them")
	msg.Content = append([]common.Block{{Kind: common.BlockText, Text: skills.MarkBlock(skills.UserMarker, "notes", "SKILL TEXT")}}, msg.Content...)
	hist, _, err := compactHistory(t, append([]common.Message{msg}, toolSteps(5)...))
	if err != nil {
		t.Fatal(err)
	}
	if got := blockTexts(hist[0]); strings.Contains(got, "SKILL TEXT") || !strings.Contains(got, "/notes write them") {
		t.Errorf("summary message = %q", got)
	}
}
