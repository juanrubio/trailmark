package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

func TestOldSessionDatesAreUnambiguous(t *testing.T) {
	// testNow is Thursday 15 Oct 2026, 12:00.
	day := func(year int, month time.Month, d int) *time.Time {
		v := time.Date(year, month, d, 9, 0, 0, 0, time.Local)
		return &v
	}
	for _, tc := range []struct {
		at           *time.Time
		age, heading string
	}{
		{day(2026, 10, 9), "Fri 09:00", "Fri 09 Oct"},
		{day(2026, 10, 8), "08 Oct", "Thu 08 Oct"},
		{day(2026, 1, 5), "05 Jan", "Mon 05 Jan"},
		{day(2025, 11, 23), "23 Nov 2025", "Sun 23 Nov 2025"},
	} {
		if got := relativeTime(tc.at, testNow); got != tc.age {
			t.Errorf("card age for %s = %q, want %q", tc.at, got, tc.age)
		}
		if got := dayHeading(tc.at, testNow); got != tc.heading {
			t.Errorf("heading for %s = %q, want %q", tc.at, got, tc.heading)
		}
	}
}

func TestOldSessionDatesInListAndOverview(t *testing.T) {
	for _, tc := range []struct {
		year               int
		heading, age, over string
	}{
		{2026, "Mon 23 Feb", "23 Feb", "Mon 23 Feb 09:00"},
		{2025, "Sun 23 Feb 2025", "23 Feb 2025", "Sun 23 Feb 2025 09:00"},
	} {
		m := testModel(t)
		when := time.Date(tc.year, 2, 23, 9, 0, 0, 0, time.Local)
		m.sessions = []index.SessionRow{{SourcePath: "/fictional/old", ID: "old", Purpose: "Old work", CWD: "/fictional/project", LastActivity: &when}}
		m.windowDays = 0
		m.detailFor = ""
		m.refreshDetail()
		m.width, m.height = 80, 24
		view := ansi.Strip(m.View().Content)
		for _, want := range []string{tc.heading + " ─", tc.age} {
			if !strings.Contains(view, want) {
				t.Errorf("80x24 list missing %q:\n%s", want, view)
			}
		}
		// The age stays right-aligned on the card's third line.
		aligned := false
		for _, line := range strings.Split(view, "\n") {
			aligned = aligned || strings.HasSuffix(strings.TrimRight(line, " "), "   "+tc.age)
		}
		if !aligned {
			t.Errorf("age %q is not right-aligned:\n%s", tc.age, view)
		}
		m.overviewOpen = true
		if view := ansi.Strip(m.View().Content); !strings.Contains(view, tc.over) {
			t.Errorf("overview missing %q:\n%s", tc.over, view)
		}
	}
}
