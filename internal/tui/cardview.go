package tui

import (
	"strings"
)

// The Card screen shows the card of one job (internal/card) full screen. It adds colour by
// the start of a line and never changes the words.

// cardWidth is the width that the card text gets. A card line is never wider than the screen.
func (m model) cardWidth() int { return max(m.w-2, 20) }

// cardLines returns the lines of the open job's card, or nil while the card loads.
func (m model) cardLines() []string {
	if m.data.card == nil || m.data.cardOf != m.job {
		return nil
	}
	return m.data.card.Lines(m.cardWidth(), m.cardFull)
}

// cardRoom is the number of card lines that the screen has: the frame holds the header and
// its rule, the footer rule, and the key lines.
func (m model) cardRoom() int {
	return max(m.h-4-len(m.footer()), 3)
}

// cardSections are the labels that start a part of the card.
var cardSections = []string{"ITEMS", "RUN", "PASS", "LIMITS", "HAND-OVER"}

// cardStyle colours one card line by its start.
func cardStyle(i int, l string) string {
	if i == 0 {
		return stBold.Render(l)
	}
	for _, s := range cardSections {
		if strings.HasPrefix(l, s+" ") {
			label, rest := l[:len(s)], l[len(s):]
			return stBold.Render(label) + rest
		}
	}
	if strings.HasPrefix(l, "  +") {
		return stDim.Render(l)
	}
	return l
}

func (m model) viewCard() string {
	lines := m.cardLines()
	var b strings.Builder
	if lines == nil {
		b.WriteString(" " + stDim.Render("loading the card…") + "\n")
		return b.String()
	}
	room := m.cardRoom()
	top := min(m.cur(), max(len(lines)-room, 0))
	end := min(top+room, len(lines))
	for i := top; i < end; i++ {
		b.WriteString(fit(" "+cardStyle(i, lines[i]), m.w) + "\n")
	}
	if end < len(lines) {
		b.WriteString(" " + stDim.Render("↓ more · j scrolls") + "\n")
	}
	return b.String()
}
