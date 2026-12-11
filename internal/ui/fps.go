package ui

import (
	"fmt"
	"image"
	"slices"
	"time"

	"gioui.org/app"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// The FPS counter, for measuring: the frame rate, its lows and the app's
// own time per frame, at the top of the window, to rate how fast the app
// draws. It has no switch in Settings: run the app with WAZZAP_FPS=1.
// (It was an Extra features switch; its old pref, fps_counter, is ignored,
// or a counter left on would keep the CPU and GPU busy for good.)
//
// While it's on, the window draws frame after frame, uncapped: it asks
// for the next frame at the end of each, and Gio's patch (app.SetUncapped)
// draws it without waiting for the display's refresh. So it shows how
// many frames a second the app can draw, of whatever is on screen, not
// how many the display shows (at most its refresh rate) or how many the
// app needed (none while nothing moves). It uses all the CPU and GPU it
// gets: it's for measuring only.
//
// It times frames by the real clock, not gtx.Now, which moves by whole
// refresh intervals while frames follow each other (frameClock).

type fpsMeter struct {
	on bool
	// start is when the frame being drawn started.
	start time.Time
	// starts are the starts of the latest frames, for the frame rate.
	starts []time.Time
	// gaps are the latest intervals between frames that followed each
	// other, in ms, a ring of fpsGaps, for the lows; next is where the
	// next one goes.
	gaps []float64
	next int
	// work is the app's time in the latest frames' layout, in ms.
	work    []float64
	text    string
	textAt  time.Time
	scratch []float64
}

const fpsGaps = 3000

// pause notes that the window stopped drawing for a reason of its own
// (it lost focus, was minimized or hidden): the gap until the next frame
// isn't the app's. While the counter is on the window draws continuously,
// so any other gap, however long, is a stall and counts in the lows.
func (m *fpsMeter) pause() {
	m.start = time.Time{}
}

// begin notes that a frame starts.
func (m *fpsMeter) begin() {
	if !m.on {
		return
	}
	now := time.Now()
	if !m.start.IsZero() {
		ms := float64(now.Sub(m.start)) / float64(time.Millisecond)
		if len(m.gaps) < fpsGaps {
			m.gaps = append(m.gaps, ms)
		} else {
			m.gaps[m.next] = ms
		}
		m.next = (m.next + 1) % fpsGaps
	}
	m.start = now
	cut := 0
	for cut < len(m.starts) && now.Sub(m.starts[cut]) > time.Second {
		cut++
	}
	m.starts = append(m.starts[:0], m.starts[cut:]...)
	m.starts = append(m.starts, now)
}

// end notes that the frame's layout ended.
func (m *fpsMeter) end() {
	if !m.on || m.start.IsZero() {
		return
	}
	ms := float64(time.Since(m.start)) / float64(time.Millisecond)
	m.work = append(m.work, ms)
	if len(m.work) > 1000 {
		m.work = append(m.work[:0], m.work[len(m.work)-500:]...)
	}
}

// low is the frame rate over the slowest frac of the gaps: the average of
// their gaps, as a rate.
func (m *fpsMeter) low(sorted []float64, frac float64) float64 {
	n := max(1, int(float64(len(sorted))*frac))
	var sum float64
	for _, g := range sorted[len(sorted)-n:] {
		sum += g
	}
	return 1000 / (sum / float64(n))
}

// label is the counter's text, made again four times a second: a new
// string every frame would be shaped every frame.
func (m *fpsMeter) label() string {
	if m.text != "" && m.start.Sub(m.textAt) < 250*time.Millisecond {
		return m.text
	}
	m.textAt = m.start
	s := fmt.Sprintf("%d fps", len(m.starts))
	if len(m.gaps) >= 10 {
		m.scratch = append(m.scratch[:0], m.gaps...)
		slices.Sort(m.scratch)
		s += fmt.Sprintf(" · 1%% low %.0f · 0.1%% low %.0f", m.low(m.scratch, 0.01), m.low(m.scratch, 0.001))
	}
	if n := len(m.work); n > 0 {
		recent := m.work[max(0, n-len(m.starts)):]
		var sum, worst float64
		for _, w := range recent {
			sum += w
			worst = max(worst, w)
		}
		s += fmt.Sprintf(" · app %.1f ms (max %.1f)", sum/float64(len(recent)), worst)
	}
	m.text = s
	return s
}

// layoutFPS draws the counter at the top of the window, over everything,
// letting the pointer through.
func (u *UI) layoutFPS(gtx C) {
	m := &u.fps
	if !m.on {
		return
	}
	// The next frame, at once. Asked for here, after everything else was
	// laid out, so no row counts as animating for it (rowcache.go).
	gtx.Execute(op.InvalidateCmd{})
	p := u.pal
	gtx.Constraints.Min = image.Point{}
	c := record(gtx, func(gtx C) D {
		return layout.Inset{Left: 8, Right: 8, Top: 3, Bottom: 3}.Layout(gtx,
			u.label(unit.Sp(12), m.label(), p.Panel).Layout)
	})
	x := (gtx.Constraints.Max.X - c.size.X) / 2
	defer op.Offset(image.Pt(x, gtx.Dp(4))).Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	fillRRect(gtx, image.Rectangle{Max: c.size}, c.size.Y/2, withAlpha(p.Text, 200))
	c.at(gtx, 0, 0)
}

// setFPS turns the FPS counter, and with it uncapped frames, on or off.
func (u *UI) setFPS(on bool) {
	u.fps = fpsMeter{on: on}
	app.SetUncapped(on)
}
