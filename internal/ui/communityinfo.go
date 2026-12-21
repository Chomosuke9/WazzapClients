package ui

import (
	"fmt"
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// communityOfAnnouncements returns the community whose announcements
// group id is, or nil.
func (u *UI) communityOfAnnouncements(id string) *model.Community {
	for _, cm := range u.communities {
		if cm.Announcements != "" && cm.Announcements == id {
			return cm
		}
	}
	return nil
}

// communityInfoRows is WhatsApp's Community info: the community's square
// picture, name and group count, Invite / Add members / Add groups, then
// the Community and Announcements tabs. members are the announcements
// group's member rows, which are the community's; chat are its rows from
// Media on.
func (u *UI) communityInfoRows(gtx C, cm *model.Community, c *model.Chat, info *model.ChatInfo,
	members, chat []layout.Widget) []layout.Widget {
	p := u.pal
	n := len(cm.Groups) + 1 // with the announcements group, as WhatsApp counts
	if u.btn("info-action:cinvite").Clicked(gtx) {
		u.fetchGroupLink(cm.ID, false, func(link string) { u.openShareText(link) })
	}
	if u.btn("info-action:cadd").Clicked(gtx) {
		if ch := u.chatByID(c.ID); ch != nil {
			u.openAddMembers(ch)
		}
	}
	if u.btn("info-action:cgroups").Clicked(gtx) || u.btn("info:managegroups").Clicked(gtx) {
		u.inform("Add groups", "This app can't add groups to communities yet. Do it from WhatsApp on your phone.")
	}
	if u.btn("info:commsettings").Clicked(gtx) {
		u.inform("Community settings", "Community permissions are set from WhatsApp on your phone.")
	}
	if u.btn("info:viewgroups").Clicked(gtx) {
		u.setPage(pageCommunities)
		u.openCommunityHome(cm.ID)
	}
	for i := range 2 {
		if u.btn("info:commtab:"+itoa(i)).Clicked(gtx) && u.info.commTab != i {
			u.info.commTab = i
		}
	}
	rows := []layout.Widget{func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Top: 18}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.avatarOf(gtx, cm.ID, avatarCommunity, 140) }),
				layout.Rigid(layout.Spacer{Height: 18}.Layout),
				layout.Rigid(u.label(24, cm.Name, p.Text, labelOpts{maxLines: 2, align: text.Middle}).Layout),
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Rigid(u.label(16, fmt.Sprintf("Community · %d groups", n), p.TextSecondary,
					labelOpts{maxLines: 1, align: text.Middle}).Layout),
				layout.Rigid(layout.Spacer{Height: 18}.Layout),
				layout.Rigid(func(gtx C) D {
					acts := []layout.FlexChild{layout.Rigid(func(gtx C) D { return u.infoAction(gtx, "cinvite", icLink, "Invite") })}
					if ch := u.chatByID(c.ID); ch != nil && u.canAddMembers(ch) {
						acts = append(acts, layout.Rigid(layout.Spacer{Width: 14}.Layout),
							layout.Rigid(func(gtx C) D { return u.infoAction(gtx, "cadd", icPersonAdd, "Add members") }))
					}
					if u.isAdminIn(info) {
						acts = append(acts, layout.Rigid(layout.Spacer{Width: 14}.Layout),
							layout.Rigid(func(gtx C) D { return u.infoAction(gtx, "cgroups", icGroupAdd, "Add groups") }))
					}
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.N.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = 0
						return layout.Flex{}.Layout(gtx, acts...)
					})
				}),
				layout.Rigid(layout.Spacer{Height: 22}.Layout),
			)
		})
	}, u.communityTabs}
	if u.info.commTab == 1 {
		return append(rows, chat...)
	}
	item := u.infoItem
	rows = append(rows, func(gtx C) D {
		return layout.Inset{Top: 14}.Layout(gtx, func(gtx C) D { return u.infoAbout(gtx, c, info) })
	})
	if u.isAdminIn(info) {
		rows = append(rows,
			item("managegroups", listItem{ic: icGroupAdd, title: "Manage groups"}),
			item("commsettings", listItem{ic: icSettings, title: "Community settings"}),
		)
	}
	rows = append(rows, item("viewgroups", listItem{ic: icGroups, title: fmt.Sprintf("View groups (%d)", n)}), u.infoDivider(6, 0))
	return append(rows, members...)
}

// communityTabs are Community info's two tabs, the open one underlined.
func (u *UI) communityTabs(gtx C) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	h := gtx.Dp(50)
	fillRect(gtx, image.Rect(gtx.Dp(infoPadX), 0, w-gtx.Dp(infoPadX), gtx.Dp(1)), p.Divider)
	for i, label := range []string{"Community", "Announcements"} {
		x0, x1 := w*i/2, w*(i+1)/2
		c := u.btn("info:commtab:" + itoa(i))
		on := u.info.commTab == i
		col := p.TextSecondary
		if on {
			col = p.Green
		}
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(x1-x0, h))
		t := op.Offset(image.Pt(x0, 0)).Push(gtx.Ops)
		clickable(gtx, c, func(gtx C) D {
			return layout.Center.Layout(gtx, u.label(16, label, col, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		})
		if on {
			fillRect(gtx, image.Rect(0, h-gtx.Dp(3), x1-x0, h), p.Green)
		}
		t.Pop()
	}
	return D{Size: image.Pt(w, h)}
}
