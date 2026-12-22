package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
)

// Lock is the writing lock, .loremd/lock. It's created with an exclusive create,
// like git's index.lock, because flock can't outlive a print-mode session and
// isn't reliably exclusive across bind mounts (architecture decision 26).
type Lock struct {
	Holder    string    `toml:"holder"`
	Operation string    `toml:"operation"`
	Since     time.Time `toml:"since"`
}

func (l *Lock) String() string {
	s := l.Holder
	if l.Operation != "" {
		s += ", " + l.Operation
	}
	if !l.Since.IsZero() {
		s += ", since " + l.Since.Format(time.RFC3339)
	}
	return s
}

// LockedError means another holder has the lock. It's never taken over automatically:
// process and host checks mean nothing across containers.
type LockedError struct{ Lock *Lock }

func (e *LockedError) Error() string {
	return fmt.Sprintf("the wiki is locked by %s; if that lock is stale, rerun with --force", e.Lock)
}

func (w *Wiki) lockPath() string { return filepath.Join(w.Root, ".loremd", "lock") }

func holder() string {
	name := "unknown"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	host, _ := os.Hostname()
	return fmt.Sprintf("%s@%s (pid %d)", name, host, os.Getpid())
}

// Lock takes the lock for op, failing fast with *LockedError if it's held.
func (w *Wiki) Lock(op string) error {
	if err := os.MkdirAll(filepath.Dir(w.lockPath()), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(w.lockPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return &LockedError{w.readLock()}
	}
	if err != nil {
		return err
	}
	encErr := toml.NewEncoder(f).Encode(Lock{Holder: holder(), Operation: op, Since: time.Now().UTC().Truncate(time.Second)})
	if err := errors.Join(encErr, f.Close()); err != nil {
		os.Remove(w.lockPath())
		return err
	}
	return nil
}

func (w *Wiki) readLock() *Lock {
	var l Lock
	if _, err := toml.DecodeFile(w.lockPath(), &l); err != nil {
		// An unreadable lock is still a lock; say so rather than guess its holder.
		return &Lock{Holder: "an unreadable lock at " + w.lockPath()}
	}
	return &l
}

// Unlock releases the lock.
func (w *Wiki) Unlock() error {
	return os.Remove(w.lockPath())
}

// BreakLock removes whoever's lock is held and returns it, or nil if none was.
func (w *Wiki) BreakLock() (*Lock, error) {
	if _, err := os.Stat(w.lockPath()); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	held := w.readLock()
	return held, w.Unlock()
}
