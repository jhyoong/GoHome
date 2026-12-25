package session

import (
	"crypto/sha1"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

func projectSlug(cwd string) string {
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	base := filepath.Base(cwd)
	sum := sha1.Sum([]byte(cwd))
	return fmt.Sprintf("%s-%x", base, sum[:3])
}

func SessionPath(home, cwd, sessionID string, t time.Time) string {
	slug := projectSlug(cwd)
	filename := t.Format("2006-01-02") + "-" + sessionID + ".jsonl"
	return filepath.Join(home, "sessions", slug, filename)
}

func ImageDirFor(sessionPath string) string {
	return strings.TrimSuffix(sessionPath, ".jsonl") + "-images"
}

func IDOf(path string) string {
	id, _ := fileSessionID(filepath.Base(path))
	return id
}
