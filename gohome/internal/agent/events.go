package agent

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type EventKind string

const (
	EventTokenDelta     EventKind = "token_delta"
	EventToolCallDone   EventKind = "tool_call_done"
	EventToolResult     EventKind = "tool_result"
	EventUsageUpdated   EventKind = "usage_updated"
	EventTurnDone       EventKind = "turn_done"
	EventSessionStarted EventKind = "session_started"
	EventSessionEnded   EventKind = "session_ended"
	EventError          EventKind = "error"
	EventSending        EventKind = "sending"
	EventThinkingDelta  EventKind = "thinking_delta"
	EventThinkingDone   EventKind = "thinking_done"
	EventToolDenied     EventKind = "tool_denied"
	EventRunDone        EventKind = "run_done"
	EventCompacting     EventKind = "compacting"
	EventCompacted      EventKind = "compacted"
	EventNotice         EventKind = "notice"
	EventToolRefused    EventKind = "tool_refused"
	EventToolStarted    EventKind = "tool_started"
	EventRetrying       EventKind = "retrying"
	EventSteerDelivered EventKind = "steer_delivered"
	EventUserImages     EventKind = "user_images"
	EventRewound        EventKind = "rewound"
)

type UserInput struct {
	Text         string
	Images       []imgpkg.Prepared
	Compact      bool
	ResumeParked bool
	Cancel       *atomic.Bool
}

func (in UserInput) Cancelled() bool { return in.Cancel != nil && in.Cancel.Load() }

type ToolResult struct {
	ToolUseID string          `json:"toolUseID"`
	Content   string          `json:"content"`
	IsError   bool            `json:"isError"`
	Duration  time.Duration   `json:"duration,omitempty"`
	Skip      common.SkipKind `json:"skip,omitempty"`
}

type TurnStats struct {
	OutputTokens     int           `json:"outputTokens"`
	InputTokens      int           `json:"inputTokens"`
	CacheReadTokens  int           `json:"cacheReadTokens"`
	CacheWriteTokens int           `json:"cacheWriteTokens"`
	Elapsed          time.Duration `json:"elapsed"`
}

type Event struct {
	Kind            EventKind         `json:"kind"`
	SessionID       string            `json:"sessionID"`
	ParentSessionID string            `json:"parentSessionID,omitempty"`
	TextDelta       string            `json:"textDelta,omitempty"`
	ToolCallID      string            `json:"toolCallID,omitempty"`
	ToolName        string            `json:"toolName,omitempty"`
	InputJSON       string            `json:"inputJSON,omitempty"`
	Dir             string            `json:"dir,omitempty"`
	Result          *ToolResult       `json:"result,omitempty"`
	Usage           *common.Usage     `json:"usage,omitempty"`
	StopReason      string            `json:"stopReason,omitempty"`
	EndReason       string            `json:"endReason,omitempty"`
	Err             error             `json:"-"`
	ErrMessage      string            `json:"errMessage,omitempty"`
	ThinkingDelta   string            `json:"thinkingDelta,omitempty"`
	TurnStats       *TurnStats        `json:"turnStats,omitempty"`
	CompactBefore   int               `json:"compactBefore,omitempty"`
	CompactAfter    int               `json:"compactAfter,omitempty"`
	Notice          string            `json:"notice,omitempty"`
	Summary         string            `json:"summary,omitempty"`
	SteerText       string            `json:"steerText,omitempty"`
	RewoundText     string            `json:"rewoundText,omitempty"`
	RetryAttempt    int               `json:"retryAttempt,omitempty"`
	RetryMax        int               `json:"retryMax,omitempty"`
	RetryDelay      time.Duration     `json:"retryDelay,omitempty"`
	RetryCompact    bool              `json:"retryCompact,omitempty"`
	Images          []common.ImageRef `json:"images,omitempty"`
}

type Frontend interface {
	Emit(sessionID string, ev Event)
	RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error)
	AwaitUserInput(ctx context.Context) (UserInput, error)
	SteerCh() <-chan string
}

type ChildSteerer interface {
	ChildSteerCh() <-chan string
}

func (a *Agent) emit(id string, ev Event) {
	ev.SessionID = id
	a.Frontend.Emit(id, ev)
}

func (a *Agent) save(ev any) {
	if w := a.State.Writer(); w != nil {
		w.Emit(ev)
	}
}

func (a *Agent) saveSynced(ev any) error {
	if w := a.State.Writer(); w != nil {
		return w.EmitSynced(ev)
	}
	return nil
}

func (a *Agent) notice(id, text string) {
	a.emit(id, Event{Kind: EventNotice, Notice: text})
}
