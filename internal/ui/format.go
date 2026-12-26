package ui

import (
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
)

func trimSpace(s string) string { return strings.TrimSpace(s) }

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// daysAgo counts calendar days between t and now.
func daysAgo(t, now time.Time) int {
	y, m, d := t.Date()
	t0 := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	y, m, d = now.Date()
	n0 := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	return int(n0.Sub(t0).Hours()/24 + 0.5)
}

// listTime formats a timestamp for the chat list, like WhatsApp does.
func listTime(t, now time.Time) string {
	switch d := daysAgo(t, now); {
	case d == 0:
		return daytime.Format(t)
	case d == 1:
		return "Yesterday"
	case d < 7:
		return t.Weekday().String()
	default:
		return shortDate(t)
	}
}

// dateChip formats the day separator shown between messages.
func dateChip(t, now time.Time) string {
	switch d := daysAgo(t, now); {
	case d == 0:
		return "Today"
	case d == 1:
		return "Yesterday"
	case d < 7:
		return t.Weekday().String()
	default:
		return shortDate(t)
	}
}

// withStop ends s with a full stop unless it ends with punctuation already
// (or is empty).
func withStop(s string) string {
	t := strings.TrimRight(s, " ")
	if t == "" || strings.HasSuffix(t, ".") || strings.HasSuffix(t, "!") || strings.HasSuffix(t, "?") || strings.HasSuffix(t, "…") {
		return t
	}
	return t + "."
}
