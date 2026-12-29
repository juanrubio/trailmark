package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/tmux"
)

// opener starts prepared commands. Its methods run in commands, off the
// update path, and take no part in deciding what the user is asked.
type opener interface {
	// check finds out where a command would open, and whether its
	// conversation is open already.
	check(ctx context.Context, r openRequest) openCheck
	// open opens it there, unless the place is no longer the one shown.
	open(ctx context.Context, r openRequest, shown openCheck, where openWhere) openResult
	// show goes to a window that is open already.
	show(ctx context.Context, at tmux.Window) openResult
	// windows lists every pane on the tmux server, and the agents in
	// them. stores says where conversations are kept.
	windows(ctx context.Context, stores []launch.Conversation) ([]tmuxPane, error)
	// state says whether a launch is still running.
	state(path string) launch.State
}

type openWhere int

const (
	openTmux openWhere = iota
	openHere           // in Trailmark's own terminal
)

// openRequest is one command to open, from a sheet.
type openRequest struct {
	prepared      continuation.Prepared
	store         string
	anyway        bool         // even if the conversation is already open
	width, height int          // of the terminal
	before        func() error // makes what the command needs, or nil
}

// openCheck is what the sheet shows about opening.
type openCheck struct {
	reason     string // why the command cannot be opened, or ""
	tmux       bool   // whether it can open in tmux
	tmuxReason string // why not, where the user may want to know
	dest       tmux.Destination
	found      launch.Found
	at         *tmux.Pane // where the conversation is open, if in tmux
}

// openResult is what came of opening or showing.
type openResult struct {
	changed *openCheck      // the place moved: nothing was opened
	run     tea.ExecCommand // still to run, and needs the terminal
	failed  string          // what to say if that cannot run
	launch  string          // the launch file, to watch
	notice  string
	err     error
}

type openCheckedMsg struct {
	seq   int
	check openCheck
}

type openedMsg struct {
	seq    int
	result openResult
}
