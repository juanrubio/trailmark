package launch

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

// Conversation is one session of one harness, in one of its stores.
type Conversation struct {
	Provider       model.Provider
	Store          string
	SessionID, Dir string
}

// home is the folder in which its harness keeps the conversation and
// everything about it.
func (c Conversation) home() string {
	switch c.Provider {
	case model.ProviderClaudeCode:
		return filepath.Dir(filepath.Dir(c.Store))
	case model.ProviderAgy:
		return filepath.Dir(c.Store)
	}
	return c.Store
}

// Found is what is known about who has a conversation open.
type Found struct {
	Open bool
	PID  int // a process of the agent or its supervisor; 0 if unknown
	// Maybe means that the harness runs in the conversation's folder, and
	// nothing says which conversation it has.
	Maybe bool
}

// Check looks for an agent that has a conversation open: the launches
// that are running, and what each harness leaves behind while it runs.
// None of the latter is documented, so whatever cannot be read, or is
// not as expected, counts as unknown. proc is where /proc is.
func Check(c Conversation, running []Running, proc string) Found {
	var records []claudeRecord
	switch c.Provider {
	case model.ProviderClaudeCode:
		records = claudeRecords(filepath.Join(c.home(), "sessions"), proc)
	case model.ProviderAgy:
		if pid, ok := lockedPresence(filepath.Join(c.home(), "presence"), c.SessionID, proc); ok {
			return Found{Open: true, PID: pid}
		}
	}
	for _, r := range records {
		if c.SessionID != "" && r.SessionID == c.SessionID {
			return Found{Open: true, PID: r.PID}
		}
	}
	maybe := c.Provider == model.ProviderCodex && codexRunsIn(c.Dir, proc)
	for _, l := range running {
		if l.Provider != c.Provider || slices.ContainsFunc(records, func(r claudeRecord) bool {
			return slices.Contains(Ancestors(proc, r.PID), l.AgentPID)
		}) {
			continue // another harness, or its conversation is among the records
		}
		switch {
		case l.Action != continuation.Resume: // a new conversation, with an ID nobody has told
			maybe = maybe || sameDir(l.Dir, c.Dir)
		case l.Store == c.Store && l.SessionID == c.SessionID:
			return Found{Open: true, PID: l.PID}
		}
	}
	return Found{Maybe: maybe}
}

// Agent is a process of an agent that is running.
type Agent struct {
	PID          int // of the agent or its supervisor
	Conversation     // SessionID is empty if nothing says which one it has
}

// Has reports whether the agent has a conversation open.
func (a Agent) Has(c Conversation) bool {
	return a.SessionID != "" && a.SessionID == c.SessionID && a.Provider == c.Provider && a.home() == c.home()
}

// Agents lists the agents that are running, from the same evidence as
// Check. stores says where conversations are kept.
func Agents(stores []Conversation, running []Running, proc string) []Agent {
	var out []Agent
	add := func(pid int, c Conversation, id string) {
		c.SessionID, c.Dir = id, ""
		out = append(out, Agent{PID: pid, Conversation: c})
	}
	seen := map[Conversation]bool{}
	for _, c := range stores {
		home := Conversation{Provider: c.Provider, Store: c.home()}
		if seen[home] {
			continue
		}
		seen[home] = true
		switch c.Provider {
		case model.ProviderClaudeCode:
			for _, r := range claudeRecords(filepath.Join(c.home(), "sessions"), proc) {
				add(r.PID, c, r.SessionID)
			}
		case model.ProviderAgy:
			dir := filepath.Join(c.home(), "presence")
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				id, ok := strings.CutSuffix(e.Name(), ".lock")
				if pid, locked := lockedPresence(dir, id, proc); ok && locked && pid > 0 {
					add(pid, c, id)
				}
			}
		}
	}
	for _, pid := range codexProcesses(proc) {
		add(pid, Conversation{Provider: model.ProviderCodex}, "")
	}
	recorded := slices.Clone(out)
	for _, l := range running {
		// What the harness itself says follows a change of conversation.
		if slices.ContainsFunc(recorded, func(a Agent) bool {
			return a.SessionID != "" && a.Provider == l.Provider && slices.Contains(Ancestors(proc, a.PID), l.AgentPID)
		}) {
			continue
		}
		id := ""
		if l.Action == continuation.Resume {
			id = l.SessionID
		}
		add(l.PID, l.Conversation(), id)
	}
	return out
}

func sameDir(a, b string) bool {
	return a == b || config.Canonical(a) == config.Canonical(b)
}

// claudeRecord is what Claude Code keeps about a running process.
type claudeRecord struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	ProcStart string `json:"procStart"`
}

// claudeRecords reads the records of processes that are still running.
// A process ID is used again, so the start time must match too.
func claudeRecords(dir, proc string) []claudeRecord {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []claudeRecord
	for _, e := range entries {
		pid := recordPID(e.Name())
		if pid == 0 {
			continue
		}
		data, err := readSmall(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var r claudeRecord
		if json.Unmarshal(data, &r) != nil || r.PID != pid {
			continue
		}
		if stat := statFields(proc, pid); len(stat) > 19 && stat[19] == r.ProcStart {
			out = append(out, r)
		}
	}
	return out
}

// recordPID is the process a record file is named after, or 0 for any
// other file. There are keys in that folder, which are not to be read.
func recordPID(name string) int {
	digits, ok := strings.CutSuffix(name, ".json")
	pid, err := strconv.Atoi(digits)
	if !ok || err != nil || pid <= 0 {
		return 0
	}
	return pid
}

const maxEvidence = 64 << 10

// readSmall reads a small regular file, and nothing through a symlink.
func readSmall(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxEvidence {
		return nil, fmt.Errorf("%s: not a small file", path)
	}
	return io.ReadAll(io.LimitReader(f, maxEvidence))
}

// statFields are the fields of /proc/<pid>/stat from the third one on.
// The second is the program's name, which can hold spaces and brackets.
func statFields(proc string, pid int) []string {
	data, err := os.ReadFile(filepath.Join(proc, strconv.Itoa(pid), "stat"))
	if err != nil {
		return nil
	}
	return strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
}

// Ancestors lists a process and the ones it descends from, as far as
// they are known.
func Ancestors(proc string, pid int) []int {
	var out []int
	for pid > 1 && !slices.Contains(out, pid) {
		out = append(out, pid)
		stat := statFields(proc, pid)
		if len(stat) < 2 {
			break
		}
		pid, _ = strconv.Atoi(stat[1])
	}
	return out
}

// lockedPresence looks up the lock Antigravity holds on a file while a
// conversation is open. Trying the lock could get in its way.
func lockedPresence(dir, id, proc string) (pid int, ok bool) {
	if id == "" || id != filepath.Base(id) {
		return 0, false
	}
	var st unix.Stat_t
	if err := unix.Lstat(filepath.Join(dir, id+".lock"), &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return 0, false
	}
	data, err := os.ReadFile(filepath.Join(proc, "locks"))
	if err != nil {
		return 0, false
	}
	file := fmt.Sprintf("%02x:%02x:%d", unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev)), st.Ino)
	for line := range strings.Lines(string(data)) {
		// "1: FLOCK ADVISORY WRITE <pid> <file> 0 EOF". One that waits
		// for the lock has "->" before its kind.
		if fields := strings.Fields(line); len(fields) > 5 && fields[5] == file {
			pid, _ := strconv.Atoi(fields[4])
			return max(0, pid), true
		}
	}
	return 0, false
}

// codexRunsIn reports whether a Codex terminal session runs in a folder.
func codexRunsIn(dir, proc string) bool {
	return slices.ContainsFunc(codexProcesses(proc), func(pid int) bool {
		cwd, err := os.Readlink(filepath.Join(proc, strconv.Itoa(pid), "cwd"))
		return err == nil && sameDir(cwd, dir)
	})
}

// codexProcesses lists the processes of Codex terminal sessions. Its
// app-server serves editors and has no folder of its own.
func codexProcesses(proc string) []int {
	entries, _ := os.ReadDir(proc)
	var out []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(proc, e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if isCodex(strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")) {
			out = append(out, pid)
		}
	}
	return out
}

func isCodex(args []string) bool {
	program := filepath.Base(args[0])
	if program == "node" && len(args) > 1 {
		program = strings.TrimSuffix(filepath.Base(args[1]), ".js")
	}
	return program == "codex" && !slices.Contains(args, "app-server")
}
