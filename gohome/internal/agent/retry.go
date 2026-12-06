package agent

import (
	"fmt"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// maxRetryErrLen caps the error text shown in a retry notice.
const maxRetryErrLen = 200

// retryNotice returns a callback that tells the frontend about each retry of
// an LLM request in session sessionID.
func (a *Agent) retryNotice(sessionID string) func(common.RetryInfo) {
	return func(info common.RetryInfo) {
		a.Frontend.Emit(sessionID, Event{
			Kind:      EventNotice,
			SessionID: sessionID,
			Notice:    retryNoticeText(info),
		})
		msg := ""
		if info.Err != nil {
			msg = info.Err.Error()
		}
		a.Frontend.Emit(sessionID, Event{
			Kind:         EventRetrying,
			SessionID:    sessionID,
			RetryAttempt: info.Retry,
			RetryMax:     info.MaxRetries,
			RetryDelay:   info.Delay,
			ErrMessage:   msg,
		})
	}
}

// retryNoticeText formats a retry as one line, for example
// "Retry 2/3 in 1s: connection refused" or "Retry 7 in 30s: http 503: ...".
func retryNoticeText(info common.RetryInfo) string {
	n := fmt.Sprint(info.Retry)
	if info.MaxRetries >= 0 {
		n = fmt.Sprintf("%d/%d", info.Retry, info.MaxRetries)
	}
	msg := "unknown error"
	if info.Err != nil {
		msg = strings.Join(strings.Fields(info.Err.Error()), " ")
	}
	if r := []rune(msg); len(r) > maxRetryErrLen {
		msg = string(r[:maxRetryErrLen]) + "..."
	}
	return fmt.Sprintf("Retry %s in %s: %s", n, info.Delay.Round(100*time.Millisecond), msg)
}
