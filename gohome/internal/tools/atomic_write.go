package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"time"
)

const (
	newFileMode  = 0o644
	keptModeBits = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
)

func WriteFileAtomic(path string, data []byte, newMode os.FileMode) error {
	path = resolveLink(path)

	mode := newMode
	info, err := os.Stat(path)
	existing := err == nil
	if existing {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_ = f.Close()
		mode = info.Mode() & keptModeBits
		if hardLinked(info) {
			return writeInPlace(path, data, mode)
		}
	}

	f, tmp, err := createTemp(path, mode.Perm())
	if err != nil {
		if existing && errors.Is(err, fs.ErrPermission) {
			return writeInPlace(path, data, mode)
		}
		return err
	}
	if existing {
		if matchOwner(f, info) != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return writeInPlace(path, data, mode)
		}
	}

	if err := writeAndSync(f, data, mode, existing); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := renameFile(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if existing {
			return writeInPlace(path, data, mode)
		}
		return err
	}
	return nil
}

func createTemp(path string, mode os.FileMode) (*os.File, string, error) {
	dir, base := filepath.Split(path)
	for range 10 {
		tmp := fmt.Sprintf("%s.%s.%x.tmp", dir, base, rand.Uint64())
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err == nil {
			return f, tmp, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
	return nil, "", fmt.Errorf("cannot create a temp file next to %s", path)
}

func writeInPlace(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil && mode != mode.Perm() {
		_ = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

const renameRetryBudget = 500 * time.Millisecond

func renameWithRetry(oldPath, newPath string, rename func(oldPath, newPath string) error,
	transient func(error) bool, sleep func(time.Duration)) error {
	wait, left := 10*time.Millisecond, renameRetryBudget
	for {
		err := rename(oldPath, newPath)
		if err == nil || !transient(err) || left <= 0 {
			return err
		}
		wait = min(wait, left)
		sleep(wait)
		left -= wait
		wait *= 2
	}
}

func writeAndSync(f *os.File, data []byte, mode os.FileMode, setMode bool) error {
	_, err := f.Write(data)
	if err == nil && setMode {
		err = restoreMode(f, mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func restoreMode(f *os.File, mode os.FileMode) error {
	err := f.Chmod(mode)
	if err != nil && mode != mode.Perm() {
		return f.Chmod(mode.Perm())
	}
	return err
}

func resolveLink(path string) string {
	for range 40 {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			return path
		}
		target, err := os.Readlink(path)
		if err != nil {
			return path
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return path
}
