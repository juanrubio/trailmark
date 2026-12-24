package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/juanrubio/trailmark/internal/tmux"
	"github.com/juanrubio/trailmark/internal/tmux/tmuxtest"
)

// attached is a private server with Trailmark's pane, an agent about to
// end in another window, and a terminal that shows the agent.
type attached struct {
	srv, outer   *tmuxtest.Server
	tm           tmux.Tmux
	trailmark    string // pane
	agent        tmux.Window
	dir          string
	client       tmux.Client
	terminalPane string // the terminal, as a pane of outer
}

func attach(t *testing.T, script string, back func(a attached, terminal uint64) Return) attached {
	t.Helper()
	a := attached{srv: tmuxtest.Start(t), outer: tmuxtest.Start(t), dir: t.TempDir()}
	a.trailmark = a.srv.Window(nil, "sleep", "300")
	a.srv.Window(nil, "sleep", "300") // what tmux would show next
	var err error
	if a.tm, err = tmux.Find(t.Context(), os.Getenv("PATH"), a.srv.Env()); err != nil {
		t.Fatal(err)
	}
	a.terminalPane = a.outer.Attach(a.srv, "base")
	a.outer.WaitFor("the terminal", func() bool {
		clients, err := a.tm.Clients(t.Context())
		if err != nil || len(clients) != 1 {
			return false
		}
		a.client = clients[0]
		return true
	})
	tty, err := os.OpenFile(a.client.TTY, os.O_RDONLY|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	terminal, err := tmux.TerminalID(tty)
	if err != nil {
		t.Fatal(err)
	}
	s := Store{Dir: filepath.Join(a.dir, "launches")}
	path := scripted(t, s, a.dir, untilDone+script, func(r *Record) { r.Return = back(a, terminal) })
	if a.agent, err = a.tm.Create(t.Context(), "agent", "codex", a.dir, 80, 24, []string{self(t), Argument, path}); err != nil {
		t.Fatal(err)
	}
	if err := a.tm.Switch(t.Context(), a.client.Name, a.agent.Target()); err != nil {
		t.Fatal(err)
	}
	a.outer.WaitFor("the agent", func() bool { state, _ := s.State(path); return state == Active })
	return a
}

// shows is the pane the terminal shows, or "" once it is detached.
func (a attached) shows(t *testing.T) string {
	clients, err := a.tm.Clients(t.Context())
	if err != nil || len(clients) != 1 {
		return ""
	}
	return clients[0].PaneID
}

func (a attached) end(t *testing.T) {
	touch(t, filepath.Join(a.dir, "done"))
	a.srv.WaitFor("the agent's window to close", func() bool { return a.srv.Gone(a.agent.PaneID) })
}

func inside(a attached, _ uint64) Return {
	return Return{Tmux: a.tm.Program, Client: a.client.Name, ClientPID: a.client.PID, Pane: a.trailmark}
}

func outside(a attached, terminal uint64) Return {
	return Return{Tmux: a.tm.Program, Terminal: terminal}
}

func TestComingBackInsideTmux(t *testing.T) {
	t.Parallel()
	a := attach(t, "exit 0", inside)
	a.end(t)
	if got := a.shows(t); got != a.trailmark {
		t.Errorf("the terminal shows %q, want Trailmark in %q", got, a.trailmark)
	}
}

func TestComingBackAfterAFailure(t *testing.T) {
	t.Parallel()
	a := attach(t, "exit 7", inside)
	touch(t, filepath.Join(a.dir, "done"))
	a.srv.WaitForText(a.agent.PaneID, "status 7")
	if got := a.shows(t); got != a.agent.PaneID {
		t.Errorf("the message is not shown: %q", got)
	}
	a.outer.Run("send-keys", "-t", a.terminalPane, "Enter")
	a.srv.WaitFor("Trailmark", func() bool { return a.shows(t) == a.trailmark })
}

func TestComingBackOutsideTmux(t *testing.T) {
	t.Parallel()
	a := attach(t, "exit 0", outside)
	a.srv.Run("set-option", "-g", "detach-on-destroy", "off") // tmux would show another session
	a.end(t)
	if got := a.shows(t); got != "" {
		t.Errorf("the terminal still shows %q, want it out of tmux", got)
	}
	if out := a.srv.Run("list-sessions"); !strings.Contains(out, "base") {
		t.Errorf("sessions: %s", out)
	}
}

func TestAUserWhoMovedOnIsLeftAlone(t *testing.T) {
	for name, back := range map[string]func(attached, uint64) Return{"inside": inside, "outside": outside} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := attach(t, "exit 0", back)
			elsewhere := a.srv.Window(nil, "sleep", "300")
			if err := a.tm.Switch(t.Context(), a.client.Name, elsewhere); err != nil {
				t.Fatal(err)
			}
			a.end(t)
			if got := a.shows(t); got != elsewhere {
				t.Errorf("the terminal shows %q, want it left at %q", got, elsewhere)
			}
		})
	}
}

func TestAnotherTerminalIsLeftAlone(t *testing.T) {
	for name, back := range map[string]func(attached, uint64) Return{
		"another process with the name": func(a attached, n uint64) Return { r := inside(a, n); r.ClientPID++; return r },
		"another name":                  func(a attached, n uint64) Return { r := inside(a, n); r.Client = "/dev/none"; return r },
		"another terminal":              func(a attached, n uint64) Return { return Return{Tmux: a.tm.Program, Terminal: n + 1} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := attach(t, "exit 0", back)
			a.srv.Run("set-option", "-g", "detach-on-destroy", "off") // stay in tmux when the session ends
			a.end(t)
			if got := a.shows(t); got == "" || got == a.trailmark {
				t.Errorf("the terminal shows %q; it must stay where tmux put it", got)
			}
		})
	}
}

// A launch in Trailmark's own terminal must not touch tmux around it.
func TestNoReturnWithoutTmux(t *testing.T) {
	srv := tmuxtest.Start(t)
	s, dir := Store{Dir: t.TempDir()}, t.TempDir()
	cmd := exec.Command(self(t), Argument, scripted(t, s, dir, "exit 0"))
	cmd.Env = srv.Env("TMUX="+srv.Socket()+",1,0", "TMUX_PANE=%0")
	if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("%v: %s", err, out)
	}
}
