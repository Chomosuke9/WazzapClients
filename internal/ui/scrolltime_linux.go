//go:build linux

package ui

import (
	"time"

	"golang.org/x/sys/unix"
)

// scrollEventTime is when a pointer event with time t happened, on the
// clock frames are timed by. Wayland's and X11's event times are
// CLOCK_MONOTONIC (in ms, Gio's fling in ns): one that isn't within the
// last second, by that clock, isn't trusted.
func scrollEventTime(t time.Duration) (time.Time, bool) {
	if t <= 0 {
		return time.Time{}, false
	}
	var ts unix.Timespec
	if unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts) != nil {
		return time.Time{}, false
	}
	age := time.Duration(ts.Nano()) - t
	if age < -5*time.Millisecond || age > time.Second {
		return time.Time{}, false
	}
	return time.Now().Add(-max(0, age)), true
}
