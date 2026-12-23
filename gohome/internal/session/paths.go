package session

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// projectSlug returns a stable, filesystem-safe identifier for cwd.
// Format: <basename>-<first 6 hex chars of sha1(cwd)>
// Symlinks in cwd are resolved first, so a link and its target share a
// slug. If resolving fails, cwd is used as given.
func projectSlug(cwd string) string {
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	base := filepath.Base(cwd)
	sum := sha1.Sum([]byte(cwd))
	return fmt.Sprintf("%s-%x", base, sum[:3]) // 3 bytes = 6 hex chars
}

// SessionPath returns the canonical on-disk path for a session JSONL file.
// Format: <home>/sessions/<slug>/<date>-<sessionID>.jsonl
func SessionPath(home, cwd, sessionID string, t time.Time) string {
	slug := projectSlug(cwd)
	filename := t.Format("2006-01-02") + "-" + sessionID + ".jsonl"
	return filepath.Join(home, "sessions", slug, filename)
}

// ImageDirFor returns the folder that holds the image copies of the session
// file at sessionPath: <dir>/<name>-images for <dir>/<name>.jsonl.
func ImageDirFor(sessionPath string) string {
	return strings.TrimSuffix(sessionPath, ".jsonl") + "-images"
}

// IDOf returns the session ID in the name of the session file at path (see
// SessionPath), or "" for another name.
func IDOf(path string) string {
	id, _ := fileSessionID(filepath.Base(path))
	return id
}
