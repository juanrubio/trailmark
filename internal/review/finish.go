package review

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/juanrubio/trailmark/internal/index"
)

const (
	findingsLimit = 1 << 20 // bytes of a findings.md
	keepOpen      = 14 * 24 * time.Hour
)

// Result says what a finished review left.
type Result struct {
	File     string // with the findings
	Findings int
	NotFound int // sources whose quote is not in the message they name
	Unread   int // conversation files that the agent did not read
}

// Finish saves the findings of a review whose agent set it to finished,
// remembers what was read, and deletes its folder. It returns ErrOpen
// if the review is not finished. While running says that an agent still
// uses the folder, it stays, and findings that change are saved again. A
// result with an error is saved, but its folder is still there.
func (s Store) Finish(ctx context.Context, ix *index.Index, p Project, review string, now time.Time, running func(folder string) bool) (Result, error) {
	if !validReview(review) {
		return Result{}, fmt.Errorf("%q is not a review", review)
	}
	if _, err := os.Stat(filepath.Join(s.projectDir(p.Key), review+".json")); err != nil {
		return Result{}, err
	}
	release, err := s.lock(p.Key)
	if err != nil {
		return Result{}, err
	}
	defer release()
	r, err := s.readRecord(p.Key, review)
	if err != nil {
		return Result{}, err
	}
	text, ended, err := readOwn(filepath.Join(s.folder(review), "findings.md"), findingsLimit)
	var f findings
	if err == nil {
		f = parseFindings(clean(string(text)))
	}
	if r.Finished != nil && (err != nil || !f.finished || ended.Equal(r.Ended)) {
		return s.result(p, r), s.leave(review, running)
	}
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(s.folder(review)); err != nil {
			return Result{}, err
		}
		return Result{}, ErrOpen
	}
	if err != nil {
		return Result{}, err
	}
	if !f.finished {
		return Result{}, ErrOpen
	}
	marks, err := s.readMarks(p.Key)
	if err != nil {
		return Result{}, err
	}
	// In this order, a stop between two steps leaves a review that can
	// be finished again.
	if r.NotFound, err = f.check(ctx, ix, r); err != nil {
		return Result{}, err
	}
	file := s.findingsFile(p, r)
	if err := replaceFile(file, []byte(r.header()+strings.Join(f.lines, "\n"))); err != nil {
		return Result{}, err
	}
	read, unread := r.read(f.read)
	own, err := s.conversation(ctx, ix, p, review, ended)
	if err != nil {
		return Result{}, err
	}
	read = append(read, own...)
	for i := range read {
		read[i].Start = r.Created
	}
	marks.add(read)
	if r.All && r.Created.After(marks.Again) {
		marks.Again = r.Created
	}
	// Another review can have ended since this one was saved first.
	if r.Finished == nil || marks.Last == nil || marks.Last.File == filepath.Base(file) {
		marks.Last = &Last{Date: now, Agent: r.Agent, Findings: len(f.list), File: filepath.Base(file)}
	}
	if err := writeJSON(filepath.Join(s.projectDir(p.Key), "marks.json"), marks); err != nil {
		return Result{}, err
	}
	r.Finished, r.Ended, r.Findings, r.Unread = &now, ended, f.list, unread
	if err := s.writeRecord(p.Key, r); err != nil {
		return Result{}, err
	}
	return s.result(p, r), s.leave(review, running)
}

func (s Store) findingsFile(p Project, r record) string {
	return filepath.Join(s.projectDir(p.Key), r.Created.Format(time.DateOnly)+"-"+r.Review+".md")
}

func (s Store) result(p Project, r record) Result {
	return Result{File: s.findingsFile(p, r), Findings: len(r.Findings), NotFound: r.NotFound, Unread: r.Unread}
}

// Result returns what a review left, or ErrOpen if it is not finished.
func (s Store) Result(p Project, folder string) (Result, error) {
	r, err := s.readRecord(p.Key, filepath.Base(folder))
	if err != nil {
		return Result{}, err
	}
	if r.Finished == nil {
		return Result{}, ErrOpen
	}
	return s.result(p, r), nil
}

// leave deletes the folder of a review that is saved, unless its agent
// still runs.
func (s Store) leave(review string, running func(folder string) bool) error {
	if running != nil && running(s.folder(review)) {
		return nil
	}
	if err := os.RemoveAll(s.folder(review)); err != nil {
		return fmt.Errorf("its folder could not be deleted: %w", err)
	}
	return nil
}

// FinishAll finishes the reviews of a project that are ready for it, the
// oldest first.
func (s Store) FinishAll(ctx context.Context, ix *index.Index, p Project, now time.Time, running func(folder string) bool) ([]Result, error) {
	records, err := s.records(p.Key)
	if err != nil {
		return nil, err
	}
	var results []Result
	var failed []error
	byAge := func(a, b string) int { return records[a].Created.Compare(records[b].Created) }
	for _, name := range slices.SortedFunc(maps.Keys(records), byAge) {
		if _, err := os.Stat(s.folder(name)); err != nil {
			continue
		}
		result, err := s.Finish(ctx, ix, p, name, now, running)
		if result.File != "" && records[name].Finished == nil {
			results = append(results, result)
		}
		if err != nil && !errors.Is(err, ErrOpen) {
			failed = append(failed, err)
		}
	}
	return results, errors.Join(failed...)
}

// check looks for the quote of each source in the message that it names,
// and says in the text where it is not, or where the session is no
// longer in the index.
func (f *findings) check(ctx context.Context, ix *index.Index, r record) (notFound int, err error) {
	snapshot, err := ix.Snapshot(ctx)
	if err != nil {
		return 0, err
	}
	defer snapshot.Close()
	rows, err := snapshot.Sessions(ctx)
	if err != nil {
		return 0, err
	}
	right, gone := make([]bool, len(f.sources)), map[int]bool{}
	for _, g := range r.Sessions {
		wanted := map[int][]int{} // sources by message
		for i, s := range f.sources {
			if s.session == g.Number {
				wanted[s.message] = append(wanted[s.message], i)
			}
		}
		at := slices.IndexFunc(rows, func(row index.SessionRow) bool { return row.SourcePath == g.Log })
		if at < 0 {
			at = slices.IndexFunc(rows, g.same)
		}
		if at < 0 {
			gone[g.Number] = true
		}
		if len(wanted) == 0 || at < 0 {
			continue
		}
		number := 0
		if err := snapshot.Messages(ctx, rows[at].SourcePath, func(m index.TranscriptMessage) error {
			number++
			for _, i := range wanted[number] {
				text := m.Text
				if _, said, ok := spoken(m); ok {
					text = said
				}
				right[i] = quotes(clean(text), f.sources[i].quote)
			}
			return nil
		}); err != nil {
			return 0, err
		}
	}
	for i, s := range f.sources {
		var id identity // of no session
		if g := r.session(s.session); g != nil {
			id = g.identity
		}
		f.list[s.finding].from(id)
		switch {
		case gone[s.session]:
			f.lines[s.line] += " (quote not checked)"
		case !right[i]:
			notFound++
			f.lines[s.line] += " (quote not found)"
		}
	}
	for _, m := range f.mentions {
		if g := r.session(m.session); g != nil {
			f.list[m.finding].from(g.identity)
		}
	}
	return notFound, nil
}

func (f *Finding) from(id identity) {
	if !slices.Contains(f.Sources, id) {
		f.Sources = append(f.Sources, id)
	}
}

func (r record) session(number int) *given {
	for i := range r.Sessions {
		if r.Sessions[i].Number == number {
			return &r.Sessions[i]
		}
	}
	return nil
}

// header says what the findings are about, since their folder is gone.
func (r record) header() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Review of %s, %s\n\nProject folder: %s\nAgent: %s\n\nSessions:\n\n", line(r.Name, titleLimit), r.Created.Format(dateLayout), line(r.Dir, contextLimit), r.Agent.Label())
	for _, g := range r.Sessions {
		fmt.Fprintf(&b, "%d. %s, %s, ID %s\n", g.Number, g.Harness.Label(), g.At.Local().Format(dateLayout), fallback(line(g.ID, titleLimit), "unknown"))
	}
	return b.String() + "\n---\n\n"
}

// read returns the marks for the files that were read, of each session
// up to the first one that was not, and how many were not.
func (r record) read(files []string) (marks []mark, unread int) {
	reached := map[int]mark{}
	for _, g := range r.Sessions {
		for i, f := range g.Files {
			if !slices.Contains(files, f.Name) {
				unread += len(g.Files) - i
				for _, later := range g.Files[i:] {
					if slices.Contains(files, later.Name) {
						unread--
					}
				}
				break
			}
			reached[g.Number] = mark{identity: g.identity, Message: f.Last, Hash: f.Hash}
		}
	}
	// A session whose start stands in another one was only read if that
	// one was. The other can depend on a third one, but never back.
	var known func(number, message int) bool
	needs := map[int]*need{}
	for _, g := range r.Sessions {
		needs[g.Number] = g.Needs
	}
	known = func(number, message int) bool {
		m, ok := reached[number]
		return ok && m.Message >= message && (needs[number] == nil || known(needs[number].Number, needs[number].Message))
	}
	for _, g := range r.Sessions {
		if known(g.Number, 1) {
			marks = append(marks, reached[g.Number])
		}
	}
	return marks, unread
}

// conversation returns marks for the conversation of a review itself. It
// ends before the first message that the user typed after the review was
// finished: from there on it is new work.
func (s Store) conversation(ctx context.Context, ix *index.Index, p Project, review string, ended time.Time) ([]mark, error) {
	snapshot, err := ix.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer snapshot.Close()
	rows, err := (&Plan{Project: p}).rows(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	var marks []mark
	stop := errors.New("seen enough")
	for _, row := range rows {
		m := mark{identity: identityOf(row), Own: true}
		ours := false
		err := snapshot.Messages(ctx, row.SourcePath, func(message index.TranscriptMessage) error {
			if who, text, ok := spoken(message); ok && who == "User" {
				// The index knows the second of a message, not more.
				before := message.Timestamp != nil && message.Timestamp.Unix() < ended.Unix()
				if !ours && text != Message(s.folder(review)) || !before {
					return stop
				}
				ours = true
			}
			m.Message, m.Hash = m.Message+1, m.Hash.next(message)
			return nil
		})
		if err != nil && err != stop {
			return nil, err
		}
		if ours {
			marks = append(marks, m)
		}
	}
	return marks, nil
}

// valid returns the marks that count: those of the reviews themselves,
// and the others unless everything is read again.
func (m marks) valid(again bool) []mark {
	return slices.DeleteFunc(slices.Clone(m.Sessions), func(old mark) bool {
		return !old.Own && (again || old.Start.Before(m.Again))
	})
}

// add puts marks in place of the older ones of the same log that reach
// no further. One that reaches further stays, as it can be valid.
func (m *marks) add(new []mark) {
	for _, n := range new {
		m.Sessions = slices.DeleteFunc(slices.Clone(m.Sessions), func(old mark) bool {
			return old.identity == n.identity && old.Message <= n.Message && !old.Start.After(n.Start) && (n.Own || !old.Own)
		})
		m.Sessions = append(m.Sessions, n)
	}
}

// ready reports whether the findings of a review wait to be saved. Some
// that cannot be read can be finished too.
func (s Store) ready(review string) bool {
	projects, _ := os.ReadDir(filepath.Join(s.Dir, "projects"))
	for _, p := range projects {
		if r, err := s.readRecord(p.Name(), review); err == nil && r.Finished != nil {
			return false
		}
	}
	text, _, err := readOwn(filepath.Join(s.folder(review), "findings.md"), findingsLimit)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return parseFindings(string(text)).finished
}

// Prune deletes the folders of reviews that nobody worked on for two
// weeks. running says that an agent still runs in one.
func (s Store) Prune(now time.Time, running func(folder string) bool) error {
	entries, err := os.ReadDir(s.openDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failed []error
	for _, e := range entries {
		folder, limit := s.folder(e.Name()), keepOpen
		if name, half := strings.CutPrefix(e.Name(), halfWritten); half {
			limit = 24 * time.Hour
		} else if !validReview(name) || running != nil && running(folder) || s.ready(name) {
			continue
		}
		changed, err := lastChange(folder)
		if err == nil && now.Sub(changed) > limit {
			err = os.RemoveAll(folder)
		}
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

func lastChange(folder string) (time.Time, error) {
	var last time.Time
	err := filepath.WalkDir(folder, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
		return err
	})
	return last, err
}
