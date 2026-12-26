// Package daytime writes times of day as the system does: "15:04" on a
// 24-hour clock, "3:04 PM" on a 12-hour one.
//
// It's for what the user reads. A time that is parsed again, or sent to
// others, stays on the 24-hour clock.
package daytime

import (
	"sync/atomic"
	"time"
)

var twelve atomic.Bool // backends word times on goroutines of their own

// SetTwelve picks the 12-hour clock or the 24-hour one (the default) and
// reports whether that changed it.
func SetTwelve(on bool) (changed bool) { return twelve.Swap(on) != on }

// Layout is the time of day's layout, for time.Time's Format.
func Layout() string {
	if twelve.Load() {
		return "3:04 PM"
	}
	return "15:04"
}

// Format writes t's time of day, in t's own time zone.
func Format(t time.Time) string { return t.Format(Layout()) }
