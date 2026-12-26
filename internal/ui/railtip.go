package ui

import (
	"image"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
)

// The names of the rail's buttons, shown beside the one under the pointer
// like WhatsApp Web's tooltips.

const (
	// tipDelay is how long the pointer rests on a button before its name
	// shows, and tipWarm how soon after one hid the next shows at once: the
	// pointer going down the rail reads the names without waiting at each.
	tipDelay = 400 * time.Millisecond
	tipWarm  = 200 * time.Millisecond
	durTip   = 100 * time.Millisecond
)

// railTip is the tooltip of the rail's button under the pointer.
type railTip struct {
	c    *widget.Clickable // the button under the pointer, or nil
	from time.Time         // since when
	at   time.Time         // when its name shows
	gone time.Time         // when the last one that showed hid
	// pressed hides the name until the pointer leaves the button: a click
	// opens what it named.
	pressed bool
	fade    tween
}

// layoutRailTip shows name to the right of rail button c, sz px across and
// drawn at the origin, once the pointer has rested on it.
func (u *UI) layoutRailTip(gtx C, c *widget.Clickable, sz int, name string) {
	t := &u.rail.tip
	showing := t.c != nil && !t.pressed && !gtx.Now.Before(t.at)
	if !c.Hovered() {
		if t.c == c {
			if showing {
				t.gone = gtx.Now
			}
			t.c = nil
		}
		return
	}
	if t.c != c {
		warm := showing || !t.gone.IsZero() && gtx.Now.Sub(t.gone) < tipWarm
		*t = railTip{c: c, from: gtx.Now, at: gtx.Now.Add(tipDelay)}
		if warm {
			t.at = gtx.Now
			t.fade.snap(true)
		}
	}
	// Not Pressed: a quick click is over by the frame that hears of it.
	if h := c.History(); len(h) > 0 && !h[len(h)-1].Start.Before(t.from) {
		t.pressed = true
	}
	if t.pressed {
		return
	}
	if gtx.Now.Before(t.at) {
		gtx.Execute(op.InvalidateCmd{At: t.at})
		return
	}
	v := t.fade.step(gtx, true, durTip)
	// Over the panels, which are drawn after the rail.
	m := op.Record(gtx.Ops)
	u.drawRailTip(gtx, sz, name, v)
	op.Defer(gtx.Ops, m.Stop())
}

// drawRailTip draws the tooltip in WhatsApp Web's colors, which are the
// toasts': light on the dark theme and dark on the light one.
func (u *UI) drawRailTip(gtx C, sz int, name string, v float32) {
	p := u.pal
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(300), gtx.Dp(100))} // the rail is narrower
	txt := record(gtx, func(gtx C) D {
		return layout.Inset{Left: 9, Right: 9, Top: 5, Bottom: 5}.Layout(gtx,
			u.label(14, name, p.ToastText, labelOpts{maxLines: 1}).Layout)
	})
	x, y := sz+gtx.Dp(4), (sz-txt.size.Y)/2
	r := image.Rectangle{Max: txt.size}.Add(image.Pt(x, y))
	defer pushFx(gtx, v, moveBy(0, 0)).Pop()
	fillRRect(gtx, r.Add(image.Pt(0, gtx.Dp(1))).Inset(-gtx.Dp(1)), gtx.Dp(4), p.Shadow)
	fillRRect(gtx, r, gtx.Dp(3), p.Toast)
	txt.at(gtx, x, y)
}
