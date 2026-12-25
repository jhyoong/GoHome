package tools

import (
	"context"
	"encoding/json"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type Result struct {
	Content string
	IsError bool
	Images  []common.ImageRef
	Skip    common.SkipKind
}

type Tool interface {
	Name() string
	Description() string
	InputSchema() json.RawMessage
	Execute(ctx context.Context, in json.RawMessage) (Result, error)
}
