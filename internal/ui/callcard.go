package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/op"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// A call (model.Message.Call) is a card in its caller's bubble, as on
// WhatsApp's phones: its icon in a circle, red when it rang unanswered,
// what came of it ("Silenced voice call") and a line under it ("While in
// "Do Not Disturb"", "15 secs · 1 joined"), the time in the
// corner. Clicking it does nothing; the calls themselves are in call.go.

// callIcon is a call's icon: a phone or a camera, with an arrow in (↙) for
// a call to you and out (↗) for yours.
func callIcon(c *model.Call, fromMe bool) *icon.Icon {
	switch {
	case c.Video && fromMe:
		return icon.VideoOut
	case c.Video:
		return icon.VideoIn
	case fromMe:
		return icon.PhoneOut
	}
	return icon.PhoneIn
}

// layoutCallCard draws m's call card, w wide (0 for as wide as it needs),
// with room in its bottom right corner for the time, metaSize.
func (u *UI) layoutCallCard(gtx C, m *model.Message, w int, metaSize image.Point, bg, textCol, secondary color.NRGBA) D {
	p := u.pal
	if u.dark {
		bg = mix(bg, rgb(0xffffff), 0.1)
	} else {
		bg = mix(bg, rgb(0x000000), 0.05)
	}
	c := m.Call
	mark := textCol
	if c.Missed(m.FromMe) {
		mark = p.Danger
	}
	pad, circle, gap := gtx.Dp(10), gtx.Dp(42), gtx.Dp(11)
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	lgtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-2*pad-circle-gap)
	title := record(lgtx, u.label(15.7, c.Title(m.FromMe), textCol, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout)
	detail := part{}
	if s := c.Detail(m.FromMe); s != "" {
		dgtx := lgtx
		dgtx.Constraints.Max.X = max(0, lgtx.Constraints.Max.X-metaSize.X-gtx.Dp(10))
		detail = record(dgtx, u.label(14.2, s, secondary, labelOpts{maxLines: 1}).Layout)
	}
	textH := title.size.Y + detail.size.Y
	if w == 0 {
		textW := max(title.size.X, detail.size.X+gtx.Dp(10)+metaSize.X)
		w = max(gtx.Dp(200), pad+circle+gap+textW+gtx.Dp(8))
		w = min(w, gtx.Constraints.Max.X)
	}
	h := max(circle, textH) + 2*pad
	if detail.size.Y == 0 {
		h = max(h, circle+pad+metaSize.Y+gtx.Dp(5)) // the time under the title
	}
	fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(7), bg)
	cy := h / 2
	fillCircle(gtx, image.Pt(pad+circle/2, cy), circle/2, mix(bg, p.Text, 0.07))
	is := gtx.Dp(22)
	t := op.Offset(image.Pt(pad+(circle-is)/2, cy-is/2)).Push(gtx.Ops)
	callIcon(c, m.FromMe).Layout(gtx, 22, mark)
	t.Pop()
	x := pad + circle + gap
	y := (h - textH) / 2
	title.at(gtx, x, y)
	detail.at(gtx, x, y+title.size.Y)
	return D{Size: image.Pt(w, h)}
}
