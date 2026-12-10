package tools

import (
	"context"
	"encoding/json"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// Result is the return value from a Tool execution. Images holds image copies
// the result carries (such as a read of an image file).
type Result struct {
	Content string
	IsError bool
	Images  []common.ImageRef
}

// Tool is the core interface every tool must implement.
type Tool interface {
	Name() string
	Description() string
	InputSchema() json.RawMessage
	Execute(ctx context.Context, in json.RawMessage) (Result, error)
}
