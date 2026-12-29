package tui

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/project"
)

// renderListInFull is the previous renderer, which built every card and
// then cut out the window. The viewport renderer must match it exactly.
func renderListInFull(m *appModel, w, h int) string {
	cards := m.cards()
	if len(cards) == 0 {
		return m.emptyState(w)
	}
	now := m.now()
	var lines []string
	selectedLine := 0
	prevDay := "\x00"
	for i, c := range cards {
		day := "unknown"
		if c.row.LastActivity != nil {
			day = c.row.LastActivity.Format("2006-01-02")
		}
		if !c.child && day != prevDay {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			label := dayHeading(c.row.LastActivity, now)
			lines = append(lines, m.styles().muted.Render(label)+" "+m.rule(max(0, w-lipgloss.Width(label)-1)))
			prevDay = day
		}
		if i == m.sel {
			selectedLine = len(lines)
		}
		lines = append(lines, m.cardLines(c, i == m.sel, w)...)
		lines = append(lines, "")
	}
	return windowLines(lines, selectedLine, h)
}

// mixedSessions has parents, children, several days, and unknown dates.
func mixedSessions() []index.SessionRow {
	rows := manySessions(60)
	rows[7].LastActivity, rows[8].LastActivity = nil, nil
	rows[12].ParentID = rows[10].ID // a second child of one parent
	return rows
}

func TestViewportListMatchesFullRender(t *testing.T) {
	m := testModel(t)
	m.sessions = mixedSessions()
	m.windowDays, m.manualWindow = 0, true
	for _, expand := range []bool{false, true} {
		for _, row := range m.sessions {
			m.expanded[row.SourcePath] = expand
		}
		m.invalidateCards()
		for sel := -1; sel <= len(m.cards()); sel++ {
			m.sel = sel
			for _, size := range [][2]int{{36, 5}, {76, 1}, {76, 17}, {50, 40}, {76, 0}, {76, 1000}} {
				got, want := m.renderList(size[0], size[1]), renderListInFull(m, size[0], size[1])
				if got != want {
					t.Fatalf("expand=%v sel=%d size=%v:\n%q\nwant\n%q", expand, sel, size, got, want)
				}
			}
		}
	}
}

func TestCardCacheFollowsEveryInput(t *testing.T) {
	m := testModel(t)
	now := testNow
	m.now = func() time.Time { return now }
	check := func(step string, change func()) {
		t.Helper()
		before := append([]card(nil), m.cards()...)
		change()
		fresh := *m
		fresh.cache = listCache{}
		if !reflect.DeepEqual(m.cards(), fresh.cards()) || !reflect.DeepEqual(m.visibleSessions(), fresh.visibleSessions()) {
			t.Fatalf("%s: cached cards are stale", step)
		}
		if reflect.DeepEqual(before, m.cards()) {
			t.Fatalf("%s: did not change the list, so it proves nothing", step)
		}
	}
	pick := func(kind selectorKind, label string) {
		m.selector = kind
		for _, o := range m.selectorOptions() {
			if o.label == label {
				m.applySelector(o)
				return
			}
		}
		t.Fatalf("no option %q", label)
	}
	check("window", func() { pick(selectorTime, "All time") })
	check("harness", func() { pick(selectorHarness, "Claude Code (1)") })
	check("harness cleared", func() { pick(selectorHarness, "All harnesses") })
	check("project", func() { pick(selectorProject, "/home/dev/repos/infra") })
	check("project cleared", func() { pick(selectorProject, "All projects") })
	check("filter typed", func() { send(m, "/"); typeKeys(m, "parent") })
	check("filter cancelled", func() { m.Update(key("esc")) })
	check("expansion", func() {
		for i, c := range m.cards() {
			if c.childCount > 0 {
				m.sel = i
			}
		}
		send(m, "e")
	})
	check("collapse", func() { send(m, "e") })
	check("expansion by opening a child", func() { m.selectSession("/logs/child.jsonl") })
	check("new sessions", func() { m.applySessions(withNewSession()) })
	check("removal", func() { m.removeAbsentSessions(withNewSession()[1:]) })
	check("appended session", func() { m.sessions = append(m.sessions, withNewSession()[0]) })
	check("project resolution", func() {
		pick(selectorProject, "/home/dev/repos/infra")
		m.project = repoScope + "/fictional/.git"
		m.cards()
		m.Update(pathsResolvedMsg{gen: 1, paths: map[string]project.Info{"/home/dev/repos/infra": {Repo: "/fictional/.git"}}})
	})
	m.project = ""
	check("calendar day", func() {
		m.windowDays = 1
		m.cards()
		now = now.AddDate(0, 0, 1)
	})
}

func TestCardCacheIsReused(t *testing.T) {
	m := testModel(t)
	m.sessions = manySessions(20)
	first, second := m.cards(), m.cards()
	if len(first) == 0 || &first[0] != &second[0] {
		t.Fatal("unchanged inputs rebuilt the list")
	}
	send(m, "j")
	if after := m.cards(); &after[0] != &first[0] {
		t.Fatal("moving the selection rebuilt the list " + strconv.Itoa(m.sel))
	}
}
