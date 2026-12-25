package tools

import "context"

type sudoPasswordKey struct{}

func WithSudoPassword(ctx context.Context, password string) context.Context {
	return context.WithValue(ctx, sudoPasswordKey{}, password)
}

func SudoPasswordFrom(ctx context.Context) string {
	s, _ := ctx.Value(sudoPasswordKey{}).(string)
	return s
}
