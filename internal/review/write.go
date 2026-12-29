package review

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// ErrInside is a place for the reviews where a commit could take them.
var ErrInside = errors.New("the reviews would be stored inside the project")

// Start is what a review is started with.
type Start struct {
	Agent   model.Provider
	Skill   fs.FS // the files that tell the agent what to do
	Now     time.Time
	Missing []string // what the last scan could not read, for the agent
	Folder  string   // from NewFolder; without one, Write makes one
}

// Write makes the folder of a new review and returns its path. It
// returns ErrChanged if the index no longer holds what was counted, and
// fs.ErrExist if the folder was used before.
func (s Store) Write(ctx context.Context, ix *index.Index, plan *Plan, start Start) (folder string, err error) {
	if s.Inside(plan.Project) {
		return "", ErrInside
	}
	if start.Folder == "" {
		if start.Folder, err = s.NewFolder(); err != nil {
			return "", err
		}
	}
	review := filepath.Base(start.Folder)
	if !validReview(review) || start.Folder != s.folder(review) {
		return "", fmt.Errorf("%q is not a folder for a review", start.Folder)
	}
	if err := os.MkdirAll(s.openDir(), 0o700); err != nil {
		return "", err
	}
	release, err := s.lock(plan.Project.Key)
	if err != nil {
		return "", err
	}
	defer release()
	for _, used := range []string{s.folder(review), filepath.Join(s.projectDir(plan.Project.Key), review+".json")} {
		if _, err := os.Lstat(used); err == nil {
			return "", fmt.Errorf("%s: %w", used, fs.ErrExist)
		}
	}
	// Under another name, so that no agent finds half a folder.
	half := filepath.Join(s.openDir(), halfWritten+review)
	defer func() {
		if err != nil {
			os.RemoveAll(half)
			os.Remove(filepath.Join(s.projectDir(plan.Project.Key), review+".json"))
		}
	}()
	if err := plan.write(ctx, ix, half, start); err != nil {
		return "", err
	}
	if err := s.writeRecord(plan.Project.Key, plan.record(review, start)); err != nil {
		return "", err
	}
	if err := os.Rename(half, s.folder(review)); err != nil {
		return "", err
	}
	return s.folder(review), nil
}

const halfWritten = ".new-"

func (plan *Plan) write(ctx context.Context, ix *index.Index, folder string, start Start) error {
	if err := os.Mkdir(folder, 0o700); err != nil {
		return err
	}
	if err := fs.WalkDir(start.Skill, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(start.Skill, name)
		if err != nil {
			return err
		}
		return writeFile(folder, name, string(data))
	}); err != nil {
		return err
	}
	snapshot, err := ix.Snapshot(ctx)
	if err != nil {
		return err
	}
	defer snapshot.Close()
	rows, err := (&Plan{Project: plan.Project}).rows(ctx, snapshot)
	if err != nil {
		return err
	}
	for _, f := range plan.findings {
		if !f.in(func(id identity) bool { return slices.ContainsFunc(rows, id.same) }) {
			return ErrChanged // one of its sessions was excluded since
		}
	}
	for _, part := range plan.Parts {
		if err := part.write(ctx, snapshot, folder); err != nil {
			return err
		}
	}
	return writeFile(folder, "plan.md", plan.text(start))
}

func writeFile(folder, name, text string) error {
	path := filepath.Join(folder, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

// write writes the conversation and the outputs of one session.
func (part Part) write(ctx context.Context, snapshot *index.Snapshot, folder string) error {
	var (
		last    chain
		number  int
		file    int // the one being written
		text    strings.Builder
		context []string // the last spoken messages before the new ones
	)
	err := snapshot.Messages(ctx, part.Session.SourcePath, func(m index.TranscriptMessage) error {
		number++
		last = last.next(m)
		if number > part.To {
			return nil
		}
		if number < part.From {
			if who, said, ok := spoken(m); ok {
				context = append(context, before(number, who, said))
				context = context[max(0, len(context)-2):]
			}
			return nil
		}
		if number == part.files[file].from {
			text.Reset()
			text.WriteString(part.header(file))
			if file == 0 {
				for _, message := range context {
					text.WriteString("\n" + message)
				}
			}
		}
		text.WriteString("\n" + entry(part.number, number, m))
		if content := output(m); content != "" {
			if err := writeFile(folder, outputName(part.number, number), content); err != nil {
				return err
			}
		}
		if number < part.files[file].to {
			return nil
		}
		if last != part.files[file].hash {
			return ErrChanged
		}
		if err := writeFile(folder, part.fileName(file), text.String()); err != nil {
			return err
		}
		file++
		return nil
	})
	if err == nil && file < len(part.files) {
		return ErrChanged
	}
	return err
}

func (part Part) fileName(file int) string {
	return fmt.Sprintf("sessions/%02d-%d.md", part.number, file+1)
}

func (part Part) header(file int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Session %d, file %d of %d\n\n%s, %s. Folder: %s\n", part.number, file+1, len(part.files),
		part.Session.Provider.Label(), part.At.Local().Format(dateLayout), line(part.Session.CWD, contextLimit))
	fmt.Fprintf(&b, "Messages %d to %d.\n", part.files[file].from, part.files[file].to)
	if file > 0 || part.From == 1 {
		return b.String()
	}
	if part.copied != nil {
		fmt.Fprintf(&b, "Messages 1 to %d are the same as in session %d.\n", part.copied.message, part.copied.part)
	} else {
		fmt.Fprintf(&b, "Messages 1 to %d were read in an earlier review.\n", part.From-1)
	}
	return b.String()
}

func (part Part) title() string {
	title := part.Session.Title
	if title == "" {
		title = part.Session.Purpose
	}
	return line(title, titleLimit)
}

// text is plan.md: what to read, what is missing and what was found
// before.
func (plan *Plan) text(start Start) string {
	var b strings.Builder
	p := plan.Project
	fmt.Fprintf(&b, "# Review of %s, %s\n\nProject folder: %s\n\n## Sessions\n", line(p.Name, titleLimit), start.Now.Format(dateLayout), line(p.Dir, contextLimit))
	for _, part := range plan.Parts {
		fmt.Fprintf(&b, "\n%d. %s, %s: %s", part.number, part.Session.Provider.Label(),
			part.At.Local().Format(dateLayout), fallback(part.title(), "a session without a title"))
		if part.Session.Partial {
			b.WriteString(" (Trailmark could read its log only in part)")
		}
		b.WriteString("\n")
		if part.same > 0 {
			fmt.Fprintf(&b, "   - %s the same messages\n", plural(part.same, "more session has", "more sessions have"))
		}
		for i, file := range part.files {
			fmt.Fprintf(&b, "   - %s, messages %d to %d\n", part.fileName(i), file.from, file.to)
		}
	}
	if len(plan.Parts) == 0 {
		b.WriteString("\nNothing new.\n")
	}
	b.WriteString("\n## Not included\n\n")
	missing := start.Missing
	if plan.Later > 0 {
		missing = append([]string{plural(plan.Later, "session has", "sessions have") + " more to read in the next review"}, missing...)
	}
	if plan.Gone > 0 {
		missing = append([]string{plural(plan.Gone, "session of a folder in this project that no longer exists", "sessions of folders in this project that no longer exist")}, missing...)
	}
	if plan.Subagents > 0 {
		missing = append([]string{plural(plan.Subagents, "run of a subagent", "runs of subagents")}, missing...)
	}
	for _, text := range missing {
		fmt.Fprintf(&b, "- %s\n", line(text, contextLimit))
	}
	if len(missing) == 0 {
		b.WriteString("Nothing that Trailmark knows of.\n")
	}
	b.WriteString("\n## Earlier findings\n")
	if len(plan.findings) == 0 {
		b.WriteString("\nNone.\n")
	}
	var others []string
	for _, f := range plan.findings {
		if !f.useful() {
			others = append(others, fmt.Sprintf("- %s (%s, %s)\n", line(f.Title, contextLimit), fallback(line(f.Mark, 40), "not marked"), f.date.Format(dateLayout)))
			continue
		}
		fmt.Fprintf(&b, "\n### %s\n\nUseful, %s.\n", line(f.Title, contextLimit), f.date.Format(dateLayout))
		for _, text := range f.Text {
			b.WriteString(line(text, contextLimit) + "\n")
		}
	}
	if len(others) > 0 {
		b.WriteString("\n### Not to report again\n\n" + strings.Join(others, ""))
	}
	return b.String()
}

func fallback(text, other string) string {
	if text == "" {
		return other
	}
	return text
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return count(n) + " " + many
}

// record is what this review gets, for Trailmark only.
func (plan *Plan) record(review string, start Start) record {
	r := record{Version: version, Review: review, Name: plan.Project.Name, Dir: plan.Project.Dir, Created: start.Now, Agent: start.Agent, All: plan.All}
	for _, part := range plan.Parts {
		g := given{identity: identityOf(part.Session), Number: part.number, At: part.At}
		for i, f := range part.files {
			g.Files = append(g.Files, givenFile{Name: part.fileName(i), Last: f.to, Hash: f.hash})
		}
		if part.copied != nil {
			g.Needs = &need{Number: part.copied.part, Message: part.copied.message}
		}
		r.Sessions = append(r.Sessions, g)
	}
	return r
}

func identityOf(row index.SessionRow) identity {
	return identity{Harness: row.Provider, Store: row.Store, Log: row.SourcePath, ID: row.ID}
}
