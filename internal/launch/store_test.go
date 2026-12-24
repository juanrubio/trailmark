package launch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

func testRecord() Record {
	return Record{
		Action: continuation.Resume, Provider: model.ProviderCodex, Store: "/fictional/sessions", SessionID: "id-1",
		Program: "/fictional/bin/codex", Args: []string{"codex", "resume", "id-1"}, Dir: "/fictional/harbor",
		Env: []continuation.EnvChange{{Name: "CODEX_HOME", Unset: true}},
	}
}

func add(t *testing.T, s Store, r Record) string {
	t.Helper()
	path, err := s.Add(r)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// hold locks a launch file as a supervisor does, and records its PID.
func hold(t *testing.T, path string, pid int) *os.File {
	t.Helper()
	f, r, err := open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	r.PID = pid
	if err := rewrite(f, r); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestAddWritesAPrivateFile(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "data", "launches")}
	path := add(t, s, testRecord())
	if filepath.Dir(path) != s.Dir {
		t.Errorf("written to %s", path)
	}
	for name, want := range map[string]os.FileMode{path: 0o600, s.Dir: 0o700 | os.ModeDir} {
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != want {
			t.Errorf("%s has mode %v, want %v", name, info.Mode(), want)
		}
	}
	got, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != Version || got.SessionID != "id-1" || len(got.Args) != 3 || !got.Env[0].Unset {
		t.Errorf("read back %+v", got)
	}
	if other := add(t, s, testRecord()); other == path {
		t.Error("two launches share one file")
	}
}

func TestReadRefusesAnythingElse(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	good := add(t, s, testRecord())
	data, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, mode os.FileMode) string {
		path := filepath.Join(s.Dir, name)
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	link := filepath.Join(s.Dir, "link"+suffix)
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(s.Dir, "pipe"+suffix)
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	edited := func(old, new string) string {
		out := strings.Replace(string(data), old, new, 1)
		if out == string(data) {
			t.Fatalf("%q is not in %s", old, data)
		}
		return out
	}
	for name, path := range map[string]string{
		"missing":             filepath.Join(s.Dir, "none"+suffix),
		"relative":            filepath.Base(good),
		"directory":           s.Dir,
		"symlink":             link,
		"pipe":                pipe,
		"readable by others":  write("open"+suffix, string(data), 0o644),
		"another name":        write("other.json", string(data), 0o600),
		"not JSON":            write("text"+suffix, "launch", 0o600),
		"empty":               write("empty"+suffix, "", 0o600),
		"too large":           write("large"+suffix, string(data)+strings.Repeat(" ", maxFile), 0o600),
		"no program":          write("program"+suffix, edited("/fictional/bin/codex", "codex"), 0o600),
		"no arguments":        write("args"+suffix, edited(`"args":["codex","resume","id-1"]`, `"args":[]`), 0o600),
		"relative directory":  write("dir"+suffix, edited("/fictional/harbor", "harbor"), 0o600),
		"unexpected variable": write("env"+suffix, edited("CODEX_HOME", "LD_PRELOAD"), 0o600),
	} {
		if _, err := Read(path); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	newer := write("newer"+suffix, edited(`"version":1`, `"version":2`), 0o600)
	if _, err := Read(newer); !errors.Is(err, ErrVersion) {
		t.Errorf("another version: %v, want ErrVersion", err)
	}
	if _, err := Read(good); err != nil {
		t.Errorf("the good file is refused: %v", err)
	}
}

func TestStateFollowsTheLock(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	path := add(t, s, testRecord())
	want := func(state State) {
		t.Helper()
		if got, err := s.State(path); err != nil || got != state {
			t.Errorf("State = %v, %v, want %v", got, err, state)
		}
	}
	want(Waiting)
	f := hold(t, path, 4321)
	want(Active)
	if running, err := s.Running(); err != nil || len(running) != 1 || running[0].Path != path || running[0].PID != 4321 {
		t.Errorf("Running = %+v, %v", running, err)
	}
	// Asking must not take the lock away or leave one behind.
	want(Active)
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	want(Ended)
	if running, err := s.Running(); err != nil || len(running) != 0 {
		t.Errorf("after the end: %+v, %v", running, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	want(Ended)
}

func TestRunningSkipsWhatItCannotRead(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	hold(t, add(t, s, testRecord()), 10)
	if err := os.WriteFile(filepath.Join(s.Dir, "bad"+suffix), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := testRecord()
	other.SessionID = "id-2"
	hold(t, add(t, s, other), 11)
	running, err := s.Running()
	if err != nil || len(running) != 2 {
		t.Errorf("Running = %+v, %v, want both launches", running, err)
	}
	if none, err := (Store{Dir: filepath.Join(s.Dir, "never")}).Running(); err != nil || len(none) != 0 {
		t.Errorf("no folder yet: %v, %v", none, err)
	}
}

func TestAddRemovesOldFilesOnly(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	aged := func(age time.Duration) string {
		path := add(t, s, testRecord())
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	recent, old, running := aged(23*time.Hour), aged(25*time.Hour), aged(25*time.Hour)
	unrelated := filepath.Join(s.Dir, "notes.txt")
	if err := os.WriteFile(unrelated, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-100 * time.Hour)
	if err := os.Chtimes(unrelated, at, at); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(running, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	add(t, s, testRecord())
	for path, want := range map[string]bool{recent: true, old: false, running: true, unrelated: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", filepath.Base(path), err == nil, want)
		}
	}
}

func TestSharedLockGivesUp(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	path := add(t, s, testRecord())
	release, err := s.lockAll(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.lockAll(50 * time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Errorf("err = %v, want ErrBusy", err)
	}
	release()
	if _, err := s.State(path); err != nil {
		t.Errorf("after the release: %v", err)
	}
}

func TestAddReportsAnUnwritableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o700) })
	if _, err := (Store{Dir: filepath.Join(parent, "launches")}).Add(testRecord()); err == nil {
		t.Error("no error for a folder that cannot be created")
	}
}
