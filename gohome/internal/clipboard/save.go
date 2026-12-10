package clipboard

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	gimage "github.com/jhyoong/GoHome/gohome/internal/image"
)

// Save writes png in dir and returns its absolute path. The file is named
// after a hash of its bytes, so the same image is saved once; saving it again
// sets the file's time to now.
func Save(dir string, png []byte) (string, error) {
	path, existed, err := gimage.SaveByHash(dir, png, ".png")
	if err != nil {
		return "", err
	}
	if existed {
		// Refresh the time, so Clean keeps the file for 24 hours after this
		// paste. A failure only means it may be removed sooner.
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
	return filepath.Abs(path)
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
