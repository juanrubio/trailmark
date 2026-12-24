package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

func TestChangedDetailsApplyWithoutMovingAnything(t *testing.T) {
	for name, change := range map[string]func(r *index.SessionRow){
		"purpose": func(r *index.SessionRow) { r.Purpose, r.Title = "Renamed work", "Renamed work" },
		"origin":  func(r *index.SessionRow) { r.PurposeOrigin = model.OriginRequestExcerpt },
		"partial": func(r *index.SessionRow) { r.Partial = true },
		"cwd":     func(r *index.SessionRow) { r.CWD = "/home/dev/repos/renamed" },
		"fork":    func(r *index.SessionRow) { r.ForkedFrom = "zz" },
	} {
		m := testModel(t)
		send(m, "j")
		send(m, "enter")
		m.overviewScroll = 2
		m.View()
		selected, _ := m.selected()
		scroll := m.overviewScroll
		fresh := fixtureSessions()
		for i := range fresh {
			if fresh[i].SourcePath == selected.row.SourcePath {
				change(&fresh[i])
			}
		}
		m.Update(scanDoneMsg{sessions: fresh})
		got, _ := m.selected()
		if m.hasPending || got.row.SourcePath != selected.row.SourcePath || m.overviewScroll != scroll || m.focus != focusOverview {
			t.Errorf("%s: pending=%v selected=%s scroll=%d focus=%v", name, m.hasPending, got.row.SourcePath, m.overviewScroll, m.focus)
		}
		want := selected.row
		change(&want)
		if got.row.Purpose != want.Purpose || got.row.Partial != want.Partial || got.row.CWD != want.CWD || got.row.PurposeOrigin != want.PurposeOrigin || got.row.ForkedFrom != want.ForkedFrom {
			t.Errorf("%s: row not updated: %+v", name, got.row)
		}
		if m.partialCount != countPartial(fresh) {
			t.Errorf("%s: partial count %d", name, m.partialCount)
		}
	}
}

func TestChangedDetailsReachOpenViews(t *testing.T) {
	m := testModel(t)
	send(m, "t")
	fresh := fixtureSessions()
	fresh[0].Purpose = "Renamed work"
	m.Update(scanDoneMsg{sessions: fresh})
	if m.transcript == nil || !strings.Contains(ansi.Strip(m.View().Content), "Renamed work") {
		t.Error("transcript header kept the old purpose")
	}
	send(m, "esc")
	m.search = &searchState{ran: true, groups: []searchGroup{{row: fixtureSessions()[1], field: "purpose"}}}
	fresh = append(fresh[:0:0], fresh...)
	fresh[1].Purpose = "Second rename"
	m.Update(scanDoneMsg{sessions: fresh})
	if !strings.Contains(ansi.Strip(m.View().Content), "Second rename") {
		t.Error("search result kept the old purpose")
	}
}

// A change that would add, drop or regroup cards waits like new
// activity does.
func TestDetailsThatMoveCardsStayPending(t *testing.T) {
	for name, tc := range map[string]struct {
		setup  func(m *appModel)
		change func(rows []index.SessionRow)
	}{
		"leaves the text filter": {func(m *appModel) { m.filterText = "deployment" }, func(rows []index.SessionRow) { rows[1].Purpose = "Something else" }},
		"leaves the project":     {func(m *appModel) { m.project = "/home/dev/repos/music-lab" }, func(rows []index.SessionRow) { rows[1].CWD = "/home/dev/elsewhere" }},
		"becomes a child":        {func(*appModel) {}, func(rows []index.SessionRow) { rows[6].ParentID = "p1" }},
	} {
		m := testModel(t)
		tc.setup(m)
		m.clampSelection()
		before := fmt.Sprint(len(m.cards()))
		fresh := fixtureSessions()
		tc.change(fresh)
		m.Update(scanDoneMsg{sessions: fresh})
		if !m.hasPending || fmt.Sprint(len(m.cards())) != before {
			t.Errorf("%s: pending=%v cards=%d want %s", name, m.hasPending, len(m.cards()), before)
		}
	}
}

func BenchmarkScanWithoutChanges(b *testing.B) { benchmarkScanDone(b, false) }
func BenchmarkScanWithARename(b *testing.B)    { benchmarkScanDone(b, true) }

func benchmarkScanDone(b *testing.B, rename bool) {
	m := testModel(&testing.T{})
	m.sessions = manySessions(10000)
	m.windowDays, m.manualWindow = 0, true
	m.clampSelection()
	n := 0
	for b.Loop() {
		fresh := append([]index.SessionRow(nil), m.sessions...)
		if rename {
			n++
			fresh[50].Purpose = "Renamed " + itoa(n)
		}
		m.onScanDone(scanDoneMsg{sessions: fresh})
	}
}
