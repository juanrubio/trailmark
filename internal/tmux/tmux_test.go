package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/tmux/tmuxtest"
)

func client(t *testing.T, srv *tmuxtest.Server, more ...string) Tmux {
	t.Helper()
	tm, err := Find(t.Context(), os.Getenv("PATH"), srv.Env(more...))
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

// A developer's own settings must not change what the tests see.
func TestPrivateServersReadNoSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.Mkdir(filepath.Join(dir, "tmux"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmux", "tmux.conf"), []byte("set -g @mine yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := tmuxtest.New(t)
	srv.Run("new-session", "-d", "sleep 60")
	if got := srv.Run("show-options", "-gqv", "@mine"); got != "" {
		t.Errorf("the developer's settings were read: %q", got)
	}
}

func TestFindSaysWhatIsWrong(t *testing.T) {
	fake := func(output string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\necho '"+output+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if _, err := Find(t.Context(), t.TempDir(), nil); err == nil || err.Error() != "tmux is not installed, or not on your PATH." {
		t.Errorf("missing: %v", err)
	}
	for version, old := range map[string]bool{
		"tmux 3.1c": true, "tmux 2.9": true, "tmux 1.8": true,
		"tmux 3.2": false, "tmux 3.2a": false, "tmux 3.10": false, "tmux 4.0": false, "tmux next-3.7": false, "tmux master": false, "tmux openbsd-7.4": false,
	} {
		_, err := Find(t.Context(), fake(version), nil)
		if (err != nil) != old {
			t.Errorf("%s: %v", version, err)
		}
		if old && !strings.Contains(err.Error(), "Trailmark needs 3.2 or newer") {
			t.Errorf("%s: %v", version, err)
		}
	}
}

func TestNoServerMeansNoSessions(t *testing.T) {
	tm := client(t, tmuxtest.New(t))
	if sessions, err := tm.Sessions(t.Context()); err != nil || len(sessions) != 0 {
		t.Errorf("sessions: %v, %v", sessions, err)
	}
	if panes, err := tm.Panes(t.Context()); err != nil || len(panes) != 0 {
		t.Errorf("panes: %v, %v", panes, err)
	}
	if clients, err := tm.Clients(t.Context()); err != nil || len(clients) != 0 {
		t.Errorf("clients: %v, %v", clients, err)
	}
}

// Folder names come from log files. tmux would run part of some of them.
func TestFoldersArriveExactly(t *testing.T) {
	for _, locale := range []string{"LC_ALL=C", "LC_ALL=C.UTF-8"} {
		t.Run(locale, func(t *testing.T) {
			t.Parallel()
			base, srv := t.TempDir(), tmuxtest.New(t)
			tm := client(t, srv, locale)
			started := map[string]string{}
			for i, name := range []string{"a#(touch pwned)b", "x#[b;", "x##[b", "año 日本", "line\nbreak", "end;", "-dash", "#{session_id}", `back\slash`, "50%d"} {
				dir := filepath.Join(base, name)
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				w, err := tm.Create(t.Context(), SessionName(dir), "codex", dir, 80, 24, []string{"sh", "-c", "pwd > made; exec sleep 60"})
				if err != nil {
					t.Fatalf("%q: %v", name, err)
				}
				started[w.SessionID] = dir
				again, err := tm.AddWindow(t.Context(), w.SessionID, "codex", dir, []string{"sh", "-c", "pwd > added; exec sleep 60"})
				if err != nil || again.SessionID != w.SessionID || again.WindowID == w.WindowID || again.PaneID == "" {
					t.Fatalf("%q: %+v, %v", name, again, err)
				}
				for _, file := range []string{"made", "added"} {
					var data []byte
					tmuxtest.WaitFor(t, file, func() bool {
						data, err = os.ReadFile(filepath.Join(dir, file))
						return err == nil && len(data) > 0
					})
					if got := strings.TrimSuffix(string(data), "\n"); got != dir {
						t.Errorf("%q: %s ran in %q", name, file, got)
					}
				}
				if _, err := tm.Create(t.Context(), SessionName(dir), "codex", dir, 80, 24, []string{"sleep", "60"}); !errors.Is(err, ErrDuplicate) {
					t.Errorf("%d %q: a second session gave %v, want ErrDuplicate", i, name, err)
				}
			}
			sessions, err := tm.Sessions(t.Context())
			if err != nil || len(sessions) != len(started) {
				t.Fatalf("%d sessions, %v, want %d", len(sessions), err, len(started))
			}
			for _, s := range sessions {
				if s.Path != started[s.ID] || s.Name != SessionName(s.Path) {
					t.Errorf("session %+v, want path %q and name %q", s, started[s.ID], SessionName(started[s.ID]))
				}
			}
			panes, err := tm.Panes(t.Context())
			if err != nil || len(panes) != 2*len(started) {
				t.Fatalf("%d panes, %v", len(panes), err)
			}
			if err := filepath.WalkDir(base, func(path string, _ os.DirEntry, err error) error {
				if filepath.Base(path) == "pwned" {
					t.Errorf("a folder name was run: %s", path)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSessionKeepsTheRecordedPath(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "link")
	if err := os.Mkdir(filepath.Join(base, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", link); err != nil {
		t.Fatal(err)
	}
	tm := client(t, tmuxtest.New(t), "PWD=/elsewhere")
	if _, err := tm.Create(t.Context(), "s", "codex", link, 80, 24, []string{"sleep", "60"}); err != nil {
		t.Fatal(err)
	}
	if sessions, err := tm.Sessions(t.Context()); err != nil || len(sessions) != 1 || sessions[0].Path != link {
		t.Errorf("sessions %+v, %v, want path %s", sessions, err, link)
	}
}

func TestArgumentsArriveUnchanged(t *testing.T) {
	srv, dir := tmuxtest.New(t), t.TempDir()
	tm := client(t, srv)
	args := []string{"plain", "ends;", ";", `\;`, `a\`, "#{pane_id}", "#(touch pwned)", "$HOME `id`", "a b", "", "-t", "'\""}
	w, err := tm.Create(t.Context(), "s", "codex", dir, 80, 24, append([]string{"sh", "-c", `printf '%s\n' "$@" > out.tmp; mv out.tmp "$0"; exec sleep 60`, filepath.Join(dir, "first")}, args...))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tm.AddWindow(t.Context(), w.SessionID, "codex", dir, append([]string{"sh", "-c", `printf '%s\n' "$@" > out2.tmp; mv out2.tmp "$0"; exec sleep 60`, filepath.Join(dir, "second")}, args...)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		var data []byte
		tmuxtest.WaitFor(t, name, func() bool { data, err = os.ReadFile(filepath.Join(dir, name)); return err == nil })
		if got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"); !slices.Equal(got, args) {
			t.Errorf("%s: arguments %q, want %q", name, got, args)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Error("an argument was run")
	}
}

func TestCreateUsesTheTerminalSize(t *testing.T) {
	srv := tmuxtest.New(t)
	w, err := client(t, srv).Create(t.Context(), "s", "codex", t.TempDir(), 91, 33, []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	// The status line takes one row.
	if got := srv.Run("display-message", "-p", "-t", w.PaneID, "#{window_width}x#{window_height}"); got != "91x32" && got != "91x33" {
		t.Errorf("size %s, want 91x33", got)
	}
}

func terminalOf(t *testing.T, srv *tmuxtest.Server, pane string) uint64 {
	t.Helper()
	id, err := terminalAt(srv.Run("display-message", "-p", "-t", pane, "#{pane_tty}"))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestInside(t *testing.T) {
	srv, outer := tmuxtest.Start(t), tmuxtest.Start(t)
	ours := srv.Window(nil, "sleep", "300")
	other := srv.Window(nil, "sleep", "300")
	srv.Run("select-window", "-t", ours)
	env := []string{"TMUX=" + srv.Socket() + ",1,0", "TMUX_PANE=" + ours}
	tm := client(t, tmuxtest.New(t), env...)
	if c, ok := tm.Inside(t.Context(), ours, terminalOf(t, srv, ours)); !ok || c.Name != "" {
		t.Errorf("no terminal attached: %+v, %v, want inside without a client", c, ok)
	}

	first := outer.Attach(srv, "base")
	outer.WaitFor("the first client", func() bool { return srv.Run("list-clients") != "" })
	second := outer.Attach(srv, "base")
	outer.WaitFor("the second client", func() bool { return strings.Count(srv.Run("list-clients"), "\n") == 1 })
	for _, used := range []string{first, second, first} {
		time.Sleep(1100 * time.Millisecond) // tmux compares activity in seconds
		outer.Run("send-keys", "-t", used, "x")
		tty := outer.Run("display-message", "-p", "-t", used, "#{pane_tty}")
		outer.WaitFor("the terminal used last", func() bool {
			c, ok := tm.Inside(t.Context(), ours, terminalOf(t, srv, ours))
			return ok && c.TTY == tty && c.Name == tty && c.PID > 0 && c.PaneID == ours
		})
	}
	for name, tc := range map[string]struct {
		tm       Tmux
		pane     string
		terminal uint64
	}{
		"inherited by another terminal": {tm, ours, terminalOf(t, srv, other)},
		"pane that is gone":             {tm, "%999", terminalOf(t, srv, ours)},
		"no pane":                       {tm, "", terminalOf(t, srv, ours)},
		"server that is gone":           {client(t, tmuxtest.New(t), "TMUX=/nowhere/socket,1,0"), ours, terminalOf(t, srv, ours)},
		"no TMUX":                       {client(t, srv), ours, terminalOf(t, srv, ours)},
	} {
		if c, ok := tc.tm.Inside(t.Context(), tc.pane, tc.terminal); ok {
			t.Errorf("%s: inside, as %+v", name, c)
		}
	}
}

func TestOutsideForgetsTheOldServer(t *testing.T) {
	srv := tmuxtest.Start(t)
	tm := client(t, srv, "TMUX=/nowhere/socket,1,0", "TMUX_PANE=%1")
	if _, err := tm.Sessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	sessions, err := tm.Outside().Sessions(t.Context())
	if err != nil || len(sessions) != 1 || sessions[0].Name != "base" {
		t.Errorf("sessions %+v, %v, want base", sessions, err)
	}
	if env := tm.Outside().Env; slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, "TMUX=") || strings.HasPrefix(e, "TMUX_PANE=") }) {
		t.Errorf("env still has tmux's variables: %q", env)
	}
}

func TestSwitchDetachAndAttach(t *testing.T) {
	srv, outer := tmuxtest.Start(t), tmuxtest.Start(t)
	tm := client(t, srv)
	w, err := tm.Create(t.Context(), "harbor", "codex", t.TempDir(), 80, 24, []string{"sh", "-c", "echo made here; sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tm.AddWindow(t.Context(), w.SessionID, "codex", t.TempDir(), []string{"sh", "-c", "echo another; sleep 60"}); err != nil {
		t.Fatal(err)
	}
	outer.Attach(srv, "base")
	one := func() Client {
		clients, err := tm.Clients(t.Context())
		if err != nil || len(clients) != 1 {
			return Client{}
		}
		return clients[0]
	}
	outer.WaitFor("the client", func() bool { return one().Name != "" })
	if err := tm.Switch(t.Context(), one().Name, w.Target()); err != nil {
		t.Fatal(err)
	}
	if got := one(); got.PaneID != w.PaneID {
		t.Errorf("the client shows %s, want %s", got.PaneID, w.PaneID)
	}
	if err := tm.Detach(t.Context(), one().Name); err != nil {
		t.Fatal(err)
	}
	outer.WaitFor("the detach", func() bool { return one().Name == "" })

	attach := tm.Attach(w)
	if attach.Args[0] != "tmux" || attach.Path != tm.Program {
		t.Errorf("attach = %q", attach.Args)
	}
	pane := outer.Window(append([]string{"-u", "TMUX", "-u", "TMUX_PANE", "TERM=screen"}, tm.Env[slices.IndexFunc(tm.Env, func(e string) bool { return strings.HasPrefix(e, "TMUX_TMPDIR=") })]), attach.Args...)
	outer.WaitForText(pane, "made here")
	if err := tm.Switch(t.Context(), "/dev/none", w.PaneID); err == nil || !strings.Contains(err.Error(), "can't find client") {
		t.Errorf("unknown client: %v, want tmux's own words", err)
	}
}

func TestNoAnswer(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tm := Tmux{Program: filepath.Join(dir, "tmux"), Env: os.Environ(), patience: 100 * time.Millisecond}
	begun := time.Now()
	if _, err := tm.Sessions(t.Context()); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("err = %v, want ErrNoAnswer", err)
	}
	if took := time.Since(begun); took > 3*time.Second {
		t.Errorf("gave up after %v", took)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tm.Sessions(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestChoose(t *testing.T) {
	session := func(id int, name, path string) Session {
		return Session{ID: "$" + strconv.Itoa(id), Name: name, Path: path}
	}
	same := func(path string) bool { return path == "/work/harbor" }
	ours, other := "/work/harbor", "/else/harbor"
	for name, tc := range map[string]struct {
		sessions []Session
		want     Destination
	}{
		"none":                     {nil, Destination{Name: "harbor"}},
		"same project":             {[]Session{session(3, "harbor", ours)}, Destination{SessionID: "$3", Name: "harbor"}},
		"another project":          {[]Session{session(3, "harbor", other)}, Destination{Name: "harbor-2"}},
		"two others":               {[]Session{session(3, "harbor", other), session(4, "harbor-2", other)}, Destination{Name: "harbor-3"}},
		"numbered same project":    {[]Session{session(4, "harbor-2", ours), session(3, "harbor", other)}, Destination{SessionID: "$4", Name: "harbor-2"}},
		"longer name":              {[]Session{session(5, "harbor-old", ours)}, Destination{Name: "harbor"}},
		"same project, other name": {[]Session{session(5, "notes", ours)}, Destination{Name: "harbor"}},
	} {
		if got := Choose(tc.sessions, "harbor", same); got != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}

func TestSessionName(t *testing.T) {
	for dir, want := range map[string]string{
		"/work/harbor": "harbor", "/work/a.b:c#d;e": "a_b_c_d_e", `/work/a\b`: "a_b", "/work/año 日本": "año 日本", "/": "root", "/work/x\ny\xff": "x_y_",
	} {
		if got := SessionName(dir); got != want {
			t.Errorf("SessionName(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestTerminalID(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	id, err := TerminalID(f)
	byPath, err2 := terminalAt(os.DevNull)
	if err != nil || err2 != nil || id != byPath || id == 0 {
		t.Errorf("by file %d %v, by path %d %v", id, err, byPath, err2)
	}
	if _, err := terminalAt("/etc/hosts"); err == nil {
		t.Error("a file is not a terminal")
	}
}
