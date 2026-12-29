// Package reviewtest writes made-up logs as the harnesses write them,
// for tests and for the trial project of the review skill.
package reviewtest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // Antigravity keeps the folder of a session in a database.
)

// Say is one step of a made-up session.
type Say struct{ Who, Text string }

func User(text string) Say      { return Say{"user", text} }
func Agent(text string) Say     { return Say{"agent", text} }
func Call(text string) Say      { return Say{"call", text} }
func Output(text string) Say    { return Say{"output", text} }
func Developer(text string) Say { return Say{"developer", text} }

// Session is a made-up session. Each step takes a minute.
type Session struct {
	ID, CWD string
	Start   time.Time
	Steps   []Say
}

func (s Session) at(step int) string {
	return s.Start.Add(time.Duration(step) * time.Minute).Format(time.RFC3339)
}

// Claude writes a session as Claude Code does.
func (s Session) Claude(path string) error {
	records := []map[string]any{{"type": "system", "sessionId": s.ID, "cwd": s.CWD}}
	for i, step := range s.Steps {
		role, content := "user", any(step.Text)
		switch step.Who {
		case "agent":
			role, content = "assistant", []map[string]any{{"type": "text", "text": step.Text}}
		case "call":
			role, content = "assistant", []map[string]any{{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": step.Text}}}
		case "output":
			content = []map[string]any{{"type": "tool_result", "content": step.Text}}
		}
		records = append(records, map[string]any{"type": role, "sessionId": s.ID, "cwd": s.CWD, "timestamp": s.at(i + 1),
			"uuid": fmt.Sprint(s.ID, "-", i), "message": map[string]any{"role": role, "content": content}})
	}
	return writeLog(path, records)
}

// Codex writes a session as Codex does.
func (s Session) Codex(path string) error {
	records := []map[string]any{{"type": "session_meta", "timestamp": s.at(0), "payload": map[string]any{"id": s.ID, "cwd": s.CWD}}}
	for i, step := range s.Steps {
		var payload map[string]any
		switch step.Who {
		case "call":
			payload = map[string]any{"type": "function_call", "name": "shell", "arguments": step.Text}
		case "output":
			payload = map[string]any{"type": "function_call_output", "output": step.Text}
		default:
			role := map[string]string{"user": "user", "agent": "assistant", "developer": "developer"}[step.Who]
			payload = map[string]any{"type": "message", "role": role, "content": []map[string]any{{"type": "text", "text": step.Text}}}
		}
		records = append(records, map[string]any{"type": "response_item", "timestamp": s.at(i + 1), "payload": payload})
	}
	return writeLog(path, records)
}

// Agy writes a session as Antigravity does, below its data folder.
func (s Session) Agy(app string) error {
	if err := os.MkdirAll(app, 0o755); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", filepath.Join(app, "conversation_summaries.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS conversation_summaries (conversation_id TEXT PRIMARY KEY, title TEXT, workspace_uris TEXT, parent_conversation_id TEXT, nesting_depth INTEGER)`); err != nil {
		return err
	}
	folders, err := json.Marshal([]string{"file://" + s.CWD})
	if err != nil {
		return err
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO conversation_summaries VALUES (?, '', ?, '', 0)`, s.ID, string(folders)); err != nil {
		return err
	}
	var records []map[string]any
	for i, step := range s.Steps {
		record := map[string]any{"step_index": i, "source": "x", "created_at": s.at(i + 1), "content": step.Text}
		switch step.Who {
		case "agent":
			record["type"] = "PLANNER_RESPONSE"
		case "call":
			record["type"], record["content"] = "PLANNER_RESPONSE", ""
			record["tool_calls"] = []map[string]any{{"name": "run", "args": map[string]any{"command": step.Text}}}
		case "output":
			record["type"] = "GENERIC"
		default:
			record["type"], record["content"] = "USER_INPUT", "<USER_REQUEST>\n"+step.Text+"\n</USER_REQUEST>"
		}
		records = append(records, record)
	}
	return writeLog(filepath.Join(app, "brain", s.ID, ".system_generated", "logs", "transcript_full.jsonl"), records)
}

func writeLog(path string, records []map[string]any) error {
	var b bytes.Buffer
	lines := json.NewEncoder(&b)
	lines.SetEscapeHTML(false) // no harness does that
	for _, r := range records {
		if err := lines.Encode(r); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}
