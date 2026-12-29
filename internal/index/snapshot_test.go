package index

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/model"
)

func sessionOf(path string, texts ...string) *model.Session {
	s := &model.Session{Provider: model.ProviderCodex, ID: filepath.Base(path), SourcePath: path, CWD: "/work"}
	at := time.Unix(1_800_000_000, 0)
	s.LastActivityAt = &at
	for i, text := range texts {
		s.Messages = append(s.Messages, model.Message{Seq: i + 1, Role: "user", Kind: "message", Text: text, Timestamp: &at})
	}
	return s
}

func TestSnapshotIsOneMoment(t *testing.T) {
	ctx := context.Background()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	put := func(s *model.Session) {
		t.Helper()
		if err := ix.Upsert(ctx, s, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	put(sessionOf("/log/one", "first", "second"))
	snapshot, err := ix.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// What is written meanwhile belongs to the next moment.
	put(sessionOf("/log/one", "first", "second", "third"))
	put(sessionOf("/log/two", "other"))
	read := func(s *Snapshot, path string) (texts []string) {
		t.Helper()
		if err := s.Messages(ctx, path, func(m TranscriptMessage) error { texts = append(texts, m.Text); return nil }); err != nil {
			t.Fatal(err)
		}
		return texts
	}
	rows, err := snapshot.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].SourcePath != "/log/one" || rows[0].CWD != "/work" {
		t.Errorf("sessions %+v, %v", rows, err)
	}
	if got := read(snapshot, "/log/one"); len(got) != 2 || got[1] != "second" {
		t.Errorf("messages %q", got)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	later, err := ix.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer later.Close()
	if rows, _ := later.Sessions(ctx); len(rows) != 2 {
		t.Errorf("later there are %d sessions", len(rows))
	}
	if got := read(later, "/log/one"); len(got) != 3 {
		t.Errorf("later messages %q", got)
	}
}
