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

// LockMode says how the process that holds a session lock runs the session.
type LockMode string

const (
	LockForeground LockMode = "foreground"
	LockBackground LockMode = "background"
)

// LockInfo is the display text kept in a lock file. The OS lock, not this
// text, says whether a process holds the session.
type LockInfo struct {
	PID     int       `json:"pid"`
	Mode    LockMode  `json:"mode"`
	Policy  string    `json:"policy,omitempty"` // background only: park, deny, auto, yolo
	Updated time.Time `json:"updated"`
	// Host is the host name of the holder. Containers and hosts that share the
	// folder have their own pids. TryLock and Update set it when it is "".
	Host string `json:"host"`
}

// Hostname returns the host name for LockInfo.Host, or "" when there is none.
func Hostname() string {
	name, _ := os.Hostname()
	return name
}

// ErrLocked means another gohome process holds the session lock.
var ErrLocked = errors.New("the session is open in another gohome process")

// ErrNoLocks means the file system of the session folder has no file locks.
var ErrNoLocks = errors.New("file locks are not supported")

// errLockReleased is returned by Update when the lock is not held any more.
var errLockReleased = errors.New("the session lock is not held")

const (
	// A probe of ReadLock can briefly collide with TryLock, so TryLock tries
	// a few times before it gives up.
	tryLockAttempts = 10
	tryLockWait     = 10 * time.Millisecond
	// A live holder may be in the middle of Update.
	readLockAttempts = 5
	readLockWait     = 10 * time.Millisecond
)

// Lock is a held session lock. The OS frees it when the process dies. It is
// safe for concurrent use: a session swap can release it while the process goes
// to the background.
type Lock struct {
	path string // the session file

	mu sync.Mutex
	f  *os.File // nil after Release
}

// LockPath returns the lock file of a session file: <dir>/<name>.lock for
// <dir>/<name>.jsonl.
func LockPath(sessionPath string) string {
	return strings.TrimSuffix(sessionPath, ".jsonl") + ".lock"
}

// TryLock takes the lock of a session and writes info into the lock file. It
// returns ErrLocked when another holder has the lock. Like OpenWriter it
// creates the folder as needed, because the lock comes before the writer.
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

// Update replaces the text in the lock file, with the current time in Updated.
// After Release it writes nothing and returns an error.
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

// Release empties the lock file, unlocks it and closes it. The file stays. A
// nil Lock or a second call does nothing.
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

// ReleaseOrLog releases l, which may be nil. A failure is only logged: the OS
// frees the lock when the process ends.
func (l *Lock) ReleaseOrLog() {
	if err := l.Release(); err != nil {
		slog.Warn("session: lock release failed", "path", l.path, "err", err)
	}
}

// holds reports whether l is held and is the lock of the session at path. A
// nil Lock holds nothing.
func (l *Lock) holds(path string) bool {
	if l == nil || l.path != path {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f != nil
}

// releaseAndRemove removes the lock file and releases l, for a session whose
// files are gone. A process that was waiting for this lock then finds no
// session file to load.
func (l *Lock) releaseAndRemove() {
	path := LockPath(l.path)
	err := os.Remove(path)
	l.ReleaseOrLog()
	if err != nil {
		// Windows cannot remove an open file, so try again now it is closed.
		err = os.Remove(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("session: lock file not removed", "path", path, "err", err)
	}
}

// ReadLock reports whether a process holds the session lock, and what the
// lock file says. The probe takes a shared lock, so two probes never see each
// other as a holder, and it does not create the file.
//
// A holder that cannot be read (Update in progress) gives live true, a zero
// LockInfo and an error. A lock nobody holds gives live false and no error,
// whatever the file holds.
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
		// Nobody holds it. The file is only a leftover hint.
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
