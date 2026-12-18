//go:build unix

package tools

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestWriteFileAtomic_KeepsHardLinks checks that a file with a second hard
// link is written in place, so both names still show the same file.
func TestWriteFileAtomic_KeepsHardLinks(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	if err := os.WriteFile(a, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Skipf("hard links not supported here: %v", err)
	}
	if err := writeFileAtomic(a, []byte("new")); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}
	got, err := os.ReadFile(b)
	if err != nil || string(got) != "new" {
		t.Errorf("other link reads %q, %v; want \"new\"", got, err)
	}
	ia, _ := os.Stat(a)
	ib, _ := os.Stat(b)
	if !os.SameFile(ia, ib) {
		t.Error("the two names no longer point to the same file")
	}
}

// TestWriteFileAtomic_FolderNotWritable checks that a writable file in a
// folder that is not writable is written in place, since no temp file can be
// made next to it.
func TestWriteFileAtomic_FolderNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to any folder")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if err := writeFileAtomic(path, []byte("new")); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("file = %q, want \"new\"", got)
	}
	// A new file still needs a writable folder.
	if err := writeFileAtomic(filepath.Join(dir, "g.txt"), []byte("x")); err == nil {
		t.Error("new file in a read-only folder: got nil error")
	}
}

// TestWriteFileAtomic_KeepsGroup checks that a file whose group differs from
// the one a new file gets keeps its group when it is replaced.
func TestWriteFileAtomic_KeepsGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	orig := int(info.Sys().(*syscall.Stat_t).Gid)
	groups, _ := os.Getgroups()
	other := -1
	for _, g := range groups {
		if g != orig && os.Chown(path, -1, g) == nil {
			other = g
			break
		}
	}
	if other < 0 {
		t.Skip("no second group to give the file")
	}
	if err := writeFileAtomic(path, []byte("new")); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}
	info, _ = os.Stat(path)
	if got := int(info.Sys().(*syscall.Stat_t).Gid); got != other {
		t.Errorf("group = %d, want %d", got, other)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("file = %q, want \"new\"", got)
	}
}
