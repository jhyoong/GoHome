package tools

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"time"
)

// newFileMode is the mode a new file is created with, before the umask.
const newFileMode = 0o644

// writeFileAtomic writes data to a temp file in the same folder as path, then
// renames it over path, so a crash never leaves a partly written file.
// If path is a symlink, the file it points to is replaced and the link stays.
// An existing file keeps its mode; a new file gets newFileMode (less the umask).
func writeFileAtomic(path string, data []byte) error {
	path = resolveLink(path)

	mode := os.FileMode(newFileMode)
	existing := false
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		// Replacing by rename would skip the permission check that writing
		// in place does, so check it by opening the file for writing.
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_ = f.Close()
		mode, existing = info.Mode().Perm(), true
	}

	dir, base := filepath.Split(path)
	var f *os.File
	var tmp string
	for range 10 {
		tmp = fmt.Sprintf("%s.%s.%x.tmp", dir, base, rand.Uint64())
		var err error
		f, err = os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			return err
		}
		f = nil
	}
	if f == nil {
		return fmt.Errorf("cannot create a temp file next to %s", path)
	}

	err := writeAndSync(f, data, mode, existing)
	if err == nil {
		err = renameFile(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// renameRetryBudget is the longest total wait of renameWithRetry.
const renameRetryBudget = 500 * time.Millisecond

// renameWithRetry calls rename. While it fails with an error that transient
// accepts, it waits (10 ms, doubling) and tries again, for at most
// renameRetryBudget in total. It returns the last error.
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

// writeAndSync writes data to f, sets its mode when it replaces an existing
// file (the umask must not narrow that mode), flushes it to disk and closes it.
func writeAndSync(f *os.File, data []byte, mode os.FileMode, setMode bool) error {
	_, err := f.Write(data)
	if err == nil && setMode {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// resolveLink follows symlinks in path so the file a link points to is the
// one replaced. A link whose target does not exist is followed one step at a
// time, so the target gets created and the link stays.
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
