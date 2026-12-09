package session

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// One history with every form of thinking block: only the block with no text
// and no signature is warned about, once, with its position.
func TestValidateHistory(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	msgs := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hello"}}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: "reasoning here", Signature: "sig123"},
			{Kind: common.BlockThinking, Text: "openai reasoning"}, // no signature on the openai wire
			{Kind: common.BlockThinking, Signature: "sig-omitted"},
			{Kind: common.BlockRedactedThinking, Data: "opaque=="},
			{Kind: common.BlockText, Text: "answer"},
		}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockThinking, Text: "valid thinking"},
			{Kind: common.BlockThinking, Text: ""},
			{Kind: common.BlockText, Text: "more text"},
		}},
	}

	validateHistory(logger, "sess-1", msgs)

	out := buf.String()
	if n := strings.Count(out, "empty thinking block"); n != 1 {
		t.Fatalf("got %d empty thinking block warnings, want 1:\n%s", n, out)
	}
	for _, want := range []string{"session=sess-1", "message=2", "block=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("warning %q does not contain %q", out, want)
		}
	}
}
