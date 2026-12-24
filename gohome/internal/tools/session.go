package tools

import (
	"context"
	"path/filepath"
)

type SessionState interface {
	MarkRead(path string)
	HasRead(path string) bool
	ChangedSinceRead(path string) bool
	CWD() string
	Dir() string
	SetDir(dir string)
	ImageDir() string
}

type sessionKey struct{}

func WithSession(ctx context.Context, s SessionState) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

func SessionFrom(ctx context.Context) SessionState {
	s, _ := ctx.Value(sessionKey{}).(SessionState)
	return s
}

func ResolvePath(ctx context.Context, path string) string {
	if s := SessionFrom(ctx); s != nil {
		return ResolveIn(s.Dir(), path)
	}
	return path
}

func ResolveIn(dir, path string) string {
	if dir == "" || path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}
