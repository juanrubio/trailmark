package scan_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/juanrubio/trailmark/internal/adapter"
	"github.com/juanrubio/trailmark/internal/adapter/agy"
	"github.com/juanrubio/trailmark/internal/adapter/claudecode"
	"github.com/juanrubio/trailmark/internal/adapter/codex"
	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

const claudeLog = `{"type":"user","sessionId":"s-1","timestamp":"2026-10-14T09:00:00Z","cwd":"/work/p","uuid":"u-1","message":{"role":"user","content":"Synthetic scan task one"}}
{"type":"assistant","sessionId":"s-1","timestamp":"2026-10-14T09:01:00Z","cwd":"/work/p","uuid":"a-1","message":{"role":"assistant","content":"Done with scan task one"}}
`

func setupRoots(t *testing.T) (claudeRoot, codexRoot, logPath string) {
	t.Helper()
	base := t.TempDir()
	claudeRoot = filepath.Join(base, "claude-projects", "proj-a")
	codexRoot = filepath.Join(base, "codex-sessions", "2026", "10", "14")
	if err := os.MkdirAll(claudeRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(codexRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath = filepath.Join(claudeRoot, "s-1.jsonl")
	if err := os.WriteFile(logPath, []byte(claudeLog), 0o600); err != nil {
		t.Fatal(err)
	}
	codexBody, err := os.ReadFile(filepath.Join("..", "adapter", "codex", "testdata", "rollout-basic.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexRoot, "rollout-1.jsonl"), codexBody, 0o600); err != nil {
		t.Fatal(err)
	}
	return claudeRoot, filepath.Dir(filepath.Dir(filepath.Dir(codexRoot))), logPath
}

func newScanner(ix *index.Index, cfg *config.Config) *scan.Scanner {
	return &scan.Scanner{
		Index: ix,
		Adapters: map[model.Provider]adapter.Adapter{
			model.ProviderClaudeCode: claudecode.Adapter{},
			model.ProviderCodex:      codex.Adapter{},
			model.ProviderAgy:        agy.Adapter{},
		},
		Config: cfg,
	}
}

func TestScanIndexesBothProviders(t *testing.T) {
	ctx := context.Background()
	claudeRoot, codexRoot, _ := setupRoots(t)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{
		{Provider: model.ProviderClaudeCode, Path: filepath.Dir(claudeRoot)},
		{Provider: model.ProviderCodex, Path: codexRoot},
	}}
	stats, err := newScanner(ix, cfg).Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Indexed != 2 || stats.Failed != 0 {
		t.Errorf("stats = %+v, want 2 indexed", stats)
	}
	counts, err := ix.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts.ByProvider[model.ProviderClaudeCode] != 1 || counts.ByProvider[model.ProviderCodex] != 1 {
		t.Errorf("byProvider = %v", counts.ByProvider)
	}
}

func TestScanIsIncrementalAndDedupesOverlappingRoots(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, _ := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{
		{Provider: model.ProviderClaudeCode, Path: parent},
		{Provider: model.ProviderClaudeCode, Path: claudeRoot}, // overlaps parent
		{Provider: model.ProviderClaudeCode, Path: parent},     // exact duplicate
	}}
	sc := newScanner(ix, cfg)
	first, err := sc.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.Indexed != 1 || first.Discovered != 1 {
		t.Errorf("first = %+v, want 1 discovered and indexed once", first)
	}
	second, err := sc.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if second.Indexed != 0 || second.Skipped != 1 {
		t.Errorf("second = %+v, want unchanged file skipped", second)
	}
}

func TestScanExclusionRemovesDerivedData(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, logPath := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: parent}}}
	sc := newScanner(ix, cfg)
	if _, err := sc.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	cfg.Exclusions = []string{claudeRoot}
	stats, err := sc.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Excluded != 1 {
		t.Errorf("stats = %+v, want 1 excluded", stats)
	}
	counts, err := ix.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Sessions != 0 {
		t.Errorf("sessions = %d after exclusion, want 0", counts.Sessions)
	}
	if _, err := os.Stat(logPath); err != nil {
		t.Errorf("source log must remain on disk: %v", err)
	}
}

func TestScanExcludesByRecordedCWD(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, _ := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	// Fixture session records cwd /work/p; excluding that project
	// must keep its transcript out of the index entirely.
	cfg := &config.Config{
		Roots:      []config.Root{{Provider: model.ProviderClaudeCode, Path: parent}},
		Exclusions: []string{"/work/p"},
	}
	stats, err := newScanner(ix, cfg).Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Excluded != 1 {
		t.Errorf("stats = %+v, want 1 excluded by cwd", stats)
	}
	counts, err := ix.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Sessions != 0 {
		t.Errorf("sessions = %d, want 0 for cwd-excluded project", counts.Sessions)
	}
	hits, err := ix.SearchContent(ctx, "Synthetic scan task", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Errorf("FTS hits = %d, want 0 for cwd-excluded project", len(hits))
	}
}

func TestScanCWDExclusionRemovesPreviouslyIndexed(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, _ := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: parent}}}
	sc := newScanner(ix, cfg)
	if _, err := sc.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	cfg.Exclusions = []string{"/work/p"}
	stats, err := sc.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Excluded != 1 {
		t.Errorf("stats = %+v, want 1 excluded after config change", stats)
	}
	counts, err := ix.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Sessions != 0 {
		t.Errorf("sessions = %d, want previously indexed rows removed", counts.Sessions)
	}
}

func TestScanFollowsSymlinkedRoot(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, _ := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	linkParent := filepath.Join(t.TempDir(), "linked-projects")
	if err := os.Symlink(parent, linkParent); err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: linkParent}}}
	stats, err := newScanner(ix, cfg).Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Indexed != 1 {
		t.Errorf("stats = %+v, want 1 indexed via symlinked root", stats)
	}
}

func TestScanMissingRootDoesNotHideOthers(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, _ := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{
		{Provider: model.ProviderClaudeCode, Path: filepath.Join(t.TempDir(), "does-not-exist")},
		{Provider: model.ProviderClaudeCode, Path: parent},
	}}
	stats, err := newScanner(ix, cfg).Scan(ctx)
	if err != nil {
		t.Fatalf("missing root must not fail the whole scan: %v", err)
	}
	if stats.Indexed != 1 {
		t.Errorf("stats = %+v, want the valid root indexed", stats)
	}
	if len(stats.FailedRoots) != 1 {
		t.Errorf("FailedRoots = %v, want the missing root reported", stats.FailedRoots)
	}
}

func TestScanRootRemovalPrunesDerivedData(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, _ := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: parent}}}
	sc := newScanner(ix, cfg)
	if _, err := sc.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	cfg.Roots = nil
	if _, err := sc.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	counts, err := ix.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Sessions != 0 {
		t.Errorf("sessions = %d after root removal, want 0", counts.Sessions)
	}
}

func TestScanPrunesConfirmedDeletion(t *testing.T) {
	ctx := context.Background()
	claudeRoot, _, logPath := setupRoots(t)
	parent := filepath.Dir(claudeRoot)
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: parent}}}
	sc := newScanner(ix, cfg)
	if _, err := sc.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	stats, err := sc.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Pruned != 1 {
		t.Errorf("stats = %+v, want 1 pruned", stats)
	}
}

func TestScanOmitsTelemetryAndPrunesOldParserRows(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	telemetry := filepath.Join(root, "skill-injections.jsonl")
	body := []byte(`{"event":"skill-injection","timestamp":"2026-10-15T12:00:00Z","injectedSkills":[],"matchedSkills":[],"summaryOnly":false}`)
	if err := os.WriteFile(telemetry, body, 0600); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(root, "arbitrary-native-name.jsonl")
	if err := os.WriteFile(native, []byte(claudeLog), 0600); err != nil {
		t.Fatal(err)
	}
	dbpath := filepath.Join(t.TempDir(), "index.db")
	ix, err := index.Open(dbpath)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{DisableDefaultRoots: true, Roots: []config.Root{{Provider: model.ProviderClaudeCode, Path: root}}}
	scanner := newScanner(ix, cfg)
	stats, err := scanner.Scan(ctx)
	if err != nil || stats.Indexed != 1 || stats.Failed != 0 {
		t.Fatalf("telemetry scan=%+v err=%v", stats, err)
	}
	rows, err := ix.ListSessions(ctx, 100)
	if err != nil || len(rows) != 1 || rows[0].SourcePath != native {
		t.Fatalf("telemetry indexed: %v %v", rows, err)
	}
	// Model the prior parser's false positive with an unchanged source fingerprint.
	info, err := os.Stat(telemetry)
	if err != nil {
		t.Fatal(err)
	}
	if err := ix.Upsert(ctx, &model.Session{Provider: model.ProviderClaudeCode, SourcePath: telemetry, ID: "stale-telemetry"}, info.Size(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbpath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sessions SET parser_version = ? WHERE source_path = ?`, index.ParserVersion-1, telemetry); err != nil {
		t.Fatal(err)
	}
	db.Close()
	stats, err = scanner.Scan(ctx)
	if err != nil || stats.Pruned != 1 || stats.Failed != 0 {
		t.Fatalf("reclassification scan=%+v err=%v", stats, err)
	}
	rows, err = ix.ListSessions(ctx, 100)
	if err != nil || len(rows) != 1 || rows[0].SourcePath != native {
		t.Fatalf("stale telemetry not pruned: %v %v", rows, err)
	}
	after, err := os.ReadFile(telemetry)
	if err != nil || string(after) != string(body) {
		t.Fatal("source telemetry was modified")
	}
}

func TestScanIndexesAgyOncePerConversation(t *testing.T) {
	ctx := context.Background()
	appData := t.TempDir()
	brain := filepath.Join(appData, "brain")
	convID := "44444444-4444-4444-4444-444444444444"
	logsDir := filepath.Join(brain, convID, ".system_generated", "logs")
	chunksDir := filepath.Join(logsDir, "chunks", "transcript_full")
	if err := os.MkdirAll(chunksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sample, err := os.ReadFile(filepath.Join("..", "adapter", "agy", "testdata", "sample.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	fullPath := filepath.Join(logsDir, "transcript_full.jsonl")
	if err := os.WriteFile(fullPath, sample, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logsDir, "transcript.jsonl"), sample, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chunksDir, "00000000.jsonl"), sample, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(appData, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (
		conversation_id TEXT PRIMARY KEY,
		title TEXT NOT NULL DEFAULT '',
		workspace_uris TEXT NOT NULL DEFAULT '[]',
		parent_conversation_id TEXT NOT NULL DEFAULT '',
		nesting_depth INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?, 'Retry Loop Cleanup', '["file:///fictional/repo"]', '', 0)`, convID); err != nil {
		t.Fatal(err)
	}
	db.Close()

	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	cfg := &config.Config{DisableDefaultRoots: true, Roots: []config.Root{{Provider: model.ProviderAgy, Path: brain}}}
	stats, err := newScanner(ix, cfg).Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Indexed != 1 || stats.Failed != 0 {
		t.Fatalf("stats = %+v, want 1 indexed and 0 failed", stats)
	}
	rows, err := ix.ListSessions(ctx, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v err = %v", rows, err)
	}
	if rows[0].Provider != model.ProviderAgy || rows[0].ID != convID || rows[0].Title != "Retry Loop Cleanup" || rows[0].CWD != "/fictional/repo" {
		t.Errorf("unexpected agy row: %+v", rows[0])
	}
}
