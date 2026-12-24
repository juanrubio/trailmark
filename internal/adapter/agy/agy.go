// Package agy parses native Antigravity CLI (agy) session logs.
//
// Verified against the local store on 2026-12-23: transcripts live at
// ~/.gemini/antigravity-cli/brain/<conversation-id>/.system_generated/logs/
// transcript_full.jsonl (with a compact sibling transcript.jsonl and
// chunked copies under chunks/). Conversation titles, workspace paths,
// and explicit parent relationships live in the read-only SQLite store
// ~/.gemini/antigravity-cli/conversation_summaries.db, with titles also
// recorded in annotations/<conversation-id>.pbtxt.
package agy

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	_ "modernc.org/sqlite" // CGo-free read-only SQLite access

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/model"
)

// Summary holds conversation-level metadata read from agy's
// conversation_summaries.db.
type Summary struct {
	Title        string
	CWD          string
	ParentID     string
	NestingDepth int
}

type dbFingerprint struct {
	dbSize, dbMtime   int64
	walSize, walMtime int64
}

type cachedSummaries struct {
	fp   dbFingerprint
	data map[string]Summary
}

type summaryCache struct {
	mu    sync.Mutex
	byDir map[string]cachedSummaries
}

func statFingerprint(dbPath string) dbFingerprint {
	var fp dbFingerprint
	if info, err := os.Stat(dbPath); err == nil {
		fp.dbSize = info.Size()
		fp.dbMtime = info.ModTime().UnixNano()
	}
	if info, err := os.Stat(dbPath + "-wal"); err == nil {
		fp.walSize = info.Size()
		fp.walMtime = info.ModTime().UnixNano()
	}
	return fp
}

func (c *summaryCache) lookup(appDataDir, convID string) (Summary, bool) {
	if c == nil || appDataDir == "" || convID == "" {
		return Summary{}, false
	}
	dbPath := filepath.Join(appDataDir, "conversation_summaries.db")
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byDir == nil {
		c.byDir = map[string]cachedSummaries{}
	}
	entry, loaded := c.byDir[appDataDir]
	if loaded {
		if sum, ok := entry.data[convID]; ok && sum.Title != "" && sum.CWD != "" {
			return sum, true
		}
		fp := statFingerprint(dbPath)
		if fp == entry.fp {
			sum, ok := entry.data[convID]
			return sum, ok
		}
		m, _ := LoadSummaries(dbPath)
		c.byDir[appDataDir] = cachedSummaries{fp: fp, data: m}
		sum, ok := m[convID]
		return sum, ok
	}
	fp := statFingerprint(dbPath)
	m, _ := LoadSummaries(dbPath)
	c.byDir[appDataDir] = cachedSummaries{fp: fp, data: m}
	sum, ok := m[convID]
	return sum, ok
}

// Adapter parses Antigravity CLI (agy) JSONL transcript logs.
type Adapter struct {
	Summaries map[string]Summary // conversation ID -> preloaded summary metadata
	cache     *summaryCache
}

// New constructs an agy Adapter preloaded with summaries from the
// default ~/.gemini/antigravity-cli store when present, plus a
// per-directory cache for any additional configured roots.
func New(home string) Adapter {
	var summaries map[string]Summary
	if home != "" {
		summaries, _ = LoadSummaries(filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db"))
	}
	return Adapter{
		Summaries: summaries,
		cache:     &summaryCache{},
	}
}

func (Adapter) Provider() model.Provider { return model.ProviderAgy }

// Capability records the contract verified from `agy --help`:
// resume via --resume <id> (alias for --conversation), and a clean
// session by launching agy with no resume flags. Forking is an
// in-session slash command (/fork) with no validated CLI flag.
func (Adapter) Capability() model.Capability {
	return model.Capability{
		Provider:       model.ProviderAgy,
		ResumeTemplate: "agy --resume {id}",
		ForkSupported:  false,
		CleanTemplate:  "agy",
		Notes:          "Run in the recorded cwd. Resume and clean templates verified against local agy --help; native CLI fork is unavailable. Never executed by Trailmark.",
	}
}

// LoadSummaries reads conversation metadata from an agy
// conversation_summaries.db file without modifying it. A missing
// database is not an error; sessions fall back to annotation titles
// and request excerpts.
func LoadSummaries(dbPath string) (map[string]Summary, error) {
	info, err := os.Stat(dbPath)
	if os.IsNotExist(err) {
		return map[string]Summary{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat agy summaries %s: %w", dbPath, err)
	}
	if info.IsDir() {
		return map[string]Summary{}, nil
	}
	summaries, err := querySummaries(dbPath, false)
	if err != nil {
		// Retry immutable mode for read-only directories where WAL
		// shared-memory sidecars cannot be created.
		if fallback, ferr := querySummaries(dbPath, true); ferr == nil {
			return fallback, nil
		}
		return map[string]Summary{}, err
	}
	return summaries, nil
}

func querySummaries(dbPath string, immutable bool) (map[string]Summary, error) {
	dsnURL := url.URL{Scheme: "file", Path: filepath.ToSlash(dbPath)}
	if immutable {
		dsnURL.RawQuery = "mode=ro&immutable=1&_pragma=query_only(1)"
	} else {
		dsnURL.RawQuery = "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(2000)"
	}
	db, err := sql.Open("sqlite", dsnURL.String())
	if err != nil {
		return nil, fmt.Errorf("open agy summaries %s: %w", dbPath, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	rows, err := db.Query(`SELECT conversation_id, title, workspace_uris, parent_conversation_id, nesting_depth FROM conversation_summaries`)
	if err != nil {
		return nil, fmt.Errorf("query agy summaries %s: %w", dbPath, err)
	}
	defer rows.Close()

	out := map[string]Summary{}
	for rows.Next() {
		var id, title, workspaces, parent sql.NullString
		var depth sql.NullInt64
		if err := rows.Scan(&id, &title, &workspaces, &parent, &depth); err != nil {
			return nil, fmt.Errorf("scan agy summary: %w", err)
		}
		if !id.Valid || id.String == "" {
			continue
		}
		out[id.String] = Summary{
			Title:        strings.TrimSpace(title.String),
			CWD:          firstWorkspaceCWD(workspaces.String),
			ParentID:     strings.TrimSpace(parent.String),
			NestingDepth: int(depth.Int64),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate agy summaries %s: %w", dbPath, err)
	}
	return out, nil
}

func firstWorkspaceCWD(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var uris []string
	if err := json.Unmarshal([]byte(raw), &uris); err != nil {
		return ""
	}
	for _, entry := range uris {
		u, err := url.Parse(entry)
		if err != nil || u.Scheme != "file" || u.Path == "" {
			continue
		}
		return filepath.Clean(u.Path)
	}
	return ""
}

type record struct {
	StepIndex       *int       `json:"step_index"`
	Source          string     `json:"source"`
	Type            string     `json:"type"`
	Status          string     `json:"status"`
	CreatedAt       string     `json:"created_at"`
	Content         string     `json:"content"`
	Thinking        string     `json:"thinking"`
	Model           string     `json:"model"`
	Error           string     `json:"error"`
	ExitCode        *int       `json:"exit_code"`
	InputTokens     *int64     `json:"input_tokens"`
	CacheReadTokens *int64     `json:"cache_read_tokens"`
	OutputTokens    *int64     `json:"output_tokens"`
	ToolCalls       []toolCall `json:"tool_calls"`
}

type toolCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// ParseFile parses one agy transcript JSONL file. Chunked duplicates
// and compact transcript.jsonl files that have a full sibling are
// classified as adapter.ErrNotSession so each conversation yields one
// canonical session card. Malformed lines mark the session partial.
func (a Adapter) ParseFile(ctx context.Context, path string) (*model.Session, error) {
	if isChunkPath(path) || hasSiblingFullTranscript(path) {
		return nil, adapter.ErrNotSession
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open agy log %s: %w", path, err)
	}
	defer f.Close()

	convID, storeDir, appDataDir := conversationLayout(path)
	s := &model.Session{
		Provider:      model.ProviderAgy,
		ID:            convID,
		SourcePath:    path,
		Store:         storeDir,
		PurposeOrigin: model.OriginUnavailable,
	}
	if sum, ok := a.lookupSummary(convID, appDataDir); ok {
		s.Title = sum.Title
		s.CWD = sum.CWD
		s.ParentID = sum.ParentID
		if sum.NestingDepth > 0 {
			s.Sidechain = true
		}
	}
	if s.Title == "" && convID != "" && appDataDir != "" {
		s.Title = loadAnnotationTitle(filepath.Join(appDataDir, "annotations", convID+".pbtxt"))
	}

	seq := 0
	metadata := metadataReader{}
	validRecords, nativeEvidence := 0, false
	err = adapter.ScanLines(f, func(line []byte, lineNo int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(strings.TrimSpace(string(line))) == 0 {
			return nil
		}
		var rec record
		if err := json.Unmarshal(line, &rec); err != nil {
			s.ParseErrors++
			s.Partial = true
			return nil
		}
		validRecords++
		switch rec.Type {
		case "USER_INPUT", "PLANNER_RESPONSE", "GENERIC", "SYSTEM_MESSAGE", "CHECKPOINT", "ERROR_MESSAGE":
			nativeEvidence = true
		}
		if rec.StepIndex != nil && rec.Source != "" {
			nativeEvidence = true
		}
		ts := adapter.ParseTime(rec.CreatedAt)
		if ts != nil {
			if s.StartedAt == nil || ts.Before(*s.StartedAt) {
				s.StartedAt = ts
			}
			if s.LastActivityAt == nil || ts.After(*s.LastActivityAt) {
				s.LastActivityAt = ts
			}
		}
		metadata.read(s, rec)

		recordID := ""
		if rec.StepIndex != nil {
			recordID = fmt.Sprintf("step:%d", *rec.StepIndex)
		}
		loc := model.Locator{SourcePath: path, Line: lineNo, RecordID: recordID}

		switch rec.Type {
		case "USER_INPUT":
			text := extractUserRequest(rec.Content)
			if text != "" {
				seq++
				s.Messages = append(s.Messages, model.Message{
					Seq:       seq,
					Role:      "user",
					Kind:      "message",
					Text:      text,
					Timestamp: ts,
					Locator:   loc,
				})
			}
		case "PLANNER_RESPONSE":
			if strings.TrimSpace(rec.Content) != "" {
				seq++
				s.Messages = append(s.Messages, model.Message{
					Seq:       seq,
					Role:      "assistant",
					Kind:      "message",
					Text:      rec.Content,
					Timestamp: ts,
					Locator:   loc,
				})
			}
			for _, tc := range rec.ToolCalls {
				callText := strings.TrimSpace(tc.Name)
				args := strings.TrimSpace(string(tc.Args))
				if args != "" && args != "null" && args != "{}" {
					callText = strings.TrimSpace(callText + " " + args)
				}
				if callText == "" {
					continue
				}
				seq++
				s.Messages = append(s.Messages, model.Message{
					Seq:       seq,
					Role:      "tool",
					Kind:      "tool_call",
					Text:      callText,
					Timestamp: ts,
					Locator:   loc,
				})
			}
		case "GENERIC":
			text := joinOutput(rec.Content, rec.Error)
			if text != "" {
				seq++
				s.Messages = append(s.Messages, model.Message{
					Seq:       seq,
					Role:      "tool",
					Kind:      "tool_output",
					Text:      text,
					Timestamp: ts,
					Locator:   loc,
				})
			}
		case "ERROR_MESSAGE":
			text := joinOutput(rec.Error, rec.Content)
			if text != "" {
				seq++
				s.Messages = append(s.Messages, model.Message{
					Seq:       seq,
					Role:      "system",
					Kind:      "message",
					Text:      text,
					Timestamp: ts,
					Locator:   loc,
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("parse agy log %s: %w", path, err)
	}
	if validRecords > 0 && !nativeEvidence && s.ParseErrors == 0 {
		return nil, adapter.ErrNotSession
	}
	metadata.finish(s)
	adapter.DerivePurpose(s)
	return s, nil
}

func (a Adapter) lookupSummary(convID, appDataDir string) (Summary, bool) {
	if convID == "" {
		return Summary{}, false
	}
	if a.Summaries != nil {
		if sum, ok := a.Summaries[convID]; ok {
			return sum, true
		}
	}
	if appDataDir == "" {
		return Summary{}, false
	}
	if a.cache != nil {
		return a.cache.lookup(appDataDir, convID)
	}
	m, _ := LoadSummaries(filepath.Join(appDataDir, "conversation_summaries.db"))
	sum, ok := m[convID]
	return sum, ok
}

// Superseded reports whether another log now replaces the one at path:
// a compact transcript whose full sibling exists. The file itself need
// not have changed.
func (Adapter) Superseded(path string) (replacement string, ok bool) {
	if !hasSiblingFullTranscript(path) {
		return "", false
	}
	return filepath.Join(filepath.Dir(path), "transcript_full.jsonl"), true
}

func isChunkPath(path string) bool {
	return filepath.Base(filepath.Dir(filepath.Dir(path))) == "chunks"
}

func hasSiblingFullTranscript(path string) bool {
	if filepath.Base(path) != "transcript.jsonl" {
		return false
	}
	full := filepath.Join(filepath.Dir(path), "transcript_full.jsonl")
	info, err := os.Stat(full)
	return err == nil && info.Mode().IsRegular()
}

// conversationLayout extracts the conversation ID, shared brain store
// directory, and parent app-data directory when path follows agy's
// <appDataDir>/brain/<conversation-id>/.system_generated/logs/<file>.
func conversationLayout(path string) (convID, storeDir, appDataDir string) {
	logsDir := filepath.Dir(path)
	sysDir := filepath.Dir(logsDir)
	if filepath.Base(logsDir) == "logs" && filepath.Base(sysDir) == ".system_generated" {
		convDir := filepath.Dir(sysDir)
		brainDir := filepath.Dir(convDir)
		return filepath.Base(convDir), brainDir, filepath.Dir(brainDir)
	}
	return "", filepath.Dir(path), ""
}

// extractUserRequest unwraps agy's <USER_REQUEST>...</USER_REQUEST>
// envelope and drops trailing <ADDITIONAL_METADATA> or
// <USER_SETTINGS_CHANGE> blocks. Plain text is returned trimmed.
func extractUserRequest(content string) string {
	const openTag = "<USER_REQUEST>"
	const closeTag = "</USER_REQUEST>"
	if idx := strings.Index(content, openTag); idx >= 0 {
		body := content[idx+len(openTag):]
		if end := strings.Index(body, closeTag); end >= 0 {
			return strings.TrimSpace(body[:end])
		}
		for _, stop := range []string{"<ADDITIONAL_METADATA>", "<USER_SETTINGS_CHANGE>"} {
			if end := strings.Index(body, stop); end >= 0 {
				body = body[:end]
			}
		}
		return strings.TrimSpace(body)
	}
	return strings.TrimSpace(content)
}

func joinOutput(primary, secondary string) string {
	p := strings.TrimSpace(primary)
	s := strings.TrimSpace(secondary)
	switch {
	case p == "":
		return s
	case s == "" || strings.Contains(p, s):
		return p
	default:
		return p + "\n" + s
	}
}

const maxAnnotationBytes = 64 * 1024

// loadAnnotationTitle reads a title:"..." field from an agy .pbtxt
// annotation file. Missing or malformed files return "".
func loadAnnotationTitle(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAnnotationBytes))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "title:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "title:"))
		if raw == "" {
			continue
		}
		if unquoted, err := strconv.Unquote(raw); err == nil {
			return strings.TrimSpace(unquoted)
		}
	}
	return ""
}
