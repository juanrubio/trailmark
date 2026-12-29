package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/juanrubio/trailmark/internal/config"
	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/launch"
	"github.com/juanrubio/trailmark/internal/review"
	"github.com/juanrubio/trailmark/internal/scan"
)

// systemReviewer prepares reviews from the index on this computer.
type systemReviewer struct {
	cfg      *config.Config
	ix       *index.Index
	store    review.Store
	launches launch.Store
	home     string // with symlinks resolved
	path     func() string
	scanLogs func(ctx context.Context) ([]index.SessionRow, scan.Stats, error)
	runtime  *scanRuntime // lets shutdown wait for work with the index
	writing  sync.Mutex   // a command can be copied and opened at once
}

func newSystemReviewer(deps Deps, home string, runtime *scanRuntime, scanLogs func(ctx context.Context) ([]index.SessionRow, scan.Stats, error)) (*systemReviewer, error) {
	store, err := review.Location()
	if err != nil {
		return nil, err
	}
	launches, err := launchStore()
	if err != nil {
		return nil, err
	}
	return &systemReviewer{
		cfg: deps.Config, ix: deps.Index, store: store, launches: launches, home: home,
		path: func() string { return os.Getenv("PATH") }, scanLogs: scanLogs, runtime: runtime,
	}, nil
}

func (r *systemReviewer) scan(ctx context.Context) reviewScan {
	// Without the exclusions of now, a review could hold what the user
	// wants to keep out.
	if err := r.cfg.Reload(); err != nil {
		return reviewScan{err: fmt.Errorf("the settings could not be loaded: %w", err)}
	}
	sessions, stats, err := r.scanLogs(ctx)
	if err != nil {
		return reviewScan{err: fmt.Errorf("the logs could not be read: %w", err)}
	}
	return reviewScan{sessions: sessions, stats: stats}
}

func (r *systemReviewer) prepare(ctx context.Context, dir string, all bool) reviewReady {
	if !r.runtime.start() {
		return reviewReady{reason: notOffered(context.Canceled)}
	}
	defer r.runtime.finish()
	project, err := review.ProjectAt(dir, r.home)
	if err != nil {
		return reviewReady{reason: err.Error()}
	}
	if r.store.Inside(project) {
		return reviewReady{reason: notOffered(review.ErrInside) + " Set TRAILMARK_DATA_DIR to a folder outside it."}
	}
	agents, err := r.agents()
	if err != nil {
		return reviewReady{reason: notOffered(err)}
	}
	if continuation.HasUnsafeRunes(project.Dir + agents[0].folder) {
		return reviewReady{reason: "The path of the reviews contains control or text-direction characters, so no command is prepared."}
	}
	ready := reviewReady{agents: agents}
	if _, err := r.store.FinishAll(ctx, r.ix, project, time.Now(), r.inUse()); err != nil {
		ready.problems = append(ready.problems, "Finishing a review failed: "+sentence(err))
	}
	if err := r.pruned(); err != nil {
		ready.problems = append(ready.problems, "Old review folders could not be deleted: "+sentence(err))
	}
	if ready.plan, err = r.store.Plan(ctx, r.ix, project, review.Options{All: all}); err != nil {
		return reviewReady{reason: notOffered(err)}
	}
	return ready
}

func notOffered(err error) string { return "No review can be started: " + sentence(err) }

// agents returns the harnesses whose programs are there, each with a
// folder of its own.
func (r *systemReviewer) agents() ([]reviewAgent, error) {
	var agents []reviewAgent
	for _, provider := range review.Agents() {
		folder, err := r.store.NewFolder()
		if err != nil {
			return nil, err
		}
		args, err := review.Command(provider, folder)
		if err != nil {
			return nil, err
		}
		if _, err := launch.FindProgram(args[0], r.path()); err == nil {
			agents = append(agents, reviewAgent{provider: provider, folder: folder})
		}
	}
	if len(agents) == 0 {
		return nil, errors.New("none of claude, codex and agy was found on the PATH")
	}
	return agents, nil
}

func (r *systemReviewer) write(ctx context.Context, plan *review.Plan, start review.Start) error {
	if !r.runtime.start() {
		return context.Canceled
	}
	defer r.runtime.finish()
	r.writing.Lock()
	defer r.writing.Unlock()
	_, err := r.store.Write(ctx, r.ix, plan, start)
	if errors.Is(err, fs.ErrExist) { // only this sheet knows the folder
		if _, err = os.Stat(start.Folder); err != nil {
			err = review.ErrChanged
		}
	}
	return err
}

func (r *systemReviewer) finish(ctx context.Context, ended []endedAgent) []reviewSaved {
	if !r.runtime.start() {
		return nil
	}
	defer r.runtime.finish()
	var out []reviewSaved
	add := func(s reviewSaved) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, agent := range ended {
		project, err := review.ProjectAt(agent.dir, r.home)
		if err != nil {
			continue // a folder that is gone has no project to save for
		}
		results, failed := r.store.FinishAll(ctx, r.ix, project, time.Now(), r.inUse())
		for _, result := range results {
			add(reviewSaved{project: project.Name, findings: result.Findings})
		}
		if failed != nil && len(results) == 0 {
			add(reviewSaved{project: project.Name, err: failed})
		}
		if agent.review == "" {
			continue
		}
		// The sheet can have saved it while the agent was still open.
		result, err := r.store.Result(project, agent.review)
		switch {
		case err == nil:
			add(reviewSaved{project: project.Name, findings: result.Findings})
		case errors.Is(err, review.ErrOpen) && failed == nil:
			add(reviewSaved{project: project.Name, open: true})
		}
	}
	return out
}

// prune deletes old folders with session text, as the user may never
// open the sheet again. The sheet says so if it cannot.
func (r *systemReviewer) prune() {
	if r.runtime.start() {
		defer r.runtime.finish()
		_ = r.pruned()
	}
}

func (r *systemReviewer) pruned() error {
	running, err := r.launches.Running()
	if err != nil {
		return err // an agent may still run in one of the folders
	}
	return r.store.Prune(time.Now(), usedBy(running))
}

// inUse says whether an agent that Trailmark opened still has the folder
// of a review. If that is not known, it may.
func (r *systemReviewer) inUse() func(folder string) bool {
	running, err := r.launches.Running()
	if err != nil {
		return func(string) bool { return true }
	}
	return usedBy(running)
}

func usedBy(running []launch.Running) func(folder string) bool {
	return func(folder string) bool {
		return slices.ContainsFunc(running, func(l launch.Running) bool { return slices.Contains(l.Args, review.Message(folder)) })
	}
}
