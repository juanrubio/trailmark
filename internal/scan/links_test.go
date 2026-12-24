package scan_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/model"
)

// linked is a root whose "project" entry links to a folder outside it.
func linked(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, nil)
	f.write("elsewhere/x.jsonl", "/work/p")
	f.write("root/own/o.jsonl", "/work/p")
	f.link("elsewhere", "root/project")
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.scan()
	f.indexed("first scan", "elsewhere/x.jsonl", "root/own/o.jsonl")
	return f
}

func (f *fixture) remove(rel string) {
	f.t.Helper()
	if err := os.RemoveAll(f.path(rel)); err != nil {
		f.t.Fatal(err)
	}
}

func TestLogDeletedBehindALinkIsRemoved(t *testing.T) {
	f := linked(t)
	f.remove("elsewhere/x.jsonl")
	f.scan()
	f.indexed("log deleted", "root/own/o.jsonl")
}

func TestRemovingALinkRemovesItsSessions(t *testing.T) {
	f := linked(t)
	f.write("root/locked/l.jsonl", "/work/p")
	f.scan()
	f.lock("root/locked") // an unrelated failure must not keep them
	f.remove("root/project")
	f.scan()
	f.indexed("link removed", "root/own/o.jsonl", "root/locked/l.jsonl")
}

func TestRemovingARootRemovesLinkedSessions(t *testing.T) {
	f := linked(t)
	f.sc.Config.Roots = nil
	f.scan()
	f.indexed("root removed")
}

func TestLinkWithAMissingTargetKeepsItsSessions(t *testing.T) {
	f := linked(t)
	f.write("deeper/y.jsonl", "/work/p")
	f.link("deeper", "elsewhere/more")
	f.scan()
	all := []string{"elsewhere/x.jsonl", "deeper/y.jsonl", "root/own/o.jsonl"}
	f.indexed("nested link", all...)

	f.move("elsewhere", "unplugged")
	f.scan()
	f.scan()
	f.indexed("target missing", all...)

	f.move("unplugged", "elsewhere")
	f.remove("elsewhere/more")
	f.scan()
	f.indexed("nested link removed", "elsewhere/x.jsonl", "root/own/o.jsonl")
}

func TestUnreadableFolderHidingALinkKeepsItsSessions(t *testing.T) {
	f := newFixture(t, nil)
	f.write("elsewhere/x.jsonl", "/work/p")
	f.link("elsewhere", "root/sub/project")
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.scan()
	f.lock("root/sub")
	f.scan()
	f.scan()
	f.indexed("link hidden", "elsewhere/x.jsonl")
}

func TestLinkedFileFollowsTheSameRules(t *testing.T) {
	f := newFixture(t, nil)
	f.write("elsewhere/x.jsonl", "/work/p")
	f.link("elsewhere/x.jsonl", "root/x.jsonl")
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.scan()
	f.remove("root/x.jsonl")
	f.scan()
	f.indexed("file link removed")
}

func TestLeftoverRowsGoOnlyAfterAScanWithoutFailures(t *testing.T) {
	f := newFixture(t, nil)
	f.write("root/locked/l.jsonl", "/work/p")
	f.write("root/o.jsonl", "/work/p")
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.scan()
	// A row an earlier version left behind: nothing records how it was reached.
	left := &model.Session{Provider: model.ProviderClaudeCode, ID: "left", SourcePath: f.path("old/left.jsonl")}
	if err := f.ix.Upsert(context.Background(), left, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.lock("root/locked")
	f.scan()
	f.indexed("scan with a failure", "old/left.jsonl", "root/locked/l.jsonl", "root/o.jsonl")
	if err := os.Chmod(f.path("root/locked"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.scan()
	f.indexed("clean scan", "root/locked/l.jsonl", "root/o.jsonl")
}
