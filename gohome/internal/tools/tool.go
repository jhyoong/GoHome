package tools

import (
	"context"
	"encoding/json"
)

// Result is the return value from a Tool execution.
type Result struct {
	Content string
	IsError bool
}

// Tool is the core interface every tool must implement.
type Tool interface {
	Name() string
	Description() string
	InputSchema() json.RawMessage
	Execute(ctx context.Context, in json.RawMessage) (Result, error)
}
