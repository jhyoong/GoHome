package clipboard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
)

func TestSaveNamesByHash(t *testing.T) {
	dir := t.TempDir()
	data := imagetest.PNG(t, 2, 2)
	got, err := Save(dir, data)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	want := filepath.Join(dir, hex.EncodeToString(sum[:])[:16]+".png")
	if got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
	read, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read, data) {
		t.Fatal("file content differs from input")
	}
}

func TestSaveReusesFile(t *testing.T) {
	dir := t.TempDir()
	data := imagetest.PNG(t, 2, 2)
	first, err := Save(dir, data)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Save(dir, data)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("paths differ: %q and %q", first, second)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("folder holds %d files, want 1", len(entries))
	}
}

func TestSaveCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "clipboard")
	if _, err := Save(dir, imagetest.PNG(t, 2, 2)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %v, want 0700", info.Mode().Perm())
	}
}

func TestSaveRefusesWhatCannotBeSent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "clipboard")
	_, err := Save(dir, make([]byte, 21<<20))
	if err == nil || err.Error() != "file is 21.0 MB, the limit is 20 MB" {
		t.Errorf("err = %v, want the size limit", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("folder: %v, want nothing written", err)
	}
}

func TestCleanRemovesOld(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	oldPath := filepath.Join(dir, "old.png")
	newPath := filepath.Join(dir, "new.png")
	for _, p := range []string{oldPath, newPath} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(oldPath, now.Add(-25*time.Hour), now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newPath, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := Clean(dir, 24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old file still exists: %v", err)
	}
	if _, err := os.Stat(newPath); err != nil {
		t.Fatalf("new file missing: %v", err)
	}
}

func TestCleanMissingDir(t *testing.T) {
	if err := Clean(filepath.Join(t.TempDir(), "nope"), time.Hour, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestSaveReuseRefreshesModTime(t *testing.T) {
	dir := t.TempDir()
	data := imagetest.PNG(t, 2, 2)
	path, err := Save(dir, data)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-23 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(dir, data); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if age := time.Since(info.ModTime()); age > time.Minute {
		t.Fatalf("mod time is %v old after a second Save, want recent", age)
	}
}

func TestSaveNeedsDir(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	if _, err := Save("", imagetest.PNG(t, 2, 2)); err == nil {
		t.Fatal("Save with an empty folder: want an error")
	}
	if entries, _ := os.ReadDir(wd); len(entries) != 0 {
		t.Errorf("working folder holds %d entries, want 0", len(entries))
	}
}
