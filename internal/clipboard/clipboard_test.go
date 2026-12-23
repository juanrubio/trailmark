package clipboard

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeHelper installs a wl-copy script as the only thing on PATH, so
// no test can reach a real clipboard.
func fakeHelper(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wl-copy"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func copyWithin(t *testing.T, limit time.Duration, text string) error {
	t.Helper()
	start := time.Now()
	err := System{}.Copy(text)
	if took := time.Since(start); took > limit {
		t.Fatalf("Copy took %s, want under %s", took, limit)
	}
	return err
}

func TestHelperLeavingAChildOnStderrDoesNotStallCopy(t *testing.T) {
	fakeHelper(t, "/bin/cat >/dev/null\n/bin/sleep 3 &\nexit 0\n")
	if err := copyWithin(t, 2*time.Second, "text"); err != nil {
		t.Fatalf("a helper that exited 0 must count as success: %v", err)
	}
}

// A child that keeps the input pipe open without reading it leaves
// the writer blocked after the helper has exited.
func TestHelperLeavingAChildOnStdinDoesNotStallCopy(t *testing.T) {
	fakeHelper(t, "exec 3<&0\n/bin/sleep 3 <&3 &\nexit 0\n")
	if err := copyWithin(t, 2*time.Second, strings.Repeat("x", 1<<20)); err != nil {
		t.Fatalf("a helper that exited 0 must count as success: %v", err)
	}
}

func TestFailingHelperIsReported(t *testing.T) {
	fakeHelper(t, "/bin/sleep 3 &\nexit 1\n")
	if err := copyWithin(t, 2*time.Second, "text"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}
