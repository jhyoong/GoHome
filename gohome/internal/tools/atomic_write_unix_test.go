//go:build unix

package tools

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWriteFileAtomic_KeepsHardLinks(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	if err := os.WriteFile(a, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Skipf("hard links not supported here: %v", err)
	}
	if err := WriteFileAtomic(a, []byte("new"), newFileMode); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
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

	if err := WriteFileAtomic(path, []byte("new"), newFileMode); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("file = %q, want \"new\"", got)
	}
	if err := WriteFileAtomic(filepath.Join(dir, "g.txt"), []byte("x"), newFileMode); err == nil {
		t.Error("new file in a read-only folder: got nil error")
	}
}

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
	if err := WriteFileAtomic(path, []byte("new"), newFileMode); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	info, _ = os.Stat(path)
	if got := int(info.Sys().(*syscall.Stat_t).Gid); got != other {
		t.Errorf("group = %d, want %d", got, other)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("file = %q, want \"new\"", got)
	}
}

func TestWriteFileAtomic_KeepsSpecialModeBits(t *testing.T) {
	const want = os.ModeSetuid | os.ModeSetgid | os.ModeSticky | 0o755
	for _, linked := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "f")
		if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if linked {
			if err := os.Link(path, path+"2"); err != nil {
				t.Skipf("hard links not supported here: %v", err)
			}
		}
		if err := os.Chmod(path, want); err != nil {
			t.Skipf("cannot set the bits here: %v", err)
		}
		if info, _ := os.Stat(path); info.Mode() != want {
			t.Skipf("the system dropped bits: %v", info.Mode())
		}
		if err := WriteFileAtomic(path, []byte("new"), newFileMode); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(path); info.Mode() != want {
			t.Errorf("hard link %v: mode = %v, want %v", linked, info.Mode(), want)
		}
	}
}
