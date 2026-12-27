package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadUsage(t *testing.T) {
	before, err := readUsage(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if before.rss < 1<<20 {
		t.Errorf("rss = %d, want at least 1 MB", before.rss)
	}
	const busy = 300 * time.Millisecond
	for start := time.Now(); time.Since(start) < busy; {
	}
	after, err := readUsage(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if got := after.cpu - before.cpu; got < busy/4 || got > 20*busy {
		t.Errorf("cpu grew by %v in a busy loop of %v", got, busy)
	}
}

func TestFilesComeFromTheTextInOrder(t *testing.T) {
	src, work := t.TempDir(), t.TempDir()
	lines := strings.Repeat("0123456789\n", 1000)
	if err := os.WriteFile(filepath.Join(src, "a.go"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "skip.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	text, err := collectText(src, 1<<20)
	if err != nil || string(text) != lines {
		t.Fatalf("collectText = %d bytes, %v", len(text), err)
	}
	b := &bench{work: work, text: text}
	for range 3 {
		name, err := b.nextFile(smallFile)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(work, name))
		if err != nil || len(got) == 0 || len(got)%11 != 0 {
			t.Errorf("%s has %d bytes, %v; want whole lines", name, len(got), err)
		}
	}
}
