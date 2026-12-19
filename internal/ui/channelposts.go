package ui

import (
	"image"

	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A channel's updates look as they do on WhatsApp Web: cards of one width
// down the middle, without a tail, whoever posted them; your own green.
// Under each, from its left, are the reactions and a Forward pill, which
// counts the forwards once there are any. The channel's admins see how
// many saw each one beside its time (layoutMeta).

// postMaxW is how wide a channel's update grows (WhatsApp Web's 460 px).
const postMaxW = unit.Dp(460)

// postWidth is the width of a channel's update in a row w wide.
func postWidth(gtx C, w int) int {
	return max(min(gtx.Dp(postMaxW), w-2*gtx.Dp(12)), min(w, gtx.Dp(200)))
}

// forwardsPill is the pill under a channel's update that forwards it, with
// how many forwarded it.
func (u *UI) forwardsPill(gtx C, m *model.Message) part {
	gone := m.Kind == model.KindDeleted || m.Kind == model.KindUnsupported || m.Kind == model.KindWaiting || !m.Revoked.IsZero()
	if gone || m.Receipt == model.Pending || m.Receipt == model.Failed {
		return part{}
	}
	p := u.pal
	c := u.btn("fwdpill:" + m.ChatID + "/" + m.ID)
	if c.Clicked(gtx) {
		u.openForward([]*model.Message{m})
	}
	gtx.Constraints.Min = image.Point{}
	return record(gtx, func(gtx C) D {
		return clickable(gtx, c, func(gtx C) D {
			return u.card(gtx, 13, mix(p.BubbleIn, p.Text, 0.06*u.hover(gtx, c)), func(gtx C) D {
				gtx.Constraints.Min = image.Pt(gtx.Dp(pillH)+gtx.Dp(8), gtx.Dp(pillH))
				return layout.Center.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min = image.Point{}
					return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
						if m.Forwards <= 0 {
							return iconW(icForward, 18, p.TextSecondary)(gtx)
						}
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(iconW(icForward, 18, p.TextSecondary)),
							layout.Rigid(layout.Spacer{Width: 5}.Layout),
							layout.Rigid(u.label(13, compactCount(m.Forwards), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
						)
					})
				})
			})
		})
	})
}
