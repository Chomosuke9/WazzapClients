package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

// TestWheelReverseGlides checks that a notch turning a glide around starts
// the list still moving the old way, and takes a glide's full time: kept
// at the list's speed, it was shortened to 50 ms.
func TestWheelReverseGlides(t *testing.T) {
	var w wheelScroll
	t0 := testNow()
	w.retarget(t0, 120, 1)
	at := t0.Add(96 * time.Millisecond)
	w.retarget(at, -120, 1)
	if _, rate := w.progress(at); rate*float64(w.dist) <= 0 {
		t.Errorf("the list stops dead as the notch turns it around (rate %v)", rate)
	}
	if want := wheelDuration(w.dist); w.dur < want {
		t.Errorf("the way back takes %.0f ms, want %.0f", w.dur*1000, want*1000)
	}
}

// TestWheelReverseShortList scrolls a list that has less than a notch to
// scroll away from either end and back mid-glide: the way back must take
// a glide's time, not a few frames (it read as a jump to the end).
func TestWheelReverseShortList(t *testing.T) {
	for _, toEnd := range []bool{false, true} {
		u := &UI{pal: &lightPalette}
		var l widget.List
		l.Axis = layout.Vertical
		const n, w, h, rh = 13, 400, 300, 26 // 38 px to scroll
		if toEnd {
			l.Position.First = n
		}
		var ops op.Ops
		var r input.Router
		now := testNow()
		const step = 6 * time.Millisecond
		frame := func() {
			ops.Reset()
			gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(w, h)), Now: now}
			u.scrollList(gtx, &l, n, func(gtx C, i int) D { return D{Size: image.Pt(w, rh)} })
			r.Frame(&ops)
			now = now.Add(step)
		}
		at := func() int { return l.Position.First*rh + l.Position.Offset }
		wheel := func(d float32) {
			r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(100, 100), Scroll: f32.Pt(0, d)})
		}
		frame()
		frame()
		end := at()
		d := float32(120)
		if toEnd {
			d = -120
		}
		wheel(d)
		for range 6 {
			frame()
		}
		wheel(-d)
		frames := 0
		for ; at() != end && frames < 100; frames++ {
			frame()
		}
		if back := time.Duration(frames) * step; back < 100*time.Millisecond || back > 400*time.Millisecond {
			t.Errorf("from the end at %d, back in %v", end, back)
		}
	}
}
