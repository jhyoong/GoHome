package session

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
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
}

// ErrLocked means another gohome process holds the session lock.
var ErrLocked = errors.New("the session is open in another gohome process")

const (
	// A probe of ReadLock can briefly collide with TryLock, so TryLock tries
	// a few times before it gives up.
	tryLockAttempts = 10
	tryLockWait     = 10 * time.Millisecond
	// A live holder may be in the middle of Update.
	readLockAttempts = 5
	readLockWait     = 10 * time.Millisecond
)

// Lock is a held session lock. The OS frees it when the process dies.
type Lock struct {
	f *os.File
}

// LockPath returns the lock file of a session file: <dir>/<name>.lock for
// <dir>/<name>.jsonl.
func LockPath(sessionPath string) string {
	return strings.TrimSuffix(sessionPath, ".jsonl") + ".lock"
}

// TryLock takes the lock of a session and writes info into the lock file. It
// returns ErrLocked when another holder has the lock.
func TryLock(sessionPath string, info LockInfo) (*Lock, error) {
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
	l := &Lock{f: f}
	if err := l.Update(info); err != nil {
		_ = l.Release()
		return nil, err
	}
	return l, nil
}

// Update replaces the text in the lock file. Updated is set to the current
// time when it is zero.
func (l *Lock) Update(info LockInfo) error {
	if info.Updated.IsZero() {
		info.Updated = time.Now().UTC()
	}
	data, err := json.Marshal(info)
	if err != nil {
		return err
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
	if l == nil || l.f == nil {
		return nil
	}
	f := l.f
	l.f = nil
	truncErr := f.Truncate(0)
	unlockErr := unlockFile(f)
	closeErr := f.Close()
	return errors.Join(truncErr, unlockErr, closeErr)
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
