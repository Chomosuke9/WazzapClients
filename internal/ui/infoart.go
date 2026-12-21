package ui

import (
	"image"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// Pictures at the top of the info panel's Disappearing messages and
// Restricted chat pages, as WhatsApp Web has (drawn here: a picture of
// its own, in the same spirit), and their Learn more links.

// infoArt centres a picture px tall at the top of a page.
func (u *UI) infoArt(draw func(gtx C, px int)) layout.Widget {
	return func(gtx C) D {
		px := gtx.Dp(132)
		w := gtx.Constraints.Max.X
		t := op.Offset(image.Pt((w-px)/2, gtx.Dp(20))).Push(gtx.Ops)
		draw(gtx, px)
		t.Pop()
		return D{Size: image.Pt(w, px+gtx.Dp(36))}
	}
}

// restrictedArt is a green chat bubble with a lock, on a soft circle.
func (u *UI) restrictedArt(gtx C, px int) {
	p := u.pal
	fillCircle(gtx, image.Pt(px/2, px/2), px/2, faded(p.Green, 0.16))
	b := image.Rect(px*22/100, px*28/100, px*78/100, px*68/100)
	fillRRect(gtx, b, px/12, p.Green)
	// The bubble's tail, at its bottom left.
	pt := func(x, y int) f32.Point { return f32.Pt(float32(x), float32(y)) }
	var tail clip.Path
	tail.Begin(gtx.Ops)
	tail.MoveTo(pt(b.Min.X+px/10, b.Max.Y-1))
	tail.LineTo(pt(b.Min.X+px/22, b.Max.Y+px/9))
	tail.LineTo(pt(b.Min.X+px/4, b.Max.Y-1))
	tail.Close()
	paint.FillShape(gtx.Ops, p.Green, clip.Outline{Path: tail.End()}.Op())
	ic := px * 22 / 100
	t := op.Offset(image.Pt((b.Min.X+b.Max.X-ic)/2, (b.Min.Y+b.Max.Y-ic)/2)).Push(gtx.Ops)
	iconW(icLock, gtx.Metric.PxToDp(ic), p.OnGreen)(gtx)
	t.Pop()
}

// timerArt is the disappearing messages' timer, large, on a soft circle.
func (u *UI) timerArt(gtx C, px int) {
	p := u.pal
	fillCircle(gtx, image.Pt(px/2, px/2), px/2, faded(p.Green, 0.16))
	g := px * 62 / 100
	t := op.Offset(image.Pt((px-g)/2, (px-g)/2)).Push(gtx.Ops)
	drawDisappearingIcon(gtx, g, p.Green)
	t.Pop()
}

// learnMore is a green Learn more that opens WhatsApp's help pages.
func (u *UI) learnMore(key string, top, bottom float32) layout.Widget {
	return func(gtx C) D {
		p := u.pal
		c := u.btn(key)
		if c.Clicked(gtx) {
			u.openLink(helpCentreURL)
		}
		return layout.Inset{Left: infoPadX, Top: unit.Dp(top), Bottom: unit.Dp(bottom)}.Layout(gtx, func(gtx C) D {
			return clickable(gtx, c, u.label(14, "Learn more", p.Green).Layout)
		})
	}
}
