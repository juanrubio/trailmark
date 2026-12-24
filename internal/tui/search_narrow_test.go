package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

func TestSearchResultsFitNarrowTerminals(t *testing.T) {
	mark := func(s string) string { return index.MatchStart + s + index.MatchEnd }
	snippets := []string{
		"…one two three four five six seven eight nine ten " + mark("pangolin") + " eleven",
		"the quite extraordinarily long preamble before " + mark("pangolin"),
		mark("pangolin") + " comes first and then a long tail of words that runs past the edge",
		"数据迁移计划说明文件数据迁移计划说明文件数据迁移计划说明文件数据迁移 " + mark("pangolin") + " 之后",
	}
	m := testModel(t)
	m.deps.content = func(context.Context, string, []string, int) (index.ContentResult, error) {
		row := fixtureSessions()[0]
		var hits []index.SearchHit
		for i, s := range snippets {
			hits = append(hits, index.SearchHit{SourcePath: row.SourcePath, Seq: i + 1, Kind: "tool_output", Snippet: s})
		}
		return index.ContentResult{Groups: []index.ContentGroup{{Row: row, Count: len(hits), Hits: hits}}}, nil
	}
	typeSearch(m, "pangolin")
	for _, size := range [][2]int{{80, 24}, {40, 24}} {
		m.width, m.height = size[0], size[1]
		view := ansi.Strip(m.View().Content)
		passages := 0
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > size[0] {
				t.Errorf("%d wide: line too long: %q", size[0], line)
			}
			if strings.Contains(line, "tool output  ") {
				passages++
				if !strings.Contains(line, "[pangolin]") {
					t.Errorf("%d wide: match not shown: %q", size[0], line)
				}
			}
		}
		if passages != len(snippets) {
			t.Errorf("%d wide: %d passages shown", size[0], passages)
		}
		if size[0] == 80 {
			for _, hint := range []string{"Select", "Open", "Edit query", "All time", "All projects", "All harnesses", "Esc Back"} {
				if !strings.Contains(view, hint) {
					t.Errorf("key hint %q cut off:\n%s", hint, view)
				}
			}
		}
	}
}
