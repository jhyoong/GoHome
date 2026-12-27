package agent

import (
	"fmt"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

const maxRetryErrLen = 200

func (a *Agent) retryNotice(sessionID string, compacting bool) func(common.RetryInfo) {
	return func(info common.RetryInfo) {
		a.notice(sessionID, retryNoticeText(info))
		msg := ""
		if info.Err != nil {
			msg = info.Err.Error()
		}
		a.emit(sessionID, Event{
			Kind:         EventRetrying,
			RetryAttempt: info.Retry,
			RetryMax:     info.MaxRetries,
			RetryDelay:   info.Delay,
			ErrMessage:   msg,
			RetryCompact: compacting,
		})
	}
}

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
