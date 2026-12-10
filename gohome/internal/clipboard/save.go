package clipboard

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Save writes png in dir and returns its absolute path. The file is named
// after a hash of its bytes, so the same image is saved once; saving it again
// sets the file's time to now.
func Save(dir string, png []byte) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(png)
	path := filepath.Join(abs, hex.EncodeToString(sum[:])[:16]+".png")
	if _, err := os.Stat(path); err == nil {
		// Refresh the time, so Clean keeps the file for 24 hours after this
		// paste. A failure only means it may be removed sooner.
		now := time.Now()
		_ = os.Chtimes(path, now, now)
		return path, nil
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", err
	}
	// Write to a temp file first, so a reader never sees half a file.
	tmp, err := os.CreateTemp(abs, ".tmp-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(png); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

// Clean deletes files in dir that are older than maxAge at time now. It skips
// subfolders. A missing dir is not an error.
func Clean(dir string, maxAge time.Duration, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var firstErr error
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			// The file went away while we ran.
			continue
		}
		if now.Sub(info.ModTime()) <= maxAge {
			continue
		}
		err = os.Remove(filepath.Join(dir, e.Name()))
		if err != nil && !errors.Is(err, fs.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
