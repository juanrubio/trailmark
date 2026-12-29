package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/project"
	"github.com/juanrubio/trailmark/internal/tmux"
)

// systemOpener opens conversations with the programs on this computer.
type systemOpener struct {
	self     string // Trailmark's own program
	store    launch.Store
	home     string // with symlinks resolved, for resolvePath
	environ  func() []string
	terminal func() (uint64, error)
	proc     string
}

func newSystemOpener(home string) (*systemOpener, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	store, err := launchStore()
	if err != nil {
		return nil, err
	}
	return &systemOpener{
		self: self, store: store, home: home, environ: os.Environ,
		terminal: func() (uint64, error) { return tmux.TerminalID(os.Stdout) }, proc: "/proc",
	}, nil
}

func launchStore() (launch.Store, error) {
	data, err := config.DataDir()
	if err != nil {
		return launch.Store{}, err
	}
	data, err = filepath.Abs(data)
	return launch.Store{Dir: filepath.Join(data, "launches")}, err
}

func (o *systemOpener) lookup(name string) (value string, set bool) {
	for _, e := range o.environ() {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			value, set = v, true
		}
	}
	return value, set
}

// tmuxPlace is tmux as seen from this terminal.
type tmuxPlace struct {
	tmux.Tmux
	inside bool
	client tmux.Client // the terminal to switch, when inside
}

func (o *systemOpener) tmux(ctx context.Context) (tmuxPlace, error) {
	path, _ := o.lookup("PATH")
	t, err := tmux.Find(ctx, path, o.environ())
	if err != nil {
		return tmuxPlace{}, err
	}
	pane, _ := o.lookup("TMUX_PANE")
	if terminal, err := o.terminal(); err == nil {
		if client, ok := t.Inside(ctx, pane, terminal); ok {
			return tmuxPlace{Tmux: t, inside: true, client: client}, nil
		}
	}
	return tmuxPlace{Tmux: t.Outside()}, nil
}

func (o *systemOpener) check(ctx context.Context, r openRequest) openCheck {
	c, _ := o.look(ctx, r)
	return c
}

func (o *systemOpener) look(ctx context.Context, r openRequest) (openCheck, tmuxPlace) {
	path, _ := o.lookup("PATH")
	if _, err := launch.FindProgram(r.prepared.Args[0], path); err != nil {
		return openCheck{reason: err.Error()}, tmuxPlace{}
	}
	if info, err := os.Stat(o.self); err != nil || !info.Mode().IsRegular() {
		return openCheck{reason: launch.ErrVersion.Error()}, tmuxPlace{}
	}
	var c openCheck
	place, err := o.tmux(ctx)
	if err == nil {
		var sessions []tmux.Session
		if sessions, err = place.Sessions(ctx); err == nil {
			dir := r.prepared.TargetDir
			top := project.Resolve(dir, o.home).Top
			if top == "" {
				top = dir
			}
			c.tmux = true
			c.dest = tmux.Choose(sessions, tmux.SessionName(top), func(path string) bool { return sameProject(path, dir, o.home) })
		}
	}
	if err != nil && !errors.Is(err, tmux.ErrMissing) {
		c.tmuxReason = sentence(err)
	}
	if r.prepared.Action != continuation.Resume {
		return c, place
	}
	running, _ := o.store.Running() // the supervisor looks again, and decides
	c.found = launch.Check(launch.Conversation{
		Provider: r.prepared.Provider, Store: r.store, SessionID: r.prepared.SessionID, Dir: r.prepared.TargetDir,
	}, running, o.proc)
	if c.found.Open && c.tmux {
		c.at = o.paneOf(ctx, place, c.found.PID)
	}
	return c, place
}

// paneOf finds the pane a process runs in, or nil.
func (o *systemOpener) paneOf(ctx context.Context, place tmuxPlace, pid int) *tmux.Pane {
	panes, err := place.Panes(ctx)
	if err != nil {
		return nil
	}
	for _, ancestor := range launch.Ancestors(o.proc, pid) {
		for _, p := range panes {
			if p.PID == ancestor && !p.Dead {
				return &p
			}
		}
	}
	return nil
}

func (o *systemOpener) open(ctx context.Context, r openRequest, shown openCheck, where openWhere) openResult {
	now, place := o.look(ctx, r)
	moved := where == openTmux && (!now.tmux || now.dest != shown.dest)
	if now.reason != "" || moved || now.found.Open && !r.anyway {
		return openResult{changed: &now}
	}
	path, _ := o.lookup("PATH")
	program, err := launch.FindProgram(r.prepared.Args[0], path)
	if err != nil {
		return openResult{err: err}
	}
	p := r.prepared
	record := launch.Record{
		Action: p.Action, Provider: p.Provider, Store: r.store, SessionID: p.SessionID,
		Program: program, Args: p.Args, Dir: p.TargetDir, Env: append(o.homes(), p.Env...), Anyway: r.anyway,
	}
	if where == openHere {
		file, err := o.store.Add(record)
		if err != nil {
			return openResult{err: err}
		}
		return openResult{run: launch.DirectCommand(o.self, file), launch: file, failed: "The conversation could not be opened here"}
	}
	return o.openInTmux(ctx, r, record, now, place)
}

func (o *systemOpener) openInTmux(ctx context.Context, r openRequest, record launch.Record, now openCheck, place tmuxPlace) openResult {
	record.Return.Tmux = place.Program
	if place.inside {
		pane, _ := o.lookup("TMUX_PANE")
		record.Return.Client, record.Return.ClientPID, record.Return.Pane = place.client.Name, place.client.PID, pane
	} else if terminal, err := o.terminal(); err == nil {
		record.Return.Terminal = terminal
	}
	file, err := o.store.Add(record)
	if err != nil {
		return openResult{err: err}
	}
	args := []string{o.self, launch.Argument, file}
	var window tmux.Window
	if now.dest.SessionID == "" {
		window, err = place.Create(ctx, now.dest.Name, record.Args[0], record.Dir, r.width, r.height, args)
	} else {
		window, err = place.AddWindow(ctx, now.dest.SessionID, record.Args[0], record.Dir, args)
	}
	switch {
	case errors.Is(err, tmux.ErrDuplicate):
		again := o.check(ctx, r)
		return openResult{changed: &again}
	case errors.Is(err, tmux.ErrNoAnswer):
		return openResult{launch: file, notice: sentence(err) + " The conversation may have opened; check before trying again."}
	case err != nil:
		return openResult{err: err}
	}
	result := o.goTo(ctx, place, window,
		fmt.Sprintf("The conversation is open in tmux session %q, but it could not be shown here", now.dest.Name),
		fmt.Sprintf("Opened in tmux session %q.", now.dest.Name))
	result.launch = file
	return result
}

// goTo shows a window in this terminal. unseen is what to say if that
// fails, and shown is what to say if it does not.
func (o *systemOpener) goTo(ctx context.Context, place tmuxPlace, window tmux.Window, unseen, shown string) openResult {
	if !place.inside {
		return openResult{run: &attachCommand{cmd: place.Attach(window)}, failed: unseen}
	}
	if place.client.Name == "" {
		return openResult{notice: unseen + "."}
	}
	if err := place.Switch(ctx, place.client.Name, window.Target()); err != nil {
		return openResult{notice: unseen + ": " + sentence(err)}
	}
	return openResult{notice: shown}
}

var errWindowGone = errors.New("that window has closed")

func (o *systemOpener) show(ctx context.Context, at tmux.Window) openResult {
	place, err := o.tmux(ctx)
	if err != nil {
		return openResult{err: err}
	}
	panes, err := place.Panes(ctx)
	if err != nil {
		return openResult{err: err}
	}
	for _, p := range panes {
		if p.Window == at {
			return o.goTo(ctx, place, at, fmt.Sprintf("tmux session %q could not be shown here", p.SessionName), "")
		}
	}
	return openResult{err: errWindowGone}
}

func (o *systemOpener) windows(ctx context.Context, stores []launch.Conversation) ([]tmuxPane, error) {
	place, err := o.tmux(ctx)
	if err != nil {
		return nil, err
	}
	panes, err := place.Panes(ctx)
	if err != nil || len(panes) == 0 {
		return nil, err
	}
	running, _ := o.store.Running() // without them, less is known
	agents := launch.Agents(stores, running, o.proc)
	above := make([][]int, len(agents))
	for i, a := range agents {
		above[i] = launch.Ancestors(o.proc, a.PID)
	}
	out := make([]tmuxPane, len(panes))
	for i, p := range panes {
		out[i].Pane = p
		// An agent can start another: the one nearest to the pane counts.
		nearest := -1
		for j, a := range agents {
			distance := slices.Index(above[j], p.PID)
			closer := nearest < 0 || distance < nearest || distance == nearest && out[i].agent.SessionID == ""
			if distance >= 0 && closer && !p.Dead {
				nearest, out[i].agent = distance, &a
			}
		}
	}
	return out, nil
}

func (o *systemOpener) state(path string) launch.State {
	state, err := o.store.State(path)
	if err != nil {
		return launch.Active // ask again later
	}
	return state
}

// homes are Trailmark's own values of the variables that decide where a
// harness looks. A tmux server has its own, from when it was started.
func (o *systemOpener) homes() []continuation.EnvChange {
	var out []continuation.EnvChange
	for _, name := range []string{"HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		value, set := o.lookup(name)
		out = append(out, continuation.EnvChange{Name: name, Value: value, Unset: !set})
	}
	return out
}

// attachCommand shows a tmux window in this terminal until the user
// detaches. It is a tea.ExecCommand.
type attachCommand struct {
	cmd *exec.Cmd
}

// tmux needs the terminal itself, as an agent does.
func (a *attachCommand) SetStdin(io.Reader)  {}
func (a *attachCommand) SetStdout(io.Writer) {}
func (a *attachCommand) SetStderr(io.Writer) {}

func (a *attachCommand) Run() error {
	var message bytes.Buffer
	a.cmd.Stdin, a.cmd.Stdout, a.cmd.Stderr = os.Stdin, os.Stdout, &message
	if !term.IsTerminal(os.Stdin.Fd()) {
		terminal, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return err
		}
		defer terminal.Close()
		a.cmd.Stdin = terminal
	}
	err := a.cmd.Run()
	if said := strings.TrimSpace(message.String()); err != nil && said != "" {
		return errors.New(said)
	}
	// tmux also fails when its server ends while it is shown.
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return nil
	}
	return err
}

// sameProject reports whether two folders belong to one checkout, or
// outside Git are one folder. A linked worktree is a checkout of its
// own, and so is a repository inside another.
func sameProject(a, b, home string) bool {
	one, two := project.Resolve(a, home), project.Resolve(b, home)
	if one.Missing || two.Missing || (one.Top == "") != (two.Top == "") {
		return false
	}
	if one.Top != "" {
		a, b = one.Top, two.Top
	}
	return config.Canonical(a) == config.Canonical(b)
}

func sentence(err error) string { return strings.TrimSuffix(err.Error(), ".") + "." }
