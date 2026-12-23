package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
)

// ListAll is List for the sessions of all projects, with the most recently
// active first. It also sets Parked. A project folder that cannot be read is
// skipped, like a session file.
func ListAll(home string) ([]Listing, error) {
	root := filepath.Join(home, "sessions")
	projects, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []Listing
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(root, project.Name())
		listings, err := listDirTop(dir, func(string) bool { return true })
		if err != nil {
			slog.Warn("session: skipping unreadable folder", "path", dir, "err", err)
			continue
		}
		all = append(all, listings...)
	}
	for i := range all {
		all[i].setLock()
		all[i].Parked = endedParked(all[i].Path)
	}
	sort.SliceStable(all, func(i, j int) bool {
		return all[i].LastActive.After(all[j].LastActive)
	})
	return all, nil
}

// endedParked reports whether the last line of the session file at path is
// session_end with reason "parked". It reads only the end of the file, so it
// is quick for long sessions. After a kill it can be wrong: only a load says
// whether a call is still open.
func endedParked(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return false
	}
	// Far more than a session_end line. A longer last line is cut here, so it
	// does not decode, and it is no session_end.
	tail := make([]byte, min(info.Size(), 512))
	if _, err := f.ReadAt(tail, info.Size()-int64(len(tail))); err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	tail = bytes.TrimRight(tail, "\r\n")
	var last struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(tail[bytes.LastIndexByte(tail, '\n')+1:], &last) != nil {
		return false
	}
	return last.Type == "session_end" && last.Reason == "parked"
}
