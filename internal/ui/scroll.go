package ui

import (
	"math"
	"runtime"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
)

// Smooth wheel scrolling. Gio's List moves by a whole wheel notch (120px on
// Windows) in one frame. wheelList takes the wheel events before the list
// (and its scrollbar) does and glides the list to where the notches point,
// as a browser does: WhatsApp Web's lists scroll natively, and Chrome,
// where most people run it, eases each notch in and out along CSS's
// ease-in-out curve, in 100 to 200 ms. A notch that comes mid-glide starts
// a new curve to the new target from the speed the list has, so a
// spinning wheel glides on instead of lurching at each notch (Chromium's
// cc/animation/scroll_offset_animation_curve.cc: kInverseDelta durations,
// EaseInOutWithInitialSlope). Touchpads already scroll smoothly and move
// the list at once, as notches do with Smooth scrolling off (perf.go).
// Touch drags still go to the list.
//
// It used to be a critically damped spring, whose speed peaked 30 ms into
// a notch and then crawled to a stop for 300 ms more: a lunge, then a
// drift that read as sluggish.

// The ease-in-out curve's control points' x; the second's y is 1, the
// first's 0 when the list starts at rest (cubic-bezier(0.42, 0, 0.58, 1)).
const wheelX1, wheelX2 = 0.42, 0.58

// wheelDuration is how long a glide of dp takes: 12 frames of 60 Hz up to
// 120 dp, down to 6 from 480 dp, as Chrome's.
func wheelDuration(dp float32) float64 {
	frames := math.Max(6, math.Min(12, 14-math.Abs(float64(dp))/60))
	return frames / 60
}

// wheelLead is the time a scroll's first frame moves the glide by. It is
// shorter than any display's frame interval (4.2 ms at 240 Hz), so the
// first step is never bigger than the ones after it.
const wheelLead = 4 * time.Millisecond

// wheelScroll is a list's wheel scroll in motion. Only lists that are
// moving have one.
type wheelScroll struct {
	left float32 // px from where the list really is to the target, positive towards the end
	// frac is how far the list really is past its whole-pixel offset:
	// it moves by whole pixels and carries the rest.
	frac float32
	// The glide: from start, dist px over dur seconds along the curve
	// whose first control point's y is y1; moved is how much of it the
	// list has covered.
	start time.Time
	dur   float64
	dist  float32
	y1    float64
	moved float32
	at    layout.Position // where the last frame left the list
}

// bezier is one coordinate of a cubic Bézier curve from 0 to 1 with
// control points a and b, at s, and its derivative.
func bezier(a, b, s float64) (v, d float64) {
	r := 1 - s
	v = 3*a*s*r*r + 3*b*s*s*r + s*s*s
	d = 3*a*r*r + 6*(b-a)*s*r + 3*(1-b)*s*s
	return v, d
}

// curveAt returns the curve's parameter s where its x is u.
func curveAt(u float64) float64 {
	s := u
	for range 8 {
		x, dx := bezier(wheelX1, wheelX2, s)
		if math.Abs(x-u) < 1e-7 || dx < 1e-6 {
			break
		}
		s = min(1, max(0, s-(x-u)/dx))
	}
	return s
}

// progress returns the share of the glide covered at t, and its rate per
// second.
func (w *wheelScroll) progress(t time.Time) (p, rate float64) {
	if w.dur <= 0 {
		return 1, 0
	}
	u := t.Sub(w.start).Seconds() / w.dur
	if u >= 1 {
		return 1, 0
	}
	u = max(0, u)
	s := curveAt(u)
	y, dy := bezier(w.y1, 1, s)
	_, dx := bezier(wheelX1, wheelX2, s)
	if dx > 1e-6 {
		rate = dy / dx / w.dur
	}
	return y, rate
}

// advance moves the glide on to t, carrying what it covered into frac.
func (w *wheelScroll) advance(t time.Time) {
	p, _ := w.progress(t)
	at := float32(p) * w.dist
	if p >= 1 {
		at = w.dist
	}
	w.frac += at - w.moved
	w.moved = at
	w.left = w.dist - w.moved
}

// retarget starts a glide at t that covers what was left and d px more,
// from the speed the list has (px a second, pxPerDp px to a dp).
func (w *wheelScroll) retarget(t time.Time, d, pxPerDp float32) {
	_, rate := w.progress(t)
	vel := rate * float64(w.dist)
	w.advance(t)
	w.start, w.moved = t, 0
	w.dist = w.left + d
	w.left = w.dist
	w.dur = wheelDuration(w.dist / pxPerDp)
	w.y1 = 0
	if math.Abs(float64(w.dist)) < 1 {
		return
	}
	// The curve's slope at its start is y1/x1 times the average speed.
	// Faster than the curve can start, shorten it rather than overshoot:
	// either way, since a notch that turns the list around starts it
	// still moving the old way (a negative slope).
	slope := vel * w.dur / float64(w.dist)
	if math.Abs(slope*wheelX1) > 1 {
		w.dur = max(0.05, math.Abs(float64(w.dist)/(vel*wheelX1)))
		slope = vel * w.dur / float64(w.dist)
	}
	w.y1 = min(1, max(-1, slope*wheelX1))
}

// done reports whether the glide has ended by t.
func (w *wheelScroll) done(t time.Time) bool {
	return w.dur <= 0 || t.Sub(w.start).Seconds() >= w.dur
}

// wheelNotch reports whether a scroll of d px comes from a mouse wheel's
// notches, which are eased in. Windows sends multiples of 120 for those,
// and any amount from a precision touchpad. Other systems' deltas are all
// eased.
func wheelNotch(d float32) bool {
	return runtime.GOOS != "windows" || math.Mod(float64(d), 120) == 0
}

// wheelList lays out list l with lay, smoothing its mouse wheel scrolling.
func (u *UI) wheelList(gtx C, l *layout.List, lay layout.Widget) D {
	if l.Axis != layout.Vertical {
		return lay(gtx)
	}
	if u.wheels == nil {
		u.wheels = make(map[*layout.List]*wheelScroll)
	}
	w := u.wheels[l]
	if w != nil && l.Position != w.at {
		// Moved by something else (a jump to a message, a chat switch).
		delete(u.wheels, l)
		w = nil
	}

	// Claim only what the list can still scroll, so wheel events at its
	// ends go on to whatever is under it. The list clamps the rest.
	var ahead float32 // px still to move
	if w != nil {
		ahead = w.left + w.frac
	}
	pos := l.Position
	rng := pointer.ScrollRange{Min: -1e6, Max: 1e6}
	if pos.First == 0 {
		rng.Min = -max(0, pos.Offset+int(ahead))
	}
	if !pos.BeforeEnd {
		rng.Max = max(0, -int(ahead))
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: l, Kinds: pointer.Scroll, ScrollY: rng})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok || e.Kind != pointer.Scroll || e.Scroll.Y == 0 {
			continue
		}
		u.scrollInput = gtx.Now // see rowcache.go
		if w == nil {
			w = &wheelScroll{start: gtx.Now.Add(-wheelLead), at: l.Position}
			u.wheels[l] = w
		}
		if wheelNotch(e.Scroll.Y) && perf.smoothScroll && !gtx.Now.IsZero() {
			start := gtx.Now
			if w.dur == 0 {
				start = w.start // a new glide: lead into it
			}
			w.retarget(start, e.Scroll.Y, max(gtx.Metric.PxPerDp, 0.1))
		} else {
			w.frac += e.Scroll.Y
		}
	}

	if w != nil {
		w.advance(gtx.Now)
		done := gtx.Now.IsZero() || w.done(gtx.Now)
		if done {
			w.frac += w.left
			w.left = 0
		}
		if d := int(math.Round(float64(w.frac))); d != 0 {
			if d < 0 && l.ScrollToEnd && !l.Position.BeforeEnd {
				// Let go of the end, or the list snaps back to it.
				l.Position.BeforeEnd = true
			}
			l.Position.Offset += d
			w.frac -= float32(d)
		}
		if done {
			delete(u.wheels, l)
			w = nil
		} else {
			gtx.Execute(op.InvalidateCmd{})
		}
	}

	dims := lay(gtx)

	if w != nil {
		atStart := l.Position.First == 0 && l.Position.Offset <= 0
		atEnd := !l.Position.BeforeEnd
		if ahead := w.left + w.frac; atStart && ahead < 0 || atEnd && ahead > 0 {
			delete(u.wheels, l)
		}
		w.at = l.Position
	}
	// On top of the list, so the wheel reaches this first; clicks pass.
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, l)
	return dims
}

// keepVisible scrolls list l, whose rows have one height and of which
// rows show at once, just enough that row i shows whole: a picker's
// highlighted row as the arrow keys move it.
func keepVisible(l *layout.List, i, rows int) {
	p := &l.Position
	switch {
	case i < p.First || i == p.First && p.Offset > 0:
		p.First, p.Offset = i, 0
	case i >= p.First+rows:
		p.First, p.Offset = i-rows+1, 0
	}
}
