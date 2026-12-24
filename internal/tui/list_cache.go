package tui

import (
	"sort"
	"time"

	"github.com/juanrubio/trailmark/internal/index"
	"github.com/juanrubio/trailmark/internal/model"
)

// listKey holds the inputs of the card list that are compared on every
// read, so no assignment to them can leave the list stale.
type listKey struct {
	first           *index.SessionRow // with count, which slice of sessions
	count           int
	project, filter string
	harness         model.Provider
	windowDays      int
	day             time.Time // time windows move at midnight
	revision        int       // bumped by invalidateCards
}

// listCache is the filtered card list and where each card falls in the
// rendered list, so a frame only builds the cards it shows.
type listCache struct {
	built   bool
	key     listKey
	visible []index.SessionRow
	cards   []card
	heading []bool // the card opens a day
	start   []int  // line of each card's block; one extra for the total
	// settles is when the next future session stops being one, which
	// changes the headings; zero when there is none.
	settles time.Time
}

// cardHeight is a card's three lines and the blank line after it.
const cardHeight = 4

// invalidateCards covers the inputs a listKey cannot see change: which
// parents are expanded and how directories resolved to projects.
func (m *appModel) invalidateCards() { m.revision++ }

func (m *appModel) list() *listCache {
	key := listKey{count: len(m.sessions), project: m.project, filter: m.filterText, harness: m.harness, windowDays: m.windowDays, day: calendarDay(m.now()), revision: m.revision}
	if len(m.sessions) > 0 {
		key.first = &m.sessions[0]
	}
	now := m.now()
	if m.cache.built && m.cache.key == key && (m.cache.settles.IsZero() || now.Before(m.cache.settles)) {
		return &m.cache
	}
	visible := m.filterSessions()
	cards := m.buildCards(visible)
	c := listCache{built: true, key: key, visible: visible, cards: cards, heading: make([]bool, len(cards)), start: make([]int, len(cards)+1)}
	previous := "\x00"
	for i, card := range cards {
		day := "unknown"
		if card.row.LastActivity != nil {
			day = card.row.LastActivity.Format("2006-01-02")
			if at := *card.row.LastActivity; isFuture(at, now) {
				day = "future " + day // headed apart from the same date's past
				if settles := at.Add(-clockSkew); c.settles.IsZero() || settles.Before(c.settles) {
					c.settles = settles
				}
			}
		}
		c.start[i+1] = c.start[i] + cardHeight
		if !card.child && day != previous {
			c.heading[i], previous = true, day
			c.start[i+1] += headingHeight(i)
		}
	}
	m.cache = c
	return &m.cache
}

// headingHeight is a day label, preceded by a blank line after the first.
func headingHeight(i int) int {
	if i == 0 {
		return 1
	}
	return 2
}

// window returns the lines to show and the cards that hold them, keeping
// the selected card in view as windowLines would.
func (c *listCache) window(sel, h int) (from, to, firstCard int) {
	total := c.start[len(c.cards)]
	if h <= 0 || total <= h {
		return 0, total, 0
	}
	selected := 0
	if sel >= 0 && sel < len(c.cards) {
		selected = c.start[sel]
		if c.heading[sel] {
			selected += headingHeight(sel)
		}
	}
	from = scrollStart(total, selected-h/2, h)
	firstCard = sort.Search(len(c.cards), func(i int) bool { return c.start[i+1] > from })
	return from, from + h, firstCard
}
