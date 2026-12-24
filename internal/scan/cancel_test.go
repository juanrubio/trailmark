package scan_test

import (
	"context"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/scan"
)

// cancelAfter runs a scan that is cancelled once n logs have been handled.
func (f *fixture) cancelAfter(n int) {
	f.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.sc.Observer = func(p scan.Progress) {
		if p.Stats.Indexed+p.Stats.Skipped >= n {
			cancel()
		}
	}
	defer func() { f.sc.Observer = nil }()
	if _, err := f.sc.Scan(ctx); err == nil {
		f.t.Fatal("cancelled scan reported no error")
	}
}

func (f *fixture) meta(key string) string {
	f.t.Helper()
	value, _, err := f.ix.GetMeta(context.Background(), key)
	if err != nil {
		f.t.Fatal(err)
	}
	return value
}

func TestCancelledScanDeletesNothingAndKeepsLinkData(t *testing.T) {
	f := linked(t)
	f.write("root/own/p.jsonl", "/work/p")
	f.scan()
	links := f.meta("linked_paths")
	all := []string{"elsewhere/x.jsonl", "root/own/o.jsonl", "root/own/p.jsonl"}

	f.remove("root/own/p.jsonl")
	f.write("more/y.jsonl", "/work/p")
	f.link("more", "root/a-more") // sorts first, so it is walked before the cancel
	f.cancelAfter(1)
	f.indexed("cancelled", append([]string{"more/y.jsonl"}, all...)...)
	if got := f.meta("linked_paths"); got != links {
		t.Errorf("linked_paths = %s, want it unchanged: %s", got, links)
	}
}

func TestCancelledScanKeepsTheCompactTranscriptUntilItIsReplaced(t *testing.T) {
	f := agyFixture(t)
	f.writeAgy(agyLogs + "transcript.jsonl")
	f.scan()
	days := 7
	f.sc.Config.IndexingDays = &days
	f.sc.Now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
	f.writeAgy(agyLogs + "transcript_full.jsonl")
	f.cancelAfter(1)
	f.indexed("cancelled before the full transcript", agyLogs+"transcript.jsonl")
	f.scan()
	f.indexed("next scan", agyLogs+"transcript_full.jsonl")
}

// A row the prune cannot see could never be deleted, even by an exclusion.
func TestPruningSeesEveryRow(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, nil)
	now := time.Now()
	rows := []*model.Session{
		{SourcePath: "/gone/bare.jsonl"},
		{SourcePath: "/gone/child.jsonl", Provider: model.ProviderAgy, ID: "c", ParentID: "p", Sidechain: true, Partial: true},
		{SourcePath: "/gone/dated.jsonl", Provider: model.ProviderCodex, ID: "d", LastActivityAt: &now},
		{SourcePath: "/gone/twin.jsonl", Provider: model.ProviderCodex, ID: "d"},
	}
	for _, s := range rows {
		if err := f.ix.Upsert(ctx, s, 0, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := f.ix.ListSessions(ctx, 1<<31-1)
	if err != nil || len(listed) != len(rows) {
		t.Fatalf("ListSessions = %d rows, %v; want %d", len(listed), err, len(rows))
	}
	f.sc.Config.Exclusions = []string{"/gone"}
	if stats := f.scan(); stats.Excluded != len(rows) {
		t.Errorf("Excluded = %d, want %d", stats.Excluded, len(rows))
	}
	f.indexed("all excluded")
}
