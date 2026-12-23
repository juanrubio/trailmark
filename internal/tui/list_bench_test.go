package tui

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// manySessions spreads synthetic sessions over days and projects, with a
// child under every tenth one.
func manySessions(n int) []index.SessionRow {
	rows := make([]index.SessionRow, n)
	for i := range rows {
		when := testNow.Add(-time.Duration(i) * 3 * time.Hour)
		id := strconv.Itoa(i)
		rows[i] = index.SessionRow{SourcePath: "/fictional/" + id, ID: id, Provider: model.ProviderCodex, Purpose: "Synthetic task " + id, CWD: "/home/dev/repos/project-" + strconv.Itoa(i%40), LastActivity: &when}
		if i%10 == 1 {
			rows[i].ParentID = strconv.Itoa(i - 1)
		}
	}
	return rows
}

// BenchmarkListKeypress measures one movement key and the frame after it.
func BenchmarkListKeypress(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			m := newModel(context.Background(), dataDeps{}, nil, "", "/home/dev", manySessions(n))
			m.now = func() time.Time { return testNow }
			m.windowDays, m.manualWindow = 0, true
			m.width, m.height = 120, 40
			m.sel = n / 2
			down, up := key("j"), key("k")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if i%2 == 0 {
					m.Update(down)
				} else {
					m.Update(up)
				}
				m.View()
			}
		})
	}
}
