package ui

import (
	"fmt"
	"image"
	"strings"
)

// prefWindow is the size the window had, in dp, and whether it was
// maximized ("1200x780", "1200x780 max"), which the next one opens with,
// after a restart too. It's an app preference (appPrefs).
const prefWindow = "window"

// parseWindow reads prefWindow. The size is zero, for the default, when
// there's none that makes sense.
func parseWindow(s string) (size image.Point, maximized bool) {
	s, maximized = strings.CutSuffix(s, " max")
	if _, err := fmt.Sscanf(s, "%dx%d", &size.X, &size.Y); err != nil ||
		size.X < 200 || size.Y < 200 || size.X > 16384 || size.Y > 16384 {
		size = image.Point{}
	}
	return size, maximized
}

func formatWindow(size image.Point, maximized bool) string {
	s := fmt.Sprintf("%dx%d", size.X, size.Y)
	if maximized {
		s += " max"
	}
	return s
}

// loadWindow reads the size the first window opens at.
func (h *host) loadWindow() {
	h.size, h.maximized = parseWindow(h.b.Pref(prefWindow))
}

// saveWindow remembers the window's size, if it changed. It isn't called
// for every size a window has while it's dragged: each would be a write to
// the disk.
func (h *host) saveWindow() {
	if h.size == (image.Point{}) && !h.maximized {
		return // no window yet
	}
	if s := formatWindow(h.size, h.maximized); s != h.b.Pref(prefWindow) {
		h.b.SetPref(prefWindow, s)
	}
}
