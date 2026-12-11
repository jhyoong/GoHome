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

func TestMarkRead(t *testing.T) {
	abs, err := filepath.Abs("foo.go")
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	cases := []struct {
		name   string
		marked string
		read   map[string]bool // path -> HasRead after marking
	}{
		{"absolute", "/tmp/x/foo.go", map[string]bool{"/tmp/x/foo.go": true, "/tmp/x/bar.go": false}},
		{"relative path is normalized", "foo.go",
			map[string]bool{"foo.go": true, "./foo.go": true, abs: true, "dir/../foo.go": true, "bar.go": false}},
		{"absolute then relative", abs, map[string]bool{"./foo.go": true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewSession("id", "/tmp/x", "m", "e")
			for p := range c.read {
				if s.HasRead(p) {
					t.Errorf("HasRead(%q) = true before MarkRead", p)
				}
			}
			s.MarkRead(c.marked)
			for p, want := range c.read {
				if got := s.HasRead(p); got != want {
					t.Errorf("HasRead(%q) = %v after MarkRead(%q), want %v", p, got, c.marked, want)
				}
			}
		})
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
	cases := []struct {
		name         string
		marked, read string
	}{
		{"mark link, read real", filepath.Join(link, "a.txt"), filepath.Join(real, "a.txt")},
		{"mark real, read link", filepath.Join(real, "a.txt"), filepath.Join(link, "a.txt")},
		// The file does not exist, so only the parent folder can be resolved.
		{"missing file under link", filepath.Join(link, "missing.txt"), filepath.Join(real, "missing.txt")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewSession("id6", "/tmp/x", "m", "e")
			s.MarkRead(c.marked)
			if !s.HasRead(c.read) {
				t.Errorf("HasRead(%q) = false after MarkRead(%q), want true", c.read, c.marked)
			}
		})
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

// Create gives a new session its file path and the image folder next to it.
func TestCreate(t *testing.T) {
	home := t.TempDir()
	s, path := Create(home, "id1", "/tmp/work", "gpt-4o", "local")
	if s.ID != "id1" || s.CWD() != "/tmp/work" || s.Model != "gpt-4o" || s.ModelConfig != "local" {
		t.Errorf("session = %+v", s)
	}
	if want := SessionPath(home, "/tmp/work", "id1", s.StartedAt); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	if got, want := s.ImageDir(), ImageDirFor(path); got != want {
		t.Errorf("ImageDir() = %q, want %q", got, want)
	}
}

func TestChangedSinceRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSession("id", t.TempDir(), "m", "c")

	if s.ChangedSinceRead(path) {
		t.Error("never-read file reported as changed")
	}
	s.MarkRead(path)
	if s.ChangedSinceRead(path) {
		t.Error("unchanged file reported as changed")
	}

	// Same size, different modification time.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if !s.ChangedSinceRead(path) {
		t.Error("changed modification time not detected")
	}
	s.MarkRead(path)
	if s.ChangedSinceRead(path) {
		t.Error("MarkRead did not store the new modification time")
	}

	// Different size, same modification time.
	if err := os.WriteFile(path, []byte("three"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if !s.ChangedSinceRead(path) {
		t.Error("changed size not detected")
	}
}
