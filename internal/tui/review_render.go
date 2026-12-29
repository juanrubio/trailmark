package tui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/juanrubio/trailmark/internal/review"
	"github.com/juanrubio/trailmark/internal/scan"
)

const reviewDate = "2 Jan 2006"

// missingLogs says what a scan could not give to a review.
func missingLogs(stats scan.Stats) []string {
	var out []string
	if n := len(stats.FailedRoots); n > 0 {
		out = append(out, countOf(n, "folder or file", "folders or files")+" could not be read")
	}
	if n := stats.Deferred; n > 0 {
		out = append(out, countOf(n, "older log is", "older logs are")+" outside your indexing period")
	}
	return out
}

// reviewLines is the text of the sheet above its actions, and where its
// command ends.
func (m *appModel) reviewLines(w int, command []string) (lines []string, commandEnd int) {
	r, plan := m.review, m.review.ready.plan
	lines = []string{m.styles().heading.Render(m.sheet.Title), ""}
	add := func(text string) {
		if text != "" {
			lines = append(lines, wrap(oneLine(text), w)...)
		}
	}
	switch {
	case r.reading:
		add("Reading the logs…")
		return lines, 0
	case r.ready.reason != "":
		add(r.ready.reason)
		return lines, 0
	}
	add("Project: " + plan.Project.Name)
	if last := plan.Last; last != nil {
		add("Last review: " + last.Date.Local().Format(reviewDate) + ", " + counted(last.Findings, "finding"))
	}
	add(r.amount())
	if plan.Later > 0 {
		add("Left for the next review: " + counted(plan.Later, "session"))
	}
	if plan.Changed > 0 {
		add("Read again, because the start changed: " + counted(plan.Changed, "session"))
	}
	if plan.Gone > 0 {
		add("Not included: " + countOf(plan.Gone, "session of a folder in this project that no longer exists", "sessions of folders in this project that no longer exist"))
	}
	if missing := r.missing(); len(missing) > 0 {
		add("May be missing: " + strings.Join(missing, ", "))
	}
	add(unfinished(plan.Open))
	for _, problem := range r.ready.problems {
		for _, line := range wrap(oneLine(problem), w) {
			lines = append(lines, m.styles().gold.Render(line))
		}
	}
	if !m.sheet.Available {
		return append(lines, m.lastFindings(w)...), 0
	}
	lines = append(lines, "")
	lines = append(lines, m.reviewAgents(w)...)
	if agent := m.sheet.Provider; len(m.agentOptions()[agent]) > 0 {
		add("Your agent_options for " + providerLabel(agent) + " are not used here.")
	}
	lines = append(lines, "", m.styles().heading.Render("Command"))
	lines = append(lines, command...)
	commandEnd = len(lines)
	lines = append(lines, "", m.styles().heading.Render("What happens"))
	add(r.whatHappens(providerLabel(m.sheet.Provider)))
	return append(lines, m.lastFindings(w)...), commandEnd
}

// amount says how much there is to read, and of which harnesses.
func (r *reviewSheet) amount() string {
	plan := r.ready.plan
	switch {
	case len(plan.Parts) == 0 && plan.Last != nil && !r.all:
		return "Nothing new since then."
	case len(plan.Parts) == 0:
		return "This project has no sessions to review."
	}
	var labels []string
	counts := map[string]int{}
	for _, provider := range review.Agents() {
		labels = append(labels, provider.Label())
	}
	for _, part := range plan.Parts {
		counts[part.Session.Provider.Label()]++
	}
	var of []string
	for _, label := range labels {
		if counts[label] > 0 {
			of = append(of, label+" "+thousands(counts[label]))
		}
	}
	name := "New: "
	if r.all {
		name = "All: "
	}
	return name + counted(len(plan.Parts), "session") + ", about " + thousands(rounded(plan.Tokens)) + " tokens (" + strings.Join(of, " · ") + ")"
}

func (r *reviewSheet) missing() []string {
	partial := 0
	for _, part := range r.ready.plan.Parts {
		if part.Session.Partial {
			partial++
		}
	}
	missing := missingLogs(r.stats)
	if partial == 0 {
		return missing
	}
	read := countOf(partial, "log was", "logs were") + " read only in part"
	if len(r.stats.FailedRoots) > 0 {
		return append([]string{missing[0], read}, missing[1:]...)
	}
	return append([]string{read}, missing...)
}

func unfinished(open []review.Open) string {
	if len(open) == 0 {
		return ""
	}
	last := open[len(open)-1]
	name := last.Agent.Label() + ", " + last.Created.Local().Format(reviewDate)
	if len(open) == 1 {
		return "Not finished: " + name + ". Resume its conversation from the list to go on with it."
	}
	return "Not finished: " + thousands(len(open)) + " reviews, the last one " + name + ". Resume a conversation from the list to go on with it."
}

// reviewAgents is the line that names the agent, and the ones Tab leads to.
func (m *appModel) reviewAgents(w int) []string {
	r := m.review
	lines := wrap("Agent: "+providerLabel(m.sheet.Provider), w)
	n := len(r.ready.agents)
	if n < 2 {
		return lines
	}
	var others []string
	for i := 1; i < n; i++ {
		others = append(others, providerLabel(r.ready.agents[(r.agent+i)%n].provider))
	}
	// Beside the agent if there is space.
	hint := m.hintLines(w, "Tab", strings.Join(others, " · "))[0]
	if beside := lines[0] + "   " + hint; len(lines) == 1 && lipgloss.Width(beside) <= w {
		return []string{beside}
	}
	return append(lines, truncate(hint, w))
}

func (r *reviewSheet) whatHappens(agent string) string {
	what := "the new sessions of all harnesses"
	if r.all {
		what = "all sessions of all harnesses again"
	}
	text := "Your agent reads " + what + " with their outputs"
	if n := r.ready.plan.Earlier; n > 0 {
		text += ", and " + countOf(n, "earlier finding", "earlier findings")
	}
	return text + ". It checks what it finds against this project, and shows at most 12 findings. What it reads goes to the provider of " + agent + "."
}

func (m *appModel) lastFindings(w int) []string {
	last := m.review.ready.plan.Last
	if last == nil {
		return nil
	}
	return append([]string{""}, wrap("The last findings are in "+oneLine(last.File), w)...)
}

// countOf is a number with its noun, as in "1,200 sessions".
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return thousands(n) + " " + many
}

func thousands(n int) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

// rounded keeps two digits, as an estimate deserves no more.
func rounded(n int) int {
	unit := 1
	for n/unit >= 100 {
		unit *= 10
	}
	return (n + unit/2) / unit * unit
}
