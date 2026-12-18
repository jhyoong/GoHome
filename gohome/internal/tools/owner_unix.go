//go:build unix

package tools

import (
	"os"
	"syscall"
)

// hardLinked reports whether the file described by info has more than one
// hard link. Replacing it by rename would split the links.
func hardLinked(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1
}

// matchOwner gives the new file f the owner and group of the file described
// by info, if they differ. It fails when the process may not set them: only
// root can give a file to another user, and a user can only pick a group
// they are in.
func matchOwner(f *os.File, info os.FileInfo) error {
	want, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	got, err := f.Stat()
	if err != nil {
		return err
	}
	have, ok := got.Sys().(*syscall.Stat_t)
	if !ok || (have.Uid == want.Uid && have.Gid == want.Gid) {
		return nil
	}
	return f.Chown(int(want.Uid), int(want.Gid))
}
