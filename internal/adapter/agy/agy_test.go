package agy_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/adapter/agy"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestParseSample(t *testing.T) {
	s, err := (agy.Adapter{}).ParseFile(context.Background(), filepath.Join("testdata", "sample.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if s.Provider != model.ProviderAgy {
		t.Errorf("provider = %q, want %q", s.Provider, model.ProviderAgy)
	}
	if s.Partial || s.ParseErrors != 0 {
		t.Errorf("partial=%v errors=%d, want clean parse", s.Partial, s.ParseErrors)
	}
	if s.PurposeOrigin != model.OriginRequestExcerpt {
		t.Errorf("purpose origin = %q, want %q", s.PurposeOrigin, model.OriginRequestExcerpt)
	}
	if s.Purpose != "Refactor the retry loop to honor context cancellation." {
		t.Errorf("purpose = %q", s.Purpose)
	}
	if len(s.Messages) != 4 {
		t.Fatalf("messages = %d, want 4: %+v", len(s.Messages), s.Messages)
	}
	if s.Messages[0].Role != "user" || s.Messages[0].Kind != "message" || strings.Contains(s.Messages[0].Text, "USER_REQUEST") || strings.Contains(s.Messages[0].Text, "ADDITIONAL_METADATA") {
		t.Errorf("user message not cleanly unwrapped: %+v", s.Messages[0])
	}
	if s.Messages[0].Locator.Line != 1 || s.Messages[0].Locator.RecordID != "step:0" {
		t.Errorf("user locator = %+v", s.Messages[0].Locator)
	}
	if s.Messages[1].Role != "tool" || s.Messages[1].Kind != "tool_call" || !strings.Contains(s.Messages[1].Text, "read_file") || !strings.Contains(s.Messages[1].Text, "/fictional/repo/retry.go") {
		t.Errorf("tool_call = %+v", s.Messages[1])
	}
	if s.Messages[2].Role != "tool" || s.Messages[2].Kind != "tool_output" || !strings.Contains(s.Messages[2].Text, "func Loop()") {
		t.Errorf("tool_output = %+v", s.Messages[2])
	}
	if s.Messages[3].Role != "assistant" || s.Messages[3].Kind != "message" || !strings.Contains(s.Messages[3].Text, "Updated the retry loop") {
		t.Errorf("assistant = %+v", s.Messages[3])
	}
	if s.StartedAt == nil || s.LastActivityAt == nil || !s.LastActivityAt.After(*s.StartedAt) {
		t.Errorf("timestamps = start:%v last:%v", s.StartedAt, s.LastActivityAt)
	}
}

func TestParseMalformedIsPartial(t *testing.T) {
	s, err := (agy.Adapter{}).ParseFile(context.Background(), filepath.Join("testdata", "malformed.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if !s.Partial || s.ParseErrors != 2 {
		t.Errorf("partial=%v errors=%d, want partial with 2 errors", s.Partial, s.ParseErrors)
	}
	if len(s.Messages) != 2 {
		t.Errorf("messages = %d, want 2", len(s.Messages))
	}
	if s.Purpose != "Check the failing migration test." {
		t.Errorf("purpose = %q", s.Purpose)
	}
}

func TestParseRejectsUnrelatedJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	if err := os.WriteFile(path, []byte(`{"event":"metric","value":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := (agy.Adapter{}).ParseFile(context.Background(), path)
	if !errors.Is(err, adapter.ErrNotSession) {
		t.Fatalf("err = %v, want ErrNotSession", err)
	}
}

func TestBrainLayoutSummariesAnnotationsAndDedup(t *testing.T) {
	appData := t.TempDir()
	brain := filepath.Join(appData, "brain")
	parentID := "11111111-1111-1111-1111-111111111111"
	childID := "22222222-2222-2222-2222-222222222222"
	annOnlyID := "33333333-3333-3333-3333-333333333333"

	// Create a synthetic conversation_summaries.db.
	dbPath := filepath.Join(appData, "conversation_summaries.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE conversation_summaries (
		conversation_id TEXT PRIMARY KEY,
		title TEXT NOT NULL DEFAULT '',
		workspace_uris TEXT NOT NULL DEFAULT '[]',
		parent_conversation_id TEXT NOT NULL DEFAULT '',
		nesting_depth INTEGER NOT NULL DEFAULT 0
	)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO conversation_summaries VALUES
		(?, 'Fix Auth Middleware', '["file:///fictional/my%20repos/auth-service"]', '', 0),
		(?, 'Inspect Token Cache', '["file:///fictional/my%20repos/auth-service"]', ?, 1)`,
		parentID, childID, parentID)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	// Annotation fallback for a conversation absent from conversation_summaries.db.
	annDir := filepath.Join(appData, "annotations")
	if err := os.MkdirAll(annDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(annDir, annOnlyID+".pbtxt"), []byte(`title:"Review \"Quoted\" Annotation Title"`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	writeTranscript := func(convID, name, body string) string {
		dir := filepath.Join(brain, convID, ".system_generated", "logs")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	sample, err := os.ReadFile(filepath.Join("testdata", "sample.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	parentFull := writeTranscript(parentID, "transcript_full.jsonl", string(sample))
	parentCompact := writeTranscript(parentID, "transcript.jsonl", string(sample))
	chunkDir := filepath.Join(brain, parentID, ".system_generated", "logs", "chunks", "transcript_full")
	if err := os.MkdirAll(chunkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	chunkFile := filepath.Join(chunkDir, "00000000.jsonl")
	if err := os.WriteFile(chunkFile, sample, 0o600); err != nil {
		t.Fatal(err)
	}
	childFull := writeTranscript(childID, "transcript_full.jsonl", string(sample))
	annOnlyCompact := writeTranscript(annOnlyID, "transcript.jsonl", string(sample))

	ad := agy.Adapter{}

	// Canonical full transcript parses with summary metadata.
	s, err := ad.ParseFile(context.Background(), parentFull)
	if err != nil {
		t.Fatalf("parse parent full: %v", err)
	}
	if s.ID != parentID || s.Store != brain {
		t.Errorf("id=%q store=%q, want %q %q", s.ID, s.Store, parentID, brain)
	}
	if s.Title != "Fix Auth Middleware" || s.Purpose != "Fix Auth Middleware" || s.PurposeOrigin != model.OriginNativeTitle {
		t.Errorf("title=%q purpose=%q origin=%q", s.Title, s.Purpose, s.PurposeOrigin)
	}
	if s.CWD != "/fictional/my repos/auth-service" {
		t.Errorf("cwd = %q, want decoded path with space", s.CWD)
	}
	if s.ParentID != "" || s.Sidechain {
		t.Errorf("parent=%q sidechain=%v, want top-level", s.ParentID, s.Sidechain)
	}

	// Sibling compact transcript and chunk copies are ignored as non-session duplicates.
	if _, err := ad.ParseFile(context.Background(), parentCompact); !errors.Is(err, adapter.ErrNotSession) {
		t.Errorf("sibling transcript.jsonl err = %v, want ErrNotSession", err)
	}
	if _, err := ad.ParseFile(context.Background(), chunkFile); !errors.Is(err, adapter.ErrNotSession) {
		t.Errorf("chunk file err = %v, want ErrNotSession", err)
	}

	// Child session preserves ParentID, Sidechain, and shares the same Store.
	child, err := ad.ParseFile(context.Background(), childFull)
	if err != nil {
		t.Fatalf("parse child: %v", err)
	}
	if child.ParentID != parentID || !child.Sidechain || child.Store != s.Store {
		t.Errorf("child parent=%q sidechain=%v store=%q (parent store=%q)", child.ParentID, child.Sidechain, child.Store, s.Store)
	}

	// Conversation with only compact transcript.jsonl and .pbtxt annotation still parses cleanly.
	annSess, err := ad.ParseFile(context.Background(), annOnlyCompact)
	if err != nil {
		t.Fatalf("parse annotation-only session: %v", err)
	}
	if annSess.Title != `Review "Quoted" Annotation Title` || annSess.PurposeOrigin != model.OriginNativeTitle {
		t.Errorf("annotation title = %q origin = %q", annSess.Title, annSess.PurposeOrigin)
	}
}

func TestCapabilityAndContinuation(t *testing.T) {
	cap := (agy.Adapter{}).Capability()
	if cap.Provider != model.ProviderAgy {
		t.Fatalf("provider = %q", cap.Provider)
	}
	if cap.ResumeTemplate != "agy --resume {id}" || cap.CleanTemplate != "agy" || cap.ForkSupported {
		t.Fatalf("unexpected capability: %+v", cap)
	}
	dir := t.TempDir()
	res := continuation.Prepare(continuation.Request{Action: continuation.Resume, Capability: cap, Provider: model.ProviderAgy, SessionID: "conv-123", CWD: dir})
	if !res.Available || !strings.HasSuffix(res.Command, " && agy --resume conv-123") {
		t.Errorf("resume = %+v", res)
	}
	fork := continuation.Prepare(continuation.Request{Action: continuation.Fork, Capability: cap, Provider: model.ProviderAgy, SessionID: "conv-123", CWD: dir})
	if fork.Available || fork.Command != "" || !strings.Contains(fork.Reason, "Fork unavailable") {
		t.Errorf("fork should be unavailable: %+v", fork)
	}
	clean := continuation.Prepare(continuation.Request{Action: continuation.Clean, Capability: cap, Provider: model.ProviderAgy, SessionID: "conv-123", CWD: dir})
	if !clean.Available || !strings.HasSuffix(clean.Command, " && agy") {
		t.Errorf("clean = %+v", clean)
	}
}
