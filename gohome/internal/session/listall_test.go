package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestListAll(t *testing.T) {
	home := t.TempDir()
	one, two := t.TempDir(), t.TempDir()
	base := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)

	// add writes a session that was last written age after base.
	add := func(cwd string, start SessionStart, age time.Duration, events ...any) string {
		t.Helper()
		start.StartedAt = base
		path := writeSession(t, home, cwd, start, append([]any{userEv("task of " + start.ID)}, events...)...)
		if err := os.Chtimes(path, base.Add(age), base.Add(age)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	add(one, SessionStart{ID: "done1"}, 1*time.Hour, SessionEnd{Reason: "exit"})
	add(two, SessionStart{ID: "park1"}, 3*time.Hour, Parked{ToolUseID: "t1"}, SessionEnd{Reason: "parked"})
	// Only the last line counts: this session went on after its park.
	add(two, SessionStart{ID: "went1"}, 2*time.Hour, SessionEnd{Reason: "parked"}, userEv("more"))
	live := add(one, SessionStart{ID: "live1"}, 5*time.Hour)
	add(one, SessionStart{ID: "done1-sub-1", ParentID: "done1", Depth: 1}, 6*time.Hour)

	// A file that cannot be read, and a file next to the project folders.
	broken := SessionPath(home, one, "bad1", base)
	for _, path := range []string{broken, filepath.Join(home, "sessions", "note.txt")} {
		if err := os.WriteFile(path, []byte("not a session\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	lock, err := TryLock(live, LockInfo{PID: 4321, Mode: LockBackground})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Release() })
	// A free lock file with text in it says nothing.
	stale := []byte(`{"pid":1,"mode":"background"}`)
	if err := os.WriteFile(LockPath(SessionPath(home, one, "done1", base)), stale, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ListAll(home)
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	want := []Listing{
		{ID: "live1", CWD: one, Live: true, LockMode: LockBackground},
		{ID: "park1", CWD: two, Parked: true},
		{ID: "went1", CWD: two},
		{ID: "done1", CWD: one},
	}
	if len(got) != len(want) {
		t.Fatalf("ListAll = %+v, want %d sessions", got, len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.ID != w.ID || g.CWD != w.CWD || g.Live != w.Live || g.LockMode != w.LockMode || g.Parked != w.Parked {
			t.Errorf("session %d = %+v, want %+v", i, g, w)
		}
		if g.Title != "task of "+w.ID || !g.StartedAt.Equal(base) || g.LastActive.Before(base) {
			t.Errorf("session %d = %+v, want its title and times", i, g)
		}
	}

	// List sets LockMode too.
	listed, err := List(home, one)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range listed {
		want := LockMode("")
		if l.ID == "live1" {
			want = LockBackground
		}
		if l.LockMode != want || l.CWD != one {
			t.Errorf("List: %+v, want lock mode %q", l, want)
		}
	}
}

func TestListAll_NoSessions(t *testing.T) {
	got, err := ListAll(t.TempDir())
	if err != nil || len(got) != 0 {
		t.Errorf("ListAll = %v, %v; want none", got, err)
	}
}
