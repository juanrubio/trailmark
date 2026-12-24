// Package tmuxtest runs a private tmux server for tests. It never
// reaches the user's own server: every command names a socket in a
// temporary folder, and no configuration is read.
package tmuxtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Server is a running private server with one session named "base".
type Server struct {
	t   testing.TB
	dir string
}

// Start starts a server, or skips the test if tmux is not installed.
func Start(t testing.TB) *Server {
	t.Helper()
	s := New(t)
	s.Run("-f", "/dev/null", "new-session", "-d", "-s", "base", "-x", "100", "-y", "30", "sleep 300")
	return s
}

// New prepares a server without starting it.
func New(t testing.TB) *Server {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	// Not t.TempDir: a socket path must stay under about 100 bytes.
	dir, err := os.MkdirTemp("", "tm")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{t: t, dir: dir}
	t.Cleanup(func() {
		cmd := exec.Command("tmux", "kill-server")
		cmd.Env = s.Env()
		_ = cmd.Run() // it may never have started, or be gone already
		_ = os.RemoveAll(dir)
	})
	return s
}

// Env is the environment in which "tmux" means this server, with more
// entries added. The developer's own tmux settings are out of reach.
func (s *Server) Env(more ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(e string) bool {
		name, _, _ := strings.Cut(e, "=")
		return slices.Contains([]string{"TMUX", "TMUX_PANE", "TMUX_TMPDIR", "HOME", "XDG_CONFIG_HOME"}, name)
	})
	return append(append(env, "TMUX_TMPDIR="+s.dir, "HOME="+s.dir), more...)
}

// Socket is the server's socket.
func (s *Server) Socket() string {
	found, _ := filepath.Glob(filepath.Join(s.dir, "tmux-*", "default"))
	if len(found) != 1 {
		s.t.Fatalf("no tmux socket in %s", s.dir)
	}
	return found[0]
}

// Run runs one tmux command and returns its output.
func (s *Server) Run(args ...string) string {
	s.t.Helper()
	out, err := s.Try(args...)
	if err != nil {
		s.t.Fatalf("tmux %q: %v: %s", args, err, out)
	}
	return out
}

// Try is Run for a command that may fail.
func (s *Server) Try(args ...string) (string, error) {
	cmd := exec.Command("tmux", args...)
	cmd.Env = s.Env()
	out, err := cmd.CombinedOutput()
	return strings.TrimSuffix(string(out), "\n"), err
}

// Window runs a command in a new window with more environment entries
// and returns its pane.
func (s *Server) Window(env []string, command ...string) string {
	s.t.Helper()
	args := []string{"new-window", "-d", "-P", "-F", "#{pane_id}", "-t", "base:", "--", "env"}
	return s.Run(append(append(args, env...), command...)...)
}

// Attach attaches a terminal of this server to a target on another
// private server, and returns the pane that is that terminal.
func (s *Server) Attach(to *Server, target string) string {
	s.t.Helper()
	return s.Window([]string{"-u", "TMUX", "-u", "TMUX_PANE", "TMUX_TMPDIR=" + to.dir, "TERM=screen"}, "tmux", "attach", "-t", target)
}

// Screen is the text shown in a pane, without blank lines. It is empty
// when the pane is gone.
func (s *Server) Screen(pane string) string {
	out, err := s.Try("capture-pane", "-p", "-t", pane)
	if err != nil {
		return ""
	}
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimRight(line, " "); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// Gone reports whether a pane has closed.
func (s *Server) Gone(pane string) bool {
	out, err := s.Try("list-panes", "-a", "-F", "#{pane_id}")
	return err != nil || !slices.Contains(strings.Split(out, "\n"), pane)
}

// WaitFor waits until a condition holds.
func (s *Server) WaitFor(what string, ok func() bool) {
	s.t.Helper()
	WaitFor(s.t, what, ok)
}

// WaitForText waits until a pane shows a text.
func (s *Server) WaitForText(pane, text string) {
	s.t.Helper()
	deadline := time.Now().Add(patience)
	for !strings.Contains(s.Screen(pane), text) {
		if time.Now().After(deadline) {
			s.t.Fatalf("%q never appeared; the pane shows:\n%s", text, s.Screen(pane))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

const patience = 10 * time.Second

// WaitFor waits until a condition holds.
func WaitFor(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(patience); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
