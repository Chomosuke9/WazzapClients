package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// emptyState draws WhatsApp's empty page: a green icon in a soft green
// circle, a title and a line under it, centred in the width given and
// top from the top. Our own icons stand in for WhatsApp's art.
func (u *UI) emptyState(gtx C, ic *icon.Icon, title, sub string, top unit.Dp) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Inset{Top: top, Left: 32, Right: 32, Bottom: 24}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				d := gtx.Dp(96)
				fillCircle(gtx, image.Pt(d/2, d/2), d/2, withAlpha(p.Green, 0x26))
				return centerIn(gtx, d, iconW(ic, 44, p.Green))
			}),
			layout.Rigid(layout.Spacer{Height: 20}.Layout),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.label(17, title, p.Text, labelOpts{weight: font.Medium, align: text.Middle}).Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx C) D {
				if sub == "" {
					return D{}
				}
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				l := u.label(14.5, sub, p.TextSecondary, labelOpts{align: text.Middle})
				l.MaxLines = 0
				return l.Layout(gtx)
			}),
		)
	})
}

// layoutFilterEmpty is the chat list's empty page when a filter chip
// finds nothing, as WhatsApp draws it, with a green action under it.
func (u *UI) layoutFilterEmpty(gtx C) (D, bool) {
	var ic *icon.Icon
	var title, sub, action string
	var run func()
	all := func() { u.sidebar.filter, u.sidebar.listID = filterAll, "" }
	switch u.sidebar.filter {
	case filterFavorites:
		ic, title, sub, action = icHeart, "Add to Favourites",
			"Make it easy to find the people and groups that matter most across WhatsApp.", "Add to Favourites"
		run = u.openFavPicker
	case filterUnread:
		ic, title, sub, action, run = icChats, "No unread chats", "", "View all chats", all
	case filterGroups:
		ic, title, sub, action, run = icGroupsFill, "No group chats", "", "View all chats", all
	case filterList:
		ic, title, sub, action, run = icChats, "No chats in this list", "", "View all chats", all
	default:
		return D{}, false
	}
	if u.btn("filterempty:action").Clicked(gtx) {
		run()
	}
	p := u.pal
	top := unit.Dp(max(24, gtx.Metric.PxToDp(gtx.Constraints.Max.Y)/2-180))
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.emptyState(gtx, ic, title, sub, top) }),
		layout.Rigid(func(gtx C) D {
			c := u.btn("filterempty:action")
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.N.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = 0
				return clickable(gtx, c, func(gtx C) D {
					return layout.UniformInset(8).Layout(gtx,
						u.label(15, action, p.Green, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
				})
			})
		}),
	), true
}

// openFavPicker picks chats to add to Favourites.
func (u *UI) openFavPicker() {
	u.openChatPicker(nil)
	u.dialog.toFav = true
	for _, c := range u.chats {
		if c.Favorite {
			u.dialog.picked = append(u.dialog.picked, c.ID)
		}
	}
}
