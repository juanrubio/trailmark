package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// program is Trailmark, built once for the tests that run it.
var program string

func TestMain(m *testing.M) {
	os.Exit(func() int {
		dir, err := os.MkdirTemp("", "trailmark")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		program = filepath.Join(dir, "trailmark")
		if out, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
			panic(string(out))
		}
		return m.Run()
	}())
}

func TestSupervisorIsNotAnOption(t *testing.T) {
	out, err := exec.Command(program, "--help").CombinedOutput()
	if err != nil || strings.Contains(string(out), "supervise") {
		t.Errorf("--help: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"__supervise"}, {"__supervise", "/nowhere/x.launch"}, {"__supervise", "/etc/hosts"}} {
		cmd := exec.Command(program, args...)
		out, err := cmd.CombinedOutput()
		if err == nil || cmd.ProcessState.ExitCode() != 2 || len(out) == 0 {
			t.Errorf("%q: %v, %q, want status 2 and a message", args, err, out)
		}
	}
}
