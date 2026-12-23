package session

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// Event variant structs — each maps to a JSONL event type.

type SessionStart struct {
	ID          string    `json:"id"`
	ParentID    string    `json:"parentId"`
	CWD         string    `json:"cwd"`
	Model       string    `json:"model"`
	ModelConfig string    `json:"modelConfig"`
	Depth       int       `json:"depth"`
	StartedAt   time.Time `json:"startedAt"`

	// ParentToolUseID is the parent's subagent tool_use ID (children only).
	ParentToolUseID string `json:"parentToolUseId,omitempty"`

	// SystemPrompt is the identity override of a child session, so a resume
	// can reuse it. It replaces only the identity section. Empty when the
	// parent identity is used.
	SystemPrompt string `json:"systemPrompt,omitempty"`
}

// SubagentResumed is written to a child's file each time a later subagent
// call resumes it. ParentToolUseID is that call's tool_use ID.
type SubagentResumed struct {
	ParentToolUseID string `json:"parentToolUseId"`
}

// ModelChange records that the session continues with another model, for
// example after a resume with a different model config. It overrides the
// model in SessionStart when the session is loaded.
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
	ToolUseID string `json:"toolUseId"`
	Content   string `json:"content"`
	IsError   bool   `json:"isError"`
	// Dir is the shell folder after the call, set when it is not the
	// project folder. Load restores the folder from the last result.
	Dir string `json:"dir,omitempty"`
	// Images are the image copies the result carries (a read of an image).
	Images []common.ImageRef `json:"images,omitempty"`
}

type Approval struct {
	ToolUseID    string `json:"toolUseId"`
	Outcome      string `json:"outcome"`
	SavedPattern string `json:"savedPattern,omitempty"`
	SteerMessage string `json:"steerMessage,omitempty"`
}

// Parked records that a run stopped at a tool call that waits for the
// user's approval. ChildID is set when the call is a subagent call whose
// child parked.
type Parked struct {
	ToolUseID string `json:"toolUseId"`
	ChildID   string `json:"childId,omitempty"`
}

type SubagentSpawn struct {
	ChildID string `json:"childId"`
	Task    string `json:"task"`
	// Resumed marks a spawn that resumes an existing child.
	Resumed bool `json:"resumed,omitempty"`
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

const CompactSummaryPrefix = "[Auto-compact summary]\n\n"

type Compaction struct {
	BeforeTokens int              `json:"beforeTokens"`
	AfterTokens  int              `json:"afterTokens"`
	Summary      string           `json:"summary"`
	History      []common.Message `json:"history,omitempty"`
}

// EncodeEvent serialises ev as a flat single-line JSON object with "type" and "ts" fields.
// Returns an error for unknown event types.
func EncodeEvent(ev any) ([]byte, error) {
	var typeName string
	switch ev.(type) {
	case SessionStart:
		typeName = "session_start"
	case ModelChange:
		typeName = "model_change"
	case UserMessage:
		typeName = "user_message"
	case AssistantMessage:
		typeName = "assistant_message"
	case ToolResult:
		typeName = "tool_result"
	case Approval:
		typeName = "approval"
	case Parked:
		typeName = "parked"
	case SubagentResumed:
		typeName = "subagent_resumed"
	case SubagentSpawn:
		typeName = "subagent_spawn"
	case SubagentDone:
		typeName = "subagent_done"
	case SessionEnd:
		typeName = "session_end"
	case Compaction:
		typeName = "compaction"
	case Warning:
		typeName = "warning"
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
