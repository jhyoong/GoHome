package clipboard

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	gimage "github.com/jhyoong/GoHome/gohome/internal/image"
)

func Save(dir string, png []byte) (string, error) {
	if err := gimage.CheckSize(int64(len(png))); err != nil {
		return "", err
	}
	path, existed, err := gimage.SaveByHash(dir, png, ".png")
	if err != nil {
		return "", err
	}
	if existed {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
	return filepath.Abs(path)
}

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
