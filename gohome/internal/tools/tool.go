package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type Result struct {
	Content string
	IsError bool
	Images  []common.ImageRef
	Skip    common.SkipKind
}

func failf(format string, a ...any) (Result, error) {
	return Result{IsError: true, Content: fmt.Sprintf(format, a...)}, nil
}

type Tool interface {
	Name() string
	Description() string
	InputSchema() json.RawMessage
	Execute(ctx context.Context, in json.RawMessage) (Result, error)
}
