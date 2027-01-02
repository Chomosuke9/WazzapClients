package ui

import (
	"gioui.org/layout"
	"gioui.org/text"
)

// layoutCallsList draws the Calls page. Calls show in their chats
// (callcard.go) and aren't listed here, so it only says where to call from.
func (u *UI) layoutCallsList(gtx C) D {
	p := u.pal
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.pageHeader(gtx, "Calls")
		}),
		layout.Rigid(func(gtx C) D {
			return u.sectionLabel(gtx, "Recent", layout.Inset{Left: 27, Top: 20, Bottom: 22}, labelOpts{maxLines: 1})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 27, Right: 27}.Layout(gtx, func(gtx C) D {
				l := u.label(15.2, "Call someone with the buttons at the top of their chat. Calls show in their chats.",
					p.TextSecondary, labelOpts{align: text.Start})
				l.MaxLines = 0
				return l.Layout(gtx)
			})
		}),
	)
}
