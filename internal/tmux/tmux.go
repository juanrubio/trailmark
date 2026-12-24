// Package tmux runs the few tmux commands Trailmark needs. It only ever
// runs the tmux program itself, never a wrapper around it.
//
// Folder names and session names are not trusted. tmux expands formats,
// and runs commands inside them, in some arguments: a folder is therefore
// never passed as an argument, sessions are targeted by ID, and text is
// read by its length.
package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Tmux is a tmux program and the environment that says which server it
// talks to.
type Tmux struct {
	Program string
	Env     []string

	patience time.Duration // how long to wait for an answer; 0 is the default
}

const defaultPatience = 5 * time.Second

var (
	// ErrMissing is no tmux on the PATH.
	ErrMissing = errors.New("tmux is not installed, or not on your PATH.")
	// ErrNoAnswer is a command that did not end in time. What it asked
	// for may have happened.
	ErrNoAnswer = errors.New("tmux did not answer")
	// ErrDuplicate is a new session whose name was taken meanwhile.
	ErrDuplicate = errors.New("a tmux session with that name already exists")

	errNoServer = errors.New("no tmux server is running")
)

// Session is one tmux session. Path is the folder it was created in.
type Session struct{ ID, Name, Path string }

// Window is a place to go to: a window can be in several sessions.
type Window struct{ SessionID, WindowID, PaneID string }

// Target names the window for tmux.
func (w Window) Target() string { return w.SessionID + ":" + w.WindowID + "." + w.PaneID }

// Pane is one pane, listed once for each session its window is in.
type Pane struct {
	Window
	SessionName  string
	WindowIndex  int
	WindowActive bool // the session's current window
	PaneActive   bool // the window's current pane
	Dead         bool // its program has ended
	PID          int  // of the program it was started with
	Command      string
	Path         string
	Attached     int // terminals showing the session
	Activity     time.Time
}

// Client is a terminal attached to tmux. PaneID is what it shows.
type Client struct {
	Name, TTY, PaneID string
	PID               int
}

// Find finds tmux on a PATH and checks its version. env is what decides
// which server it talks to.
func Find(ctx context.Context, path string, env []string) (Tmux, error) {
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		program, err := exec.LookPath(filepath.Join(dir, "tmux"))
		if err != nil {
			continue
		}
		t := Tmux{Program: program, Env: env}
		version, err := t.run(ctx, "", "-V")
		if err != nil {
			return Tmux{}, err
		}
		if version = strings.TrimSpace(version); tooOld(version) {
			return Tmux{}, fmt.Errorf("%s is too old. Trailmark needs 3.2 or newer.", version)
		}
		return t, nil
	}
	return Tmux{}, ErrMissing
}

var released = regexp.MustCompile(`^tmux (?:next-)?(\d+)\.(\d+)`)

// tooOld reports a version before 3.2, which cannot give the length of
// a text. A version that is not a release number passes.
func tooOld(version string) bool {
	m := released.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major < 3 || major == 3 && minor < 2
}

// Outside is tmux for a Trailmark that does not run in it: the server
// is then the user's default one.
func (t Tmux) Outside() Tmux {
	t.Env = slices.DeleteFunc(slices.Clone(t.Env), func(e string) bool {
		return strings.HasPrefix(e, "TMUX=") || strings.HasPrefix(e, "TMUX_PANE=")
	})
	return t
}

// run runs one tmux command in a folder, and returns what it printed.
func (t Tmux) run(ctx context.Context, dir string, args ...string) (string, error) {
	patience := t.patience
	if patience == 0 {
		patience = defaultPatience
	}
	limited, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	cmd := exec.CommandContext(limited, t.Program, escape(args)...)
	cmd.Args[0] = "tmux"
	cmd.Env = slices.Clone(t.Env)
	if dir != "" {
		// tmux takes the folder of a new session or window from here.
		// It prefers PWD, as long as that is the same folder.
		cmd.Dir, cmd.Env = dir, append(cmd.Env, "PWD="+dir)
	}
	cmd.WaitDelay = 500 * time.Millisecond
	var out, message bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &message
	err := cmd.Run()
	switch {
	case err == nil:
		return out.String(), nil
	case ctx.Err() != nil:
		return "", ctx.Err()
	case limited.Err() != nil:
		return "", ErrNoAnswer
	}
	said := strings.TrimSpace(message.String())
	switch {
	case strings.HasPrefix(said, "no server running"), strings.HasPrefix(said, "error connecting to"):
		return "", errNoServer
	case strings.HasPrefix(said, "duplicate session"):
		return "", ErrDuplicate
	case said != "":
		return "", errors.New("tmux: " + said)
	}
	return "", fmt.Errorf("tmux: %w", err)
}

// escape keeps tmux from reading an argument that ends in ";" as the
// end of the command.
func escape(args []string) []string {
	out := slices.Clone(args)
	for i, arg := range out {
		if rest, ok := strings.CutSuffix(arg, ";"); ok {
			out[i] = rest + `\;`
		}
	}
	return out
}

// format asks for fields as their length, a colon and the text, because
// a folder can contain anything, line breaks included.
func format(fields []string) string {
	var out strings.Builder
	for _, field := range fields {
		out.WriteString("#{n:" + field + "}:#{" + field + "}")
	}
	return out.String()
}

// parse reads the lines printed for format.
func parse(out string, fields int) ([][]string, error) {
	bad := errors.New("tmux gave an answer Trailmark does not understand")
	var rows [][]string
	for out != "" {
		row := make([]string, fields)
		for i := range row {
			length, rest, ok := strings.Cut(out, ":")
			n, err := strconv.Atoi(length)
			if !ok || err != nil || n < 0 || n > len(rest) {
				return nil, bad
			}
			row[i], out = rest[:n], rest[n:]
		}
		var ok bool
		if out, ok = strings.CutPrefix(out, "\n"); !ok {
			return nil, bad
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// ask runs a command that prints fields. -u makes tmux print text that
// is not ASCII as it is, whatever the locale.
func (t Tmux) ask(ctx context.Context, dir string, fields []string, command string, args ...string) ([][]string, error) {
	out, err := t.run(ctx, dir, append([]string{"-u", command, "-F", format(fields)}, args...)...)
	if err != nil {
		return nil, err
	}
	return parse(out, len(fields))
}

// list is ask for a list that is empty when there is no server.
func (t Tmux) list(ctx context.Context, fields []string, command string, args ...string) ([][]string, error) {
	rows, err := t.ask(ctx, "", fields, command, args...)
	if errors.Is(err, errNoServer) {
		return nil, nil
	}
	return rows, err
}

// Sessions lists every session. Without a server there are none.
func (t Tmux) Sessions(ctx context.Context) ([]Session, error) {
	rows, err := t.list(ctx, []string{"session_id", "session_name", "session_path"}, "list-sessions")
	var out []Session
	for _, r := range rows {
		out = append(out, Session{ID: r[0], Name: r[1], Path: r[2]})
	}
	return out, err
}

// Panes lists every pane, by session and window.
func (t Tmux) Panes(ctx context.Context) ([]Pane, error) {
	rows, err := t.list(ctx, []string{
		"session_id", "window_id", "pane_id", "session_name", "window_index", "window_active", "pane_active", "pane_dead",
		"pane_pid", "pane_current_command", "pane_current_path", "session_attached", "window_activity",
	}, "list-panes", "-a")
	var out []Pane
	for _, r := range rows {
		p := Pane{
			Window: Window{SessionID: r[0], WindowID: r[1], PaneID: r[2]}, SessionName: r[3], WindowIndex: number(r[4]),
			WindowActive: r[5] == "1", PaneActive: r[6] == "1", Dead: r[7] == "1", PID: number(r[8]),
			Command: r[9], Path: r[10], Attached: number(r[11]),
		}
		if at := number(r[12]); at > 0 {
			p.Activity = time.Unix(int64(at), 0)
		}
		out = append(out, p)
	}
	return out, err
}

func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

var clientFields = []string{"client_name", "client_tty", "client_pid", "pane_id"}

func clientFrom(r []string) Client {
	return Client{Name: r[0], TTY: r[1], PID: number(r[2]), PaneID: r[3]}
}

// Clients lists the terminals attached to the server.
func (t Tmux) Clients(ctx context.Context) ([]Client, error) {
	rows, err := t.list(ctx, clientFields, "list-clients")
	var out []Client
	for _, r := range rows {
		out = append(out, clientFrom(r))
	}
	return out, err
}

// Inside reports whether this process runs in the given pane, and which
// terminal shows that pane. The variables that name the pane and server
// may be old, or inherited by a program with another terminal, so the
// pane's terminal must be this process's own.
func (t Tmux) Inside(ctx context.Context, pane string, terminal uint64) (Client, bool) {
	if pane == "" || !slices.ContainsFunc(t.Env, func(e string) bool { return strings.HasPrefix(e, "TMUX=") && e != "TMUX=" }) {
		return Client{}, false
	}
	// Of several terminals, tmux answers for the one used last. That is
	// where the key was pressed.
	fields := append(slices.Clone(clientFields), "pane_tty")
	out, err := t.run(ctx, "", "-u", "display-message", "-p", "-t", pane, format(fields))
	if err != nil {
		return Client{}, false
	}
	rows, err := parse(out, len(fields))
	if err != nil || len(rows) != 1 {
		return Client{}, false
	}
	own, err := terminalAt(rows[0][4])
	if err != nil || own != terminal {
		return Client{}, false
	}
	return clientFrom(rows[0]), true
}

var windowFields = []string{"session_id", "window_id", "pane_id"}

func windowFrom(rows [][]string, err error) (Window, error) {
	if err != nil {
		return Window{}, err
	}
	if len(rows) != 1 {
		return Window{}, errors.New("tmux did not say what it opened")
	}
	return Window{SessionID: rows[0][0], WindowID: rows[0][1], PaneID: rows[0][2]}, nil
}

// Create creates a session with one window running a program, and does
// not show it. tmux expands formats in the window's name, so that must
// not come from a log. args needs two entries or more: tmux gives a
// single one to a shell.
func (t Tmux) Create(ctx context.Context, name, window, dir string, width, height int, args []string) (Window, error) {
	options := []string{"-d", "-P", "-s", name, "-n", window, "-x", strconv.Itoa(width), "-y", strconv.Itoa(height), "--"}
	return windowFrom(t.ask(ctx, dir, windowFields, "new-session", append(options, args...)...))
}

// AddWindow adds a window running a program to a session, and does not
// show it.
func (t Tmux) AddWindow(ctx context.Context, sessionID, window, dir string, args []string) (Window, error) {
	options := []string{"-d", "-P", "-t", sessionID + ":", "-n", window, "--"}
	return windowFrom(t.ask(ctx, dir, windowFields, "new-window", append(options, args...)...))
}

// Attach prepares the command that shows a window in this terminal. It
// lasts until the user detaches.
func (t Tmux) Attach(w Window) *exec.Cmd {
	return &exec.Cmd{Path: t.Program, Args: []string{"tmux", "attach-session", "-t", w.Target()}, Env: t.Env}
}

// Switch makes a terminal in tmux show a target.
func (t Tmux) Switch(ctx context.Context, client, target string) error {
	_, err := t.run(ctx, "", "switch-client", "-c", client, "-t", target)
	return err
}

// Detach takes a terminal out of tmux.
func (t Tmux) Detach(ctx context.Context, client string) error {
	_, err := t.run(ctx, "", "detach-client", "-t", client)
	return err
}

// TerminalID identifies the terminal behind a file. One terminal has
// several names, such as /dev/tty.
func TerminalID(f *os.File) (uint64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return deviceOf(info)
}

func terminalAt(path string) (uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return deviceOf(info)
}

// On reports whether a client is on the given terminal.
func (c Client) On(terminal uint64) bool {
	id, err := terminalAt(c.TTY)
	return err == nil && id == terminal
}
