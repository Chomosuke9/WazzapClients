package ui

import (
	"math"
	"testing"
	"time"
)

// TestWheelReverseKeepsSpeed checks that a notch turning a glide around
// starts the new one at the speed the list had, rather than clamping its
// curve and slowing the list at once.
func TestWheelReverseKeepsSpeed(t *testing.T) {
	var w wheelScroll
	t0 := testNow()
	w.retarget(t0, 120, 1)
	at := t0.Add(96 * time.Millisecond)
	_, rate := w.progress(at)
	before := rate * float64(w.dist)
	w.retarget(at, -120, 1)
	_, rate = w.progress(at)
	after := rate * float64(w.dist)
	if before <= 0 || math.Abs(after-before) > before*0.02 {
		t.Fatalf("speed %.0f px/s before the notch, %.0f after", before, after)
	}
}
