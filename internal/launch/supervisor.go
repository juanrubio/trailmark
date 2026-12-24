package launch

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/termtext"
)

// Argument makes Trailmark run as a supervisor. It is not for users.
const Argument = "__supervise"

const statusUsage = 2

// errOpen refuses to put a second agent on one conversation.
var errOpen = errors.New("This conversation is already open.")

// Supervise starts the agent of one launch file, waits for it, and
// returns the exit status for this process.
func Supervise(args []string) int {
	if len(args) != 1 {
		fmt.Println("trailmark: this is not a command for you to run; start trailmark without arguments")
		return statusUsage
	}
	// These keys are for the agent. They are caught and not ignored,
	// because an agent would inherit ignoring them. SIGTTOU may be
	// ignored already, by a Trailmark that is handing over its terminal.
	keys := make(chan os.Signal, 8)
	signal.Notify(keys, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTSTP, syscall.SIGTTIN, syscall.SIGTTOU)
	terminal, _ := term.GetState(os.Stdin.Fd())
	f, r, err := open(args[0])
	if err != nil {
		if errors.Is(err, ErrVersion) {
			err = ErrVersion
		}
		waitForEnter(err.Error(), keys)
		return statusUsage
	}
	defer comeBack(r.Return)
	pid, err := start(Store{Dir: filepath.Dir(args[0])}, f, r)
	if err != nil {
		waitForEnter(err.Error(), keys)
		return 1
	}
	signal.Ignore(syscall.SIGTTOU) // the agent has started, so it does not inherit this
	status := wait(pid)
	// Before any message, and even if the agent left programs running
	// that still hold the file.
	_ = flock(f, syscall.LOCK_UN)
	takeTerminal(os.Stdin)
	if status == 0 || status == 128+int(syscall.SIGINT) {
		return status
	}
	if terminal != nil {
		_ = term.Restore(os.Stdin.Fd(), terminal)
		fmt.Print(plainScreen)
	}
	waitForEnter(fmt.Sprintf("The agent ended with status %d.", status), keys)
	return status
}

// plainScreen turns off what a crashed agent may have left on: special
// key reports, mouse reports and marked pastes. It shows the cursor.
const plainScreen = "\x1b[=0u\x1b[>4m\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[?25h"

// start decides whether the agent may start, and starts it. Only one
// supervisor at a time gets past the shared lock, so two starts of one
// conversation cannot both find it free.
func start(s Store, f *os.File, r Record) (pid int, err error) {
	release, err := s.lockAll(lockWait)
	if err != nil {
		return 0, err
	}
	defer release()
	open := slices.ContainsFunc(s.running(), func(other Running) bool { return other.holds(r) })
	if r.PID != 0 || flock(f, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return 0, errors.New("This launch has already been used.")
	}
	// From here on the file says that its supervisor has started.
	r.PID = os.Getpid()
	defer func() {
		if err != nil {
			_ = flock(f, syscall.LOCK_UN)
		}
	}()
	if err := rewrite(f, r); err != nil {
		return 0, err
	}
	if open && !r.Anyway {
		return 0, errOpen
	}
	cmd := &exec.Cmd{
		Path: r.Program, Args: r.Args, Dir: r.Dir, Env: agentEnv(os.Environ(), r),
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		// The agent keeps the lock if this process is killed.
		ExtraFiles: []*os.File{f},
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("The agent could not be started: %w.", err)
	}
	r.AgentPID = cmd.Process.Pid
	_ = rewrite(f, r) // only used to recognize the agent
	return cmd.Process.Pid, nil
}

// holds reports whether a running launch has the conversation that next
// wants to resume. Fork and Clean start conversations of their own.
func (r Running) holds(next Record) bool {
	return next.Action == continuation.Resume && r.Action == continuation.Resume &&
		r.Provider == next.Provider && r.Store == next.Store && r.SessionID == next.SessionID
}

// agentEnv is the agent's environment: this one, with a PATH that does
// not reach into the project, and the launch's changes in order.
func agentEnv(env []string, r Record) []string {
	set := func(name, value string, unset bool) {
		env = slices.DeleteFunc(env, func(e string) bool { return strings.HasPrefix(e, name+"=") })
		if !unset {
			env = append(env, name+"="+value)
		}
	}
	for _, e := range env {
		if path, ok := strings.CutPrefix(e, "PATH="); ok {
			set("PATH", CleanPath(path), false)
			break
		}
	}
	set("PWD", r.Dir, false)
	for _, change := range r.Env {
		set(change.Name, change.Value, change.Unset)
	}
	return env
}

// wait waits for the agent and returns its status as a shell would. An
// agent that stops itself is continued: there is no shell to do it from.
func wait(pid int) int {
	for {
		var status syscall.WaitStatus
		_, err := syscall.Wait4(pid, &status, syscall.WUNTRACED, nil)
		switch {
		case err == syscall.EINTR:
		case err != nil:
			return 1
		case status.Exited():
			return status.ExitStatus()
		case status.Signaled():
			return 128 + int(status.Signal())
		default:
			group, err := syscall.Getpgid(pid)
			if err != nil {
				group = syscall.Getpgrp()
			}
			_ = foreground(os.Stdin, group)
			_ = syscall.Kill(-group, syscall.SIGCONT)
		}
	}
}

// waitForEnter shows a message until the user has read it. Without a
// terminal there is nobody to wait for.
func waitForEnter(message string, keys <-chan os.Signal) {
	message = termtext.Sanitize(message)
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Println(message)
		return
	}
	for len(keys) > 0 {
		<-keys // meant for the agent
	}
	fmt.Printf("\r\n%s Press Enter to close.\r\n", message)
	entered := make(chan struct{})
	go func() {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		close(entered)
	}()
	for {
		select {
		case <-entered:
			return
		case key := <-keys:
			if key == syscall.SIGINT || key == syscall.SIGQUIT {
				return
			}
		}
	}
}

// foreground gives a terminal to a process group. The caller must be
// ignoring SIGTTOU unless its own group has the terminal.
func foreground(terminal *os.File, group int) error {
	return unix.IoctlSetPointerInt(int(terminal.Fd()), unix.TIOCSPGRP, group)
}

// takeTerminal gives a terminal back to this process.
func takeTerminal(terminal *os.File) { _ = foreground(terminal, syscall.Getpgrp()) }
