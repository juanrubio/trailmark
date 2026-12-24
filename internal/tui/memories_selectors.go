package tui

import (
	"strings"
	"time"

	"github.com/juanrubio/trailmark/internal/memory"
	"github.com/juanrubio/trailmark/internal/model"
)

// memUnknown is the project choice for entries without a recorded
// directory. Recorded directories are absolute paths, so none equals it.
const memUnknown = "unknown"

// memProjects groups the directories recorded by memories the way the
// session list groups its own.
func (m *appModel) memProjects() []projectGroup {
	return m.groupProjects(func(yield func(string, time.Time) bool) {
		if m.mem.catalog == nil {
			return
		}
		for _, e := range m.mem.catalog.Entries {
			if e.ProjectCWD != "" && !yield(e.ProjectCWD, e.ModTime) {
				return
			}
		}
	})
}

// projectScope is the chosen project as the selector's rows name it:
// an appModel.project value, or memUnknown.
func (st *memoriesState) projectScope() string {
	if st.scope != "" {
		return st.scope
	}
	return st.project
}

// memProjectOptions lists the project selector's rows in Memories. As
// in Sessions, the counts leave out every other filter.
func (m *appModel) memProjectOptions() []selectorOption {
	st := m.mem
	current := st.projectScope()
	terms := strings.Fields(strings.ToLower(m.selQuery))
	option := func(value, label, path string, count int) selectorOption {
		o := selectorOption{label: label, name: label, path: path, count: count, value: value, apply: func(m *appModel) {
			m.chooseMemProject(value)
		}}
		if value == current {
			o.note = "current"
		}
		return o
	}
	groups := m.memProjects()
	total, unknown := 0, 0
	if st.catalog != nil {
		total = len(st.catalog.Entries)
		for _, e := range st.catalog.Entries {
			if e.ProjectCWD == "" {
				unknown++
			}
		}
	}
	first := []selectorOption{option("", "All projects", "", total)}
	if m.currentProjectAvailable() {
		first = append(first, option("current", "Current project", "", m.memScopeCount("current")))
	}
	// A scope carried from Sessions may have no memories, and so no row.
	if row := m.listedScope(groups, current); row != "" {
		current = row
	} else if current != "" && current != "current" && current != memUnknown {
		path := m.scopePath(current)
		carried := option(current, m.scopeLabel(current), oneLine(shortenHome(path, m.home)), m.memScopeCount(current))
		carried.label = path
		first = append(first, carried)
	}
	var out []selectorOption
	for _, o := range first {
		if matchesTerms(terms, o.name, o.path, o.label) {
			out = append(out, o)
		}
	}
	out = append(out, m.groupOptions(groups, terms, current, (*appModel).chooseMemProject)...)
	if last := option(memUnknown, "Unknown/global", "", unknown); matchesTerms(terms, last.name) {
		out = append(out, last)
	}
	return out
}

// listedScope is the row standing for a scope: its own, or the project's
// when that lists the same memories. It is "" when there is none.
func (m *appModel) listedScope(groups []projectGroup, scope string) string {
	if hasRow(groups, scope) {
		return scope
	}
	if m.mem.catalog == nil || !strings.HasPrefix(scope, dirScope) {
		return ""
	}
	project, count := "", 0
	for _, e := range m.mem.catalog.Entries {
		if e.ProjectCWD == "" || !m.inScope(scope, e.ProjectCWD) {
			continue
		}
		key := m.projectKey(e.ProjectCWD)
		if count++; count > 1 && key != project {
			return ""
		}
		project = key
	}
	for _, g := range groups {
		if g.value == project && g.count == count {
			return project
		}
	}
	return ""
}

func hasRow(groups []projectGroup, scope string) bool {
	for _, g := range groups {
		if g.value == scope {
			return true
		}
		for _, c := range g.children {
			if c.value == scope {
				return true
			}
		}
	}
	return false
}

// memScopeCount counts the memories recorded in a project scope.
func (m *appModel) memScopeCount(scope string) int {
	n := 0
	if m.mem.catalog != nil {
		for _, e := range m.mem.catalog.Entries {
			if e.ProjectCWD != "" && m.inScope(scope, e.ProjectCWD) {
				n++
			}
		}
	}
	return n
}

func (m *appModel) chooseMemProject(scope string) {
	root := ""
	if scope == "current" {
		root = m.currentProjectRoot()
	}
	m.setMemProject(scope, root)
	m.mem.afterScopeChange()
}

// setMemProject scopes Memories to a project scope of Sessions, to all
// projects with "", or to memUnknown. root is Current project's root.
func (m *appModel) setMemProject(scope, root string) {
	st := m.mem
	st.project, st.scope, st.match, st.label = "", "", nil, nil
	switch scope {
	case "":
		return
	case memUnknown:
		st.project = memUnknown
		return
	case "current":
		st.project = root
	default:
		st.project = m.scopePath(scope)
	}
	st.scope = scope
	st.match = func(cwd string) bool { return cwd != "" && m.inScope(scope, cwd) }
	st.label = func() string { return m.scopeLabel(scope) }
}

// memHarnessOptions lists the harnesses that have a memory store. As in
// Sessions, the counts follow the rest of the scope.
func (m *appModel) memHarnessOptions() []selectorOption {
	st := m.mem
	var out []selectorOption
	for _, p := range []model.Provider{"", model.ProviderClaudeCode, model.ProviderCodex} {
		label := "All harnesses"
		if p != "" {
			label = providerLabel(p)
			if st.catalog != nil {
				f := st.filter()
				f.Provider, f.Text = p, ""
				label += " (" + itoa(len(memory.FilterEntries(st.catalog, f))) + ")"
			}
		}
		o := selectorOption{label: label, apply: func(m *appModel) {
			m.mem.harness = p
			m.mem.afterScopeChange()
		}}
		if st.harness == p {
			o.note = "current"
		}
		out = append(out, o)
	}
	return out
}

func memoryCount(n int) string {
	if n == 1 {
		return "1 memory"
	}
	return itoa(n) + " memories"
}
