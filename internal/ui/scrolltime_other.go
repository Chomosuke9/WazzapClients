//go:build !linux

package ui

import "time"

// scrollEventTime reports false: this system's scroll events are moved
// as they come (see padScroll).
func scrollEventTime(time.Duration) (time.Time, bool) { return time.Time{}, false }
