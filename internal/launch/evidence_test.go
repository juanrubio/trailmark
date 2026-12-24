package launch

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/tmux/tmuxtest"
)

// machine is a made-up /proc and a folder for provider homes.
type machine struct {
	t          *testing.T
	proc, base string
}

func newMachine(t *testing.T) machine {
	return machine{t: t, proc: t.TempDir(), base: t.TempDir()}
}

func (m machine) write(path, body string) string {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		m.t.Fatal(err)
	}
	return path
}

// process adds a process. start is its start time in clock ticks.
func (m machine) process(pid, parent int, start, name, dir string, args ...string) {
	m.t.Helper()
	at := filepath.Join(m.proc, strconv.Itoa(pid))
	fields := make([]string, 50)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0], fields[1], fields[19] = "S", strconv.Itoa(parent), start
	m.write(filepath.Join(at, "stat"), fmt.Sprintf("%d (%s) %s\n", pid, name, strings.Join(fields, " ")))
	m.write(filepath.Join(at, "cmdline"), strings.Join(args, "\x00")+"\x00")
	if dir != "" {
		if err := os.Symlink(dir, filepath.Join(at, "cwd")); err != nil {
			m.t.Fatal(err)
		}
	}
}

// claude adds the record Claude Code keeps for a process.
func (m machine) claude(name string, pid int, session, start string) string {
	return m.write(filepath.Join(m.base, "claude", "sessions", name), fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":%q,"cwd":"/work","extra":[1]}`, pid, session, start))
}

func (m machine) conversation(p model.Provider, id string) Conversation {
	store := map[model.Provider]string{
		model.ProviderClaudeCode: "claude/projects/-work", model.ProviderCodex: "codex/sessions", model.ProviderAgy: "agy/brain",
	}[p]
	return Conversation{Provider: p, Store: filepath.Join(m.base, store), SessionID: id, Dir: "/work"}
}

func TestClaudeCodeRecords(t *testing.T) {
	m := newMachine(t)
	m.process(100, 1, "5000", "claude", "/work", "claude")
	m.process(200, 1, "6000", "odd) S 1 (x", "/work", "claude")
	m.process(300, 1, "7000", "bash", "/work", "bash")
	m.claude("100.json", 100, "running", "5000")
	m.claude("200.json", 200, "odd-name", "6000")
	m.claude("300.json", 300, "reused-pid", "1234")
	m.claude("400.json", 400, "ended", "8000")
	m.claude("101.json", 100, "other-file", "5000")
	m.claude("100.key", 100, "key-file", "5000")
	m.claude("notes.json", 100, "other-name", "5000")
	m.write(filepath.Join(m.base, "claude/sessions/500.json"), `{"pid":500,"sessionId":`)
	m.process(500, 1, "1", "claude", "/work", "claude")
	m.write(filepath.Join(m.base, "claude/sessions/600.json"), `{"pid":600,"sessionId":"large","procStart":"1"}`+strings.Repeat(" ", 64<<10))
	m.process(600, 1, "1", "claude", "/work", "claude")
	m.write(filepath.Join(m.base, "elsewhere.json"), `{"pid":700,"sessionId":"linked","procStart":"1"}`)
	m.process(700, 1, "1", "claude", "/work", "claude")
	if err := os.Symlink(filepath.Join(m.base, "elsewhere.json"), filepath.Join(m.base, "claude/sessions/700.json")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(m.base, "claude/sessions/800.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	for id, pid := range map[string]int{
		"running": 100, "odd-name": 200,
		"reused-pid": 0, "ended": 0, "other-file": 0, "key-file": 0, "other-name": 0, "large": 0, "linked": 0, "never": 0, "": 0,
	} {
		got := Check(m.conversation(model.ProviderClaudeCode, id), nil, m.proc)
		if want := (Found{Open: pid != 0, PID: pid}); got != want {
			t.Errorf("%q: %+v, want %+v", id, got, want)
		}
	}
	c := m.conversation(model.ProviderClaudeCode, "running")
	if got := Check(c, nil, filepath.Join(m.proc, "none")); got != (Found{}) {
		t.Errorf("without /proc: %+v, want nothing known", got)
	}
	c.Store = filepath.Join(m.base, "copy", "projects", "-work")
	if got := Check(c, nil, m.proc); got != (Found{}) {
		t.Errorf("the same ID in another home: %+v", got)
	}
}

func TestKeyFilesAreNeverOpened(t *testing.T) {
	m := newMachine(t)
	// Opening a pipe to read would leave a trace: it would wait, or be
	// seen by a writer.
	m.claude("1.json", 1, "x", "1")
	key := filepath.Join(m.base, "claude/sessions/1.key")
	if err := syscall.Mkfifo(key, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(key)
	if err != nil {
		t.Fatal(err)
	}
	Check(m.conversation(model.ProviderClaudeCode, "x"), nil, m.proc)
	if after, err := os.Stat(key); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("key file: %v", err)
	}
	for name, want := range map[string]bool{"12.json": true, "12.key": false, "12.json.key": false, "x.json": false, "-1.json": false, ".json": false} {
		if got := recordPID(name) != 0; got != want {
			t.Errorf("recordPID(%q) reads it: %v, want %v", name, got, want)
		}
	}
}

func TestAntigravityLocks(t *testing.T) {
	m := newMachine(t)
	line := func(path, kind string, pid int) string {
		var st unix.Stat_t
		if err := unix.Stat(path, &st); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("1: %sFLOCK  ADVISORY  WRITE %d %02x:%02x:%d 0 EOF\n", kind, pid, unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev)), st.Ino)
	}
	lock := func(id string) string { return m.write(filepath.Join(m.base, "agy/presence", id+".lock"), "") }
	open, _, waiting, unseen := lock("open"), lock("left-over"), lock("waiting"), lock("no-pid")
	m.write(filepath.Join(m.proc, "locks"), "2: POSIX  ADVISORY  READ 5 08:01:12 0 EOF\ngarbage\n"+line(open, "", 77)+line(waiting, "-> ", 78)+line(unseen, "", -1))
	for id, want := range map[string]Found{
		"open": {Open: true, PID: 77}, "no-pid": {Open: true},
		"left-over": {}, "waiting": {}, "never": {}, "": {}, "../presence/open": {},
	} {
		if got := Check(m.conversation(model.ProviderAgy, id), nil, m.proc); got != want {
			t.Errorf("%q: %+v, want %+v", id, got, want)
		}
	}
	if err := os.Symlink(open, filepath.Join(m.base, "agy/presence/linked.lock")); err != nil {
		t.Fatal(err)
	}
	if got := Check(m.conversation(model.ProviderAgy, "linked"), nil, m.proc); got != (Found{}) {
		t.Errorf("through a symlink: %+v", got)
	}
	if got := Check(m.conversation(model.ProviderAgy, "open"), nil, filepath.Join(m.proc, "none")); got != (Found{}) {
		t.Errorf("without /proc: %+v", got)
	}
}

// The check reads the real /proc/locks format, and takes no lock.
func TestAntigravityLockOfARealProcess(t *testing.T) {
	if _, err := os.Stat("/proc/locks"); err != nil {
		t.Skip("no /proc/locks")
	}
	m := newMachine(t)
	path := m.write(filepath.Join(m.base, "agy/presence/real.lock"), "")
	holder := exec.Command("flock", path, "sleep", "60")
	if err := holder.Start(); err != nil {
		t.Skip("flock is not installed")
	}
	defer func() { _ = holder.Process.Kill(); _ = holder.Wait() }()
	if fs := new(unix.Statfs_t); unix.Statfs(path, fs) == nil && uint32(fs.Type) == 0x9123683e {
		t.Skip("btrfs shows other device numbers")
	}
	tmuxtest.WaitFor(t, "the lock", func() bool {
		return Check(m.conversation(model.ProviderAgy, "real"), nil, "/proc").Open
	})
}

func TestCodexMayBeOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		dir  string
		args []string
		want bool
	}{
		"in the folder":            {"/work", []string{"codex"}, true},
		"full path, with options":  {"/work", []string{"/opt/bin/codex", "--search"}, true},
		"started by node":          {"/work", []string{"node", "/usr/lib/node_modules/codex/bin/codex.js"}, true},
		"resuming another":         {"/work", []string{"codex", "resume", "id-9"}, true},
		"app-server":               {"/work", []string{"codex", "app-server"}, false},
		"app-server, with options": {"/work", []string{"codex", "-c", "x=1", "app-server"}, false},
		"in another folder":        {"/work/sub", []string{"codex"}, false},
		"another program":          {"/work", []string{"vim", "codex"}, false},
		"no arguments":             {"/work", nil, false},
	} {
		m := newMachine(t)
		m.process(10, 1, "1", "x", tc.dir, tc.args...)
		if got := Check(m.conversation(model.ProviderCodex, "id-1"), nil, m.proc); got != (Found{Maybe: tc.want}) {
			t.Errorf("%s: %+v, want Maybe %v", name, got, tc.want)
		}
		if got := Check(m.conversation(model.ProviderAgy, "id-1"), nil, m.proc); got != (Found{}) {
			t.Errorf("%s: says something about another harness: %+v", name, got)
		}
	}
	m := newMachine(t)
	real, link := filepath.Join(m.base, "real"), filepath.Join(m.base, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	m.process(10, 1, "1", "codex", resolved, "codex")
	c := m.conversation(model.ProviderCodex, "id-1")
	if c.Dir = link; !Check(c, nil, m.proc).Maybe {
		t.Error("a folder reached through a symlink is the same folder")
	}
}

func TestLaunchesAsEvidence(t *testing.T) {
	m := newMachine(t)
	const claude, codex, agy = model.ProviderClaudeCode, model.ProviderCodex, model.ProviderAgy
	launched := func(p model.Provider, action continuation.Action, id, dir string) []Running {
		return []Running{{Record: Record{Provider: p, Store: m.conversation(p, id).Store, SessionID: id, Action: action, Dir: dir, PID: 40, AgentPID: 41}}}
	}
	// Claude Code started by Trailmark as 41 runs as 42, and has moved to
	// another conversation.
	m.process(40, 1, "1", "trailmark", "/work", "trailmark")
	m.process(41, 40, "1", "sh", "/work", "sh")
	m.process(42, 41, "9", "claude", "/work", "claude")
	m.claude("42.json", 42, "moved-to", "9")
	copied := launched(codex, continuation.Resume, "a", "/work")
	copied[0].Store = "/another/sessions"
	for name, tc := range map[string]struct {
		c       Conversation
		running []Running
		want    Found
	}{
		"resumed":                          {m.conversation(codex, "a"), launched(codex, continuation.Resume, "a", "/work"), Found{Open: true, PID: 40}},
		"resumed, another":                 {m.conversation(codex, "b"), launched(codex, continuation.Resume, "a", "/work"), Found{}},
		"another store":                    {m.conversation(codex, "a"), copied, Found{}},
		"another harness":                  {m.conversation(agy, "a"), launched(codex, continuation.Resume, "a", "/work"), Found{}},
		"clean, same folder":               {m.conversation(agy, "a"), launched(agy, continuation.Clean, "a", "/work"), Found{Maybe: true}},
		"fork, same folder":                {m.conversation(codex, "a"), launched(codex, continuation.Fork, "a", "/work"), Found{Maybe: true}},
		"clean, another folder":            {m.conversation(codex, "a"), launched(codex, continuation.Clean, "a", "/work/sub"), Found{}},
		"moved away":                       {m.conversation(claude, "first"), launched(claude, continuation.Resume, "first", "/work"), Found{}},
		"moved to":                         {m.conversation(claude, "moved-to"), launched(claude, continuation.Resume, "first", "/work"), Found{Open: true, PID: 42}},
		"clean, its conversation is known": {m.conversation(claude, "first"), launched(claude, continuation.Clean, "x", "/work"), Found{}},
	} {
		if got := Check(tc.c, tc.running, m.proc); got != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
	// Without /proc, launches still count.
	if got := Check(m.conversation(claude, "first"), launched(claude, continuation.Resume, "first", "/work"), "/none"); got != (Found{Open: true, PID: 40}) {
		t.Errorf("without /proc: %+v", got)
	}
}

func TestAncestors(t *testing.T) {
	m := newMachine(t)
	m.process(10, 1, "1", "a", "")
	m.process(20, 10, "1", "b ) (", "")
	m.process(30, 20, "1", "c", "")
	m.process(50, 51, "1", "loop", "")
	m.process(51, 50, "1", "loop", "")
	if got := Ancestors(m.proc, 30); !slices.Equal(got, []int{30, 20, 10}) {
		t.Errorf("Ancestors = %v", got)
	}
	if got := Ancestors(m.proc, 99); !slices.Equal(got, []int{99}) {
		t.Errorf("unknown process: %v", got)
	}
	if got := Ancestors(m.proc, 50); len(got) != 2 {
		t.Errorf("a loop: %v", got)
	}
	if got := Ancestors("/proc", 0); len(got) != 0 {
		t.Errorf("no process: %v", got)
	}
}

// The supervisor itself looks, in the real /proc.
func TestSupervisorSeesAgentsOpenedElsewhere(t *testing.T) {
	stat, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		t.Skip("no /proc")
	}
	fields := strings.Fields(string(stat[strings.LastIndex(string(stat), ")")+1:]))
	m := newMachine(t)
	m.claude(strconv.Itoa(os.Getpid())+".json", os.Getpid(), "id-1", fields[19])
	c := m.conversation(model.ProviderClaudeCode, "id-1")
	s := Store{Dir: filepath.Join(m.base, "launches")}
	run := func(edit func(*Record)) (string, error) {
		out, err := exec.Command(self(t), Argument, scripted(t, s, m.base, "echo started", func(r *Record) {
			r.Provider, r.Store, r.SessionID = c.Provider, c.Store, c.SessionID
			edit(r)
		})).CombinedOutput()
		return string(out), err
	}
	if out, err := run(func(*Record) {}); err == nil || !strings.Contains(out, "This conversation is already open.") {
		t.Errorf("open elsewhere: %v, %s", err, out)
	}
	for name, edit := range map[string]func(*Record){
		"anyway":  func(r *Record) { r.Anyway = true },
		"fork":    func(r *Record) { r.Action = continuation.Fork },
		"another": func(r *Record) { r.SessionID = "id-2" },
	} {
		if out, err := run(edit); err != nil || !strings.Contains(out, "started") {
			t.Errorf("%s: %v, %s", name, err, out)
		}
	}
}

func TestAgents(t *testing.T) {
	m := newMachine(t)
	claude, codex, agy := m.conversation(model.ProviderClaudeCode, "c-1"), m.conversation(model.ProviderCodex, "x-1"), m.conversation(model.ProviderAgy, "a-1")
	m.process(100, 90, "5000", "claude", "/work", "claude")
	m.claude("100.json", 100, "c-1", "5000")
	m.process(110, 1, "1", "node", "/work", "node", "/usr/bin/codex")
	m.process(120, 1, "1", "codex", "/work", "codex", "app-server")
	lock := m.write(filepath.Join(m.base, "agy/presence/a-1.lock"), "")
	m.write(filepath.Join(m.base, "agy/presence/a-2.lock"), "") // nobody holds it
	m.write(filepath.Join(m.base, "agy/presence/a-1.json"), "")
	var st unix.Stat_t
	if err := unix.Stat(lock, &st); err != nil {
		t.Fatal(err)
	}
	m.write(filepath.Join(m.proc, "locks"), fmt.Sprintf("1: FLOCK  ADVISORY  WRITE 130 %02x:%02x:%d 0 EOF\n", unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev)), st.Ino))

	launched := func(pid int, c Conversation, action continuation.Action, agent int) Running {
		return Running{Record: Record{Action: action, Provider: c.Provider, Store: c.Store, SessionID: c.SessionID, PID: pid, AgentPID: agent}}
	}
	running := []Running{
		launched(90, m.conversation(model.ProviderClaudeCode, "c-0"), continuation.Resume, 100), // it has moved on to c-1
		launched(200, codex, continuation.Resume, 201),
		launched(210, m.conversation(model.ProviderCodex, "x-2"), continuation.Fork, 211),
	}
	twice := claude
	twice.Store = filepath.Join(m.base, "claude/projects/-other") // the same home
	got := map[int]string{}
	agents := Agents([]Conversation{claude, twice, codex, agy}, running, m.proc)
	for _, a := range agents {
		if _, again := got[a.PID]; again {
			t.Errorf("process %d is listed twice", a.PID)
		}
		got[a.PID] = string(a.Provider) + " " + a.SessionID
	}
	want := map[int]string{100: "claude-code c-1", 110: "codex ", 130: "agy a-1", 200: "codex x-1", 210: "codex "}
	if !maps.Equal(got, want) {
		t.Errorf("agents = %v, want %v", got, want)
	}
	for _, a := range agents {
		for _, c := range []Conversation{claude, codex, agy} {
			if has := a.Has(c); has != (a.PID == map[model.Provider]int{model.ProviderClaudeCode: 100, model.ProviderCodex: 200, model.ProviderAgy: 130}[c.Provider]) {
				t.Errorf("%+v has %+v: %v", a, c, has)
			}
		}
		copied := claude
		copied.Store = filepath.Join(m.base, "copy/projects/-work")
		if a.Has(copied) || a.Has(m.conversation(a.Provider, "")) {
			t.Errorf("%+v has a conversation of another home, or none", a)
		}
	}
}
