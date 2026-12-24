package launch

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
)

// ErrInterrupted says that an agent ended because its supervisor did.
var ErrInterrupted = errors.New("The agent was interrupted, because the program that started it was killed.")

// Direct runs a supervisor in this terminal. It is a tea.ExecCommand.
type Direct struct{ self, path string }

// DirectCommand prepares the launch in a file to run in this terminal.
// self is Trailmark's own program.
func DirectCommand(self, path string) *Direct { return &Direct{self: self, path: path} }

// The agent needs the terminal itself, not what Bubble Tea reads from
// and writes to in its place.
func (d *Direct) SetStdin(io.Reader)  {}
func (d *Direct) SetStdout(io.Writer) {}
func (d *Direct) SetStderr(io.Writer) {}

// Run waits for the supervisor. It reports only that it could not run
// or was killed: how the agent ended, the supervisor has already said.
func (d *Direct) Run() error {
	terminal, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer terminal.Close()
	// A process that is not in the foreground may change that only while
	// it ignores this signal: the child before it starts the supervisor,
	// and this process afterwards.
	signal.Ignore(syscall.SIGTTOU)
	defer signal.Reset(syscall.SIGTTOU)
	cmd := exec.Command(d.self, Argument, d.path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if !term.IsTerminal(os.Stdin.Fd()) {
		cmd.Stdin = terminal
	}
	// In a group of its own, Ctrl+C and Ctrl+Z do not reach Trailmark.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Foreground: true, Ctty: int(terminal.Fd())}
	before, _ := term.GetState(terminal.Fd())
	err = cmd.Run()
	var exit *exec.ExitError
	killed := errors.As(err, &exit) && !exit.Exited()
	if killed {
		hangUp(cmd.Process.Pid)
	}
	takeTerminal(terminal)
	switch {
	case killed:
		// The supervisor would have done this.
		if before != nil {
			_ = term.Restore(terminal.Fd(), before)
		}
		_, _ = terminal.WriteString(plainScreen)
		return ErrInterrupted
	case exit != nil:
		return nil
	}
	return err
}

// hangUp tells a process group that its terminal is gone, as closing
// the window would, and gives it a moment to end.
func hangUp(group int) {
	_ = syscall.Kill(-group, syscall.SIGHUP)
	_ = syscall.Kill(-group, syscall.SIGCONT) // in case it is stopped
	for range 40 {
		if syscall.Kill(-group, 0) != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
