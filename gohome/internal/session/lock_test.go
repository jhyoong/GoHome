package session

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func lockTestPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "2026-12-23-abc.jsonl")
}

func TestLockPath(t *testing.T) {
	if got := LockPath("/a/2026-12-23-abc.jsonl"); got != "/a/2026-12-23-abc.lock" {
		t.Fatalf("LockPath = %q", got)
	}
}

func TestTryLock_SecondFails(t *testing.T) {
	p := lockTestPath(t)
	l, err := TryLock(p, LockInfo{PID: 1, Mode: LockForeground})
	if err != nil {
		t.Fatalf("first TryLock: %v", err)
	}
	if _, err := TryLock(p, LockInfo{PID: 2, Mode: LockForeground}); !errors.Is(err, ErrLocked) {
		t.Fatalf("second TryLock err = %v, want ErrLocked", err)
	}
	if err := l.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	l3, err := TryLock(p, LockInfo{PID: 3, Mode: LockForeground})
	if err != nil {
		t.Fatalf("third TryLock: %v", err)
	}
	_ = l3.Release()
}

// The lock is taken before the writer creates the sessions folder.
func TestTryLock_CreatesFolder(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sessions", "proj", "2026-12-23-abc.jsonl")
	l, err := TryLock(p, LockInfo{PID: 1, Mode: LockForeground})
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	_ = l.Release()
}

func TestTryLock_OnlyOneWins(t *testing.T) {
	p := lockTestPath(t)
	var wins atomic.Int32
	var wg sync.WaitGroup
	locks := make(chan *Lock, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := TryLock(p, LockInfo{PID: 1, Mode: LockForeground})
			if err == nil {
				wins.Add(1)
				locks <- l
			}
		}()
	}
	wg.Wait()
	close(locks)
	for l := range locks {
		_ = l.Release()
	}
	if wins.Load() != 1 {
		t.Fatalf("%d winners, want 1", wins.Load())
	}
}

func TestReadLock_LiveAndInfo(t *testing.T) {
	p := lockTestPath(t)
	l, err := TryLock(p, LockInfo{PID: 42, Mode: LockBackground, Policy: "park"})
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	defer func() { _ = l.Release() }()
	info, live, err := ReadLock(p)
	if err != nil || !live {
		t.Fatalf("ReadLock live=%v err=%v", live, err)
	}
	if info.PID != 42 || info.Mode != LockBackground || info.Policy != "park" || info.Updated.IsZero() {
		t.Fatalf("info = %+v", info)
	}
	if err := l.Update(LockInfo{PID: 42, Mode: LockForeground}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	info, live, err = ReadLock(p)
	if err != nil || !live {
		t.Fatalf("ReadLock live=%v err=%v", live, err)
	}
	if info.Mode != LockForeground || info.Policy != "" {
		t.Fatalf("info after Update = %+v", info)
	}
}

func TestReadLock_DeadHolderIsNotLive(t *testing.T) {
	p := lockTestPath(t)
	if err := os.WriteFile(LockPath(p), []byte(`{"pid":7,"mode":"background"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, live, err := ReadLock(p); live || err != nil {
		t.Fatalf("dead holder: live=%v err=%v", live, err)
	}
	if err := os.WriteFile(LockPath(p), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, live, err := ReadLock(p); live || err != nil {
		t.Fatalf("broken file: live=%v err=%v", live, err)
	}
	p2 := lockTestPath(t)
	if _, live, err := ReadLock(p2); live || err != nil {
		t.Fatalf("missing file: live=%v err=%v", live, err)
	}
	if _, err := os.Stat(LockPath(p2)); !os.IsNotExist(err) {
		t.Fatalf("ReadLock created the lock file: %v", err)
	}
}

func TestReadLock_DoesNotKeepLock(t *testing.T) {
	p := lockTestPath(t)
	if err := os.WriteFile(LockPath(p), []byte(`{"pid":7}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, live, err := ReadLock(p); live || err != nil {
		t.Fatalf("live=%v err=%v", live, err)
	}
	l, err := TryLock(p, LockInfo{PID: 1, Mode: LockForeground})
	if err != nil {
		t.Fatalf("TryLock after ReadLock: %v", err)
	}
	_ = l.Release()
}

func TestReadLock_ConcurrentProbesNotLive(t *testing.T) {
	p := lockTestPath(t)
	if err := os.WriteFile(LockPath(p), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var bad atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				if _, live, _ := ReadLock(p); live {
					bad.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if bad.Load() != 0 {
		t.Fatalf("%d probes reported live with no holder", bad.Load())
	}
}

func TestTryLock_SucceedsWhileProbed(t *testing.T) {
	p := lockTestPath(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_, _, _ = ReadLock(p)
				}
			}
		}()
	}
	l, err := TryLock(p, LockInfo{PID: 1, Mode: LockForeground})
	close(stop)
	wg.Wait()
	if err != nil {
		t.Fatalf("TryLock while probed: %v", err)
	}
	_ = l.Release()
}

func TestRelease_ClearsFileAndIsSafe(t *testing.T) {
	p := lockTestPath(t)
	l, err := TryLock(p, LockInfo{PID: 9, Mode: LockForeground})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if err := l.Release(); err != nil {
		t.Fatalf("second Release: %v", err)
	}
	var nilLock *Lock
	if err := nilLock.Release(); err != nil {
		t.Fatalf("nil Release: %v", err)
	}
	if b, err := os.ReadFile(LockPath(p)); err != nil || len(b) != 0 {
		t.Fatalf("file after Release = %q, %v", b, err)
	}
}

func TestReadLock_LiveWithBrokenFile(t *testing.T) {
	p := lockTestPath(t)
	l, err := TryLock(p, LockInfo{PID: 9, Mode: LockForeground})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	if err := os.WriteFile(LockPath(p), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, live, err := ReadLock(p)
	if !live || err == nil || info != (LockInfo{}) {
		t.Fatalf("info=%+v live=%v err=%v", info, live, err)
	}
}

// Update after Release must not write: another process may hold the lock by
// then, and the file text would be about this one.
func TestUpdate_AfterReleaseIsAnError(t *testing.T) {
	p := lockTestPath(t)
	l, err := TryLock(p, LockInfo{PID: 1, Mode: LockForeground})
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	if err := l.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if err := l.Update(LockInfo{PID: 1, Mode: LockBackground}); !errors.Is(err, errLockReleased) {
		t.Errorf("Update = %v, want errLockReleased", err)
	}
	if data, err := os.ReadFile(LockPath(p)); err != nil || len(data) != 0 {
		t.Errorf("lock file = %q (err %v), want empty", data, err)
	}
	var none *Lock
	if err := none.Update(LockInfo{}); !errors.Is(err, errLockReleased) {
		t.Errorf("Update of a nil Lock = %v, want errLockReleased", err)
	}
}

// A session swap can release the lock while the process goes to the
// background. Run with -race.
func TestUpdate_DuringRelease(t *testing.T) {
	for range 50 {
		p := lockTestPath(t)
		l, err := TryLock(p, LockInfo{PID: 1, Mode: LockForeground})
		if err != nil {
			t.Fatalf("TryLock: %v", err)
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := l.Update(LockInfo{PID: 1, Mode: LockBackground, Policy: "park"}); err != nil && !errors.Is(err, errLockReleased) {
				t.Errorf("Update: %v", err)
			}
		})
		wg.Go(func() {
			if err := l.Release(); err != nil {
				t.Errorf("Release: %v", err)
			}
		})
		wg.Wait()
		if data, err := os.ReadFile(LockPath(p)); err != nil || len(data) != 0 {
			t.Fatalf("lock file = %q (err %v), want empty after Release", data, err)
		}
	}
}
