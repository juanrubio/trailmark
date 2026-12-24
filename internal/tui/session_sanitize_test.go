package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/termtext"
)

// attack puts an OSC 52, a title sequence, CSI 2J, a C1 control, a
// bidirectional override, a tab, and a newline after a field's marker.
func attack(marker string) string {
	return marker + "\x1b]52;c;eA==\x07\x1b]0;t\x1b\\\x1b[2J\u009b\u202e\tq\nz"
}

var styleSequence = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// hostileModel carries the attack in every log-derived and path-derived
// field a session view can show.
func hostileModel(t *testing.T, width, height int) *appModel {
	t.Helper()
	m := testModel(t)
	m.width, m.height, m.noColor = width, height, false
	row := index.SessionRow{
		SourcePath: "/fictional/a", ID: "a", Provider: model.Provider(attack("PV")), Purpose: attack("PU"),
		PurposeOrigin: model.OriginNativeTitle, CWD: "/fictional/" + attack("CW"), LastActivity: at(15, 10),
		ParentID: attack("PA"), ForkedFrom: attack("FK"),
	}
	m.sessions = []index.SessionRow{row}
	m.detailFor = ""
	m.deps.overview = func(context.Context, string) (*index.Overview, error) {
		return &index.Overview{
			InitialRequest: attack("IR"), LatestUser: attack("LU"), LatestAssistant: attack("LA"),
			Metadata: model.SessionMetadata{
				Models: []string{attack("MO")}, ReasoningEfforts: []string{attack("EF")},
				Git:    model.GitMetadata{Branch: attack("GB"), Commit: attack("GC"), Repository: attack("GR")},
				Tokens: model.TokenUsage{Scope: attack("TS")},
				Work:   model.WorkSummary{LatestCommand: attack("LC"), LatestCommandStatus: attack("LS"), ChangedFiles: []string{attack("CF")}},
			},
		}, nil
	}
	m.clampSelection()
	m.refreshDetail()
	return m
}

type hostileView struct {
	name    string
	markers string
	set     func(m *appModel)
}

var hostileViews = []hostileView{
	{"cards and overview", "PU CW PV", func(m *appModel) {}},
	{"overview fields", "PU CW IR LU LA MO EF GB GC GR TS LC LS CF PA FK", func(m *appModel) {
		m.overviewOpen, m.focus, m.workExpanded = !m.isWide(), focusOverview, true
	}},
	{"header, footer, notices", "CW FR NO", func(m *appModel) {
		m.project = m.sessions[0].CWD
		m.failedRoots = []string{attack("FR")}
		m.notice = attack("NO")
	}},
	{"repository scope", "RP", func(m *appModel) {
		m.project, m.repos = repoScope+"k", map[string]string{"k": "/fictional/" + attack("RP")}
	}},
	{"filter with no result", "FI", func(m *appModel) {
		m.overlay, m.filterText = overlayFilter, attack("FI")
	}},
	{"overview find", "OF", func(m *appModel) {
		m.overviewOpen, m.focus = !m.isWide(), focusOverview
		m.overviewFind.editing, m.overviewFind.draft = true, attack("OF")
	}},
	{"applied overview find", "OQ", func(m *appModel) {
		m.overviewOpen, m.focus = !m.isWide(), focusOverview
		m.overviewFind.query = attack("OQ")
	}},
	{"project selector", "CW", func(m *appModel) {
		m.openSelector(selectorProject)
	}},
	{"project query", "PQ", func(m *appModel) {
		m.openSelector(selectorProject)
		m.selQuery = attack("PQ")
	}},
	{"content search", "PU CW SQ SN", func(m *appModel) {
		m.search = &searchState{ran: true, query: attack("SQ"), groups: []searchGroup{{row: m.sessions[0], hits: []index.SearchHit{{Kind: "message", Snippet: attack("SN")}}, count: 1}}}
	}},
	{"transcript", "PU CW MT TL TQ", func(m *appModel) {
		m.transcript = &transcriptState{row: m.sessions[0], searching: true, query: attack("TQ"), expanded: map[int]bool{}, msgs: []index.TranscriptMessage{
			{Seq: 1, Role: "user", Kind: "message", Text: attack("MT")},
			{Seq: 2, Kind: "tool_output", Text: strings.ReplaceAll(attack("TL"), "\n", " ")},
		}}
	}},
	{"sheet", "SP SD SR CH", func(m *appModel) {
		p := continuation.Prepare(continuation.Request{Action: continuation.Resume, Capability: m.deps.caps[model.ProviderCodex], Provider: model.ProviderCodex, SessionID: "a", CWD: "/fictional/" + attack("SD"), Purpose: attack("SP")})
		p.Reason, p.ConfigHome = attack("SR"), attack("CH")
		m.sheet, m.overlay = &p, overlaySheet
	}},
	{"sheet command", "CM", func(m *appModel) {
		m.sheet, m.overlay = &continuation.Prepared{Title: "Resume session", Available: true, Command: attack("CM"), TargetDir: "/fictional"}, overlaySheet
	}},
	{"sheet copy failed", "CM", func(m *appModel) {
		m.sheet, m.overlay, m.sheetState = &continuation.Prepared{Title: "Resume session", Available: true, Command: attack("CM"), TargetDir: "/fictional"}, overlaySheet, "failed"
	}},
	{"copy preview", "CP", func(m *appModel) {
		m.copyPreview, m.overlay = &copyItem{label: "Copy initial request", text: attack("CP"), available: true}, overlayCopyPreview
	}},
	{"settings", "RT EX IX SC ST", func(m *appModel) {
		m.settings = &settingsState{mode: "list", status: attack("ST"), settings: SettingsStatus{IndexPath: attack("IX"), LastScan: attack("SC")}, items: []settingsItem{
			{kind: "root", label: attack("RT"), root: RootInfo{LastOK: attack("OK")}},
			{kind: "exclusion", label: attack("EX")},
		}}
	}},
	{"settings input", "IN", func(m *appModel) {
		m.settings = &settingsState{mode: "input", inputKind: "root", input: attack("IN")}
	}},
	{"settings confirm", "CQ", func(m *appModel) {
		m.settings = &settingsState{mode: "confirm", confirm: attack("CQ")}
	}},
	{"theme error", "TE", func(m *appModel) {
		m.settings = &settingsState{mode: "theme", status: attack("TE")}
	}},
	{"indexing scope error", "SE", func(m *appModel) {
		m.chooseIndexingScope, m.scopeError = true, attack("SE")
	}},
	{"reference chooser", "RL", func(m *appModel) {
		m.mem = &memoriesState{catalog: &memory.Catalog{}, searchActive: true, matches: []memory.Match{{Entry: memory.Entry{ID: "e", References: []memory.Reference{{Kind: "session", SessionID: attack("RL")}}}}}}
		m.selector, m.overlay = selectorReference, overlaySelector
	}},
}

func TestSessionViewsSanitizeEveryField(t *testing.T) {
	for _, view := range hostileViews {
		for _, size := range [][2]int{{80, 60}, {160, 60}, {80, 24}, {40, 12}} {
			m := hostileModel(t, size[0], size[1])
			view.set(m)
			content := m.View().Content
			plain := styleSequence.ReplaceAllString(content, "")
			if at := strings.IndexFunc(plain, func(r rune) bool {
				return r != '\n' && (unicode.IsControl(r) || termtext.IsBidiControl(r))
			}); at >= 0 {
				t.Errorf("%s %v: control sequence left: %q", view.name, size, plain[max(0, at-30):min(len(plain), at+30)])
				continue
			}
			lines := strings.Split(content, "\n")
			if len(lines) != size[1] {
				t.Errorf("%s %v: %d lines", view.name, size, len(lines))
			}
			for _, line := range lines {
				if lipgloss.Width(line) > size[0] {
					t.Errorf("%s %v: line too wide: %q", view.name, size, ansi.Strip(line))
				}
			}
			// Each field must really be on screen, or it proves nothing.
			if size[0] >= 80 && size[1] == 60 {
				for _, marker := range strings.Fields(view.markers) {
					if !strings.Contains(ansi.Strip(content), marker) {
						t.Errorf("%s %v: field %s not shown:\n%s", view.name, size, marker, ansi.Strip(content))
					}
				}
			}
		}
	}
}

func TestSheetShowsExactlyTheCopiedCommand(t *testing.T) {
	m := testModel(t)
	m.width, m.height, m.noColor = 200, 40, false
	rows := fixtureSessions()[:1]
	rows[0].Purpose = attack("PU")
	m.sessions = rows
	send(m, "r")
	if m.sheet == nil || !m.sheet.Available {
		t.Fatal("no command prepared")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), m.sheet.Command) {
		t.Fatalf("command %q is not shown as is:\n%s", m.sheet.Command, ansi.Strip(m.View().Content))
	}
	send(m, "c")
	if got := m.deps.copier.(*fakeClipboard).text; got != m.sheet.Command {
		t.Fatalf("copied %q, shown %q", got, m.sheet.Command)
	}
}

func TestSnippetSanitizingKeepsMatches(t *testing.T) {
	const on, off = index.MatchStart, index.MatchEnd
	style := testModel(t).styles().match
	for _, tc := range []struct{ snippet, want string }{
		{"a " + on + "word" + off + "\x1b[2J b", "a [word] b"},
		{"a \x1b" + on + "word" + off + " b", "a [word] b"},
		{"\x1b[" + on + "31m" + off + " red", "[31m] red"},
		{"\x1b" + on + "upload" + off + "\tworker\ndone", "[upload] worker done"},
		{"\x1b[31m" + on + "word" + off, "[word]"},
	} {
		if got := ansi.Strip(renderSnippet(tc.snippet, style)); got != tc.want {
			t.Errorf("%q: got %q want %q", tc.snippet, got, tc.want)
		}
	}
}
