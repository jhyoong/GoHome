package session

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewSession(t *testing.T) {
	before := time.Now().UTC()
	s := NewSession("id1", "/tmp/work", "gpt-4o", "https://api.example.com")
	after := time.Now().UTC()

	if s.ID != "id1" {
		t.Errorf("ID: got %q, want %q", s.ID, "id1")
	}
	if s.CWD() != "/tmp/work" {
		t.Errorf("CWD: got %q, want %q", s.CWD(), "/tmp/work")
	}
	if s.Model != "gpt-4o" {
		t.Errorf("Model: got %q, want %q", s.Model, "gpt-4o")
	}
	if s.ModelConfig != "https://api.example.com" {
		t.Errorf("ModelConfig: got %q, want %q", s.ModelConfig, "https://api.example.com")
	}
	if s.StartedAt.Before(before) || s.StartedAt.After(after) {
		t.Errorf("StartedAt %v not in [%v, %v]", s.StartedAt, before, after)
	}
	if s.Depth != 0 {
		t.Errorf("Depth: got %d, want 0", s.Depth)
	}
	if s.ParentID != "" {
		t.Errorf("ParentID: got %q, want empty", s.ParentID)
	}
}

func TestMarkReadHasRead(t *testing.T) {
	s := NewSession("id2", "/tmp/x", "m", "e")

	if s.HasRead("/tmp/x/foo.go") {
		t.Error("HasRead returned true before MarkRead")
	}
	s.MarkRead("/tmp/x/foo.go")
	if !s.HasRead("/tmp/x/foo.go") {
		t.Error("HasRead returned false after MarkRead")
	}
	if s.HasRead("/tmp/x/bar.go") {
		t.Error("HasRead returned true for unread path")
	}
}

func TestMarkReadNormalizesPath(t *testing.T) {
	s := NewSession("id4", "/tmp/x", "m", "e")
	s.MarkRead("foo.go")

	abs, err := filepath.Abs("foo.go")
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	for _, p := range []string{"foo.go", "./foo.go", abs, "dir/../foo.go"} {
		if !s.HasRead(p) {
			t.Errorf("HasRead(%q) = false, want true", p)
		}
	}
	if s.HasRead("bar.go") {
		t.Error("HasRead(\"bar.go\") = true, want false")
	}
}

func TestMarkReadAbsoluteThenRelative(t *testing.T) {
	s := NewSession("id5", "/tmp/x", "m", "e")
	abs, err := filepath.Abs("foo.go")
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	s.MarkRead(abs)
	if !s.HasRead("./foo.go") {
		t.Error("HasRead(\"./foo.go\") = false after MarkRead(abs), want true")
	}
}

func TestMarkReadConcurrent(t *testing.T) {
	s := NewSession("id3", "/tmp/y", "m", "e")
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := "/tmp/y/file.go"
			s.MarkRead(path)
			_ = s.HasRead(path)
		}(i)
	}
	wg.Wait()
}

func TestNewID(t *testing.T) {
	id := NewID()
	if len(id) != 8 {
		t.Fatalf("NewID: expected 8-char ID, got %d chars: %q", len(id), id)
	}
	if id != strings.ToLower(id) {
		t.Fatalf("NewID: expected lowercase, got %q", id)
	}
	id2 := NewID()
	if id == id2 {
		t.Fatal("NewID: two calls returned the same ID")
	}
}

func TestNextSubagentID(t *testing.T) {
	a := NewSession("aaaa", "/tmp", "m", "e")
	b := NewSession("bbbb", "/tmp", "m", "e")
	if got := a.NextSubagentID(); got != "aaaa-sub-1" {
		t.Errorf("first ID = %q, want aaaa-sub-1", got)
	}
	if got := a.NextSubagentID(); got != "aaaa-sub-2" {
		t.Errorf("second ID = %q, want aaaa-sub-2", got)
	}
	if got := b.NextSubagentID(); got != "bbbb-sub-1" {
		t.Errorf("other parent ID = %q, want bbbb-sub-1", got)
	}
}

// symlinkDir creates <tmp>/real and <tmp>/link -> real and returns both.
// It skips the test if symlinks are not supported.
func symlinkDir(t *testing.T) (real, link string) {
	t.Helper()
	tmp := t.TempDir()
	real = filepath.Join(tmp, "real")
	link = filepath.Join(tmp, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}
	return real, link
}

func TestMarkReadFollowsSymlinks(t *testing.T) {
	real, link := symlinkDir(t)
	if err := os.WriteFile(filepath.Join(real, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	s := NewSession("id6", "/tmp/x", "m", "e")
	s.MarkRead(filepath.Join(link, "a.txt"))
	if !s.HasRead(filepath.Join(real, "a.txt")) {
		t.Error("HasRead(real) = false after MarkRead(link), want true")
	}

	s = NewSession("id7", "/tmp/x", "m", "e")
	s.MarkRead(filepath.Join(real, "a.txt"))
	if !s.HasRead(filepath.Join(link, "a.txt")) {
		t.Error("HasRead(link) = false after MarkRead(real), want true")
	}
}

func TestMarkReadMissingFileUnderSymlink(t *testing.T) {
	real, link := symlinkDir(t)

	// The file does not exist, so only the parent folder can be resolved.
	s := NewSession("id8", "/tmp/x", "m", "e")
	s.MarkRead(filepath.Join(link, "missing.txt"))
	if !s.HasRead(filepath.Join(real, "missing.txt")) {
		t.Error("HasRead(real/missing.txt) = false after MarkRead(link/missing.txt), want true")
	}
}

func TestStartEventCoversSessionFields(t *testing.T) {
	s := NewSession("c1", "/proj", "m", "cfg")
	s.Depth = 1
	s.ParentID = "p"
	s.ParentToolUseID = "tu"
	s.SystemPrompt = "sp"
	want := SessionStart{
		ID: "c1", ParentID: "p", ParentToolUseID: "tu", CWD: "/proj", Model: "m",
		ModelConfig: "cfg", Depth: 1, StartedAt: s.StartedAt, SystemPrompt: "sp",
	}
	if got := s.StartEvent(); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
