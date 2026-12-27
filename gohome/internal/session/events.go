package session

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

const (
	eventSessionStart     = "session_start"
	eventModelChange      = "model_change"
	eventUserMessage      = "user_message"
	eventAssistantMessage = "assistant_message"
	eventToolResult       = "tool_result"
	eventApproval         = "approval"
	eventParked           = "parked"
	eventSubagentResumed  = "subagent_resumed"
	eventSubagentSpawn    = "subagent_spawn"
	eventSubagentDone     = "subagent_done"
	eventSessionEnd       = "session_end"
	eventCompaction       = "compaction"
	eventWarning          = "warning"
)

const (
	EndDone           = "done"
	EndParked         = "parked"
	EndCancelled      = "cancelled"
	EndStopped        = "stopped"
	EndError          = "error"
	EndExit           = "exit"
	EndPromptDone     = "prompt_done"
	EndUserQuit       = "user_quit"
	EndBackgroundDone = "background_done"
	EndSwitch         = "switch"
)

type SessionStart struct {
	ID          string    `json:"id"`
	ParentID    string    `json:"parentId"`
	CWD         string    `json:"cwd"`
	Model       string    `json:"model"`
	ModelConfig string    `json:"modelConfig"`
	Depth       int       `json:"depth"`
	StartedAt   time.Time `json:"startedAt"`

	ParentToolUseID string `json:"parentToolUseId,omitempty"`

	SystemPrompt string `json:"systemPrompt,omitempty"`
}

type SubagentResumed struct {
	ParentToolUseID string `json:"parentToolUseId"`
}

type ModelChange struct {
	Model       string `json:"model"`
	ModelConfig string `json:"modelConfig"`
}

type UserMessage struct {
	Content []common.Block `json:"content"`
}

type AssistantMessage struct {
	Content    []common.Block `json:"content"`
	StopReason string         `json:"stopReason"`
	Usage      *common.Usage  `json:"usage,omitempty"`
}

type ToolResult struct {
	ToolUseID string            `json:"toolUseId"`
	Content   string            `json:"content"`
	IsError   bool              `json:"isError"`
	Dir       string            `json:"dir,omitempty"`
	Images    []common.ImageRef `json:"images,omitempty"`
	Skip      common.SkipKind   `json:"skip,omitempty"`
}

type Approval struct {
	ToolUseID    string `json:"toolUseId"`
	Outcome      string `json:"outcome"`
	SavedPattern string `json:"savedPattern,omitempty"`
	SteerMessage string `json:"steerMessage,omitempty"`
}

type Parked struct {
	ToolUseID string `json:"toolUseId"`
	ChildID   string `json:"childId,omitempty"`
}

type SubagentSpawn struct {
	ChildID string `json:"childId"`
	Task    string `json:"task"`
	Resumed bool   `json:"resumed,omitempty"`
}

type SubagentDone struct {
	ChildID string `json:"childId"`
	IsError bool   `json:"isError"`
}

type SessionEnd struct {
	Reason string `json:"reason"`
}

type Warning struct {
	Message string `json:"message"`
}

const CompactSummaryPrefix = "[Auto-compact summary]\n" +
	"Earlier messages of this conversation, shortened to save space. This is not a new request: go on from the latest messages below.\n\n"

type Compaction struct {
	BeforeTokens int              `json:"beforeTokens"`
	AfterTokens  int              `json:"afterTokens"`
	Summary      string           `json:"summary"`
	History      []common.Message `json:"history,omitempty"`
}

func EncodeEvent(ev any) ([]byte, error) {
	var typeName string
	switch ev.(type) {
	case SessionStart:
		typeName = eventSessionStart
	case ModelChange:
		typeName = eventModelChange
	case UserMessage:
		typeName = eventUserMessage
	case AssistantMessage:
		typeName = eventAssistantMessage
	case ToolResult:
		typeName = eventToolResult
	case Approval:
		typeName = eventApproval
	case Parked:
		typeName = eventParked
	case SubagentResumed:
		typeName = eventSubagentResumed
	case SubagentSpawn:
		typeName = eventSubagentSpawn
	case SubagentDone:
		typeName = eventSubagentDone
	case SessionEnd:
		typeName = eventSessionEnd
	case Compaction:
		typeName = eventCompaction
	case Warning:
		typeName = eventWarning
	default:
		return nil, fmt.Errorf("session: unknown event type %T", ev)
	}

	raw, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("session: marshal event: %w", err)
	}

	ts := time.Now().UTC().Format(time.RFC3339)
	header := fmt.Sprintf(`{"type":%q,"ts":%q`, typeName, ts)
	if len(raw) > 2 {
		return append([]byte(header+","), raw[1:]...), nil
	}
	return []byte(header + "}"), nil
}
