package tools

import "context"

type toolUseIDKey struct{}

// WithToolUseID stores the ID of the tool_use block being executed in ctx.
func WithToolUseID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, toolUseIDKey{}, id)
}

// ToolUseIDFrom retrieves the ID stored by WithToolUseID.
// Returns an empty string if no ID is present in ctx.
func ToolUseIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(toolUseIDKey{}).(string)
	return id
}

type sessionIDKey struct{}

// WithSessionID stores the ID of the session that runs the tool in ctx.
func WithSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionIDKey{}, id)
}

// SessionIDFrom retrieves the ID stored by WithSessionID.
// Returns an empty string if no ID is present in ctx.
func SessionIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(sessionIDKey{}).(string)
	return id
}
