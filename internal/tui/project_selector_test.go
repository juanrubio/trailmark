package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// selectorModel has projects with distinct recency, one of them old.
func selectorModel(t *testing.T, cwds ...string) *appModel {
	t.Helper()
	m := testModel(t)
	var rows []index.SessionRow
	for i, cwd := range cwds {
		rows = append(rows, index.SessionRow{SourcePath: fmt.Sprintf("/fictional/%d", i), ID: itoa(i + 1), Provider: model.ProviderCodex, CWD: cwd, LastActivity: at(15, 11-i%10)})
	}
	m.sessions = rows
	m.clampSelection()
	m.refreshDetail()
	return m
}

func typeKeys(m *appModel, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func optionLabels(m *appModel) []string {
	var out []string
	for _, o := range m.selectorOptions() {
		out = append(out, o.label)
	}
	return out
}

func TestProjectSelectorFiltersByTyping(t *testing.T) {
	m := selectorModel(t, "/home/dev/repos/zephyr", "/home/dev/repos/jukebox", "/home/dev/clients/kiwi/api", "/home/dev/repos/jukebox")
	send(m, "p")
	if got := strings.Join(optionLabels(m), "|"); got != "All projects|Current project (unavailable)|/home/dev/repos/zephyr|/home/dev/repos/jukebox|/home/dev/clients/kiwi/api" {
		t.Fatalf("unfiltered order = %s", got)
	}
	typeKeys(m, "jk") // text here, not movement
	if m.selQuery != "jk" {
		t.Fatalf("query = %q", m.selQuery)
	}
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "No projects match") {
		t.Fatalf("missing empty state:\n%s", got)
	}
	m.Update(key("enter"))
	if m.overlay != overlaySelector {
		t.Fatal("enter on no matches must keep the selector open")
	}
	m.Update(key("backspace"))
	m.Update(key("backspace"))
	typeKeys(m, "juke")
	if got := strings.Join(optionLabels(m), "|"); got != "/home/dev/repos/jukebox" {
		t.Fatalf("name match = %s", got)
	}
	m.Update(key("esc"))
	if m.overlay != overlaySelector || m.selQuery != "" {
		t.Fatal("first Esc must clear the query")
	}
	typeKeys(m, "KIWI api ~/clients")
	if got := strings.Join(optionLabels(m), "|"); got != "/home/dev/clients/kiwi/api" {
		t.Fatalf("all terms must match name or path, got %s", got)
	}
	m.Update(key("enter"))
	if m.project != "/home/dev/clients/kiwi/api" || m.overlay != overlayNone {
		t.Fatalf("enter selected %q", m.project)
	}
	send(m, "p")
	if m.selQuery != "" {
		t.Fatal("reopening must start with an empty query")
	}
	m.Update(tea.PasteMsg{Content: "all proj\n"})
	if got := strings.Join(optionLabels(m), "|"); got != "All projects" {
		t.Fatalf("pasted label query = %s", got)
	}
	m.Update(key("esc"))
	m.Update(key("esc"))
	if m.overlay != overlayNone || m.project != "/home/dev/clients/kiwi/api" {
		t.Fatal("Esc with an empty query must close and keep the scope")
	}
}

func TestOtherSelectorsKeepJK(t *testing.T) {
	for _, open := range []string{"w", "h"} {
		m := testModel(t)
		send(m, open)
		before := m.selCursor
		send(m, "j")
		if m.selCursor != before+1 {
			t.Fatalf("%s: j must move", open)
		}
		send(m, "k")
		if m.selCursor != before {
			t.Fatalf("%s: k must move", open)
		}
	}
}

func TestProjectSelectorPagingKeys(t *testing.T) {
	var cwds []string
	for i := range 60 {
		cwds = append(cwds, fmt.Sprintf("/home/dev/repos/p%02d", i))
	}
	m := selectorModel(t, cwds...)
	m.width, m.height = 80, 24
	send(m, "p")
	press := func(code rune) { m.Update(tea.KeyPressMsg{Code: code}) }
	press(tea.KeyEnd)
	if m.selCursor != len(m.selectorOptions())-1 {
		t.Fatalf("End: cursor %d", m.selCursor)
	}
	last := m.selectorOptions()[m.selCursor].name
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, last) {
		t.Fatalf("list did not scroll to %s:\n%s", last, got)
	}
	press(tea.KeyHome)
	if m.selCursor != 0 {
		t.Fatalf("Home: cursor %d", m.selCursor)
	}
	press(tea.KeyPgDown)
	page := m.selCursor
	if page < 5 || page > 22 {
		t.Fatalf("PgDown moved %d rows", page)
	}
	press(tea.KeyPgDown)
	press(tea.KeyPgUp)
	if m.selCursor != page {
		t.Fatalf("PgUp: cursor %d, want %d", m.selCursor, page)
	}
	press(tea.KeyUp)
	press(tea.KeyPgUp)
	if m.selCursor != 0 {
		t.Fatalf("PgUp must stop at the top, got %d", m.selCursor)
	}
}

func TestProjectSelectorRowsStayDistinguishable(t *testing.T) {
	long := "/home/dev/" + strings.Repeat("shared-prefix-directory/", 3)
	suffix := strings.Repeat("/shared-suffix-directory", 3) + "/api"
	m := selectorModel(t,
		long+"client-alpha"+suffix,
		long+"client-bravo"+suffix,
		"/home/dev/a/api", "/home/dev/b/api",
		"/home/dev/"+strings.Repeat("unbroken", 30)+"/web",
		"/home/dev/with\nnewline\x1b[31m/web",
	)
	for _, width := range []int{80, 120, 40} {
		m.width, m.height = width, 24
		send(m, "p")
		for range m.selectorOptions() {
			view := m.View().Content
			if strings.Contains(view, "\x1b[31m") {
				t.Fatal("path injected terminal style")
			}
			lines := strings.Split(ansi.Strip(view), "\n")
			if len(lines) != 24 {
				t.Fatalf("%d: %d lines", width, len(lines))
			}
			seen := map[string]bool{}
			rows := 0
			for _, line := range lines {
				if !strings.Contains(line, "1 session") {
					continue
				}
				rows++
				text := strings.Trim(line, " │▌>")
				if seen[text] && width >= 80 {
					t.Fatalf("%d: identical rows %q:\n%s", width, text, ansi.Strip(view))
				}
				seen[text] = true
			}
			if rows < 6 {
				t.Fatalf("%d: rows wrapped or vanished:\n%s", width, ansi.Strip(view))
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		}
		if width >= 80 {
			view := ansi.Strip(m.View().Content)
			for _, want := range []string{"client-alpha", "client-bravo", "~/a/api", "~/b/api"} {
				if !strings.Contains(view, want) {
					t.Errorf("%d: missing %q:\n%s", width, want, view)
				}
			}
		}
		m.Update(key("esc"))
	}
}

func TestProjectSelectorCountsIgnoreTheTimeWindow(t *testing.T) {
	m := testModel(t)
	send(m, "p")
	for _, o := range m.selectorOptions() {
		// infra holds one session older than the seven-day window.
		if o.label == "/home/dev/repos/infra" && o.count != 4 {
			t.Fatalf("infra count = %d, want 4", o.count)
		}
		if o.label == "All projects" && o.count != len(m.sessions) {
			t.Fatalf("all count = %d", o.count)
		}
	}
}

// Repositories are found in the background. Finding one gives a row
// another value and can move it, and the cursor must stay on it.
func TestProjectSelectorKeepsTheRowWhenItsRepositoryIsFound(t *testing.T) {
	f := newRepoFixture(t)
	m := launchedAt(f.plain, "/fictional/home", sessionsAt(f.app, f.sub, f.wt, f.clone))
	send(m, "p")
	row := func() string { return m.selectorOptions()[m.selCursor].label }
	for row() != f.clone {
		m.Update(key("down"))
	}
	before := m.selCursor
	resolve(m)
	if options := m.selectorOptions(); options[before].label == f.clone {
		t.Fatalf("the row did not move: %q", optionLabels(m))
	}
	if got := row(); got != f.clone {
		t.Errorf("the cursor moved to %q, want %q", got, f.clone)
	}
}
