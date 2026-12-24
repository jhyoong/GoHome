package tools

import (
	"context"
	"path/filepath"
)

// SessionState tracks file access and the shell folder within a single
// agent session.
type SessionState interface {
	MarkRead(path string)
	HasRead(path string) bool
	// ChangedSinceRead reports whether the file differs (modification time
	// or size) from when it was last marked as read.
	ChangedSinceRead(path string) bool
	// CWD is the folder gohome was launched in (the project folder).
	CWD() string
	// Dir is the current shell folder. It starts at CWD.
	Dir() string
	SetDir(dir string)
	// ImageDir is the folder for this session's image copies.
	ImageDir() string
}

type sessionKey struct{}

// WithSession stores s in ctx under the session key.
func WithSession(ctx context.Context, s SessionState) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

// SessionFrom retrieves the SessionState stored by WithSession.
// Returns nil if no session is present in ctx.
func SessionFrom(ctx context.Context) SessionState {
	s, _ := ctx.Value(sessionKey{}).(SessionState)
	return s
}

// ResolvePath returns path joined to the session's current shell folder when
// path is relative. File tools and the guard use it so both see the same
// file. Without a session, path is returned unchanged.
func ResolvePath(ctx context.Context, path string) string {
	if s := SessionFrom(ctx); s != nil {
		return ResolveIn(s.Dir(), path)
	}
	return path
}

// ResolveIn returns path joined to dir when path is relative. An empty path or
// dir changes nothing. The approval prompt uses it to find the file of a call.
func ResolveIn(dir, path string) string {
	if dir == "" || path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}
