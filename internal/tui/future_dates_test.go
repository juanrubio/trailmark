package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/juanrubio/trailmark/internal/index"
)

func TestFutureSessionsShowTheirDate(t *testing.T) {
	in := func(d time.Duration) *time.Time { at := testNow.Add(d); return &at }
	nextYear := time.Date(2027, 1, 23, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		at           *time.Time
		age, heading string
	}{
		{in(4 * time.Minute), "just now", "Today"},
		{in(6 * time.Minute), "15 Oct 12:06", "Thu 15 Oct"},
		{in(50 * time.Hour), "17 Oct 14:00", "Sat 17 Oct"},
		{&nextYear, "23 Jan 2027 12:00", "Sat 23 Jan 2027"},
		{in(-time.Hour), "1h ago", "Today"},
	} {
		if got := relativeTime(tc.at, testNow); got != tc.age {
			t.Errorf("age of %s = %q, want %q", tc.at, got, tc.age)
		}
		if got := dayHeading(tc.at, testNow); got != tc.heading {
			t.Errorf("heading of %s = %q, want %q", tc.at, got, tc.heading)
		}
	}
	// A few minutes past midnight ahead is still today.
	late := time.Date(2026, 10, 15, 23, 58, 0, 0, time.Local)
	soon := late.Add(3 * time.Minute)
	if got := dayHeading(&soon, late); got != "Today" {
		t.Errorf("heading just past midnight = %q", got)
	}
}

func TestFutureSessionsHaveTheirOwnHeadingInEveryWindow(t *testing.T) {
	m := testModel(t)
	now := testNow
	m.now = func() time.Time { return now }
	later, past := testNow.Add(2*time.Hour), testNow.Add(-time.Hour)
	m.sessions = []index.SessionRow{
		{SourcePath: "/logs/ahead", Purpose: "Ahead of the clock", LastActivity: &later},
		{SourcePath: "/logs/now", Purpose: "Recent work", LastActivity: &past},
	}
	for _, days := range []int{1, 3, 7, 30, 0} {
		m.windowDays = days
		view := ansi.Strip(m.View().Content)
		order := []int{strings.Index(view, "Thu 15 Oct ─"), strings.Index(view, "Ahead of the clock"), strings.Index(view, "Today ─"), strings.Index(view, "Recent work")}
		for i := range order {
			if order[i] < 0 || i > 0 && order[i] < order[i-1] {
				t.Fatalf("window %d: headings %v:\n%s", days, order, view)
			}
		}
	}
	// Once its time arrives it joins Today.
	now = later
	view := ansi.Strip(m.View().Content)
	if strings.Contains(view, "Thu 15 Oct ─") || !strings.Contains(view, "Today ─") {
		t.Errorf("heading not updated:\n%s", view)
	}
}
