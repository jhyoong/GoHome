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

// newFileMode is the mode a new file is created with, before the umask.
const newFileMode = 0o644

// writeFileAtomic writes data to a temp file in the same folder as path, then
// renames it over path, so a crash never leaves a partly written file.
// If path is a symlink, the file it points to is replaced and the link stays.
// An existing file keeps its mode; a new file gets newFileMode (less the umask).
//
// An existing file is written in place instead (writeInPlace) when a rename
// would lose something or cannot work: the file has more than one hard link
// (Unix), the temp file cannot get the file's owner and group (Unix), no temp
// file can be made in the folder, or the rename fails (for example on a
// single-file bind mount). Extended attributes and ACLs are not copied, so a
// file replaced by rename loses them.
func writeFileAtomic(path string, data []byte) error {
	path = resolveLink(path)

	mode := os.FileMode(newFileMode)
	info, err := os.Stat(path)
	existing := err == nil
	if existing {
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
		mode = info.Mode().Perm()
		if hardLinked(info) {
			return writeInPlace(path, data)
		}
	}

	f, tmp, err := createTemp(path, mode)
	if err != nil {
		if existing && errors.Is(err, fs.ErrPermission) {
			return writeInPlace(path, data)
		}
		return err
	}
	if existing {
		// Chown before writeAndSync sets the mode: chown can clear the
		// setuid and setgid bits.
		if matchOwner(f, info) != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return writeInPlace(path, data)
		}
	}

	if err := writeAndSync(f, data, mode, existing); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := renameFile(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if existing {
			return writeInPlace(path, data)
		}
		return err
	}
	return nil
}

// createTemp creates a new temp file with mode next to path and returns it
// open for writing, with its name.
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

// writeInPlace truncates the file at path and writes data to it. The file
// keeps its links, owner, group, mode, extended attributes and ACLs, but a
// crash can leave it partly written.
func writeInPlace(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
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
