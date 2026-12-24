package launch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Store is the folder holding launch files, inside the data directory.
type Store struct{ Dir string }

// State is what the lock on a launch file says.
type State int

const (
	Waiting State = iota // its supervisor has not started yet
	Active
	Ended
)

// Running is a launch whose agent is running.
type Running struct {
	Path string
	Record
}

// ErrBusy is another Trailmark holding the shared lock for too long.
var ErrBusy = errors.New("another Trailmark is busy starting an agent; try again")

const (
	lockWait = 5 * time.Second
	keepFor  = 24 * time.Hour
)

// lockAll takes the lock common to all launches. Everyone who looks at
// or locks a launch file holds it for that moment, so that looking
// never gets in the way of a supervisor that is starting, and only one
// of several supervisors decides at a time.
func (s Store) lockAll(wait time.Duration) (release func(), err error) {
	f, err := os.OpenFile(filepath.Join(s.Dir, "all.lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(wait); ; time.Sleep(10 * time.Millisecond) {
		err := flock(f, syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if err != syscall.EWOULDBLOCK {
			f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, ErrBusy
		}
	}
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); err != syscall.EINTR {
			return err
		}
	}
}

// Add writes a new launch file, and deletes those of launches that
// ended more than a day ago.
func (s Store) Add(r Record) (string, error) {
	r.Version = Version
	if err := r.check(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	release, err := s.lockAll(lockWait)
	if err != nil {
		return "", err
	}
	defer release()
	s.prune(time.Now().Add(-keepFor))
	f, err := os.CreateTemp(s.Dir, "*"+suffix) // mode 0600
	if err != nil {
		return "", err
	}
	if err := errors.Join(rewrite(f, r), f.Close()); err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("write launch file: %w", err)
	}
	return f.Name(), nil
}

// prune deletes unlocked launch files last written before a time. A
// file that is only a little old may belong to a launch that is
// starting. Call it with the shared lock held.
func (s Store) prune(before time.Time) {
	for _, path := range s.files() {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(before) || locked(path) {
			continue
		}
		os.Remove(path)
	}
}

func (s Store) files() []string {
	files, _ := filepath.Glob(filepath.Join(globEscape(s.Dir), "*"+suffix))
	return files
}

// globEscape makes a folder name match only itself.
func globEscape(dir string) string {
	var out []byte
	for i := range len(dir) {
		switch dir[i] {
		case '*', '?', '[', '\\':
			out = append(out, '\\')
		}
		out = append(out, dir[i])
	}
	return string(out)
}

// locked reports whether an agent holds a launch file. What cannot be
// opened counts as unlocked. Call it with the shared lock held.
func locked(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	return flock(f, syscall.LOCK_EX|syscall.LOCK_NB) == syscall.EWOULDBLOCK
}

// Running lists the launches whose agents are running, whatever their
// action. Files that cannot be read are left out.
func (s Store) Running() ([]Running, error) {
	if _, err := os.Stat(s.Dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	release, err := s.lockAll(lockWait)
	if err != nil {
		return nil, err
	}
	defer release()
	return s.running(), nil
}

func (s Store) running() []Running {
	var out []Running
	for _, path := range s.files() {
		if !locked(path) {
			continue
		}
		if r, err := Read(path); err == nil {
			out = append(out, Running{Path: path, Record: r})
		}
	}
	return out
}

// State says whether one launch has started and ended. A file that is
// gone belongs to a launch that ended.
func (s Store) State(path string) (State, error) {
	release, err := s.lockAll(lockWait)
	if err != nil {
		return Waiting, err
	}
	defer release()
	if locked(path) {
		return Active, nil
	}
	r, err := Read(path)
	switch {
	case err != nil:
		return Ended, nil
	case r.PID == 0:
		return Waiting, nil
	}
	return Ended, nil
}
