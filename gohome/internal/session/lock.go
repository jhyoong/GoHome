package session

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type LockMode string

const (
	LockForeground LockMode = "foreground"
	LockBackground LockMode = "background"
)

type LockInfo struct {
	PID     int       `json:"pid"`
	Mode    LockMode  `json:"mode"`
	Policy  string    `json:"policy,omitempty"`
	Updated time.Time `json:"updated"`
	Host    string    `json:"host"`
}

func Hostname() string {
	name, _ := os.Hostname()
	return name
}

var ErrLocked = errors.New("the session is open in another gohome process")

var ErrNoLocks = errors.New("file locks are not supported")

var errLockReleased = errors.New("the session lock is not held")

const (
	tryLockAttempts  = 10
	tryLockWait      = 10 * time.Millisecond
	readLockAttempts = 5
	readLockWait     = 10 * time.Millisecond
)

type Lock struct {
	path string

	mu sync.Mutex
	f  *os.File
}

func LockPath(sessionPath string) string {
	return strings.TrimSuffix(sessionPath, ".jsonl") + ".lock"
}

func TryLock(sessionPath string, info LockInfo) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(LockPath(sessionPath), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for i := 0; ; i++ {
		err = tryLockFile(f, true)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrLocked) || i == tryLockAttempts-1 {
			_ = f.Close()
			return nil, err
		}
		time.Sleep(tryLockWait)
	}
	l := &Lock{f: f, path: sessionPath}
	if err := l.Update(info); err != nil {
		_ = l.Release()
		return nil, err
	}
	return l, nil
}

func (l *Lock) Update(info LockInfo) error {
	if l == nil {
		return errLockReleased
	}
	info.Updated = time.Now().UTC()
	if info.Host == "" {
		info.Host = Hostname()
	}
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return errLockReleased
	}
	if err := l.f.Truncate(0); err != nil {
		return err
	}
	_, err = l.f.WriteAt(data, 0)
	return err
}

func (l *Lock) Release() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	f := l.f
	l.f = nil
	truncErr := f.Truncate(0)
	unlockErr := unlockFile(f)
	closeErr := f.Close()
	return errors.Join(truncErr, unlockErr, closeErr)
}

func (l *Lock) ReleaseOrLog() {
	if err := l.Release(); err != nil {
		slog.Warn("session: lock release failed", "path", l.path, "err", err)
	}
}

func (l *Lock) holds(path string) bool {
	if l == nil || l.path != path {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f != nil
}

func (l *Lock) releaseAndRemove() {
	path := LockPath(l.path)
	err := os.Remove(path)
	l.ReleaseOrLog()
	if err != nil {
		err = os.Remove(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("session: lock file not removed", "path", path, "err", err)
	}
}

func ReadLock(sessionPath string) (info LockInfo, live bool, err error) {
	f, err := os.Open(LockPath(sessionPath))
	if errors.Is(err, os.ErrNotExist) {
		return LockInfo{}, false, nil
	}
	if err != nil {
		return LockInfo{}, false, err
	}
	defer func() { _ = f.Close() }()

	switch err := tryLockFile(f, false); {
	case err == nil:
		_ = unlockFile(f)
		info, _ = readLockInfo(f)
		return info, false, nil
	case !errors.Is(err, ErrLocked):
		return LockInfo{}, false, err
	}

	for i := 0; ; i++ {
		info, err = readLockInfo(f)
		if err == nil {
			return info, true, nil
		}
		if i == readLockAttempts-1 {
			return LockInfo{}, true, err
		}
		time.Sleep(readLockWait)
	}
}

func readLockInfo(f *os.File) (LockInfo, error) {
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return LockInfo{}, err
	}
	var info LockInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return LockInfo{}, err
	}
	return info, nil
}
