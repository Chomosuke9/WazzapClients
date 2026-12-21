package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// editMsgPanel is the Edit message window: its title and X, the message
// on the chat's wallpaper, and the composer's editor holding its text with
// an emoji button and a check that saves.
func (u *UI) editMsgPanel(gtx C) D {
	p := u.pal
	c := &u.conv
	m := c.edit.msg
	if u.btn("editmsg:close").Clicked(gtx) {
		u.closeDialog()
	}
	if m != nil && u.btn("editmsg:save").Clicked(gtx) && u.dialog.isOpen() {
		u.finishEdit()
	}
	if u.btn("editmsg:emoji").Clicked(gtx) {
		u.openPicker(pickComposer, nil)
	}
	w := min(gtx.Dp(660), gtx.Constraints.Max.X-gtx.Dp(32))
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y-gtx.Dp(48))}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return vcenter(gtx, gtx.Dp(68), func(gtx C) D {
				return layout.Inset{Left: 12, Right: 20}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("editmsg:close"), icClose, 40, 24, p.IconStrong) }),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(1, u.label(18, "Edit message", p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
					)
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			if m == nil {
				return D{}
			}
			return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D { return u.editMsgPreview(gtx, m) })
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 16, Bottom: 24}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				rec := op.Record(gtx.Ops)
				dims := layout.Flex{Alignment: layout.End}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						gtx.Constraints.Min.Y = 0
						return u.layoutComposerEditor(gtx, "Type a message")
					}),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(func(gtx C) D {
						return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx C) D {
							return u.iconButton(gtx, u.btn("editmsg:emoji"), icEmoji, 40, 26, p.TextSecondary)
						})
					}),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx C) D {
						return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
							b := u.btn("editmsg:save")
							sz := gtx.Dp(48)
							return clickable(gtx, b, func(gtx C) D {
								fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(p.Green, p.Text, 0.1*u.hover(gtx, b)))
								return centerIn(gtx, sz, iconW(icTick, 26, p.OnGreen))
							})
						})
					}),
				)
				rec.Stop().Add(gtx.Ops)
				line := gtx.Dp(2)
				fillRect(gtx, image.Rect(0, dims.Size.Y+gtx.Dp(6)-line, dims.Size.X, dims.Size.Y+gtx.Dp(6)), p.Green)
				return D{Size: image.Pt(dims.Size.X, dims.Size.Y+gtx.Dp(6))}
			})
		}),
	)
}

// editMsgPreview is the message on the chat's wallpaper, as it stands
// before the edit.
func (u *UI) editMsgPreview(gtx C, m *model.Message) D {
	c := u.chatByID(m.ChatID)
	if c == nil {
		c = &model.Chat{ID: m.ChatID}
	}
	if tp := u.chatPalette(c); tp != u.pal {
		old := u.pal
		u.pal = tp
		defer func() { u.pal = old }()
	}
	w := gtx.Constraints.Max.X
	pad := gtx.Dp(32)
	maxW := max(w-2*pad, gtx.Dp(120))
	bgtx := gtx.Disabled()
	bgtx.Constraints = layout.Constraints{Max: image.Pt(maxW, gtx.Dp(2000))}
	bub := record(bgtx, func(gtx C) D { return u.layoutBubble(gtx, c, m, true, maxW) })
	h := max(gtx.Dp(300), bub.size.Y+2*pad)
	h = min(h, max(bub.size.Y+2*pad, gtx.Constraints.Max.Y))
	wgtx := gtx
	wgtx.Constraints = layout.Exact(image.Pt(w, h))
	defer clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(6)).Push(gtx.Ops).Pop()
	u.layoutWallpaper(wgtx)
	bub.at(gtx, (w-bub.size.X)/2+gtx.Dp(40), (h-bub.size.Y)/2)
	return D{Size: image.Pt(w, h)}
}
