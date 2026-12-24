package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/tmux/tmuxtest"
)

// desk is a home with fictional sessions, fake harnesses and a private
// tmux server, seen through a terminal of another private server.
type desk struct {
	home     string
	tmux     *tmuxtest.Server // the one Trailmark uses
	terminal *tmuxtest.Server
}

const (
	wanted = "019d0000-0000-7000-8000-00000000000b"
	newer  = "019d0000-0000-7000-8000-00000000000a"
	shown  = "00000000000b" // a long ID is wrapped at its hyphens
)

func newDesk(t *testing.T) desk {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := desk{home: home, tmux: tmuxtest.New(t), terminal: tmuxtest.Start(t)}
	write := func(name, text string, mode os.FileMode) {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, "repos", "harbor", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{newer, wanted} {
		at := time.Now().Add(-time.Duration(i+1) * time.Hour).UTC().Format(time.RFC3339)
		write("codex/sessions/2026/12/20/rollout-"+id+".jsonl", fmt.Sprintf(
			`{"timestamp":%[1]q,"type":"session_meta","payload":{"id":%[2]q,"timestamp":%[1]q,"cwd":%[3]q}}
{"timestamp":%[1]q,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Fictional task %[4]d"}]}}
`, at, id, filepath.Join(home, "repos", "harbor"), i+1), 0o644)
	}
	log := "$CODEX_HOME/sessions/2026/12/20/rollout-" + wanted + ".jsonl"
	write("bin/codex", "#!/bin/sh\necho \"AGENT $* IN $PWD HOME $CODEX_HOME\"\nread line\ncat \"$CODEX_HOME/answer\" >> \""+log+"\"\n", 0o755)
	write("codex/answer", fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Fictional answer"}]}}
`, time.Now().UTC().Format(time.RFC3339)), 0o644)
	return d
}

// env is what Trailmark runs with.
func (d desk) env() []string {
	return []string{"HOME=" + d.home, "CODEX_HOME=" + filepath.Join(d.home, "codex"), "CLAUDE_CONFIG_DIR=" + filepath.Join(d.home, "claude"),
		"TRAILMARK_CONFIG_DIR=" + filepath.Join(d.home, "config"), "TRAILMARK_DATA_DIR=" + filepath.Join(d.home, "data"),
		"PATH=" + filepath.Join(d.home, "bin") + ":" + os.Getenv("PATH"), "TERM=screen"}
}

// choose selects the older session, so that a selection that falls back
// to the first one is noticed, and shows its sheet.
func (d desk) choose(t *testing.T, pane string) {
	t.Helper()
	d.terminal.WaitForText(pane, "Choose initial indexing scope")
	d.terminal.Run("send-keys", "-t", pane, "Enter")
	d.terminal.WaitForText(pane, "Fictional task 2")
	d.terminal.Run("send-keys", "-t", pane, "j")
	d.terminal.Run("send-keys", "-t", pane, "r")
	d.terminal.WaitForText(pane, shown)
}

// useAgent checks the agent, ends it, and checks that Trailmark is back
// where it was.
func (d desk) useAgent(t *testing.T, pane string) {
	t.Helper()
	d.terminal.WaitForText(pane, "AGENT")
	plain := strings.NewReplacer("\n", "", " ", "").Replace // long lines are wrapped
	screen := plain(d.terminal.Screen(pane))
	for _, want := range []string{"AGENT resume " + wanted, "IN " + filepath.Join(d.home, "repos", "harbor"), "HOME " + filepath.Join(d.home, "codex")} {
		if !strings.Contains(screen, plain(want)) {
			t.Errorf("no %q:\n%s", want, d.terminal.Screen(pane))
		}
	}
	d.terminal.Run("send-keys", "-t", pane, "Enter")
	d.terminal.WaitForText(pane, "Fictional task 1")
	d.terminal.WaitForText(pane, "just now") // scanned again without R
	if screen := d.terminal.Screen(pane); strings.Contains(screen, "Opened in tmux") {
		t.Errorf("the agent has ended:\n%s", screen)
	}
	d.terminal.Run("send-keys", "-t", pane, "r")
	d.terminal.WaitForText(pane, "Resume session")
	d.terminal.WaitForText(pane, shown)
	d.terminal.Run("send-keys", "-t", pane, "Escape")
	d.terminal.WaitFor("the sheet to close", func() bool { return !strings.Contains(d.terminal.Screen(pane), "Resume session") })
}

func TestOpenInThisTerminal(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	pane := d.terminal.Window(append([]string{"-u", "TMUX", "-u", "TMUX_PANE"}, append(d.env(), tmuxDir(d.tmux))...), program)
	d.choose(t, pane)
	d.terminal.WaitForText(pane, "(new session)")
	d.terminal.Run("send-keys", "-t", pane, "o")
	d.useAgent(t, pane)
	if out, err := d.tmux.Try("list-sessions"); err == nil {
		t.Errorf("tmux was used: %s", out)
	}
	quit(t, d, pane)
}

func TestOpenInTmuxFromOutside(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	pane := d.terminal.Window(append([]string{"-u", "TMUX", "-u", "TMUX_PANE"}, append(d.env(), tmuxDir(d.tmux))...), program)
	d.choose(t, pane)
	d.terminal.WaitForText(pane, `"harbor" (new session)`)
	d.terminal.Run("send-keys", "-t", pane, "Enter")
	d.terminal.WaitForText(pane, "AGENT")
	if got := d.tmux.Run("list-sessions", "-F", "#{session_name} #{session_attached}"); got != "harbor 1" {
		t.Errorf("sessions = %q", got)
	}
	d.useAgent(t, pane)
	quit(t, d, pane)
}

func TestOpenInTmuxFromInside(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.tmux.Run("-f", "/dev/null", "new-session", "-d", "-s", "base", "-x", "100", "-y", "30", "sleep 300")
	inner := d.tmux.Window(d.env(), program)
	d.tmux.Run("select-window", "-t", inner)
	pane := d.terminal.Attach(d.tmux, "base")
	d.choose(t, pane)
	d.terminal.WaitForText(pane, `"harbor" (new session)`)
	d.terminal.Run("send-keys", "-t", pane, "Enter")
	d.terminal.WaitForText(pane, "AGENT")
	if got := d.tmux.Run("list-clients", "-F", "#{session_name}"); got != "harbor" {
		t.Errorf("the terminal shows session %q", got)
	}
	d.useAgent(t, pane)
	d.terminal.Run("send-keys", "-t", pane, "q", "y")
	d.terminal.WaitFor("Trailmark to end", func() bool { return d.tmux.Gone(inner) })
}

func tmuxDir(s *tmuxtest.Server) string {
	for _, e := range s.Env() {
		if strings.HasPrefix(e, "TMUX_TMPDIR=") {
			return e
		}
	}
	panic("no TMUX_TMPDIR")
}

func quit(t *testing.T, d desk, pane string) {
	t.Helper()
	d.terminal.Run("send-keys", "-t", pane, "q", "y")
	d.terminal.WaitFor("Trailmark to end", func() bool { return d.terminal.Gone(pane) })
}
