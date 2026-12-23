package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/adapter/codex"
	"github.com/juanrubio/trailmark/internal/index"
)

func TestCodexChildNestsUnderParentFromAnotherDay(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "sessions")
	ix, err := index.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()

	write := func(day, id, parent string) string {
		dir := filepath.Join(root, "2026", "12", day)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "rollout-"+id+".jsonl")
		body := fmt.Sprintf(`{"timestamp":"2026-12-%sT10:00:00Z","type":"session_meta","payload":{"id":%q,"cwd":"/work/nest","parent_thread_id":%q}}`+"\n", day, id, parent)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := codex.Adapter{}.ParseFile(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := ix.Upsert(ctx, s, int64(len(body)), time.Now()); err != nil {
			t.Fatal(err)
		}
		return path
	}
	parentPath := write("20", "parent", "")
	childPath := write("21", "child", "parent")

	rows, err := ix.ListSessions(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(ctx, dataDeps{}, nil, "", "", rows)
	m.windowDays = 0 // All time

	cards := m.cards()
	if len(cards) != 1 || cards[0].row.SourcePath != parentPath || cards[0].childCount != 1 {
		t.Fatalf("cards = %+v, want only the parent with one child", cards)
	}
	if !m.selectSession(childPath) {
		t.Fatal("selectSession could not reach the collapsed child")
	}
	if c, ok := m.selected(); !ok || c.row.SourcePath != childPath || !c.child {
		t.Fatalf("selected = %+v, want the nested child", c)
	}
}
