package review

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

const (
	reviewTokens = 150_000 // conversation in one review
	fileTokens   = 10_000  // conversation in one file
)

// Options change what a review reads.
type Options struct {
	All    bool // everything again, whatever was read before
	Budget int  // tokens of conversation; 0 is the usual limit
}

// Plan is what a review would read. It holds no text, only which
// messages and their hash, so that Write gives exactly what was counted.
type Plan struct {
	Project   Project
	Parts     []Part // in order of time
	Tokens    int    // an estimate, without the outputs
	Later     int    // sessions with new messages that do not fit
	Changed   int    // sessions read again, as their start changed
	Subagents int    // runs of subagents, which are not read
	Gone      int    // sessions of folders that no longer exist
	All       bool   // everything is read again
	Earlier   int    // earlier findings that the agent gets
	Last      *Last
	Open      []Open // reviews that are not finished
	findings  []Finding
}

// Part is what a review reads of one session.
type Part struct {
	Session  index.SessionRow
	From, To int // the first and last new message, from 1
	At       time.Time
	files    []filePart
	copied   *copied
	same     int // more sessions that have only messages of this one
	number   int // in the review, from 1
}

type filePart struct {
	from, to int
	hash     chain // of the session up to its last message
}

// copied is another part that shows the messages before From.
type copied struct {
	part    int // in order of planning, then the number of the session
	message int
}

// Files is the number of conversation files.
func (p Part) Files() int { return len(p.files) }

// Open is a review that was started and is not finished.
type Open struct {
	Folder  string
	Created time.Time
	Agent   model.Provider
}

// session is a session of the project while a plan is made.
type session struct {
	row    index.SessionRow
	chains []chain // of each message with all before it
	agent  []int   // the numbers of the agent's messages
	typed  string  // the first message that a person typed
}

// Message is the first message of a review. Trailmark knows the
// conversation of a review by it.
func Message(folder string) string {
	return "Do the Trailmark review in " + folder + ". Read SKILL.md there first."
}

// Plan says what is new in the index since the last reviews of a
// project. It writes nothing.
func (s Store) Plan(ctx context.Context, ix *index.Index, p Project, o Options) (*Plan, error) {
	marks, err := s.readMarks(p.Key)
	if err != nil {
		return nil, err
	}
	records, err := s.records(p.Key)
	if err != nil {
		return nil, err
	}
	snapshot, err := ix.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer snapshot.Close()
	plan := &Plan{Project: p, Open: s.open(records), All: o.All}
	if marks.Last != nil {
		last := *marks.Last
		last.File = filepath.Join(s.projectDir(p.Key), filepath.Base(last.File))
		plan.Last = &last
	}
	sessions, err := plan.sessions(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	plan.findings = earlier(records, func(id identity) bool {
		return slices.ContainsFunc(sessions, func(s session) bool { return id.same(s.row) })
	})
	plan.Earlier = len(plan.findings)

	// The conversation of an open review is not read. If the review was
	// abandoned, it is: somebody can have worked on in it.
	unfinished := map[string]bool{}
	for _, open := range plan.Open {
		unfinished[Message(open.Folder)] = true
	}
	sessions = slices.DeleteFunc(sessions, func(s session) bool { return unfinished[s.typed] })
	if o.Budget == 0 {
		o.Budget = reviewTokens
	}
	if err := plan.choose(ctx, snapshot, sessions, marks.valid(o.All), o.Budget); err != nil {
		return nil, err
	}
	plan.number()
	return plan, nil
}

// open returns the unfinished reviews whose folder is there.
func (s Store) open(records map[string]record) []Open {
	var open []Open
	for name, r := range records {
		if _, err := os.Stat(s.folder(name)); err == nil && r.Finished == nil {
			open = append(open, Open{Folder: s.folder(name), Created: r.Created, Agent: r.Agent})
		}
	}
	slices.SortFunc(open, func(a, b Open) int { return a.Created.Compare(b.Created) })
	return open
}

// rows returns the sessions of the project, the newest first.
func (plan *Plan) rows(ctx context.Context, snapshot *index.Snapshot) ([]index.SessionRow, error) {
	all, err := snapshot.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	var rows []index.SessionRow
	type place struct{ in, gone bool }
	places := map[string]place{}
	for _, row := range all {
		at, known := places[row.CWD]
		if !known {
			at.in, at.gone = plan.Project.holds(row.CWD)
			places[row.CWD] = at
		}
		subagent := row.Sidechain || row.ParentID != ""
		switch {
		case at.gone && !subagent:
			plan.Gone++
		case !at.in:
		case subagent:
			plan.Subagents++
		default:
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (plan *Plan) sessions(ctx context.Context, snapshot *index.Snapshot) ([]session, error) {
	rows, err := plan.rows(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	var sessions []session
	for _, row := range rows {
		s := session{row: row}
		var last chain
		err := snapshot.Messages(ctx, row.SourcePath, func(m index.TranscriptMessage) error {
			last = last.next(m)
			s.chains = append(s.chains, last)
			switch who, text, ok := spoken(m); {
			case ok && who == "Agent":
				s.agent = append(s.agent, len(s.chains))
			case ok && s.typed == "":
				s.typed = text
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}
	return sessions, nil
}

// choose takes what is new, the newest sessions first, up to a limit.
func (plan *Plan) choose(ctx context.Context, snapshot *index.Snapshot, sessions []session, marks []mark, budget int) error {
	marked := map[chain][]mark{}
	for _, m := range marks {
		marked[m.Hash] = append(marked[m.Hash], m)
	}
	valid := map[chain]bool{}
	read := make([]int, len(sessions)) // how far each session was read
	// shown is where a conversation up to a message can be read: in an
	// earlier review (-1) or in a part of this one.
	shown := map[chain]int{}
	for i, s := range sessions {
		seen := 0
		for n, c := range s.chains {
			if of := marked[c]; of != nil {
				valid[c], seen = true, n+1
				if slices.ContainsFunc(of, func(m mark) bool { return m.same(s.row) }) {
					read[i] = n + 1
				}
			}
		}
		// The mark of another session only says that a copy was read.
		for _, c := range s.chains[:seen] {
			shown[c] = -1
		}
	}
	full := false
	for i, s := range sessions {
		part := Part{Session: s.row, From: read[i] + 1}
		if n, where := s.copy(read[i], shown); n > read[i] {
			part.From = n + 1
			if where >= 0 {
				part.copied = &copied{part: where, message: n}
			}
		}
		if part.From > len(s.chains) {
			if part.copied != nil {
				plan.Parts[part.copied.part].same++
			}
			continue
		}
		if read[i] == 0 && changed(s.row, marks, valid) {
			plan.Changed++
		}
		if full {
			plan.Later++
			continue
		}
		size, err := part.split(ctx, snapshot, s.chains, budget-plan.Tokens, len(plan.Parts) == 0)
		if err != nil {
			return err
		}
		if part.To < len(s.chains) {
			full = true
			plan.Later++
		}
		if len(part.files) == 0 {
			continue
		}
		plan.Tokens += size
		for _, c := range s.chains[:part.To] {
			if _, ok := shown[c]; !ok {
				shown[c] = len(plan.Parts)
			}
		}
		plan.Parts = append(plan.Parts, part)
	}
	return nil
}

// copy says how much of a session, beyond what was read, can be read in
// another one that starts with the same messages. It ends with an answer
// of the agent: two sessions that only begin with the same request are
// no copies, but a request that was made twice.
func (s session) copy(read int, shown map[chain]int) (messages, where int) {
	same := read
	for same < len(s.chains) {
		if _, ok := shown[s.chains[same]]; !ok {
			break
		}
		same++
	}
	for _, n := range slices.Backward(s.agent) {
		if n <= read {
			break
		}
		if n <= same {
			return n, shown[s.chains[n-1]]
		}
	}
	return read, -1
}

// changed reports whether a session was read, but no longer starts with
// what was read.
func changed(row index.SessionRow, marks []mark, valid map[chain]bool) bool {
	return slices.ContainsFunc(marks, func(m mark) bool { return !valid[m.Hash] && m.same(row) })
}

func (id identity) same(row index.SessionRow) bool {
	return id.Harness == row.Provider && (id.Log == row.SourcePath || id.ID != "" && id.ID == row.ID)
}

// split puts the new messages of a session into files and returns their
// size. If they do not all fit, it takes whole files while the space is
// worth it, and at least one if asked to.
func (part *Part) split(ctx context.Context, snapshot *index.Snapshot, chains []chain, space int, one bool) (int, error) {
	var sizes []int // of the files
	number := 0
	err := snapshot.Messages(ctx, part.Session.SourcePath, func(m index.TranscriptMessage) error {
		number++
		if number < part.From {
			return nil
		}
		if part.At.IsZero() && m.Timestamp != nil {
			part.At = *m.Timestamp
		}
		size, last := tokens(len(entry(0, number, m))+1), len(sizes)-1
		if last < 0 || sizes[last]+size > fileTokens {
			part.files, sizes = append(part.files, filePart{from: number}), append(sizes, 0)
			last++
		}
		sizes[last] += size
		part.files[last].to, part.files[last].hash = number, chains[number-1]
		return nil
	})
	if err != nil {
		return 0, err
	}
	if part.At.IsZero() && part.Session.LastActivity != nil {
		part.At = *part.Session.LastActivity
	}
	total := 0
	for _, size := range sizes {
		total += size
	}
	if total > space {
		fit, used := 0, 0
		for space >= fileTokens && fit < len(sizes) && used+sizes[fit] <= space {
			used += sizes[fit]
			fit++
		}
		if fit == 0 && one {
			fit, used = 1, sizes[0]
		}
		part.files, total = part.files[:fit], used
	}
	if n := len(part.files); n > 0 {
		part.To = part.files[n-1].to
	}
	return total, nil
}

// number puts the parts in order of time.
func (plan *Plan) number() {
	order := make([]int, len(plan.Parts)) // of planning
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		one, two := plan.Parts[a], plan.Parts[b]
		return cmp.Or(one.At.Compare(two.At), cmp.Compare(one.Session.SourcePath, two.Session.SourcePath))
	})
	numbers := make([]int, len(order))
	parts := make([]Part, len(order))
	for i, planned := range order {
		numbers[planned] = i + 1
		parts[i] = plan.Parts[planned]
		parts[i].number = i + 1
	}
	for i, part := range parts {
		if part.copied != nil {
			parts[i].copied = &copied{part: numbers[part.copied.part], message: part.copied.message}
		}
	}
	plan.Parts = parts
}
