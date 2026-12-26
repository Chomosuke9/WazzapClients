package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// senderColor is the color of a member's name in a chat, the same on their
// messages and quotes of them there, and kept by ID (names change; the ID
// doesn't). Each chat gives its members colors of its own (memberColors);
// a channel's are all the first, like WhatsApp's.
func (u *UI) senderColor(chat, id, name string) color.NRGBA {
	c := 1
	if !strings.HasSuffix(chat, "@newsletter") {
		c = u.memberColors.get(u.backend, chat, memberKey(id, name))
	}
	return u.pal.Members[c-1]
}

// layoutSenderName draws a group message's sender: their name in their
// color and, beside it, the label they gave themselves in the group, in a
// pill of that color, like WhatsApp, then an amber "Admin" pill when they
// administer the group (adminBadge). The pills keep their width and the
// name is cut short when they don't all fit.
//
// Measured on WhatsApp for Android: the label's caps are 0.85 of the
// name's and share its baseline, and the pill reaches 14 dp above that
// baseline and 4 dp below it, 6 dp past the label's sides and 4 dp after
// the name (scaled here to the 13 sp name).
func (u *UI) layoutSenderName(gtx C, m *model.Message, bg color.NRGBA) D {
	defer u.as(secretNames)()
	col := u.senderColor(m.ChatID, m.SenderID, m.Sender)
	nameStyle := u.label(13, m.Sender, col, labelOpts{weight: font.SemiBold, maxLines: 1})
	admin := u.senderAdmin(m)
	if m.SenderLabel == "" && !admin {
		return nameStyle.Layout(gtx)
	}
	gap := gtx.Dp(3)
	above, below := gtx.Dp(13), gtx.Dp(3.5)

	type pill struct {
		call       op.CallOp
		size       image.Point
		base       int // the text's baseline from its top
		pad        int
		fill, rim  color.NRGBA
		icon       *icon.Icon
		iconCol    color.NRGBA
		iconW, gap int
	}
	var pills []pill
	room := gtx.Constraints.Max.X / 2
	add := func(txt string, fg, fill, rim color.NRGBA, ic *icon.Icon) {
		pl := pill{pad: gtx.Dp(5.5), fill: fill, rim: rim, icon: ic, iconCol: fg}
		if ic != nil {
			pl.iconW, pl.gap = gtx.Dp(11), gtx.Dp(3)
			pl.pad = gtx.Dp(5)
		}
		lgtx := gtx
		lgtx.Constraints.Min = image.Point{}
		lgtx.Constraints.Max.X = max(0, room-2*pl.pad-pl.iconW-pl.gap)
		lm := op.Record(gtx.Ops)
		ld := u.label(11, txt, fg, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout(lgtx)
		pl.call = lm.Stop()
		pl.size, pl.base = ld.Size, ld.Size.Y-ld.Baseline
		room -= pl.size.X + 2*pl.pad + pl.iconW + pl.gap + gap
		pills = append(pills, pl)
	}
	if m.SenderLabel != "" {
		// The Admin pill keeps its room: a long tag is cut instead.
		reserve := 0
		if admin {
			ag := gtx
			ag.Constraints.Min = image.Point{}
			am := op.Record(gtx.Ops)
			ad := u.label(11, "Admin", color.NRGBA{}, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout(ag)
			am.Stop()
			reserve = ad.Size.X + 2*gtx.Dp(5) + gtx.Dp(11) + gtx.Dp(3) + gap
		}
		room -= reserve
		fg, fill, rim := u.labelColors(col, bg)
		add(m.SenderLabel, fg, fill, rim, nil)
		room += reserve
	}
	if admin {
		fg, fill, rim := u.adminColors(bg)
		add("Admin", fg, fill, rim, icAdminBadge)
	}
	pillsW := 0
	for _, pl := range pills {
		pillsW += gap + pl.size.X + 2*pl.pad + pl.iconW + pl.gap
	}

	ngtx := gtx
	ngtx.Constraints.Min = image.Point{}
	ngtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-pillsW)
	nm := op.Record(gtx.Ops)
	nd := nameStyle.Layout(ngtx)
	name := nm.Stop()

	// Baselines, from the top of each.
	nb := nd.Size.Y - nd.Baseline
	base := max(nb, above)
	at := func(c op.CallOp, x, y int) {
		t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		c.Add(gtx.Ops)
		t.Pop()
	}
	at(name, 0, base-nb)
	x := nd.Size.X
	for _, pl := range pills {
		x += gap
		w := pl.size.X + 2*pl.pad + pl.iconW + pl.gap
		r := image.Rect(x, base-above, x+w, base+below)
		rad := (above + below) / 2
		if pl.rim != pl.fill {
			rim := max(1, gtx.Dp(0.5))
			fillRRect(gtx, r, rad, pl.rim)
			r, rad = r.Inset(rim), rad-rim
		}
		fillRRect(gtx, r, rad, pl.fill)
		tx := x + pl.pad
		if pl.icon != nil {
			t := op.Offset(image.Pt(tx, base-above+(above+below-pl.iconW)/2)).Push(gtx.Ops)
			drawIcon(gtx, pl.icon, unit.Dp(11), pl.iconCol)
			t.Pop()
			tx += pl.iconW + pl.gap
		}
		at(pl.call, tx, base-pl.base)
		x += w
	}
	h := max(base-nb+nd.Size.Y, base+below)
	w := max(x, gtx.Constraints.Min.X)
	return D{Size: image.Pt(w, max(h, gtx.Constraints.Min.Y)), Baseline: max(h, gtx.Constraints.Min.Y) - base}
}

// labelColors are a member label's text, pill and pill edge colors for a
// sender color on a bubble of bg. On WhatsApp's dark theme the text is the
// name's color a little lighter, and the pill a deep shade of its hue (not
// the name's color seen through, which would come out grey): measured,
// about a fifth of the hue at full saturation and 55% value over the
// bubble, inside a hairline rim a touch lighter and greyer. On the light
// theme, where names are already deep, the text is the name's color and
// the pill a light wash of it, without a rim.
func (u *UI) labelColors(col, bg color.NRGBA) (text, pill, rim color.NRGBA) {
	if !u.dark {
		pill = mix(bg, col, 0.12)
		return col, pill, pill
	}
	pill = mix(bg, vivid(col, 0.55), 0.2)
	return mix(col, rgb(0xffffff), 0.18), pill, mix(pill, rgb(0xffffff), 0.06)
}

// vivid is c's hue at full saturation and value v (0-1).
func vivid(c color.NRGBA, v float32) color.NRGBA {
	r, g, b := float32(c.R), float32(c.G), float32(c.B)
	hi, lo := max(r, g, b), min(r, g, b)
	if hi == lo {
		return c
	}
	// Stretch the channels so the lowest is 0 and the highest v.
	f := func(x float32) uint8 { return uint8((x - lo) / (hi - lo) * v * 255) }
	return color.NRGBA{R: f(r), G: f(g), B: f(b), A: c.A}
}

// labelChanged gives the open chat's loaded messages of a member their new
// label.
func (u *UI) labelChanged(e model.LabelEvent) {
	if u.conv.membersFor == e.ChatID {
		u.conv.membersFor = ""       // the member list shows labels too
		u.conv.admins = adminCache{} // and says whose Admin pill is off
	}
	if u.info.open && u.info.chatID == e.ChatID {
		u.info.stale = true // read once after the batch (applyEvents)
	}
	if u.dialog.kind == dialogMemberTag && u.memberTag.chatID == e.ChatID {
		u.memberTag.stale = true // synced once after the batch (applyEvents)
	}
	if u.selected == nil || u.selected.ID != e.ChatID {
		return
	}
	for _, m := range u.msgs {
		if m.FromMe {
			continue
		}
		for _, id := range e.Members {
			if m.SenderID == id {
				m.SenderLabel = e.Label
			}
		}
	}
}
