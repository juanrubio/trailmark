package launch

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/tmux/tmuxtest"
)

// The test program also plays Trailmark's own parts: its supervisor, and
// Trailmark itself giving its terminal to one.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "direct" {
		err := DirectCommand(os.Args[0], os.Args[2]).Run()
		fmt.Println("back in Trailmark:", err)
		var line string
		fmt.Scanln(&line)
		fmt.Println("read:", line)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == Argument {
		os.Exit(Supervise(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// scripted writes a launch file for an agent that is a shell script.
func scripted(t *testing.T, s Store, dir, script string, edit ...func(*Record)) string {
	t.Helper()
	r := testRecord()
	r.Program, r.Args, r.Dir, r.Env = "/bin/sh", []string{"sh", "-c", script}, dir, nil
	for _, change := range edit {
		change(&r)
	}
	return add(t, s, r)
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func self(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

const untilDone = `while [ ! -e done ]; do sleep 0.05; done; `

func TestKeysReachTheAgentOnly(t *testing.T) {
	for _, mode := range []string{Argument, "direct"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			srv, s, dir := tmuxtest.Start(t), Store{Dir: t.TempDir()}, t.TempDir()
			path := scripted(t, s, dir, `trap 'echo interrupted' INT; echo ready; `+untilDone+`kill -STOP $$; echo went on; sleep 1`)
			pane := srv.Window(nil, self(t), mode, path)
			srv.WaitForText(pane, "ready")
			srv.Run("send-keys", "-t", pane, "C-c")
			srv.WaitForText(pane, "interrupted")
			srv.Run("send-keys", "-t", pane, "C-z")
			srv.Run("send-keys", "-t", pane, "C-z")
			if state, err := s.State(path); err != nil || state != Active {
				t.Fatalf("after the keys: %v, %v", state, err)
			}
			touch(t, filepath.Join(dir, "done"))
			srv.WaitForText(pane, "went on")
			if mode == Argument {
				srv.WaitFor("the window to close", func() bool { return srv.Gone(pane) })
				return
			}
			srv.WaitForText(pane, "back in Trailmark: <nil>")
			srv.Run("send-keys", "-t", pane, "hello", "Enter")
			srv.WaitForText(pane, "read: hello")
		})
	}
}

func TestAgentIgnoresNoSignals(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	for _, mode := range []string{Argument, "direct"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			srv, s, dir := tmuxtest.Start(t), Store{Dir: t.TempDir()}, t.TempDir()
			pane := srv.Window(nil, self(t), mode, scripted(t, s, dir, `grep SigIgn /proc/self/status; `+untilDone))
			srv.WaitForText(pane, "SigIgn:\t0000000000000000")
			touch(t, filepath.Join(dir, "done"))
		})
	}
}

func TestHowTheAgentEnded(t *testing.T) {
	for _, tc := range []struct{ name, script, message string }{
		{"normally", "exit 0", ""},
		{"with Ctrl+C's status", "exit 130", ""},
		{"by Ctrl+C", "kill -INT $$", ""},
		{"failed", "echo sorry; exit 3", "The agent ended with status 3. Press Enter to close."},
		{"failed with a changed terminal", "stty raw -echo; exit 1", "The agent ended with status 1. Press Enter to close."},
		{"crashed", "kill -SEGV $$", "The agent ended with status 139. Press Enter to close."},
		{"crashed while another program had the terminal", "set -m; sh -c 'kill -KILL $PPID'", "The agent ended with status 137. Press Enter to close."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, s, dir := tmuxtest.Start(t), Store{Dir: t.TempDir()}, t.TempDir()
			path := scripted(t, s, dir, untilDone+tc.script)
			pane := srv.Window(nil, self(t), Argument, path)
			srv.WaitFor("the agent", func() bool { state, _ := s.State(path); return state == Active })
			touch(t, filepath.Join(dir, "done"))
			if tc.message != "" {
				srv.WaitForText(pane, tc.message)
				if state, err := s.State(path); err != nil || state != Ended {
					t.Errorf("while the message shows: %v, %v, want Ended", state, err)
				}
				time.Sleep(100 * time.Millisecond)
				if srv.Gone(pane) {
					t.Fatal("the window closed before Enter")
				}
				srv.Run("send-keys", "-t", pane, "Enter")
			}
			srv.WaitFor("the window to close", func() bool { return srv.Gone(pane) })
		})
	}
}

// Without its supervisor, an agent in Trailmark's own terminal would
// keep reading and writing behind Trailmark.
func TestKilledSupervisorTakesItsAgentAlong(t *testing.T) {
	srv, s, dir := tmuxtest.Start(t), Store{Dir: t.TempDir()}, t.TempDir()
	path := scripted(t, s, dir, `trap 'touch hung-up; exit' HUP; echo ready; stty raw -echo; `+untilDone)
	pane := srv.Window(nil, self(t), "direct", path)
	srv.WaitForText(pane, "ready")
	running, err := s.Running()
	if err != nil || len(running) != 1 {
		t.Fatalf("Running = %+v, %v", running, err)
	}
	if err := syscall.Kill(running[0].PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	srv.WaitForText(pane, "back in Trailmark: The agent was interrupted")
	if _, err := os.Stat(filepath.Join(dir, "hung-up")); err != nil {
		t.Error("the agent was not told, or Trailmark did not wait for it")
	}
	if state, err := s.State(path); err != nil || state != Ended {
		t.Errorf("state %v, %v, want Ended", state, err)
	}
	// Enter ends a line only if the terminal is as it was before.
	srv.Run("send-keys", "-t", pane, "hello", "Enter")
	srv.WaitForText(pane, "read: hello")
}

func TestAgentThatCannotStart(t *testing.T) {
	srv, s := tmuxtest.Start(t), Store{Dir: t.TempDir()}
	path := scripted(t, s, filepath.Join(t.TempDir(), "gone"), "true")
	pane := srv.Window(nil, self(t), Argument, path)
	srv.WaitForText(pane, "The agent could not be started")
	srv.WaitForText(pane, "Press Enter to close.")
	if state, err := s.State(path); err != nil || state != Ended {
		t.Errorf("state %v, %v, want Ended", state, err)
	}
	srv.Run("send-keys", "-t", pane, "C-c")
	srv.WaitFor("Ctrl+C to close the message", func() bool { return srv.Gone(pane) })
}

// started runs a supervisor without a terminal.
func started(t *testing.T, path string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	cmd := exec.Command(self(t), Argument, path)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, &out
}

func TestOneConversationStartsOnce(t *testing.T) {
	s, dir := Store{Dir: t.TempDir()}, t.TempDir()
	script := `echo x >> started; ` + untilDone
	agents := func() int {
		data, _ := os.ReadFile(filepath.Join(dir, "started"))
		return bytes.Count(data, []byte("x"))
	}
	paths := make([]string, 10)
	for i := range paths {
		paths[i] = scripted(t, s, dir, script)
	}
	var wait sync.WaitGroup
	var mu sync.Mutex
	refused := 0
	for _, path := range paths {
		cmd, out := started(t, path)
		wait.Go(func() {
			_ = cmd.Wait()
			mu.Lock()
			defer mu.Unlock()
			if strings.Contains(out.String(), "This conversation is already open.") {
				refused++
			}
		})
	}
	tmuxtest.WaitFor(t, "nine refusals", func() bool { mu.Lock(); defer mu.Unlock(); return refused == 9 })
	if n := agents(); n != 1 {
		t.Fatalf("%d agents started, want 1", n)
	}

	anyway := scripted(t, s, dir, script, func(r *Record) { r.Anyway = true })
	second, _ := started(t, anyway)
	tmuxtest.WaitFor(t, "the second agent", func() bool { return agents() == 2 })
	third, out := started(t, scripted(t, s, dir, script))
	if err := third.Wait(); err == nil || !strings.Contains(out.String(), "already open") {
		t.Errorf("third start: %v, %s", err, out)
	}
	// Others are not in its way.
	for name, edit := range map[string]func(*Record){
		"another conversation": func(r *Record) { r.SessionID = "id-2" },
		"another store":        func(r *Record) { r.Store = "/fictional/copy" },
		"another harness":      func(r *Record) { r.Provider = model.ProviderAgy },
		"a fork":               func(r *Record) { r.Action = continuation.Fork },
		"a clean session":      func(r *Record) { r.Action = continuation.Clean },
	} {
		if out, err := exec.Command(self(t), Argument, scripted(t, s, dir, "true", edit)).CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", name, err, out)
		}
	}
	touch(t, filepath.Join(dir, "done"))
	wait.Wait()
	_ = second.Wait()
	if running, err := s.Running(); err != nil || len(running) != 0 {
		t.Errorf("after the end: %v, %v", running, err)
	}
	if out, err := exec.Command(self(t), Argument, anyway).CombinedOutput(); err == nil || agents() != 2 {
		t.Errorf("a launch file started twice: %v, %s", err, out)
	}
}

// A fork holds a conversation of its own, so resuming the first is fine.
func TestForkDoesNotHoldItsOrigin(t *testing.T) {
	s, dir := Store{Dir: t.TempDir()}, t.TempDir()
	path := scripted(t, s, dir, untilDone, func(r *Record) { r.Action = continuation.Fork })
	fork, _ := started(t, path)
	tmuxtest.WaitFor(t, "the fork", func() bool { state, _ := s.State(path); return state == Active })
	if out, err := exec.Command(self(t), Argument, scripted(t, s, dir, "true")).CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
	touch(t, filepath.Join(dir, "done"))
	_ = fork.Wait()
}

func TestLockOutlivesTheSupervisorButNotTheAgent(t *testing.T) {
	s, dir := Store{Dir: t.TempDir()}, t.TempDir()
	path := scripted(t, s, dir, untilDone)
	cmd := exec.Command(self(t), Argument, path) // no pipes: the agent would hold them open
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	state := func(path string, want State) func() bool {
		return func() bool { got, err := s.State(path); return err == nil && got == want }
	}
	tmuxtest.WaitFor(t, "the agent", state(path, Active))
	running, err := s.Running()
	if err != nil || len(running) != 1 || running[0].PID != cmd.Process.Pid || running[0].AgentPID == 0 {
		t.Fatalf("Running = %+v, %v", running, err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	time.Sleep(100 * time.Millisecond)
	if !state(path, Active)() {
		t.Error("a killed supervisor must not end the launch while the agent runs")
	}
	touch(t, filepath.Join(dir, "done"))
	tmuxtest.WaitFor(t, "the launch to end", state(path, Ended))

	leaves := scripted(t, s, dir, `sleep 60 >/dev/null 2>&1 </dev/null & echo $! > left`)
	if out, err := exec.Command(self(t), Argument, leaves).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, "left"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	left, _ := os.FindProcess(pid)
	defer left.Kill()
	if !state(leaves, Ended)() {
		t.Error("a program the agent left behind must not keep the launch running")
	}
}

// The agent must get what a shell would give it for the shown command.
func TestAgentGetsWhatTheCommandSays(t *testing.T) {
	base := t.TempDir()
	bin := filepath.Join(base, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(bin, "codex")
	script := `#!/bin/sh
{ printf '[%s]\n' "$0" "$@"; pwd; env | grep -E '^(PWD|HOME|CODEX_HOME|CLAUDE_CONFIG_DIR|PATH|OTHER)=' | sort; } > "$OUT"
`
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	codex := model.Capability{Provider: model.ProviderCodex, ResumeTemplate: "codex resume {id}"}
	for i, change := range []continuation.EnvChange{{}, {Name: "CODEX_HOME", Value: "/alt home's $(x)"}, {Name: "CODEX_HOME", Unset: true}} {
		dir := filepath.Join(base, "it's a #(touch x) dir;"+strconv.Itoa(i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := continuation.Prepare(continuation.Request{Action: continuation.Resume, Capability: codex, Provider: model.ProviderCodex,
			SessionID: "$HOME `id`;", CWD: dir, Home: continuation.Home{Env: change, Known: true}, Options: []string{"--x", "", "a\\b;"}})
		if !p.Available {
			t.Fatal(p.Reason)
		}
		run := func(out, path string, args ...string) string {
			cmd := exec.Command(args[0], args[1:]...)
			cmd.Dir = base
			cmd.Env = []string{"OUT=" + filepath.Join(base, out), "PATH=" + path, "HOME=" + base, "CODEX_HOME=outer", "OTHER=kept", "PWD=/wrong"}
			if msg, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, msg)
			}
			data, err := os.ReadFile(filepath.Join(base, out))
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		clean := bin + ":/usr/bin:/bin"
		want := run("shell", clean, "/bin/sh", "-c", p.Command)
		r := testRecord()
		r.Program, r.Args, r.Dir, r.Env = program, p.Args, p.TargetDir, p.Env
		path := add(t, Store{Dir: filepath.Join(base, "launches")}, r)
		got := run("supervisor", bin+"::/usr/bin:relative/bin:/bin:.", self(t), Argument, path)
		if got != want {
			t.Errorf("%+v\n got %s\nwant %s", change, got, want)
		}
		if !strings.Contains(got, "PWD="+dir) || !strings.Contains(got, "PATH="+clean+"\n") {
			t.Errorf("directory or PATH: %s", got)
		}
	}
}

// The command's own change comes after Trailmark's values.
func TestLaterEnvironmentChangesWin(t *testing.T) {
	got := agentEnv([]string{"PATH=/bin", "CODEX_HOME=server", "HOME=/server", "CLAUDE_CONFIG_DIR=/server", "PWD=/", "X=1"}, Record{Dir: "/work", Env: []continuation.EnvChange{
		{Name: "HOME", Value: "/home/me"}, {Name: "CODEX_HOME", Value: "/mine"}, {Name: "CLAUDE_CONFIG_DIR", Unset: true}, {Name: "CODEX_HOME", Value: "/shown"},
	}})
	slices.Sort(got)
	if want := []string{"CODEX_HOME=/shown", "HOME=/home/me", "PATH=/bin", "PWD=/work", "X=1"}; !slices.Equal(got, want) {
		t.Errorf("env = %q, want %q", got, want)
	}
}

func TestSuperviseRefusesAnythingElse(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	bad := filepath.Join(s.Dir, "bad"+suffix)
	if err := os.WriteFile(bad, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	newer := filepath.Join(s.Dir, "newer"+suffix)
	if err := os.WriteFile(newer, []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"nothing":         {nil, "not a command"},
		"missing file":    {[]string{filepath.Join(s.Dir, "none"+suffix)}, "no such file"},
		"two files":       {[]string{bad, bad}, "not a command"},
		"another version": {[]string{newer}, "Trailmark was updated while it was open. Restart it and try again."},
		"ordinary file":   {[]string{"/etc/hosts"}, "not a launch file"},
	} {
		out, err := exec.Command(self(t), append([]string{Argument}, tc.args...)...).CombinedOutput()
		var exit *exec.ExitError
		if e, ok := err.(*exec.ExitError); ok {
			exit = e
		}
		if exit == nil || exit.ExitCode() != 2 || !strings.Contains(string(out), tc.want) {
			t.Errorf("%s: %v, %q, want status 2 and %q", name, err, out, tc.want)
		}
	}
}

func TestFindProgram(t *testing.T) {
	base := t.TempDir()
	write := func(name string, mode os.FileMode) {
		path := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("one/claude", 0o644)
	write("two/claude", 0o755)
	write("three/claude", 0o755)
	write("here/claude", 0o755)
	write("dir/claude/x", 0o644)
	t.Chdir(filepath.Join(base, "here"))
	join := func(dirs ...string) string { return strings.Join(dirs, ":") }
	at := func(name string) string { return filepath.Join(base, name) }
	got, err := FindProgram("claude", join("", ".", "../three", at("dir"), at("one"), at("two"), at("three")))
	if err != nil || got != at("two/claude") {
		t.Errorf("FindProgram = %q, %v", got, err)
	}
	for _, path := range []string{"", ".", "../three", at("one"), at("none")} {
		if got, err := FindProgram("claude", path); err == nil || err.Error() != "claude was not found on your PATH." {
			t.Errorf("PATH %q: %q, %v", path, got, err)
		}
	}
	if got := CleanPath(":/a:b:./c::/d:"); got != "/a:/d" {
		t.Errorf("CleanPath = %q", got)
	}
}
