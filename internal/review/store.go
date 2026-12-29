// Package review prepares the past sessions of a project for a person's
// own agent to read, and remembers what was read.
//
// Trailmark writes a folder for each review. The agent reads it and
// writes its findings there. What counts as read comes only from a
// record that Trailmark keeps elsewhere, as an agent can change its
// folder and a log can change during a review.
package review

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

// Store is the folder that holds the reviews:
//
//	open/<review>/                  what the agent reads, during a review
//	projects/<project>/<review>.json      what Trailmark gave to a review
//	projects/<project>/<date>-<review>.md its findings and marks
//	projects/<project>/marks.json         what was read
type Store struct{ Dir string }

// Location is beside Trailmark's data folder, which the user may delete
// at any time, and not in it.
func Location() (Store, error) {
	data, err := config.DataDir()
	if err != nil {
		return Store{}, err
	}
	data, err = filepath.Abs(data)
	if err != nil {
		return Store{}, fmt.Errorf("locate the reviews: %w", err)
	}
	return Store{Dir: data + "-reviews"}, nil
}

var (
	// ErrChanged is an index that no longer holds what a plan counted.
	ErrChanged = errors.New("the sessions changed since they were counted")
	// ErrOpen is a review that its agent has not set to finished.
	ErrOpen = errors.New("the review is not finished")
	// ErrVersion is a file written by a newer Trailmark.
	ErrVersion = errors.New("the reviews of this project were written by a newer version of Trailmark")
	// ErrBusy is another Trailmark that holds the lock for too long.
	ErrBusy = errors.New("another Trailmark is busy with the reviews of this project; try again")
)

// version is the format of the files that Trailmark keeps.
const version = 1

func (s Store) openDir() string             { return filepath.Join(s.Dir, "open") }
func (s Store) folder(review string) string { return filepath.Join(s.openDir(), review) }
func (s Store) projectDir(key string) string {
	return filepath.Join(s.Dir, "projects", key)
}

// newReview names a review, so that no text from a log is in a command.
func newReview() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validReview(name string) bool {
	b, err := hex.DecodeString(name)
	return err == nil && len(b) == 16 && hex.EncodeToString(b) == name
}

// record is what Trailmark gave to one review.
type record struct {
	Version  int            `json:"version"`
	Review   string         `json:"review"`
	Name     string         `json:"name"` // of the project
	Dir      string         `json:"dir"`  // where the agent started
	Created  time.Time      `json:"created"`
	Agent    model.Provider `json:"agent"`
	All      bool           `json:"all,omitempty"` // everything is read again
	Sessions []given        `json:"sessions"`
	Finished *time.Time     `json:"finished,omitempty"`
	Ended    time.Time      `json:"ended,omitzero"` // the last change of the findings that were saved
	Findings []Finding      `json:"findings,omitempty"`
	NotFound int            `json:"not_found,omitempty"`
	Unread   int            `json:"unread,omitempty"`
}

// identity says which session something came from.
type identity struct {
	Harness model.Provider `json:"harness"`
	Store   string         `json:"store"`
	Log     string         `json:"log"`
	ID      string         `json:"id"`
}

// given is one session as it was given to a review.
type given struct {
	identity
	Number int         `json:"number"` // in this review
	At     time.Time   `json:"at"`     // its first new message
	Files  []givenFile `json:"files"`
	Needs  *need       `json:"needs,omitempty"`
}

// givenFile is one conversation file, up to a message.
type givenFile struct {
	Name string `json:"name"`
	Last int    `json:"last"`
	Hash chain  `json:"hash"` // of all messages of the session up to Last
}

// need is another session of the review that shows the start of this one.
type need struct {
	Number  int `json:"number"`
	Message int `json:"message"`
}

// marks is what was read of a project.
type marks struct {
	Version int   `json:"version"`
	Last    *Last `json:"last,omitempty"`
	// Again is when the user began to read everything again. That can
	// take several reviews, so marks of earlier ones no longer count.
	Again    time.Time `json:"again,omitzero"`
	Sessions []mark    `json:"sessions,omitempty"`
}

// mark says that a session was read up to a message. It is valid while
// the messages up to there have that hash.
type mark struct {
	identity
	Message int       `json:"message"`
	Hash    chain     `json:"hash"`
	Start   time.Time `json:"start"`         // of the review that read it
	Own     bool      `json:"own,omitempty"` // the conversation of a review
}

// Last is the last finished review of a project.
type Last struct {
	Date     time.Time      `json:"date"`
	Agent    model.Provider `json:"agent"`
	Findings int            `json:"findings"`
	// File holds the findings. In marks.json it is a name only.
	File string `json:"file"`
}

// NewFolder names the folder of a new review, for a command that is
// shown before Write makes the folder.
func (s Store) NewFolder() (string, error) {
	review, err := newReview()
	if err != nil {
		return "", err
	}
	return s.folder(review), nil
}

func (s Store) readMarks(key string) (marks, error) {
	m := marks{Version: version}
	err := readJSON(filepath.Join(s.projectDir(key), "marks.json"), &m)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	return m, err
}

// records returns the reviews of a project, by name.
func (s Store) records(key string) (map[string]record, error) {
	files, err := os.ReadDir(s.projectDir(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]record{}
	for _, f := range files {
		name := f.Name()
		if filepath.Ext(name) != ".json" || !validReview(name[:len(name)-len(".json")]) {
			continue
		}
		name = name[:len(name)-len(".json")]
		r, err := s.readRecord(key, name)
		if err != nil {
			return nil, err
		}
		out[name] = r
	}
	return out, nil
}

func (s Store) readRecord(key, review string) (record, error) {
	var r record
	err := readJSON(filepath.Join(s.projectDir(key), review+".json"), &r)
	return r, err
}

func (s Store) writeRecord(key string, r record) error {
	return writeJSON(filepath.Join(s.projectDir(key), r.Review+".json"), r)
}

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var format struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(data, &format) == nil && format.Version > version {
		return ErrVersion
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(path, append(data, '\n'))
}

// replaceFile writes a private file in one step: a full disk or a crash
// leaves the old one.
func replaceFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

const lockWait = 5 * time.Second

// lock keeps other copies of Trailmark from changing the reviews of a
// project, and makes its folder.
func (s Store) lock(key string) (release func(), err error) {
	dir := s.projectDir(key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Earlier or by hand, it may have been made readable for others.
	if err := os.Chmod(s.Dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(lockWait); ; time.Sleep(10 * time.Millisecond) {
		switch err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); {
		case err == nil:
			return func() { f.Close() }, nil
		case err != syscall.EWOULDBLOCK && err != syscall.EINTR:
			f.Close()
			return nil, err
		case time.Now().After(deadline):
			f.Close()
			return nil, ErrBusy
		}
	}
}

// readOwn reads a file that an agent wrote: a regular file, not reached
// through a link, of at most max bytes. It also returns when the file
// was changed.
func readOwn(path string, max int64) ([]byte, time.Time, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	switch {
	case err != nil:
		return nil, time.Time{}, err
	case !info.Mode().IsRegular():
		return nil, time.Time{}, fmt.Errorf("%s is not a file", path)
	case info.Size() > max:
		return nil, time.Time{}, fmt.Errorf("%s is too large", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, max))
	return data, info.ModTime(), err
}
