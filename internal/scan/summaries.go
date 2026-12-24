package scan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/juanrubio/trailmark/internal/adapter/agy"
	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// summaryDirsKey lists the Antigravity app directories whose summary
// database has been read, so that one that disappears is noticed.
const summaryDirsKey = "agy_summary_dirs"

// summaries is what one scan knows about Antigravity's conversation
// summary databases, which hold each conversation's title and
// workspace apart from its transcript. Each is read once per scan.
type summaries struct {
	stats  *Stats
	known  map[string]map[string]agy.Summary // indexed values by app directory and conversation
	loaded map[string]map[string]agy.Summary
	failed map[string]bool
	read   []string // app directories whose database has been read
}

func (sc *Scanner) newSummaries(ctx context.Context, rows []index.SessionRow, stats *Stats) (*summaries, error) {
	s := &summaries{
		stats:  stats,
		known:  map[string]map[string]agy.Summary{},
		loaded: map[string]map[string]agy.Summary{},
		failed: map[string]bool{},
	}
	raw, ok, err := sc.Index.GetMeta(ctx, summaryDirsKey)
	if err != nil {
		return nil, err
	}
	if ok && raw != "" {
		if err := json.Unmarshal([]byte(raw), &s.read); err != nil {
			return nil, fmt.Errorf("decode summary directories: %w", err)
		}
	}
	for _, row := range rows {
		dir, id := agy.Conversation(row.SourcePath)
		if row.Provider != model.ProviderAgy || dir == "" {
			continue
		}
		if s.known[dir] == nil {
			s.known[dir] = map[string]agy.Summary{}
		}
		sum := agy.Summary{Title: row.Title, CWD: row.CWD, ParentID: row.ParentID}
		if row.Sidechain {
			sum.NestingDepth = 1
		}
		s.known[dir][id] = sum
	}
	return s, nil
}

func (sc *Scanner) storeSummaryDirs(ctx context.Context, s *summaries) error {
	data, err := json.Marshal(s.read)
	if err != nil {
		return fmt.Errorf("encode summary directories: %w", err)
	}
	return sc.Index.SetMeta(ctx, summaryDirsKey, string(data))
}

// load returns the summaries for one app directory. When its database
// cannot be read, the indexed values stand in for it.
func (s *summaries) load(dir string) map[string]agy.Summary {
	if data, ok := s.loaded[dir]; ok {
		return data
	}
	path := filepath.Join(dir, "conversation_summaries.db")
	data, err := agy.LoadSummaries(path)
	if _, statErr := os.Stat(path); err == nil {
		switch {
		case statErr == nil:
			if !slices.Contains(s.read, dir) {
				s.read = append(s.read, dir)
			}
		case errors.Is(statErr, fs.ErrNotExist) && slices.Contains(s.read, dir):
			err = statErr // it was there before
		}
	}
	if err != nil {
		s.failed[dir] = true
		s.stats.FailedRoots = append(s.stats.FailedRoots, path)
		data = maps.Clone(s.known[dir])
	}
	s.loaded[dir] = data
	return data
}

// changed returns the indexed logs whose title, workspace or parent no
// longer match, so they are reparsed although they are unchanged.
func (s *summaries) changed(rows []index.SessionRow) []string {
	var out []string
	for _, row := range rows {
		dir, id := agy.Conversation(row.SourcePath)
		if row.Provider != model.ProviderAgy || dir == "" {
			continue
		}
		sum, listed := s.load(dir)[id]
		if s.failed[dir] {
			continue
		}
		title := agy.Title(dir, id, sum)
		switch {
		case listed && (row.Title != title || row.CWD != sum.CWD || row.ParentID != sum.ParentID || row.Sidechain != (sum.NestingDepth > 0)),
			!listed && title != "" && row.Title != title:
			out = append(out, row.SourcePath)
		}
	}
	return out
}

// hidesWorkspace reports whether the workspace of an unindexed log
// cannot be established, so that exclusions cannot be applied to it.
func (s *summaries) hidesWorkspace(path string) bool {
	dir, id := agy.Conversation(path)
	if dir == "" {
		return false
	}
	s.load(dir)
	_, known := s.known[dir][id]
	return s.failed[dir] && !known
}
