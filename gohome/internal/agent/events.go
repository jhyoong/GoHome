package agent

import (
	"context"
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
	EventSessionSwapped EventKind = "session_swapped"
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
	// EventToolStarted is sent after the guard allows a call, right before the
	// tool runs. It carries ToolCallID, ToolName and InputJSON.
	EventToolStarted EventKind = "tool_started"
	// EventRetrying is sent for each retry of an LLM request. RetryAttempt,
	// RetryMax and RetryDelay mirror common.RetryInfo (RetryMax < 0 means no
	// limit); ErrMessage holds the reason.
	EventRetrying EventKind = "retrying"
	// EventSteerDelivered is sent when a message the user typed during a run
	// is added to the history. SteerText holds the message and Images the
	// images attached to it.
	EventSteerDelivered EventKind = "steer_delivered"
	// EventUserImages is sent after a user message with images is added to
	// the history. Images holds the attached images.
	EventUserImages EventKind = "user_images"
	// EventRewound is sent when a cancelled run is removed from the history
	// and the session file (see cutRun). RewoundText holds the text of the
	// removed user message.
	EventRewound EventKind = "rewound"
)

// UserInput is one message from the user. Images holds images given
// explicitly (headless), already prepared, so they are saved without a second
// decode; the TUI leaves it empty, and image paths named in Text are found by
// the agent. Compact asks for a compaction instead of a message (the TUI's
// /compact), and ResumeParked to carry on from the parked call of the session
// (Agent.ResumeParked); Text and Images are then empty.
type UserInput struct {
	Text         string
	Images       []imgpkg.Prepared
	Compact      bool
	ResumeParked bool
}

type ToolResult struct {
	ToolUseID string        `json:"toolUseID"`
	Content   string        `json:"content"`
	IsError   bool          `json:"isError"`
	Duration  time.Duration `json:"duration,omitempty"`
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
	Images          []common.ImageRef `json:"images,omitempty"`
}

type Frontend interface {
	// Emit sends ev as an event of session sessionID. It sets ev.SessionID
	// to sessionID, so callers may leave it unset.
	Emit(sessionID string, ev Event)
	RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error)
	AwaitUserInput(ctx context.Context) (UserInput, error)
	SteerCh() <-chan string
}

// ChildSteerer is an optional Frontend extension for steering a running
// subagent. Subagents run one at a time, so one channel is enough: Spawn
// gives it to the child agent as its steer channel.
type ChildSteerer interface {
	ChildSteerCh() <-chan string
}

// emit sends ev to the frontend as an event of session id.
func (a *Agent) emit(id string, ev Event) {
	ev.SessionID = id
	a.Frontend.Emit(id, ev)
}

// save writes ev to the current session file, if there is one.
func (a *Agent) save(ev any) {
	if w := a.State.Writer(); w != nil {
		w.Emit(ev)
	}
}

// notice shows text to the user as a notice in session id.
func (a *Agent) notice(id, text string) {
	a.emit(id, Event{Kind: EventNotice, Notice: text})
}
