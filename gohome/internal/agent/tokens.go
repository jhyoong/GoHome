package agent

import (
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

const bytesPerToken = 4

// Measured: 2.5 bytes per token (ADR-013).
func resultTokens(bytes int) int { return bytes * 2 / 5 }

func resultBytes(tokens int) int { return tokens * 5 / 2 }

func messageTokens(msgs ...common.Message) int {
	results := 0
	for _, msg := range msgs {
		for _, b := range msg.Content {
			results += len(b.ResultText)
		}
	}
	return (messageBytes(msgs)-results)/bytesPerToken + resultTokens(results) + imageTokens(msgs)
}

func messageBytes(msgs []common.Message) int {
	n := 0
	for _, msg := range msgs {
		for _, b := range msg.Content {
			n += len(b.Text) + len(b.InputJSON) + len(b.ResultText)
		}
	}
	return n
}

func imageTokens(msgs []common.Message) int {
	n := 0
	for _, msg := range msgs {
		for _, b := range msg.Content {
			for _, ref := range b.Images {
				n += ref.Tokens()
			}
		}
	}
	return n
}

type sizeMark struct {
	sessionID string
	tokens    int
	histLen   int
}

func (a *Agent) markSize(sess *session.Session, usage common.Usage) {
	a.sizeMark = sizeMark{
		sessionID: sess.ID,
		tokens:    usage.Total(),
		histLen:   len(sess.History),
	}
}

func (a *Agent) estimateTokens(sess *session.Session) int {
	m := a.sizeMark
	if m.sessionID == sess.ID && m.histLen > 0 && m.histLen <= len(sess.History) {
		return m.tokens + messageTokens(sess.History[m.histLen:]...)
	}
	return len(a.Prompt.Text())/bytesPerToken + messageTokens(sess.History...)
}
