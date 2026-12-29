// Command trailmark-review-trial prepares a review of a made-up project,
// to try the review skill in a real harness. It is a development tool
// only. Run it again when the agent has finished: it then says what the
// review left and what is new.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/juanrubio/trailmark/internal/continuation"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
	"github.com/juanrubio/trailmark/internal/review"
	"github.com/juanrubio/trailmark/internal/review/reviewtest"
	"github.com/juanrubio/trailmark/internal/scan"
	"github.com/juanrubio/trailmark/skills"
)

func main() {
	dir := flag.String("dir", "", "folder of the trial (required); made if it is not there")
	agent := flag.String("agent", string(model.ProviderClaudeCode), "claude-code, codex or agy")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "trailmark-review-trial: -dir is required")
		os.Exit(2)
	}
	if err := run(*dir, model.Provider(*agent)); err != nil {
		fmt.Fprintln(os.Stderr, "trailmark-review-trial:", err)
		os.Exit(1)
	}
}

func run(dir string, agent model.Provider) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	made := reviewtest.In(dir)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := made.Make(); err != nil {
			return err
		}
	} else if _, err := os.Stat(made.Dir); err != nil {
		return fmt.Errorf("%s is there already and is not a trial", dir)
	}
	ix, err := index.Open(filepath.Join(dir, "data", "index.db"))
	if err != nil {
		return err
	}
	defer ix.Close()
	ctx := context.Background()
	scanner := scan.Scanner{Index: ix, Config: made.Config, Adapters: scan.DefaultAdapters()}
	if _, err := scanner.Scan(ctx); err != nil {
		return err
	}
	project, err := review.ProjectAt(made.Dir, "")
	if err != nil {
		return err
	}
	store := review.Store{Dir: filepath.Join(dir, "data-reviews")}
	finished, err := store.FinishAll(ctx, ix, project, time.Now())
	if err != nil {
		return err
	}
	for _, r := range finished {
		fmt.Printf("Finished: %d findings, %d quotes not found, %d files not read\n%s\n\n", r.Findings, r.NotFound, r.Unread, r.File)
	}
	plan, err := store.Plan(ctx, ix, project, review.Options{})
	if err != nil {
		return err
	}
	for _, open := range plan.Open {
		fmt.Printf("Not finished: %s\n", open.Folder)
	}
	if len(plan.Parts) == 0 {
		fmt.Println("Nothing new.")
		return nil
	}
	folder, err := store.Write(ctx, ix, plan, review.Start{Agent: agent, Skill: skills.Review(), Now: time.Now()})
	if err != nil {
		return err
	}
	arguments, err := review.Command(agent, folder)
	if err != nil {
		return err
	}
	for i, a := range arguments {
		arguments[i] = continuation.ShellQuote(a)
	}
	fmt.Printf("New: %d sessions, about %d tokens\n\ncd -- %s && %s\n", len(plan.Parts), plan.Tokens, continuation.ShellQuote(made.Dir), strings.Join(arguments, " "))
	return nil
}
