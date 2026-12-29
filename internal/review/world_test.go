package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

// world is a made-up machine: folders, logs of the three harnesses as
// they write them, and an index filled by a real scan.
type world struct {
	t     *testing.T
	base  string // holds everything
	home  string
	cfg   *config.Config
	ix    *index.Index
	store Store
	now   time.Time
	line  time.Time // of the next message
}

func newWorld(t *testing.T) *world {
	t.Helper()
	base := config.Canonical(t.TempDir())
	w := &world{t: t, base: base, home: filepath.Join(base, "home"), store: Store{Dir: filepath.Join(base, "home", "data-reviews")}}
	w.line = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	w.now = time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	w.cfg = &config.Config{DisableDefaultRoots: true, Roots: []config.Root{
		{Path: w.claudeRoot(), Provider: model.ProviderClaudeCode},
		{Path: filepath.Join(w.home, "codex", "sessions"), Provider: model.ProviderCodex},
		{Path: filepath.Join(w.home, "agy", "brain"), Provider: model.ProviderAgy},
	}}
	for _, root := range w.cfg.Roots {
		w.mkdir(root.Path)
	}
	ix, err := index.Open(filepath.Join(w.home, "data", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	w.ix = ix
	return w
}

func (w *world) claudeRoot() string { return filepath.Join(w.home, "claude", "projects") }

func (w *world) mkdir(dirs ...string) {
	w.t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) write(path, content string) {
	w.t.Helper()
	if !filepath.IsAbs(path) {
		w.t.Fatalf("%q is not in the made-up world", path)
	}
	w.mkdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// repository makes a Git repository by hand, worktree one more checkout.
func (w *world) repository(name string) string {
	w.t.Helper()
	dir := filepath.Join(w.base, name)
	w.gitDir(filepath.Join(dir, ".git"))
	return dir
}

func (w *world) gitDir(dir string) {
	w.mkdir(filepath.Join(dir, "objects"), filepath.Join(dir, "refs"))
	w.write(filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n")
}

func (w *world) worktree(repository, name string) string {
	w.t.Helper()
	dir, admin := filepath.Join(w.base, name), filepath.Join(repository, ".git", "worktrees", filepath.Base(name))
	w.write(filepath.Join(admin, "commondir"), "../..\n")
	w.write(filepath.Join(dir, ".git"), "gitdir: "+admin+"\n")
	return dir
}

// say is one line of a log.
type say struct{ who, text string }

func typed(text string) say  { return say{"user", text} }
func answer(text string) say { return say{"agent", text} }
func call(text string) say   { return say{"call", text} }
func result(text string) say { return say{"output", text} }

func (w *world) stamp() string {
	w.line = w.line.Add(time.Minute)
	return w.line.Format(time.RFC3339)
}

func (w *world) jsonl(path string, records []map[string]any) string {
	w.t.Helper()
	var b strings.Builder
	for _, r := range records {
		data, err := json.Marshal(r)
		if err != nil {
			w.t.Fatal(err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	w.write(path, b.String())
	return path
}

func (w *world) claude(id, cwd string, lines ...say) string {
	w.t.Helper()
	return w.claudeAt(filepath.Join(w.claudeRoot(), "work", id+".jsonl"), id, cwd, lines...)
}

func (w *world) claudeAt(path, id, cwd string, lines ...say) string {
	w.t.Helper()
	records := []map[string]any{{"type": "system", "sessionId": id, "cwd": cwd}}
	for i, l := range lines {
		r := map[string]any{"type": "user", "sessionId": id, "cwd": cwd, "timestamp": w.stamp(), "uuid": fmt.Sprint(id, "-", i)}
		var content any = l.text
		role := "user"
		switch l.who {
		case "agent":
			role, content = "assistant", []map[string]any{{"type": "text", "text": l.text}}
		case "call":
			role, content = "assistant", []map[string]any{{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": l.text}}}
		case "output":
			content = []map[string]any{{"type": "tool_result", "content": l.text}}
		}
		r["type"], r["message"] = role, map[string]any{"role": role, "content": content}
		records = append(records, r)
	}
	return w.jsonl(path, records)
}

func (w *world) codex(id, cwd string, lines ...say) string {
	w.t.Helper()
	records := []map[string]any{{"type": "session_meta", "timestamp": w.stamp(), "payload": map[string]any{"id": id, "cwd": cwd}}}
	for _, l := range lines {
		var p map[string]any
		switch l.who {
		case "call":
			p = map[string]any{"type": "function_call", "name": "shell", "arguments": l.text}
		case "output":
			p = map[string]any{"type": "function_call_output", "output": l.text}
		default:
			role := map[string]string{"agent": "assistant", "developer": "developer"}[l.who]
			if role == "" {
				role = "user"
			}
			p = map[string]any{"type": "message", "role": role, "content": []map[string]any{{"type": "text", "text": l.text}}}
		}
		records = append(records, map[string]any{"type": "response_item", "timestamp": w.stamp(), "payload": p})
	}
	return w.jsonl(filepath.Join(w.home, "codex", "sessions", "2026", "12", "01", "rollout-"+id+".jsonl"), records)
}

func (w *world) agy(id, cwd string, lines ...say) string {
	w.t.Helper()
	app := filepath.Join(w.home, "agy")
	db, err := sql.Open("sqlite", filepath.Join(app, "conversation_summaries.db"))
	if err != nil {
		w.t.Fatal(err)
	}
	defer db.Close()
	uris, _ := json.Marshal([]string{"file://" + cwd})
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS conversation_summaries (conversation_id TEXT PRIMARY KEY, title TEXT, workspace_uris TEXT, parent_conversation_id TEXT, nesting_depth INTEGER)`,
		fmt.Sprintf(`INSERT OR REPLACE INTO conversation_summaries VALUES ('%s', '', '%s', '', 0)`, id, uris),
	} {
		if _, err := db.Exec(stmt); err != nil {
			w.t.Fatal(err)
		}
	}
	var records []map[string]any
	for i, l := range lines {
		r := map[string]any{"step_index": i, "source": "x", "created_at": w.stamp(), "content": l.text}
		switch l.who {
		case "agent":
			r["type"] = "PLANNER_RESPONSE"
		case "call":
			r["type"], r["content"] = "PLANNER_RESPONSE", ""
			r["tool_calls"] = []map[string]any{{"name": "run", "args": map[string]any{"command": l.text}}}
		case "output":
			r["type"] = "GENERIC"
		default:
			r["type"], r["content"] = "USER_INPUT", "<USER_REQUEST>\n"+l.text+"\n</USER_REQUEST>"
		}
		records = append(records, r)
	}
	return w.jsonl(filepath.Join(app, "brain", id, ".system_generated", "logs", "transcript_full.jsonl"), records)
}

func (w *world) scan() {
	w.t.Helper()
	sc := &scan.Scanner{Index: w.ix, Adapters: scan.DefaultAdapters(), Config: w.cfg}
	if _, err := sc.Scan(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) project(cwd string) Project {
	w.t.Helper()
	p, err := ProjectAt(cwd, w.home)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

// plan scans and says what a review would read.
func (w *world) plan(cwd string) *Plan {
	w.t.Helper()
	w.scan()
	return w.planOf(cwd, Options{})
}

func (w *world) planOf(cwd string, o Options) *Plan {
	w.t.Helper()
	plan, err := w.store.Plan(context.Background(), w.ix, w.project(cwd), o)
	if err != nil {
		w.t.Fatal(err)
	}
	return plan
}

var skill = fstest.MapFS{"SKILL.md": {Data: []byte("the skill")}, "format.md": {Data: []byte("the format")}}

// start writes the folder of a review.
func (w *world) start(plan *Plan) string {
	w.t.Helper()
	folder, err := w.store.Write(context.Background(), w.ix, plan, Start{Agent: model.ProviderClaudeCode, Skill: skill, Now: w.now})
	if err != nil {
		w.t.Fatal(err)
	}
	return folder
}

// finish writes findings as an agent does, and lets Trailmark finish
// the review. Without files, all of them were read.
func (w *world) finish(cwd, folder, findings string, files ...string) Result {
	w.t.Helper()
	if files == nil {
		files = conversationFiles(w.t, folder)
	}
	text := "# Findings\n\nStatus: finished\n\n## Read\n\n"
	for _, f := range files {
		text += "- " + f + "\n"
	}
	w.write(filepath.Join(folder, "findings.md"), text+"\n## Findings\n\n"+findings)
	result, err := w.store.Finish(context.Background(), w.ix, w.project(cwd), filepath.Base(folder), w.now)
	if err != nil {
		w.t.Fatal(err)
	}
	return result
}

func conversationFiles(t *testing.T, folder string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(folder, "sessions", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		files[i] = "sessions/" + filepath.Base(f)
	}
	return files
}

func read(t *testing.T, elements ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(elements...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// parts names what a plan reads: the ID of each session and its first
// and last new message.
func parts(p *Plan) string {
	var out []string
	for _, part := range p.Parts {
		out = append(out, fmt.Sprintf("%s:%d-%d", part.Session.ID, part.From, part.To))
	}
	return strings.Join(out, " ")
}

func wantParts(t *testing.T, when string, p *Plan, want string) {
	t.Helper()
	if got := parts(p); got != want {
		t.Errorf("%s: reads %q, want %q", when, got, want)
	}
}
