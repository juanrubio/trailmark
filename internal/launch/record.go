// Package launch starts coding agents and knows which ones it started.
//
// Each launch is one file in Trailmark's data directory. A supervisor,
// a second copy of Trailmark, reads it, starts the agent without a
// shell, and holds a lock on the file while the agent runs. The lock
// says whether a launch is running; the file alone says nothing.
package launch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

// Version is the format of launch files. Trailmark can be updated while
// it is open, so the copy that reads a file may not be the one that
// wrote it.
const Version = 1

const (
	suffix  = ".launch"
	maxFile = 1 << 20
)

// ErrVersion is a launch file written by another version of Trailmark.
var ErrVersion = errors.New("Trailmark was updated while it was open. Restart it and try again.")

// Record is what a supervisor needs to start one agent.
type Record struct {
	Version   int                      `json:"version"`
	Action    continuation.Action      `json:"action"`
	Provider  model.Provider           `json:"provider"`
	Store     string                   `json:"store"`
	SessionID string                   `json:"session_id"`
	Program   string                   `json:"program"` // absolute path
	Args      []string                 `json:"args"`    // the program's name first
	Dir       string                   `json:"dir"`
	Env       []continuation.EnvChange `json:"env,omitempty"`
	// Anyway starts the agent even if the conversation is already open.
	Anyway bool   `json:"anyway,omitempty"`
	Return Return `json:"return"`

	// Written by the supervisor.
	PID      int `json:"pid,omitempty"`
	AgentPID int `json:"agent_pid,omitempty"`
}

// Conversation is the one the launch was prepared from.
func (r Record) Conversation() Conversation {
	return Conversation{Provider: r.Provider, Store: r.Store, SessionID: r.SessionID, Dir: r.Dir}
}

// Return says how to bring the user back once the agent has ended.
type Return struct {
	Tmux string `json:"tmux,omitempty"` // the tmux program; empty when not in tmux
	// Inside tmux, the client is switched back to Trailmark's pane.
	Client    string `json:"client,omitempty"`
	ClientPID int    `json:"client_pid,omitempty"`
	Pane      string `json:"pane,omitempty"`
	// Outside tmux, the client on Trailmark's terminal is detached.
	Terminal uint64 `json:"terminal,omitempty"`
}

// variables are the only ones a launch may change.
var variables = []string{"HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR"}

func (r Record) check() error {
	switch {
	case r.Version != Version:
		return ErrVersion
	case !filepath.IsAbs(r.Program) || !filepath.IsAbs(r.Dir) || len(r.Args) == 0:
		return errors.New("not a valid launch file")
	}
	for _, e := range r.Env {
		if !slices.Contains(variables, e.Name) {
			return errors.New("not a valid launch file")
		}
	}
	return nil
}

// Read reads a launch file: a private regular file of this user, not
// reached through a symlink.
func Read(path string) (Record, error) {
	f, r, err := open(path)
	if err != nil {
		return Record{}, err
	}
	f.Close()
	return r, nil
}

func open(path string) (*os.File, Record, error) {
	if !filepath.IsAbs(path) || !strings.HasSuffix(path, suffix) {
		return nil, Record{}, errors.New("not a launch file")
	}
	// O_NONBLOCK so that opening a pipe cannot hang.
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, Record{}, err
	}
	r, err := decode(f)
	if err != nil {
		f.Close()
		return nil, Record{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return f, r, nil
}

func decode(f *os.File) (Record, error) {
	info, err := f.Stat()
	if err != nil {
		return Record{}, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || info.Size() > maxFile || !ok || int(owner.Uid) != os.Geteuid() {
		return Record{}, errors.New("not a private launch file")
	}
	data, err := io.ReadAll(io.NewSectionReader(f, 0, maxFile))
	if err != nil {
		return Record{}, err
	}
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return Record{}, errors.New("not a valid launch file")
	}
	return r, r.check()
}

// rewrite replaces an open launch file's content.
func rewrite(f *os.File, r Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.WriteAt(data, 0)
	return err
}
