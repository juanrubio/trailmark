package tui

import (
	"context"
	"errors"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/review"
	"github.com/juanrubio/trailmark/internal/scan"
	"github.com/juanrubio/trailmark/skills"
)

// reviewer prepares reviews of past sessions. Its methods run in
// commands, off the update path.
type reviewer interface {
	// scan reads the settings and the logs again.
	scan(ctx context.Context) reviewScan
	// prepare finishes the reviews of a project that are ready for it,
	// and counts what is new. dir is the folder of one of its sessions.
	prepare(ctx context.Context, dir string, all bool) reviewReady
	// write makes the folder that an agent reads, once: a command can be
	// copied and then opened. It returns review.ErrChanged if the review
	// in that folder has ended since.
	write(ctx context.Context, plan *review.Plan, start review.Start) error
	// finish saves the reviews that are ready in the projects of agents
	// that have ended.
	finish(ctx context.Context, ended []endedAgent) []reviewSaved
}

type reviewScan struct {
	sessions []index.SessionRow
	stats    scan.Stats
	err      error
}

// reviewReady is what the sheet offers.
type reviewReady struct {
	reason   string // why it offers no review
	plan     *review.Plan
	agents   []reviewAgent
	problems []string // that do not stop a review
}

// reviewAgent is a harness that was found, and the folder it would read.
type reviewAgent struct {
	provider model.Provider
	folder   string
}

// endedAgent is an agent that Trailmark opened and that has ended.
type endedAgent struct {
	dir    string
	review string // the folder of the review it was opened for, or ""
}

// reviewSaved is what became of one review.
type reviewSaved struct {
	project  string
	findings int
	open     bool // its agent ended without finishing it
	err      error
}

type reviewReadyMsg struct {
	seq   int
	scan  scanDoneMsg
	stats scan.Stats
	ready reviewReady
}

// reviewSheet is what a sheet knows about the review it would start.
type reviewSheet struct {
	seq     int // of the count whose result is awaited
	stop    context.CancelFunc
	dir     string         // of the selected session
	prefer  model.Provider // the harness to offer first, if it is there
	chosen  bool           // the user chose it
	all     bool           // also what was read before
	reading bool
	stats   scan.Stats
	ready   reviewReady
	agent   int    // in ready.agents
	notice  string // why it was counted again
}

// openReview shows the sheet that reviews the project of the selected
// session, and starts to find out what is new in it.
func (m *appModel) openReview() tea.Cmd {
	c, ok := m.selected()
	if !ok {
		return nil
	}
	if m.deps.reviews == nil {
		m.notice = "Reviews are not available: Trailmark could not find a folder for them."
		return nil
	}
	m.overlay = overlaySheet
	m.review = &reviewSheet{dir: c.row.CWD, prefer: c.row.Provider, stop: func() {}}
	if m.clearing {
		m.showReview(nil)
		m.review.ready.reason = "The cache is being cleared. Try again when that has ended."
		return nil
	}
	return m.countForReview()
}

// showReview puts a command on the sheet, or none.
func (m *appModel) showReview(p *continuation.Prepared) {
	if p == nil {
		p = &continuation.Prepared{Action: continuation.Review}
	}
	p.Title = "Review past sessions"
	m.sheet, m.sheetState = p, ""
	m.opening = sheetOpening{seq: m.opening.seq + 1}
}

// countForReview reads the logs again and counts what is new. The scan
// is one like any other: it goes on when the sheet is closed, and its
// result is for the list too.
func (m *appModel) countForReview() tea.Cmd {
	r := m.review
	m.showReview(nil)
	m.sheetScroll = 0
	m.reviewSeq++
	r.seq, r.reading, r.ready = m.reviewSeq, true, reviewReady{}
	ctx, stop := context.WithCancel(m.ctx)
	r.stop = stop
	m.scansRunning++
	m.scanSeq++
	msg := reviewReadyMsg{seq: r.seq, scan: scanDoneMsg{id: m.scanSeq}}
	all, dir, reviews, background := r.all, r.dir, m.deps.reviews, m.ctx
	return func() tea.Msg {
		done := reviews.scan(background)
		msg.stats, msg.scan.sessions, msg.scan.failedRoots, msg.scan.err = done.stats, done.sessions, done.stats.FailedRoots, done.err
		if done.err == nil && ctx.Err() == nil {
			msg.ready = reviews.prepare(ctx, dir, all)
		}
		return msg
	}
}

func (m *appModel) onReviewReady(msg reviewReadyMsg) tea.Cmd {
	m.onScanDone(msg.scan)
	resolve := m.resolvePathsCmd(m.sessions, msg.scan.sessions)
	r := m.review
	if r == nil || r.seq != msg.seq {
		return resolve
	}
	r.stop()
	r.reading, r.ready, r.stats = false, msg.ready, msg.stats
	switch {
	case msg.scan.err != nil:
		r.ready.reason = "No review can be started: " + sentence(msg.scan.err)
	case r.ready.reason == "" && r.new():
		if last := r.ready.plan.Last; last != nil && !r.chosen && r.has(last.Agent) {
			r.prefer = last.Agent
		}
		r.agent = max(0, r.find(r.prefer))
		return tea.Batch(resolve, m.showReviewAgent())
	}
	return resolve
}

// new reports whether there is something to read.
func (r *reviewSheet) new() bool { return r.ready.plan != nil && len(r.ready.plan.Parts) > 0 }

func (r *reviewSheet) find(p model.Provider) int {
	return slices.IndexFunc(r.ready.agents, func(a reviewAgent) bool { return a.provider == p })
}

func (r *reviewSheet) has(p model.Provider) bool { return r.find(p) >= 0 }

// showReviewAgent puts the command for the chosen agent on the sheet.
func (m *appModel) showReviewAgent() tea.Cmd {
	r := m.review
	agent, plan := r.ready.agents[r.agent], r.ready.plan
	args, err := review.Command(agent.provider, agent.folder)
	if err != nil {
		r.ready.reason = err.Error() + "."
		m.showReview(nil)
		return nil
	}
	ctx, reviews := m.ctx, m.deps.reviews
	start := review.Start{Agent: agent.provider, Skill: skills.Review(), Now: m.now(), Folder: agent.folder, Missing: missingLogs(r.stats)}
	p := continuation.Prepared{
		Action: continuation.Review, Provider: agent.provider, TargetDir: plan.Project.Dir, Available: true,
		Args: args, Command: continuation.CommandLine(plan.Project.Dir, nil, args),
	}
	m.showReview(&p)
	w, h := m.terminalSize()
	m.opening.request = openRequest{prepared: p, width: w, height: h, before: func() error { return reviews.write(ctx, plan, start) }}
	if m.deps.opener == nil {
		return nil
	}
	return m.checkOpening()
}

// changeReviewAgent is what Tab does, but not while the command of an
// agent is opened or copied.
func (m *appModel) changeReviewAgent(step int) tea.Cmd {
	r := m.review
	if m.sheet == nil || !m.sheet.Available || m.opening.phase == openStarting || m.copying || len(r.ready.agents) < 2 {
		return nil
	}
	n := len(r.ready.agents)
	r.agent = (r.agent + step + n) % n
	r.prefer, r.chosen, r.notice = r.ready.agents[r.agent].provider, true, ""
	return m.showReviewAgent()
}

// readAllAgain is offered when nothing is new.
func (m *appModel) readAllAgain() tea.Cmd {
	r := m.review
	if !r.offersAll() {
		return nil
	}
	r.all = true
	return m.countForReview()
}

func (r *reviewSheet) offersAll() bool {
	plan := r.ready.plan
	return plan != nil && !r.new() && !r.all && plan.Last != nil
}

// sheetFailed says why a command was not opened or copied. If sessions
// to review have changed since they were counted, it counts them again.
func (m *appModel) sheetFailed(err error, what string) tea.Cmd {
	if m.review != nil && errors.Is(err, review.ErrChanged) {
		m.review.notice = "The sessions changed, so they were counted again."
		return m.countForReview()
	}
	m.opening.notice = what + ": " + err.Error()
	return nil
}

// finishReviews saves the reviews in the projects of some agents once a
// scan has ended, as the scan reads what the agents said last.
func (m *appModel) finishReviews(scan tea.Cmd, ended []endedAgent) tea.Cmd {
	reviews, ctx := m.deps.reviews, m.ctx
	if scan == nil || reviews == nil || len(ended) == 0 {
		return scan
	}
	return func() tea.Msg {
		msg := scan()
		if done, ok := msg.(scanDoneMsg); ok && done.err == nil {
			done.saved = reviews.finish(ctx, ended)
			return done
		}
		return msg
	}
}

// sayReviews says what became of reviews whose agents have ended.
func (m *appModel) sayReviews(saved []reviewSaved) {
	for _, s := range saved {
		switch name := "The review of " + oneLine(s.project); {
		case s.err != nil:
			m.notice = name + " could not be saved: " + oneLine(sentence(s.err)) + " Press b to try again."
		case !s.open:
			m.notice = name + " is saved, with " + counted(s.findings, "finding") + ". Press b to see where."
		case m.returning.failed == "" || m.notice != m.returning.failed: // or it never ran
			m.notice = name + " is not finished. Resume its conversation to go on."
		}
	}
}
