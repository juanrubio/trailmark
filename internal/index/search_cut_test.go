package index

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSearchReportsTheSessionsTheLimitCut(t *testing.T) {
	ctx := context.Background()
	ix := openInternal(t, filepath.Join(t.TempDir(), "index.db"))
	var paths []string
	for i := range 7 {
		path := fmt.Sprintf("/logs/%d", i)
		paths = append(paths, path)
		if err := ix.Upsert(ctx, textSession(path, "needle"), 1, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	paths = append(paths, "/logs/none")
	got, err := ix.SearchContentRanked(ctx, "needle", paths, 5)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, g := range got.Groups {
		all = append(all, g.Row.SourcePath)
	}
	all = append(all, got.Cut...)
	slices.Sort(all)
	if len(got.Groups) != 5 || len(got.Cut) != 2 || !slices.Equal(all, paths[:7]) {
		t.Errorf("%d groups, cut %v, all %v", len(got.Groups), got.Cut, all)
	}
}
