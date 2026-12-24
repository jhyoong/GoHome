package session

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// writeSession writes a session file for ss in home/sessions/<slug>/ and
// returns its path. It fills in the cwd, model and model config of ss.
func writeSession(t *testing.T, home, cwd string, ss SessionStart, events ...any) string {
	t.Helper()
	ss.CWD, ss.Model, ss.ModelConfig = cwd, "m", "e"
	path := SessionPath(home, cwd, ss.ID, ss.StartedAt)
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	w.Emit(ss)
	for _, ev := range events {
		w.Emit(ev)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return path
}

// writeTestJSONL writes a top-level session with one user message.
func writeTestJSONL(t *testing.T, home, cwd, id string, startedAt time.Time, userText string) string {
	t.Helper()
	return writeSession(t, home, cwd, SessionStart{ID: id, StartedAt: startedAt}, userEv(userText), SessionEnd{Reason: "done"})
}

// writeChildJSONL writes a depth-1 subagent session linked to parentID.
func writeChildJSONL(t *testing.T, home, cwd, id, parentID string, startedAt time.Time, task string) {
	t.Helper()
	writeSession(t, home, cwd, SessionStart{ID: id, ParentID: parentID, Depth: 1, StartedAt: startedAt},
		userEv(task), SessionEnd{Reason: "done"})
}

// writeBlankJSONL writes a session with no user_message events.
func writeBlankJSONL(t *testing.T, home, cwd, id string, startedAt time.Time) string {
	t.Helper()
	return writeSession(t, home, cwd, SessionStart{ID: id, StartedAt: startedAt}, SessionEnd{Reason: "user_quit"})
}

// writeFamily writes parents p1 and p2, children of p1 (out of start order),
// a child of p2 and a grandchild of p1-sub-1. Every child starts after its
// parent.
func writeFamily(t *testing.T, home, cwd string, now time.Time) {
	t.Helper()
	writeTestJSONL(t, home, cwd, "p1", now.Add(-time.Hour), "parent one")
	writeTestJSONL(t, home, cwd, "p2", now.Add(-time.Hour), "parent two")
	writeChildJSONL(t, home, cwd, "p1-sub-2", "p1", now.Add(-10*time.Minute), "second")
	writeChildJSONL(t, home, cwd, "p1-sub-1", "p1", now.Add(-20*time.Minute), "first")
	writeChildJSONL(t, home, cwd, "p2-sub-1", "p2", now.Add(-15*time.Minute), "other parent")
	writeChildJSONL(t, home, cwd, "p1-sub-1-sub-1", "p1-sub-1", now.Add(-5*time.Minute), "grandchild")
}

func TestListMissingDir(t *testing.T) {
	home := t.TempDir()
	listings, err := List(home, "/no/such/project")
	if err != nil {
		t.Fatalf("List with missing dir: %v", err)
	}
	if len(listings) != 0 {
		t.Errorf("expected empty slice, got %d entries", len(listings))
	}
	children, err := ListChildren(home, "/no/such/project", "p1")
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != 0 {
		t.Errorf("expected no children, got %d", len(children))
	}
}

func TestList(t *testing.T) {
	home := t.TempDir()
	cwd := "/home/user/myproject"
	now := time.Now().UTC()
	longText := "This is a very long user message that exceeds sixty characters for sure yes it does"

	writeTestJSONL(t, home, cwd, "sess-old", now.Add(-24*time.Hour), "What is older?")
	newPath := writeTestJSONL(t, home, cwd, "sess-new", now, "What is newer?")
	writeTestJSONL(t, home, cwd, "sess-long", now.Add(-48*time.Hour), longText)

	mtime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(newPath, mtime, mtime); err != nil {
		t.Fatal(err)
	}

	listings, err := List(home, cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listings) != 3 {
		t.Fatalf("expected 3 listings, got %d: %+v", len(listings), listings)
	}

	// Most recent first.
	for i, id := range []string{"sess-new", "sess-old", "sess-long"} {
		if listings[i].ID != id {
			t.Errorf("listings[%d].ID = %q, want %q", i, listings[i].ID, id)
		}
	}
	if listings[0].Title != "What is newer?" {
		t.Errorf("listings[0].Title = %q, want %q", listings[0].Title, "What is newer?")
	}
	if n := len([]rune(listings[2].Title)); n == 0 || n > 60 {
		t.Errorf("long Title length %d, want 1 to 60: %q", n, listings[2].Title)
	}
	if listings[0].Depth != 0 {
		t.Errorf("listings[0].Depth = %d, want 0", listings[0].Depth)
	}
	gotAbs, _ := filepath.Abs(listings[0].Path)
	wantAbs, _ := filepath.Abs(newPath)
	if gotAbs != wantAbs {
		t.Errorf("listings[0].Path = %q, want %q", listings[0].Path, newPath)
	}
	// LastActive is the file's modification time.
	if !listings[0].LastActive.Equal(mtime) {
		t.Errorf("LastActive = %v, want %v", listings[0].LastActive, mtime)
	}
}

func TestListDifferentCWD(t *testing.T) {
	home := t.TempDir()
	cwd1 := "/home/user/project1"
	cwd2 := "/home/user/project2"
	now := time.Now().UTC()

	writeTestJSONL(t, home, cwd1, "s1", now, "project1 message")
	writeTestJSONL(t, home, cwd2, "s2", now, "project2 message")

	l1, err := List(home, cwd1)
	if err != nil {
		t.Fatalf("List cwd1: %v", err)
	}
	l2, err := List(home, cwd2)
	if err != nil {
		t.Fatalf("List cwd2: %v", err)
	}

	if len(l1) != 1 || l1[0].ID != "s1" {
		t.Errorf("cwd1 listings wrong: %+v", l1)
	}
	if len(l2) != 1 || l2[0].ID != "s2" {
		t.Errorf("cwd2 listings wrong: %+v", l2)
	}
}

func TestIsBlank(t *testing.T) {
	home := t.TempDir()
	cwd := "/test/project"
	now := time.Now().UTC()
	cases := []struct {
		name string
		path string
		want bool
	}{
		{"no user_message", writeBlankJSONL(t, home, cwd, "blank1", now), true},
		{"with user_message", writeTestJSONL(t, home, cwd, "used1", now, "hello world"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			blank, err := IsBlank(c.path)
			if err != nil {
				t.Fatalf("isBlank: %v", err)
			}
			if blank != c.want {
				t.Errorf("isBlank = %v, want %v", blank, c.want)
			}
		})
	}
}

func TestRemoveIfBlank(t *testing.T) {
	home := t.TempDir()
	cwd := "/test/project"
	now := time.Now().UTC()

	own := writeBlankJSONL(t, home, cwd, "blank1", now)
	other := writeBlankJSONL(t, home, cwd, "blank2", now.Add(-time.Hour))
	used := writeTestJSONL(t, home, cwd, "used1", now, "hello")

	removed, err := RemoveIfBlank(own, nil)
	if err != nil || !removed {
		t.Fatalf("RemoveIfBlank(own) = %v, %v; want true, nil", removed, err)
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Errorf("own blank session still exists: %v", err)
	}
	// Another instance's blank session is not touched.
	if _, err := os.Stat(other); err != nil {
		t.Errorf("other blank session was removed: %v", err)
	}

	removed, err = RemoveIfBlank(used, nil)
	if err != nil || removed {
		t.Errorf("RemoveIfBlank(used) = %v, %v; want false, nil", removed, err)
	}
	if _, err := os.Stat(used); err != nil {
		t.Errorf("used session was removed: %v", err)
	}

	removed, err = RemoveIfBlank(own, nil)
	if err != nil || removed {
		t.Errorf("RemoveIfBlank(missing) = %v, %v; want false, nil", removed, err)
	}
}

func TestRemove(t *testing.T) {
	home := t.TempDir()
	path := writeTestJSONL(t, home, "/test/project", "s1", time.Now().UTC(), "hello")
	imgDir := ImageDirFor(path)
	if err := os.MkdirAll(imgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(imgDir, "a.png"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Remove(path); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("session file still exists: %v", err)
	}
	if _, err := os.Stat(imgDir); !os.IsNotExist(err) {
		t.Errorf("image folder still exists: %v", err)
	}
}

// holdLock takes the lock of the session at path until the test ends.
func holdLock(t *testing.T, path string) *Lock {
	t.Helper()
	l, err := TryLock(path, LockInfo{PID: 1, Mode: LockForeground})
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	t.Cleanup(func() { _ = l.Release() })
	return l
}

// checkGone checks that none of paths exists.
func checkGone(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still exists (err %v)", p, err)
		}
	}
}

func TestRemove_RefusesHeldLock(t *testing.T) {
	path := writeTestJSONL(t, t.TempDir(), "/test/project", "s1", time.Now().UTC(), "hello")
	holdLock(t, path)
	if err := Remove(path); !errors.Is(err, ErrLocked) {
		t.Errorf("Remove err = %v, want ErrLocked", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("session file was removed: %v", err)
	}
	if _, live, err := ReadLock(path); !live || err != nil {
		t.Errorf("lock after a refused Remove: live=%v err=%v", live, err)
	}
}

func TestRemove_RemovesLockFile(t *testing.T) {
	path := writeTestJSONL(t, t.TempDir(), "/test/project", "s1", time.Now().UTC(), "hello")
	if err := holdLock(t, path).Release(); err != nil { // leaves the file
		t.Fatal(err)
	}
	if err := Remove(path); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	checkGone(t, path, LockPath(path))
}

// A session that is already gone is an error, and leaves no new lock file.
func TestRemove_MissingSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "2026-12-23-gone.jsonl")
	if err := Remove(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Remove err = %v, want ErrNotExist", err)
	}
	checkGone(t, LockPath(path))
}

func TestRemoveIfBlank_Locks(t *testing.T) {
	home, now := t.TempDir(), time.Now().UTC()

	// The caller holds the lock: the lock file goes with the session.
	own := writeBlankJSONL(t, home, "/p", "own", now)
	held := holdLock(t, own)
	if removed, err := RemoveIfBlank(own, held); err != nil || !removed {
		t.Errorf("own: RemoveIfBlank = %v, %v; want true, nil", removed, err)
	}
	checkGone(t, own, LockPath(own))

	// Another process resumed the blank session: it is left alone. The held
	// lock is for a different session.
	other := writeBlankJSONL(t, home, "/p", "other", now)
	holdLock(t, other)
	if removed, err := RemoveIfBlank(other, held); err != nil || removed {
		t.Errorf("other: RemoveIfBlank = %v, %v; want false, nil", removed, err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a session held by another process was removed: %v", err)
	}

	// A used session keeps its file and the caller's lock.
	used := writeTestJSONL(t, home, "/p", "used", now, "hello")
	usedLock := holdLock(t, used)
	if removed, err := RemoveIfBlank(used, usedLock); err != nil || removed {
		t.Errorf("used: RemoveIfBlank = %v, %v; want false, nil", removed, err)
	}
	if _, live, _ := ReadLock(used); !live {
		t.Error("used: the caller's lock was released")
	}

	// A session file that was never written leaves no lock file.
	never := filepath.Join(home, "2026-12-23-never.jsonl")
	if err := holdLock(t, never).Release(); err != nil {
		t.Fatal(err)
	}
	if removed, err := RemoveIfBlank(never, nil); err != nil || removed {
		t.Errorf("never: RemoveIfBlank = %v, %v; want false, nil", removed, err)
	}
	checkGone(t, LockPath(never))
}

func TestListSameStartTimeKeepsOrder(t *testing.T) {
	home := t.TempDir()
	cwd := "/test/project"
	now := time.Now().UTC()
	for i := range 30 {
		id := fmt.Sprintf("s%03d", i)
		writeTestJSONL(t, home, cwd, id, now.Add(time.Duration(i%3)*time.Second), "hello")
	}
	// listAll returns the files in name order (os.ReadDir sorts them), and the
	// names end with the ID, so equal start times give ascending IDs.
	// 30 is more than 12, so an unstable sort would not fall back to insertion
	// sort. Sessions with the same start time must keep the order they were listed
	// in, so List is compared with a stable sort of listAll.
	all, err := listAll(slog.Default(), home, cwd, func(id string) bool { return !strings.Contains(id, "-sub-") })
	if err != nil {
		t.Fatal(err)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].StartedAt.After(all[j].StartedAt) })
	got, err := List(home, cwd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 30 || len(all) != 30 {
		t.Fatalf("got %d listings, listAll %d, want 30", len(got), len(all))
	}
	for i := range got {
		if got[i].ID != all[i].ID {
			t.Fatalf("listing %d is %q, want %q (same start times must keep their order)", i, got[i].ID, all[i].ID)
		}
	}
}

func TestListLongLine(t *testing.T) {
	home := t.TempDir()
	cwd := "/tmp/proj"
	writeSession(t, home, cwd, SessionStart{ID: "big", StartedAt: time.Now().UTC()},
		userEv("hello"), ToolResult{ToolUseID: "tu1", Content: strings.Repeat("x", 70*1024)})

	got, err := List(home, cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 || got[0].ID != "big" {
		t.Fatalf("List = %+v, want the big session", got)
	}
}

func TestListExcludesChildren(t *testing.T) {
	home := t.TempDir()
	cwd := "/home/user/myproject"
	// The children start after their parents, so without filtering they sort first.
	writeFamily(t, home, cwd, time.Now().UTC())

	listings, err := List(home, cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listings) != 2 {
		t.Fatalf("List = %+v, want only the two parent sessions", listings)
	}
	for _, l := range listings {
		if l.ID != "p1" && l.ID != "p2" {
			t.Errorf("List has non-parent session %q", l.ID)
		}
	}
}

// ListChildren returns direct children only, in start order: not the
// children of other parents and not grandchildren.
func TestListChildren(t *testing.T) {
	home := t.TempDir()
	cwd := "/home/user/myproject"
	writeFamily(t, home, cwd, time.Now().UTC())

	children, err := ListChildren(home, cwd, "p1")
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("ListChildren len = %d, want 2: %+v", len(children), children)
	}
	if children[0].ID != "p1-sub-1" || children[1].ID != "p1-sub-2" {
		t.Errorf("ListChildren order = [%s %s], want [p1-sub-1 p1-sub-2]", children[0].ID, children[1].ID)
	}
	if children[0].ParentID != "p1" || children[0].Depth != 1 {
		t.Errorf("child listing = %+v, want ParentID p1 and Depth 1", children[0])
	}
}

func TestLoadChildren(t *testing.T) {
	home := t.TempDir()
	cwd := "/home/user/myproject"
	writeFamily(t, home, cwd, time.Now().UTC())

	children, err := LoadChildren(home, cwd, "p1")
	if err != nil {
		t.Fatalf("LoadChildren: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("LoadChildren len = %d, want 2", len(children))
	}
	if children[0].ID != "p1-sub-1" || children[1].ID != "p1-sub-2" {
		t.Errorf("LoadChildren order = [%s %s], want [p1-sub-1 p1-sub-2]", children[0].ID, children[1].ID)
	}
	assertHistory(t, children[0].History, []common.Message{userMsg("first")})
}

// TestBlankReader_StopsAtFirstUserMessage checks that blankReader does not
// read past the first user_message: the reader fails after that line.
func TestBlankReader_StopsAtFirstUserMessage(t *testing.T) {
	r := io.MultiReader(
		strings.NewReader(`{"type":"session_start","id":"s"}`+"\n"+`{"type":"user_message","content":[]}`+"\n"),
		iotest.ErrReader(errors.New("read past first user_message")),
	)
	blank, err := blankReader(r)
	if err != nil {
		t.Fatalf("blankReader: %v", err)
	}
	if blank {
		t.Error("blank = true, want false")
	}
}

func TestFileSessionID(t *testing.T) {
	cases := []struct {
		name, id string
		ok       bool
	}{
		{"2026-12-06-abcd1234.jsonl", "abcd1234", true},
		{"2026-12-06-abcd1234-sub-2.jsonl", "abcd1234-sub-2", true},
		{"2026-12-06-.jsonl", "", false},
		{"2026-12-06-abcd1234.json", "", false},
		{"notes.jsonl", "", false},
	}
	for _, c := range cases {
		id, ok := fileSessionID(c.name)
		if id != c.id || ok != c.ok {
			t.Errorf("fileSessionID(%q) = %q, %v; want %q, %v", c.name, id, ok, c.id, c.ok)
		}
	}
}

func TestIsChildOf(t *testing.T) {
	cases := []struct {
		id, parent string
		want       bool
	}{
		{"p1-sub-1", "p1", true},
		{"p1-sub-12", "p1", true},
		{"p1-sub-1-sub-1", "p1", false}, // grandchild
		{"p1-sub-", "p1", false},
		{"p1-sub-x", "p1", false},
		{"p10-sub-1", "p1", false},
		{"p1", "p1", false},
	}
	for _, c := range cases {
		if got := isChildOf(c.id, c.parent); got != c.want {
			t.Errorf("isChildOf(%q, %q) = %v, want %v", c.id, c.parent, got, c.want)
		}
	}
}

// listingReader stops after session_start and the first user_message: the
// reader fails after those lines.
func TestListingReader_StopsAfterTitle(t *testing.T) {
	start, _ := EncodeEvent(SessionStart{ID: "s1", Model: "m", StartedAt: time.Now().UTC()})
	user, _ := EncodeEvent(UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "the title"}}})
	head := string(start) + "\n" + string(user) + "\n"
	r := io.MultiReader(strings.NewReader(head), iotest.ErrReader(errors.New("read past the title")))

	l, err := listingReader(r, "p")
	if err != nil {
		t.Fatalf("listingReader: %v", err)
	}
	if l.ID != "s1" || l.Title != "the title" {
		t.Errorf("listing = %+v, want ID s1 and title", l)
	}
}

// A file whose session_start has no startedAt comes from an older gohome
// version: List skips it and still lists the other files.
func TestListSkipsOldVersionFile(t *testing.T) {
	home := t.TempDir()
	cwd := "/home/user/myproject"
	now := time.Now().UTC()
	writeTestJSONL(t, home, cwd, "newone", now, "hello")

	oldPath := SessionPath(home, cwd, "oldone", now)
	old := `{"type":"session_start","ts":"2026-12-06T10:00:00Z","id":"oldone","cwd":"/tmp","model":"m"}` + "\n" +
		`{"type":"user_message","content":[{"kind":"text","text":"hi"}]}` + "\n"
	if err := os.WriteFile(oldPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	listings, err := List(home, cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listings) != 1 || listings[0].ID != "newone" {
		t.Fatalf("listings = %+v, want only newone", listings)
	}
}

func TestRemoveIfBlank_RemovesImageDir(t *testing.T) {
	home := t.TempDir()
	path := writeBlankJSONL(t, home, "/test/project", "blank1", time.Now().UTC())
	imgDir := ImageDirFor(path)
	if err := os.MkdirAll(imgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(imgDir, "a.png"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveIfBlank(path, nil)
	if err != nil || !removed {
		t.Fatalf("RemoveIfBlank = %v, %v; want true, nil", removed, err)
	}
	if _, err := os.Stat(imgDir); !os.IsNotExist(err) {
		t.Errorf("image folder still exists: %v", err)
	}
}

func TestList_MarksLive(t *testing.T) {
	home, cwd := t.TempDir(), "/proj"
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	held := writeTestJSONL(t, home, cwd, "aaa", t0, "one")
	writeTestJSONL(t, home, cwd, "bbb", t0.Add(time.Hour), "two")
	holdLock(t, held)
	got, err := List(home, cwd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d listings", len(got))
	}
	for _, g := range got {
		if want := g.ID == "aaa"; g.Live != want {
			t.Errorf("%s: Live = %v, want %v", g.ID, g.Live, want)
		}
	}
}

// Find takes the ID or the file name without its extension, never a subagent,
// and does not open the files of other sessions.
func TestFind(t *testing.T) {
	home, cwd := t.TempDir(), "/proj"
	at := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	for _, s := range []SessionStart{
		{ID: "s1", StartedAt: at},
		{ID: "xs1", StartedAt: at.Add(time.Hour)},
		{ID: "s1-sub-1", ParentID: "s1", Depth: 1, StartedAt: at},
	} {
		writeSession(t, home, cwd, s, userEv("hello"))
	}
	want := SessionPath(home, cwd, "s1", at)
	for id, path := range map[string]string{
		"s1":                  want,
		"2026-12-06-s1":       want,
		"2026-12-07-s1":       "",
		"s1-sub-1":            "",
		"2026-12-06-s1-sub-1": "",
		"none":                "",
	} {
		if got, err := Find(home, cwd, id); err != nil || got != path {
			t.Errorf("Find(%q) = %q, %v; want %q", id, got, err, path)
		}
	}
}

func TestRemove_MissingSessionFileStillRemovesImages(t *testing.T) {
	path := writeTestJSONL(t, t.TempDir(), "/test/project", "s1", time.Now().UTC(), "hello")
	imgDir := ImageDirFor(path)
	if err := os.MkdirAll(imgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := Remove(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Remove = %v, want ErrNotExist", err)
	}
	checkGone(t, imgDir, LockPath(path))
}
