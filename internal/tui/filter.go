package tui

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/project"
)

// card is one selectable row in the display list.
type card struct {
	row        index.SessionRow
	child      bool // shown as an expanded or orphaned child entry
	childCount int
	expanded   bool
}

// visibleSessions applies time, harness, project, and text filters
// by intersection. Order stays newest-activity first. The result is
// cached and must not be modified.
func (m *appModel) visibleSessions() []index.SessionRow { return m.list().visible }

func (m *appModel) filterSessions() []index.SessionRow {
	var out []index.SessionRow
	for _, s := range m.sessions {
		if !m.inWindow(s) {
			continue
		}
		if m.harness != "" && s.Provider != m.harness {
			continue
		}
		if !m.inProject(s) {
			continue
		}
		if m.filterText != "" && !matchesText(s, m.filterText) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func (m *appModel) inWindow(s index.SessionRow) bool {
	if m.windowDays == 0 {
		return true
	}
	if s.LastActivity == nil {
		return false // unknown dates live under All time only
	}
	now := m.now()
	cutoff := calendarDay(now).AddDate(0, 0, -(m.windowDays - 1))
	return !s.LastActivity.Before(cutoff)
}

func (m *appModel) inProject(s index.SessionRow) bool {
	return m.inScope(m.project, s.CWD)
}

// inScope reports whether a recorded directory belongs to a project
// scope. Sessions and Memories both filter through it.
func (m *appModel) inScope(scope, cwd string) bool {
	switch scope {
	case "":
		return true
	case "current":
		return m.inCurrentDir(cwd)
	}
	if key, ok := strings.CutPrefix(scope, repoScope); ok {
		return m.inRepo(cwd, key, m.repos[key])
	}
	if dir, ok := strings.CutPrefix(scope, dirScope); ok {
		return m.underDir(cwd, dir)
	}
	return cwd == scope
}

func (m *appModel) inCurrentProject(s index.SessionRow) bool {
	return m.inCurrentDir(s.CWD)
}

// inCurrentDir covers the launch repository's checkouts and
// worktrees, or outside a repository the launch directory's contents.
func (m *appModel) inCurrentDir(cwd string) bool {
	root := m.currentProjectRoot()
	if m.launch.Repo != "" {
		return m.inRepo(cwd, m.launch.Repo, root)
	}
	if m.paths[cwd].Missing {
		return cwd == root
	}
	return m.underDir(cwd, root)
}

// currentProjectRoot resolves the launch directory to its Git
// worktree root when inside one, else the launch directory itself.
// newModel calls it first, so later calls touch no files.
func (m *appModel) currentProjectRoot() string {
	if m.projectRootSet {
		return m.projectRoot
	}
	m.projectRootSet = true
	m.projectRoot = m.launchDir
	if m.launchDir != "" {
		m.launch = project.Resolve(m.launchDir, m.realHome)
		if m.launch.Repo != "" {
			m.projectRoot = m.launch.Top
			m.indexRepositories()
		}
	}
	return m.projectRoot
}

// withinDir reports whether dir is root or lies inside it. Parent
// directories of root do not match.
func withinDir(dir, root string) bool {
	if dir == "" || root == "" {
		return false
	}
	sep := string(filepath.Separator)
	return dir == root || strings.HasPrefix(dir, strings.TrimSuffix(root, sep)+sep)
}

func matchesText(s index.SessionRow, q string) bool {
	hay := strings.ToLower(s.Purpose + "\n" + s.Title + "\n" + s.CWD + "\n" + providerLabel(s.Provider) + "\n" + string(s.Provider))
	return strings.Contains(hay, strings.ToLower(q))
}

// cards flattens visible sessions into selectable entries with
// explicit children collapsed beneath their parent when the parent
// is also visible. An orphaned child stays a labeled top-level card.
// The result is cached and must not be modified.
func (m *appModel) cards() []card { return m.list().cards }

func (m *appModel) buildCards(visible []index.SessionRow) []card {
	identity := func(s index.SessionRow) string {
		return string(s.Provider) + "|" + s.Store + "|" + s.ID
	}
	byIdentity := map[string]index.SessionRow{}
	for _, s := range visible {
		if s.ID != "" {
			byIdentity[identity(s)] = s
		}
	}
	// A session attaches only to a top-level parent. Grandchildren
	// and cycle members stay visible as labeled orphan entries
	// rather than vanishing.
	attached := func(s index.SessionRow) (index.SessionRow, bool) {
		if s.ParentID == "" {
			return index.SessionRow{}, false
		}
		parent, ok := byIdentity[string(s.Provider)+"|"+s.Store+"|"+s.ParentID]
		if !ok || parent.ParentID != "" {
			return index.SessionRow{}, false
		}
		return parent, true
	}
	childOf := map[string][]index.SessionRow{}
	var top []index.SessionRow
	for _, s := range visible {
		if parent, ok := attached(s); ok {
			childOf[parent.SourcePath] = append(childOf[parent.SourcePath], s)
			continue
		}
		top = append(top, s)
	}
	var out []card
	for _, s := range top {
		children := childOf[s.SourcePath]
		c := card{row: s, childCount: len(children), expanded: m.expanded[s.SourcePath]}
		if (s.ParentID != "" && s.ID != "") || s.Sidechain {
			if _, isAttached := attached(s); !isAttached {
				c.child = true // orphan child or sidechain: labeled entry
			}
		}
		out = append(out, c)
		if c.expanded {
			for _, ch := range children {
				out = append(out, card{row: ch, child: true})
			}
		}
	}
	return out
}

// orphanChild reports whether a card is a child whose parent is not
// in the visible set, so it needs its own labeled entry.
func (m *appModel) isOrphanChild(s index.SessionRow) bool {
	if s.ParentID == "" {
		return false
	}
	for _, v := range m.visibleSessions() {
		if v.Provider == s.Provider && v.Store == s.Store && v.ID == s.ParentID && v.ParentID == "" {
			return false
		}
	}
	return true
}

func (m *appModel) selected() (card, bool) {
	cards := m.cards()
	if m.sel < 0 || m.sel >= len(cards) {
		return card{}, false
	}
	return cards[m.sel], true
}

func (m *appModel) clampSelection() {
	n := len(m.cards())
	if n == 0 {
		m.sel = 0
		return
	}
	if m.sel >= n {
		m.sel = n - 1
	}
	if m.sel < 0 {
		m.sel = 0
	}
}

// currentProjectAvailable reports whether the launch directory maps
// to a known session directory or sits inside a Git repository.
func (m *appModel) currentProjectAvailable() bool {
	if m.launchDir == "" {
		return false
	}
	if m.currentProjectRoot() != m.launchDir || m.launch.Repo != "" {
		return true // inside a Git repository
	}
	for _, s := range m.sessions {
		if s.CWD == m.launchDir {
			return true
		}
	}
	return false
}

// relativeTime renders quiet recency for card lines.
func relativeTime(t *time.Time, now time.Time) string {
	if t == nil {
		return "date unknown"
	}
	d := now.Sub(*t)
	switch {
	case isFuture(*t, now):
		return t.Format(dateLayout(*t, now, "02 Jan") + " 15:04")
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return itoa(int(d.Minutes())) + "m ago"
	case d < 24*time.Hour && t.Day() == now.Day():
		return itoa(int(d.Hours())) + "h ago"
	case calendarDay(*t).Before(calendarDay(now).AddDate(0, 0, -6)):
		// A week or more back a weekday no longer identifies the day.
		return t.Format(dateLayout(*t, now, "02 Jan"))
	default:
		return t.Format("Mon 15:04")
	}
}

// clockSkew is how far ahead a time may be and still read as now.
const clockSkew = 5 * time.Minute

// isFuture is a time too far ahead to be another machine's small
// clock difference.
func isFuture(t, now time.Time) bool { return t.Sub(now) > clockSkew }

// dateLayout adds the year to base for dates outside the current year.
func dateLayout(t, now time.Time, base string) string {
	if t.Year() != now.Year() {
		return base + " 2006"
	}
	return base
}

func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// dayHeading labels a session's last-active day.
func dayHeading(t *time.Time, now time.Time) string {
	if t == nil {
		return "Unknown date"
	}
	day := calendarDay(*t)
	today := calendarDay(now)
	if t.After(now) && !isFuture(*t, now) {
		day = today
	}
	switch {
	case isFuture(*t, now):
		return t.Format(dateLayout(*t, now, "Mon 02 Jan"))
	case day.Equal(today):
		return "Today"
	case day.Equal(today.AddDate(0, 0, -1)):
		return "Yesterday"
	default:
		return t.Format(dateLayout(*t, now, "Mon 02 Jan"))
	}
}

// applyLaunchProjectDefault scopes a fresh launch to the project
// containing the launch directory when that project has recorded
// sessions. Without any, the launch keeps All projects so the
// recent-work overview is not empty for scope alone.
func (m *appModel) applyLaunchProjectDefault() {
	if m.manualProject || m.project != "" || !m.currentProjectAvailable() {
		return
	}
	for _, row := range m.sessions {
		if m.inCurrentProject(row) {
			m.project, m.autoProject = "current", "current"
			return
		}
	}
}

// chooseAutomaticWindow widens the default scope only when its project and
// harness have no recent work. Text filtering never drives this decision.
func (m *appModel) chooseAutomaticWindow() {
	if m.manualWindow {
		return
	}
	for _, days := range []int{7, 30, 0} {
		m.windowDays = days
		for _, row := range m.sessions {
			if (m.harness == "" || row.Provider == m.harness) && m.inProject(row) && m.inWindow(row) {
				return
			}
		}
	}
	// There is no data at any age in this scope; retain the default label.
	m.windowDays = 7
}
