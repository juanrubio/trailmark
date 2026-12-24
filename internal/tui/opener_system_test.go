package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/tmux"
	"github.com/juanrubio/trailmark/internal/tmux/tmuxtest"
)

func TestSameProject(t *testing.T) {
	f := newRepoFixture(t)
	nested := filepath.Join(f.app, "nested")
	makeGitDir(t, filepath.Join(nested, ".git"))
	other := filepath.Join(f.base, "other")
	mkdirs(t, filepath.Join(f.plain, "below"), other)
	link := filepath.Join(f.base, "link")
	if err := os.Symlink(f.app, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, a, b string
		want       bool
	}{
		{"same checkout", f.app, f.sub, true},
		{"itself", f.app, f.app, true},
		{"through a symlink", filepath.Join(link, "services", "api"), f.app, true},
		{"linked worktree", f.app, f.wt, false},
		{"inside one worktree", f.wt, f.wtSub, true},
		{"another clone", f.app, f.clone, false},
		{"nested repository", f.app, nested, false},
		{"submodule", f.app, f.module, false},
		{"missing", f.app, f.gone, false},
		{"both missing", f.gone, f.gone, false},
		{"outside Git, same", f.plain, f.plain + "/", true},
		{"outside Git, below", f.plain, filepath.Join(f.plain, "below"), false},
		{"outside Git, another", f.plain, other, false},
		{"relative", "app", "app", false},
		{"empty", "", "", false},
	} {
		if got := sameProject(tc.a, tc.b, ""); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// machineOpener opens on a private tmux server, with programs that only
// wait. Nothing real is started.
type machineOpener struct {
	*systemOpener
	srv  *tmuxtest.Server
	bin  string
	repo string
}

func script(t *testing.T, path, body string) string {
	t.Helper()
	writeFile(t, path, "#!/bin/sh\n"+body+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func newMachineOpener(t *testing.T, srv *tmuxtest.Server, env ...string) machineOpener {
	t.Helper()
	base := config.Canonical(t.TempDir())
	o := machineOpener{srv: srv, bin: filepath.Join(base, "bin"), repo: filepath.Join(base, "harbor")}
	mkdirs(t, o.bin, filepath.Join(o.repo, "docs"))
	makeGitDir(t, filepath.Join(o.repo, ".git"))
	script(t, filepath.Join(o.bin, "codex"), "sleep 60")
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(o.bin, "tmux")); err != nil {
		t.Fatal(err)
	}
	environ := srv.Env(append([]string{"PATH=" + o.bin + ":/usr/bin:/bin"}, env...)...)
	o.systemOpener = &systemOpener{
		self: script(t, filepath.Join(base, "trailmark"), "sleep 60"), store: launch.Store{Dir: filepath.Join(base, "data", "launches")},
		environ: func() []string { return environ }, terminal: func() (uint64, error) { return 7, nil }, proc: filepath.Join(base, "proc"),
	}
	return o
}

func (o machineOpener) request(action continuation.Action, dir string) openRequest {
	exists := continuation.DirExists
	defer func() { continuation.DirExists = exists }()
	continuation.DirExists = func(string) bool { return true }
	p := continuation.Prepare(continuation.Request{Action: action, Capability: testCaps()[model.ProviderCodex], Provider: model.ProviderCodex,
		SessionID: "id-1", CWD: dir, Home: continuation.Home{Known: true, Env: continuation.EnvChange{Name: "CODEX_HOME", Value: "/shown"}}})
	return openRequest{prepared: p, store: "/fictional/sessions", width: 90, height: 30}
}

func (o machineOpener) launches(t *testing.T) []launch.Record {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(o.store.Dir, "*.launch"))
	if err != nil {
		t.Fatal(err)
	}
	var out []launch.Record
	for _, path := range files {
		r, err := launch.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestOpenOutsideTmux(t *testing.T) {
	srv := tmuxtest.Start(t)
	o := newMachineOpener(t, srv, "TMUX=/old/socket,1,0", "TMUX_PANE=%0", "HOME=/home/me", "CLAUDE_CONFIG_DIR=/mine")
	r := o.request(continuation.Resume, filepath.Join(o.repo, "docs"))
	c := o.check(t.Context(), r)
	if !c.tmux || c.reason != "" || c.dest != (tmux.Destination{Name: "harbor"}) || c.found.Open {
		t.Fatalf("check = %+v", c)
	}
	got := o.open(t.Context(), r, c, openTmux)
	attach, ok := got.run.(*attachCommand)
	if got.err != nil || got.changed != nil || !ok || got.launch == "" {
		t.Fatalf("open = %+v", got)
	}
	sessions := srv.Run("list-sessions", "-F", "#{session_name} #{session_path} #{session_windows}")
	if want := "harbor " + r.prepared.TargetDir + " 1"; !strings.Contains(sessions, want) {
		t.Errorf("sessions %q, want %q", sessions, want)
	}
	if line := strings.Join(attach.cmd.Args, " "); !strings.HasPrefix(line, "tmux attach-session -t $") {
		t.Errorf("attach = %q", line)
	}
	if slices.ContainsFunc(attach.cmd.Env, func(e string) bool { return strings.HasPrefix(e, "TMUX=") }) {
		t.Error("tmux refuses to attach inside another one")
	}
	recs := o.launches(t)
	if len(recs) != 1 {
		t.Fatalf("%d launch files", len(recs))
	}
	rec := recs[0]
	wantEnv := []continuation.EnvChange{{Name: "HOME", Value: "/home/me"}, {Name: "CODEX_HOME", Unset: true}, {Name: "CLAUDE_CONFIG_DIR", Value: "/mine"}, {Name: "CODEX_HOME", Value: "/shown"}}
	if !slices.Equal(rec.Env, wantEnv) {
		t.Errorf("env = %+v, want Trailmark's own values, then the command's: %+v", rec.Env, wantEnv)
	}
	if rec.Program != filepath.Join(o.bin, "codex") || !slices.Equal(rec.Args, r.prepared.Args) || rec.Dir != r.prepared.TargetDir || rec.SessionID != "id-1" || rec.Store != r.store || rec.Anyway {
		t.Errorf("record = %+v", rec)
	}
	if rec.Return.Terminal != 7 || rec.Return.Pane != "" || rec.Return.Tmux != filepath.Join(o.bin, "tmux") {
		t.Errorf("return = %+v", rec.Return)
	}

	// The next one joins the session it finds, by its ID.
	c = o.check(t.Context(), r)
	if c.dest.Name != "harbor" || c.dest.SessionID == "" {
		t.Fatalf("check = %+v", c)
	}
	if got := o.open(t.Context(), r, c, openTmux); got.err != nil || got.run == nil {
		t.Fatalf("open = %+v", got)
	}
	if sessions := srv.Run("list-sessions", "-F", "#{session_name} #{session_windows}"); !strings.Contains(sessions, "harbor 2") || strings.Contains(sessions, "harbor-2") {
		t.Errorf("sessions %q, want harbor with 2 windows", sessions)
	}
	// Not "trailmark", which is what tmux would call its supervisor.
	if names := srv.Run("list-windows", "-t", "harbor:", "-F", "#{window_name} #{automatic-rename}"); names != "codex 0\ncodex 0" {
		t.Errorf("windows %q, want them named after the harness", names)
	}
}

func TestOpenInsideTmux(t *testing.T) {
	srv, outer := tmuxtest.Start(t), tmuxtest.Start(t)
	pane := srv.Run("display-message", "-p", "-t", "base:", "#{pane_id}")
	tty, err := os.Open(srv.Run("display-message", "-p", "-t", pane, "#{pane_tty}"))
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	o := newMachineOpener(t, srv, "TMUX="+srv.Socket()+",1,0", "TMUX_PANE="+pane)
	o.terminal = func() (uint64, error) { return tmux.TerminalID(tty) }
	r := o.request(continuation.Clean, o.repo)

	// Without a terminal attached, the window opens and the notice says so.
	got := o.open(t.Context(), r, o.check(t.Context(), r), openTmux)
	if got.err != nil || got.run != nil || !strings.Contains(got.notice, `"harbor"`) || !strings.Contains(got.notice, "could not be shown") {
		t.Fatalf("open = %+v", got)
	}
	outer.Attach(srv, "base")
	outer.WaitFor("the terminal", func() bool { return srv.Run("list-clients") != "" })
	got = o.open(t.Context(), r, o.check(t.Context(), r), openTmux)
	if got.err != nil || got.run != nil || strings.Contains(got.notice, "could not") || got.launch == "" {
		t.Fatalf("open = %+v", got)
	}
	shown := srv.Run("list-clients", "-F", "#{session_name} #{window_index}")
	if shown != "harbor 1" {
		t.Errorf("the terminal shows %q, want the new window", shown)
	}
	recs := o.launches(t)
	i := slices.IndexFunc(recs, func(r launch.Record) bool { return r.Return.Client != "" })
	if i < 0 || recs[i].Return.Pane != pane || recs[i].Return.ClientPID == 0 || recs[i].Return.Terminal != 0 {
		t.Errorf("records = %+v", recs)
	}
}

func TestDestinationIsDecidedAgain(t *testing.T) {
	srv := tmuxtest.Start(t)
	o := newMachineOpener(t, srv)
	r := o.request(continuation.Resume, o.repo)
	c := o.check(t.Context(), r)
	srv.Run("new-session", "-d", "-s", "harbor", "sleep 60") // another folder
	got := o.open(t.Context(), r, c, openTmux)
	if got.changed == nil || got.changed.dest != (tmux.Destination{Name: "harbor-2"}) || got.run != nil || got.err != nil {
		t.Fatalf("open = %+v", got)
	}
	if recs := o.launches(t); len(recs) != 0 {
		t.Errorf("something was launched: %+v", recs)
	}
	// Opening here does not depend on tmux's sessions.
	if got := o.open(t.Context(), r, c, openHere); got.changed != nil || got.run == nil || got.launch == "" {
		t.Errorf("open here = %+v", got)
	}
	if recs := o.launches(t); len(recs) != 1 || recs[0].Return != (launch.Return{}) {
		t.Errorf("records = %+v, want no return through tmux", recs)
	}
}

func TestOpenedElsewhereSinceTheCheck(t *testing.T) {
	srv := tmuxtest.Start(t)
	o := newMachineOpener(t, srv)
	r := o.request(continuation.Resume, o.repo)
	c := o.check(t.Context(), r)
	if c.reason != "" || c.found.Open {
		t.Fatalf("check = %+v", c)
	}
	path, err := o.store.Add(launch.Record{
		Action: continuation.Resume, Provider: r.prepared.Provider, Store: r.store, SessionID: r.prepared.SessionID,
		Program: filepath.Join(o.bin, "codex"), Args: r.prepared.Args, Dir: o.repo,
	})
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX); err != nil { // as its supervisor does
		t.Fatal(err)
	}
	for _, where := range []openWhere{openTmux, openHere} {
		if got := o.open(t.Context(), r, c, where); got.changed == nil || !got.changed.found.Open || got.run != nil || got.err != nil {
			t.Errorf("open = %+v, want the warning", got)
		}
	}
	if recs := o.launches(t); len(recs) != 1 {
		t.Errorf("%d launches, want only the other one", len(recs))
	}
	r.anyway = true
	if got := o.open(t.Context(), r, c, openHere); got.run == nil {
		t.Errorf("open anyway = %+v", got)
	}
}

// Another program can take the name between the last look and creating.
func TestNameTakenAtTheLastMoment(t *testing.T) {
	srv := tmuxtest.Start(t)
	o := newMachineOpener(t, srv)
	r := o.request(continuation.Resume, o.repo)
	c := o.check(t.Context(), r)
	real, err := os.Readlink(filepath.Join(o.bin, "tmux"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(o.bin, "tmux")); err != nil {
		t.Fatal(err)
	}
	script(t, filepath.Join(o.bin, "tmux"), `case "$*" in *new-session*) `+real+` new-session -d -s harbor -c / "sleep 60";; esac
exec `+real+` "$@"`)
	got := o.open(t.Context(), r, c, openTmux)
	if got.changed == nil || got.changed.dest.Name != "harbor-2" || got.err != nil || got.run != nil {
		t.Errorf("open = %+v", got)
	}
}

func TestWhyItCannotOpen(t *testing.T) {
	srv := tmuxtest.Start(t)
	o := newMachineOpener(t, srv)
	r := o.request(continuation.Resume, o.repo)
	if err := os.Remove(filepath.Join(o.bin, "codex")); err != nil {
		t.Fatal(err)
	}
	if c := o.check(t.Context(), r); c.reason != "codex was not found on your PATH." {
		t.Errorf("no harness: %+v", c)
	}
	script(t, filepath.Join(o.bin, "codex"), "sleep 60")
	c := o.check(t.Context(), r)
	if c.reason != "" {
		t.Fatal(c.reason)
	}
	if err := os.Chmod(filepath.Dir(filepath.Dir(o.store.Dir)), 0o500); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 {
		for _, where := range []openWhere{openTmux, openHere} {
			if got := o.open(t.Context(), r, c, where); got.err == nil || got.run != nil {
				t.Errorf("read-only data directory: %+v", got)
			}
		}
	}
	if err := os.Chmod(filepath.Dir(filepath.Dir(o.store.Dir)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(o.self); err != nil {
		t.Fatal(err)
	}
	if c := o.check(t.Context(), r); !strings.Contains(c.reason, "Restart it") {
		t.Errorf("Trailmark's program is gone: %+v", c)
	}
	if got := o.open(t.Context(), r, c, openHere); got.changed == nil || !strings.Contains(got.changed.reason, "Restart it") {
		t.Errorf("open = %+v, want the reason on the sheet", got)
	}
}

func TestWithoutTmux(t *testing.T) {
	srv := tmuxtest.New(t)
	o := newMachineOpener(t, srv)
	if err := os.Remove(filepath.Join(o.bin, "tmux")); err != nil {
		t.Fatal(err)
	}
	path := o.bin
	o.environ = func() []string { return []string{"PATH=" + path} }
	r := o.request(continuation.Resume, o.repo)
	c := o.check(t.Context(), r)
	if c.tmux || c.tmuxReason != "" || c.reason != "" {
		t.Errorf("check = %+v, want nothing said about tmux", c)
	}
	if got := o.open(t.Context(), r, c, openHere); got.run == nil || got.err != nil {
		t.Errorf("open = %+v", got)
	}
	script(t, filepath.Join(o.bin, "tmux"), "echo tmux 3.0")
	if c := o.check(t.Context(), r); c.tmux || !strings.Contains(c.tmuxReason, "too old") {
		t.Errorf("old tmux: %+v", c)
	}
}

func TestTmuxThatStopsAnswering(t *testing.T) {
	srv := tmuxtest.Start(t)
	o := newMachineOpener(t, srv)
	r := o.request(continuation.Resume, o.repo)
	c := o.check(t.Context(), r)
	real, err := os.Readlink(filepath.Join(o.bin, "tmux"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(o.bin, "tmux")); err != nil {
		t.Fatal(err)
	}
	script(t, filepath.Join(o.bin, "tmux"), `case "$*" in *new-session*) echo x >> "`+o.repo+`/tries"; exec sleep 30;; esac
exec `+real+` "$@"`)
	got := o.open(t.Context(), r, c, openTmux)
	if got.run != nil || got.changed != nil || got.err != nil || got.notice != "tmux did not answer. The conversation may have opened; check before trying again." || got.launch == "" {
		t.Errorf("open = %+v", got)
	}
	if data, _ := os.ReadFile(filepath.Join(o.repo, "tries")); string(data) != "x\n" {
		t.Errorf("tried %q, want once", data)
	}
}

func TestFindingWhereItIsOpen(t *testing.T) {
	srv := tmuxtest.Start(t)
	o := newMachineOpener(t, srv)
	srv.Run("new-session", "-d", "-s", "work", "sleep 60")
	pane := srv.Run("new-window", "-d", "-P", "-F", "#{pane_id} #{pane_pid}", "-t", "work:", "sleep 60")
	id, pid, _ := strings.Cut(pane, " ")
	// The agent, 900002, runs below a shell in that pane.
	for child, parent := range map[string]string{"900002": "900001", "900001": pid} {
		writeFile(t, filepath.Join(o.proc, child, "stat"), child+" (x) S "+parent+strings.Repeat(" 0", 30)+"\n")
	}
	place, _ := o.tmux(t.Context())
	at := o.paneOf(t.Context(), place, 900002)
	if at == nil || at.PaneID != id || at.SessionName != "work" || at.WindowIndex != 1 {
		t.Fatalf("pane = %+v, want %s", at, id)
	}
	if other := o.paneOf(t.Context(), place, 900009); other != nil {
		t.Errorf("an unknown process is in %+v", other)
	}
	got := o.show(t.Context(), at.Window)
	if got.err != nil || got.run == nil {
		t.Errorf("show = %+v, want to attach", got)
	}
}

func TestListingWindows(t *testing.T) {
	srv := tmuxtest.New(t)
	o := newMachineOpener(t, srv)
	if panes, err := o.windows(t.Context(), nil); err != nil || len(panes) != 0 {
		t.Fatalf("without a server: %+v, %v", panes, err)
	}
	srv.Run("-f", "/dev/null", "new-session", "-d", "-s", "base", "sleep 60")
	r := o.request(continuation.Resume, o.repo)
	if got := o.open(t.Context(), r, o.check(t.Context(), r), openTmux); got.err != nil || got.run == nil {
		t.Fatalf("open = %+v", got)
	}
	// Its supervisor, which the launch file names once it has started.
	file, err := filepath.Glob(filepath.Join(o.store.Dir, "*.launch"))
	if err != nil || len(file) != 1 {
		t.Fatal(file, err)
	}
	panes, err := o.windows(t.Context(), []launch.Conversation{{Provider: r.prepared.Provider, Store: r.store}})
	if err != nil || len(panes) != 2 {
		t.Fatalf("windows = %+v, %v", panes, err)
	}
	at := slices.IndexFunc(panes, func(p tmuxPane) bool { return p.SessionName == "harbor" })
	if at < 0 || panes[at].agent != nil {
		t.Fatalf("windows = %+v", panes)
	}
	// Two agents below that pane: the one next to it is what runs there.
	pid := panes[at].PID
	for child, parent := range map[int]int{900001: pid, 900002: 900001} {
		stat := strings.Repeat(" 0", 17) + " 77" + strings.Repeat(" 0", 9)
		writeFile(t, filepath.Join(o.proc, itoa(child), "stat"), itoa(child)+" (x) S "+itoa(parent)+stat+"\n")
	}
	writeFile(t, filepath.Join(o.proc, "900002", "cmdline"), "codex\x00exec\x00")
	home := filepath.Dir(o.repo)
	writeFile(t, filepath.Join(home, "sessions", "900001.json"), `{"pid":900001,"sessionId":"c-9","procStart":"77"}`)
	store := launch.Conversation{Provider: model.ProviderClaudeCode, Store: filepath.Join(home, "projects", "-work")}
	panes, err = o.windows(t.Context(), []launch.Conversation{store})
	if err != nil || panes[at].agent == nil || panes[at].agent.SessionID != "c-9" || panes[at].agent.Provider != model.ProviderClaudeCode {
		t.Errorf("windows = %+v, %v", panes[at].agent, err)
	}
}
