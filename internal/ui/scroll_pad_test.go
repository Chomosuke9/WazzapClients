package ui

import (
	"math"
	"testing"
	"time"
)

// TestPadResample feeds a touchpad's steady swipe, 8 px every 7 ms, to a
// list drawn at 165 Hz, and checks that the list moves about as far every
// frame (as the fingers do) and follows them within a few frames: moved
// as they came, frames got one or two deltas, or none.
func TestPadResample(t *testing.T) {
	const frame = 6060 * time.Microsecond
	t0 := testNow()
	var w wheelScroll
	gap := padGapDefault
	next := t0
	var steps []float64
	moved := float32(0)
	for f := range 80 {
		now := t0.Add(time.Duration(f) * frame)
		for !next.After(now) && next.Sub(t0) < 400*time.Millisecond {
			w.addPad(next, 8, &gap)
			next = next.Add(7 * time.Millisecond)
		}
		before := w.frac
		w.padScroll(now.Add(-gap-time.Millisecond), gap)
		steps = append(steps, float64(w.frac-before))
		moved += w.frac - before
	}
	if gap < 6*time.Millisecond || gap > 8*time.Millisecond {
		t.Fatalf("measured an interval of %v, want 7 ms", gap)
	}
	// Steady from the third frame until the swipe ends.
	want := 8 * float64(frame) / float64(7*time.Millisecond)
	for i, s := range steps[3:60] {
		if math.Abs(s-want) > 0.15*want {
			t.Fatalf("frame %d moved %.2f px, want %.2f: %v", i+3, s, want, steps[:60])
		}
	}
	// It all arrives, none twice.
	if total := 8 * float32(math.Ceil(400/7.0)); math.Abs(float64(moved-total)) > 0.01 || len(w.pad) != 0 {
		t.Fatalf("moved %v of %v px, %d deltas left", moved, total, len(w.pad))
	}
}

// TestPadPause checks that a delta after the fingers stood still moves over
// one interval, not at once and not spread over the pause.
func TestPadPause(t *testing.T) {
	t0 := testNow()
	var w wheelScroll
	gap := padGapDefault
	w.addPad(t0, 10, &gap)
	w.padScroll(t0, gap)
	if w.frac != 10 {
		t.Fatalf("moved %v of the first delta", w.frac)
	}
	later := t0.Add(time.Second)
	w.addPad(later, 10, &gap)
	w.padScroll(later.Add(-gap/2), gap)
	if got := w.frac - 10; math.Abs(float64(got-5)) > 0.01 {
		t.Fatalf("half an interval into a delta after a pause moved %v px, want 5", got)
	}
}
