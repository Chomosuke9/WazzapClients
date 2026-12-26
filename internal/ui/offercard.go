package ui

import (
	"image"
	"image/color"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// An offer (model.Message.Offer) is a card in its bubble, as on WhatsApp's
// phones: under the message's header and over its text, a tag in a circle,
// the offer's title, when it ends and its code. Clicking it copies the
// code, or opens the link of one without.

// offerOut is how far the card sticks out past the bubble's text.
const offerOut = unit.Dp(4)

// offerEnds is an offer's second line: "Ends today at 01:19".
func offerEnds(o *model.Offer, now time.Time) string {
	switch {
	case o.Ends.IsZero():
		return ""
	case !now.Before(o.Ends):
		return "Offer ended"
	}
	return "Ends " + command.Day(o.Ends, now) + " at " + daytime.Format(o.Ends.In(now.Location()))
}

// layoutOffer draws an offer's card, w wide (0 for as wide as it needs).
func (u *UI) layoutOffer(gtx C, o *model.Offer, w int, bg, textCol, secondary color.NRGBA) D {
	card := mix(bg, textCol, 0.11)
	pad, circle, gap := gtx.Dp(12), gtx.Dp(48), gtx.Dp(10)
	x := pad + circle + gap
	limit := gtx.Constraints.Max.X
	if w > 0 {
		limit = w
	}
	tg := gtx
	tg.Constraints = layout.Constraints{Max: image.Pt(max(0, limit-x-pad), 1<<20)}
	var lines []part
	textW, textH := 0, 0
	add := func(size unit.Sp, s string, col color.NRGBA, op labelOpts) {
		if s == "" {
			return
		}
		l := record(tg, u.label(size, s, col, op).Layout)
		lines = append(lines, l)
		textW, textH = max(textW, l.size.X), textH+l.size.Y
	}
	title := o.Text
	if title == "" {
		title = "Offer"
	}
	add(15.5, title, textCol, labelOpts{weight: font.Medium, maxLines: 2})
	add(14, offerEnds(o, u.now()), textCol, labelOpts{maxLines: 1})
	switch {
	case o.Code != "":
		add(14, "Code: "+o.Code, secondary, labelOpts{maxLines: 1})
	case o.URL != "":
		add(14, o.URL, secondary, labelOpts{maxLines: 1})
	}
	if w == 0 {
		w = min(limit, x+textW+pad)
	}
	h := max(circle, textH) + 2*gtx.Dp(11)
	fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(8), card)
	fillCircle(gtx, image.Pt(pad+circle/2, h/2), circle/2, mix(card, bg, 0.35))
	is := gtx.Dp(24)
	t := op.Offset(image.Pt(pad+(circle-is)/2, (h-is)/2)).Push(gtx.Ops)
	drawIcon(gtx, icOffer, 24, textCol)
	t.Pop()
	y := (h - textH) / 2
	for _, l := range lines {
		l.at(gtx, x, y)
		y += l.size.Y
	}
	return D{Size: image.Pt(w, h)}
}

// offerClicked copies the code of m's offer, or opens its link, when its
// card was clicked.
func (u *UI) offerClicked(gtx C, m *model.Message) {
	if !u.btn("offer:" + m.ID).Clicked(gtx) {
		return
	}
	if m.Offer.Code != "" {
		u.pendingCopy = m.Offer.Code
		u.toast("Code copied")
	} else if !openURL(m.Offer.URL) {
		u.toast("Couldn't open the link.")
	}
}
