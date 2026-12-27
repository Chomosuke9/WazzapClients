package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A payment message's card (model.Message.Payment), over its text as
// WhatsApp's apps draw it: an order like a receipt, with its ID, its items
// and its total between dashed lines, or whose Pix key it is and the key.

// layoutPayment draws a payment's card, w wide (0 for as wide as it needs).
func (u *UI) layoutPayment(gtx C, o *model.Payment, w int, bg, textCol, secondary color.NRGBA) D {
	card := mix(bg, textCol, 0.11)
	if o.Pix {
		return u.layoutPix(gtx, o, w, card, bg, textCol, secondary)
	}
	pad, gap := gtx.Dp(14), gtx.Dp(10)
	limit := gtx.Constraints.Max.X
	if w > 0 {
		limit = w
	}
	tg := gtx
	tg.Constraints = layout.Constraints{Max: image.Pt(max(0, limit-2*pad), 1<<20)}
	label := func(size unit.Sp, s string, col color.NRGBA, op labelOpts) part {
		if s == "" {
			return part{}
		}
		return record(tg, u.label(size, s, col, op).Layout)
	}
	ref := ""
	if o.Ref != "" {
		ref = "CHARGE #" + strings.ToUpper(o.Ref)
	}
	head := label(11.5, ref, secondary, labelOpts{weight: font.Medium, maxLines: 1})
	if o.Title == "" { // a total alone
		total := label(26, o.Total, textCol, labelOpts{weight: font.Medium, maxLines: 1})
		if w == 0 {
			w = min(limit, max(total.size.X, head.size.X)+2*pad)
		}
		h := 2*gtx.Dp(18) + total.size.Y
		if head.size.Y > 0 {
			h += head.size.Y + gtx.Dp(4)
		}
		fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(8), card)
		y := gtx.Dp(18)
		if head.size.Y > 0 {
			head.at(gtx, (w-head.size.X)/2, y)
			y += head.size.Y + gtx.Dp(4)
		}
		total.at(gtx, (w-total.size.X)/2, y)
		return D{Size: image.Pt(w, h)}
	}
	title := label(15, o.Title, textCol, labelOpts{weight: font.Medium, maxLines: 3})
	detail := label(13, o.Detail, secondary, labelOpts{maxLines: 1})
	sum := label(14.5, "Total", textCol, labelOpts{maxLines: 1})
	total := label(15.5, o.Total, textCol, labelOpts{weight: font.Bold, maxLines: 1})
	if w == 0 {
		w = min(limit, max(head.size.X, title.size.X, detail.size.X, sum.size.X+gtx.Dp(28)+total.size.X)+2*pad)
	}
	h := gtx.Dp(12)
	if head.size.Y > 0 {
		h += head.size.Y + 2*gap
	}
	h += title.size.Y + detail.size.Y + 2*gap + total.size.Y + gtx.Dp(12)
	fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(8), card)
	dashes := func(y int) {
		dash, thick := gtx.Dp(4), max(1, gtx.Dp(1))
		for x := pad; x < w-pad; x += 2 * dash {
			fillRect(gtx, image.Rect(x, y, min(x+dash, w-pad), y+thick), mix(card, textCol, 0.28))
		}
	}
	y := gtx.Dp(12)
	if head.size.Y > 0 {
		head.at(gtx, pad, y)
		y += head.size.Y + gap
		dashes(y)
		y += gap
	}
	title.at(gtx, pad, y)
	y += title.size.Y
	detail.at(gtx, pad, y)
	y += detail.size.Y + gap
	dashes(y)
	y += gap
	sum.at(gtx, pad, y+(total.size.Y-sum.size.Y)/2)
	total.at(gtx, w-pad-total.size.X, y)
	return D{Size: image.Pt(w, h)}
}

// layoutPix is a Pix key's card.
func (u *UI) layoutPix(gtx C, o *model.Payment, w int, card, bg, textCol, secondary color.NRGBA) D {
	pad, circle, gap := gtx.Dp(12), gtx.Dp(44), gtx.Dp(12)
	x := pad + circle + gap
	limit := gtx.Constraints.Max.X
	if w > 0 {
		limit = w
	}
	tg := gtx
	tg.Constraints = layout.Constraints{Max: image.Pt(max(0, limit-x-pad), 1<<20)}
	name := record(tg, u.label(15.5, o.Title, textCol, labelOpts{weight: font.Medium, maxLines: 2}).Layout)
	key := record(tg, u.label(13.5, o.Detail, secondary, labelOpts{maxLines: 2}).Layout)
	if w == 0 {
		w = min(limit, x+max(name.size.X, key.size.X)+pad)
	}
	h := max(circle, name.size.Y+key.size.Y) + 2*pad
	fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(8), card)
	fillCircle(gtx, image.Pt(pad+circle/2, h/2), circle/2, mix(card, bg, 0.35))
	is := gtx.Dp(22)
	t := op.Offset(image.Pt(pad+(circle-is)/2, (h-is)/2)).Push(gtx.Ops)
	drawIcon(gtx, icKey, 22, textCol)
	t.Pop()
	y := (h - name.size.Y - key.size.Y) / 2
	name.at(gtx, x, y)
	key.at(gtx, x, y+name.size.Y)
	return D{Size: image.Pt(w, h)}
}
