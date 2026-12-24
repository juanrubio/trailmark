package scan_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/juanrubio/trailmark/internal/config"
)

// defaults points the fixture at the default folders below home.
func defaults(t *testing.T) (*fixture, func()) {
	t.Helper()
	f := newFixture(t, nil)
	t.Setenv("HOME", f.path("home"))
	t.Setenv("TRAILMARK_CONFIG_DIR", f.path("cfg"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	return f, func() {
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		f.sc.Config = cfg
	}
}

// kept scans twice, expecting everything to stay and missing to be named.
func (f *fixture) kept(missing string, want ...string) {
	f.t.Helper()
	for _, step := range []string{"first scan while missing", "second scan while missing"} {
		stats := f.scan()
		f.indexed(step, want...)
		if !slices.Contains(stats.FailedRoots, f.path(missing)) {
			f.t.Errorf("%s: FailedRoots = %v, want %s", step, stats.FailedRoots, missing)
		}
	}
}

func TestStoppedFirstScanStillKeepsAMissingDefaultRoot(t *testing.T) {
	f, load := defaults(t)
	all := []string{"home/.claude/projects/p/x.jsonl"}
	f.write(all[0], "/work/p")
	f.write("home/.claude/projects/p/y.jsonl", "/work/p")
	load()
	f.cancelAfter(1)
	f.move("home/.claude", "home/away")
	load()
	f.kept("home/.claude/projects", all...)

	f.move("home/away", "home/.claude")
	load()
	f.scan()
	f.indexed("folder back", append(all, "home/.claude/projects/p/y.jsonl")...)
	f.sc.Config.DisableDefaultRoots = true
	f.scan()
	f.indexed("defaults removed")
}

// chainedLink is a root whose "project" entry reaches disk/v2 through
// the second link disk/current.
func chainedLink(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, nil)
	f.write("disk/v2/x.jsonl", "/work/p")
	f.write("root/o.jsonl", "/work/p")
	f.link("disk/v2", "disk/current")
	f.link("disk/current", "root/project")
	f.sc.Config.Roots = []config.Root{f.root("root")}
	f.scan()
	return f
}

func TestLinkThroughASecondLinkKeepsItsSessions(t *testing.T) {
	f := chainedLink(t)
	all := []string{"disk/v2/x.jsonl", "root/o.jsonl"}
	f.move("disk", "unplugged")
	f.kept("disk/v2", all...)
	f.move("unplugged", "disk")
	f.scan()
	f.indexed("folder back", all...)
	f.remove("root/project")
	f.scan()
	f.indexed("link removed", "root/o.jsonl")
}

func TestRetargetedChainRemovesTheOldSessions(t *testing.T) {
	f := chainedLink(t)
	f.write("disk/v3/y.jsonl", "/work/p")
	f.remove("disk/current")
	f.link("disk/v3", "disk/current")
	f.scan()
	f.indexed("retargeted", "disk/v3/y.jsonl", "root/o.jsonl")
}

// chainedRoot configures "logs", a link to disk/current, a link to v2.
// A link inside it leads to "outside".
func chainedRoot(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, nil)
	f.write("disk/v2/x.jsonl", "/work/p")
	f.write("outside/y.jsonl", "/work/p")
	f.link("outside", "disk/v2/more")
	f.link("disk/v2", "disk/current")
	f.link("disk/current", "logs")
	f.sc.Config.Roots = []config.Root{f.root("logs")}
	f.scan()
	return f
}

func TestRootThroughASecondLinkKeepsItsSessions(t *testing.T) {
	all := []string{"disk/v2/x.jsonl", "outside/y.jsonl"}
	t.Run("returns", func(t *testing.T) {
		f := chainedRoot(t)
		f.move("disk", "unplugged")
		f.kept("logs", all...)
		if f.status("disk/current") != "unavailable" {
			t.Errorf("status = %q, want unavailable", f.status("disk/current"))
		}
		f.move("unplugged", "disk")
		f.scan()
		f.indexed("folder back", all...)
		f.sc.Config.Roots = nil
		f.scan()
		f.indexed("root removed")
	})
	t.Run("removed while missing", func(t *testing.T) {
		f := chainedRoot(t)
		f.move("disk", "unplugged")
		f.scan()
		f.sc.Config.Roots = nil
		f.scan()
		f.indexed("root removed")
	})
}

func TestDefaultRootThroughASecondLinkKeepsItsSessions(t *testing.T) {
	f, load := defaults(t)
	f.write("disk/v2/projects/p/x.jsonl", "/work/p")
	f.link("disk/v2", "disk/current")
	f.link("disk/current", "home/.claude")
	load()
	f.scan()
	f.move("disk", "unplugged")
	load()
	f.kept("home/.claude/projects", "disk/v2/projects/p/x.jsonl")
	f.sc.Config.DisableDefaultRoots = true
	f.scan()
	f.indexed("defaults removed")
}

// forgetRootRecords rewrites the link data as earlier versions stored it.
func (f *fixture) forgetRootRecords() {
	f.t.Helper()
	var links map[string]map[string]string
	if err := json.Unmarshal([]byte(f.meta("linked_paths")), &links); err != nil {
		f.t.Fatal(err)
	}
	delete(links, "")
	data, err := json.Marshal(links)
	if err != nil {
		f.t.Fatal(err)
	}
	for key, value := range map[string]string{"linked_paths": string(data), "linked_roots_recorded": ""} {
		if err := f.ix.SetMeta(context.Background(), key, value); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestIndexWithoutRootRecordsDeletesNothing(t *testing.T) {
	f := chainedRoot(t)
	f.forgetRootRecords()
	all := []string{"disk/v2/x.jsonl", "outside/y.jsonl"}
	f.move("disk", "unplugged")
	f.kept("logs", all...)
	f.move("unplugged", "disk")
	f.scan()
	f.move("disk", "unplugged")
	f.kept("logs", all...) // the records now exist
	f.sc.Config.Roots = nil
	f.scan()
	f.indexed("root removed")
}

func TestIndexWithoutRootRecordsKeepsAMissingDefaultRoot(t *testing.T) {
	f, load := defaults(t)
	f.write("disk/v2/projects/p/x.jsonl", "/work/p")
	f.link("disk/v2", "disk/current")
	f.link("disk/current", "home/.claude")
	load()
	f.scan()
	f.forgetRootRecords()
	f.move("disk", "unplugged")
	load()
	f.kept("home/.claude/projects", "disk/v2/projects/p/x.jsonl")
}

// The link and root tests again, each link going through two more.
func TestThroughAChainOfLinks(t *testing.T) {
	linkHops = 3
	defer func() { linkHops = 1 }()
	for name, test := range map[string]func(*testing.T){
		"missing symlinked root":  TestMissingSymlinkedRootKeepsItsSessions,
		"log deleted":             TestLogDeletedBehindALinkIsRemoved,
		"link removed":            TestRemovingALinkRemovesItsSessions,
		"root removed":            TestRemovingARootRemovesLinkedSessions,
		"missing target":          TestLinkWithAMissingTargetKeepsItsSessions,
		"link hidden":             TestUnreadableFolderHidingALinkKeepsItsSessions,
		"linked file":             TestLinkedFileFollowsTheSameRules,
		"cancelled":               TestCancelledScanDeletesNothingAndKeepsLinkData,
		"exclusion after a link":  TestExclusionsReachSessionsThatCannotBeVisited,
		"missing default root":    TestMissingDefaultRootKeepsItsSessions,
		"leftover rows":           TestLeftoverRowsGoOnlyAfterAScanWithoutFailures,
		"unreadable root folders": TestUnreadableFolderDoesNotStopItsRoot,
	} {
		t.Run(name, test)
	}
}

func TestStoppedScanRecordsANewLinkedRoot(t *testing.T) {
	f := newFixture(t, nil)
	f.write("old/o.jsonl", "/work/p")
	f.sc.Config.Roots = []config.Root{f.root("old")}
	f.scan() // root records exist from here on
	f.write("disk/v2/x.jsonl", "/work/p")
	f.write("disk/v2/y.jsonl", "/work/p")
	f.link("disk/v2", "disk/current")
	f.link("disk/current", "logs")
	f.sc.Config.Roots = append(f.sc.Config.Roots, f.root("logs"))
	f.cancelAfter(2)
	f.move("disk", "unplugged")
	f.kept("logs", "disk/v2/x.jsonl", "old/o.jsonl")
}
