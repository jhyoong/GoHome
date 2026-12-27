package image

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveByHash(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub")
	data := []byte("image bytes")
	sum := sha256.Sum256(data)
	want := filepath.Join(dir, hex.EncodeToString(sum[:])[:16]+".png")

	path, existed, err := SaveByHash(dir, data, ".png")
	if err != nil || path != want || existed {
		t.Fatalf("first save = %q, %v, %v; want %q, false, nil", path, existed, err, want)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("file = %q, %v; want %q", got, err, data)
	}

	path, existed, err = SaveByHash(dir, data, ".png")
	if err != nil || path != want || !existed {
		t.Fatalf("second save = %q, %v, %v; want %q, true, nil", path, existed, err, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("dir holds %d entries, want 1 (no temp files left)", len(entries))
	}
}

func TestSaveByHashNeedsDir(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	if _, _, err := SaveByHash("", []byte("x"), ".png"); err == nil {
		t.Fatal("SaveByHash with an empty folder: want an error")
	}
	if entries, _ := os.ReadDir(wd); len(entries) != 0 {
		t.Errorf("working folder holds %d entries, want 0", len(entries))
	}
}

func TestSaveByHash_WrongSizeIsWrittenAgain(t *testing.T) {
	dir := t.TempDir()
	data := []byte("image bytes")
	path, _, err := SaveByHash(dir, data, ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	again, existed, err := SaveByHash(dir, data, ".png")
	if err != nil || again != path || existed {
		t.Fatalf("save over an empty file = %q, %v, %v; want %q, false, nil", again, existed, err, path)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) {
		t.Errorf("file = %q, want %q", got, data)
	}
}
