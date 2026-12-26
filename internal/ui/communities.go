package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

type communityState struct {
	list widget.List
	// home is the community whose home page covers the list, as WhatsApp
	// Web opens it from its name or View all; "" for the list.
	home     string
	homeList widget.List
}

// communityGroupsShown is how many linked groups a collapsed community
// lists under its announcements, before "View all".
const communityGroupsShown = 2

type communityEntry struct {
	kind      int // entryHeader, entryGroup, entryViewAll, entryEnd, entryDivider
	community *model.Community
	chat      *model.Chat
	announce  bool
}

const (
	entryHeader = iota
	entryGroup
	entryViewAll
	entryEnd // the margin of a community without "View all"
	entryDivider
)

func (u *UI) communityEntries() []communityEntry {
	var entries []communityEntry
	for i, c := range u.communities {
		if i > 0 {
			entries = append(entries, communityEntry{kind: entryDivider})
		}
		entries = append(entries, communityEntry{kind: entryHeader, community: c})
		if ch := u.chatByID(c.Announcements); ch != nil {
			entries = append(entries, communityEntry{kind: entryGroup, community: c, chat: ch, announce: true})
		}
		var groups []*model.Chat
		for _, id := range c.Groups {
			if ch := u.chatByID(id); ch != nil {
				groups = append(groups, ch)
			}
		}
		if len(groups) > communityGroupsShown {
			groups = groups[:communityGroupsShown] // the rest are on its home
		}
		for _, ch := range groups {
			entries = append(entries, communityEntry{kind: entryGroup, community: c, chat: ch})
		}
		// View all, which opens the community's home, as WhatsApp offers it
		// under every community.
		entries = append(entries, communityEntry{kind: entryViewAll, community: c})
	}
	return entries
}

// layoutCommunityList draws the Communities page: each community with its
// announcements and most recent groups.
func (u *UI) layoutCommunityList(gtx C) D {
	if u.commun.home != "" {
		if c := u.communityByID(u.commun.home); c != nil {
			return u.layoutCommunityHome(gtx, c)
		}
		u.commun.home = ""
	}
	entries := u.communityEntries()
	add := u.btn("communities:add")
	if add.Clicked(gtx) || u.btn("communities:new").Clicked(gtx) {
		u.openNewCommunity()
	}
	// WhatsApp Web's "New community" row leads the list.
	newRow := func(gtx C) D {
		return u.simpleRow(gtx, u.btn("communities:new"), func(gtx C) D {
			return roundedSquare(gtx, 51, 12, u.pal.Green, icGroups, 27, u.pal.OnGreen)
		}, "New community", font.Normal)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.pageHeader(gtx, "Communities", u.headerButton(add, icAddCircle, 27))
		}),
		layout.Flexed(1, func(gtx C) D {
			if len(entries) == 0 {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(newRow),
					layout.Rigid(func(gtx C) D {
						return layout.Inset{Left: 27, Right: 27, Top: 20}.Layout(gtx, func(gtx C) D {
							l := u.label(15.2, "No communities yet. The ones you create or join show here.", u.pal.TextSecondary)
							l.MaxLines = 0
							return l.Layout(gtx)
						})
					}))
			}
			return u.scrollList(gtx, &u.commun.list, len(entries)+1, func(gtx C, i int) D {
				if i == 0 {
					return newRow(gtx)
				}
				return u.layoutCommunityEntry(gtx, entries[i-1])
			})
		}),
	)
}

// openNewCommunity starts New community over the Communities list: its
// intro, then the form.
func (u *UI) openNewCommunity() {
	nc := &u.newChat
	u.ctx = ctxMenu{}
	nc.step, nc.base = ncCommIntro, ncCommIntro
}

func (u *UI) layoutCommunityEntry(gtx C, e communityEntry) D {
	p := u.pal
	switch e.kind {
	case entryHeader:
		// The name opens the community's home page, as WhatsApp Web's does.
		click := u.btn("community:" + e.community.ID)
		if click.Clicked(gtx) {
			u.openCommunityHome(e.community.ID)
		}
		defer u.hiding(gtx, secretNames, "community:"+e.community.ID, click.Hovered())()
		return u.simpleRow(gtx, click, func(gtx C) D {
			return u.avatarOf(gtx, e.community.ID, avatarCommunity, 52)
		}, e.community.Name, font.SemiBold)
	case entryGroup:
		c := e.chat
		click := u.btn("cgroup:" + c.ID)
		if click.Clicked(gtx) {
			u.open(c)
		}
		o := rowOpts{
			click:   click,
			sel:     u.sidebar.openSel.of(c.ID),
			avatarW: 15,
			textGap: 21,
			avatar:  func(gtx C) D { return u.avatar(gtx, c.ID, c.Name, true, 43) },
		}
		if e.announce {
			// The announcement group is named after the community;
			// WhatsApp labels it generically.
			ann := *c
			ann.Name = "Announcements"
			c = &ann
			o.avatarW, o.textGap = 15, 20
			o.avatar = func(gtx C) D {
				return roundedSquare(gtx, 51, 12, p.AnnounceBg, icCampaign, 25, p.AnnounceIcon)
			}
		}
		return u.chatRow(gtx, c, o)
	case entryViewAll:
		click := u.btn("viewall:" + e.community.ID)
		if click.Clicked(gtx) {
			u.openCommunityHome(e.community.ID)
		}
		label := "View all"
		return layout.Inset{Left: 91.5, Top: 17, Bottom: 29}.Layout(gtx, func(gtx C) D {
			return clickable(gtx, click, u.label(16.7, label, p.Green).Layout)
		})
	case entryEnd:
		return layout.Spacer{Height: 17}.Layout(gtx)
	case entryDivider:
		return layout.Inset{Left: 21, Right: 34, Bottom: 7}.Layout(gtx, func(gtx C) D {
			h := max(1, gtx.Dp(1))
			fillRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), p.Divider)
			return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
		})
	}
	return D{}
}

// simpleRow is a hoverable row with a picture and a single line of text. A
// nil c makes it a plain one.
func (u *UI) simpleRow(gtx C, c *widget.Clickable, pic layout.Widget, title string, weight font.Weight) D {
	p := u.pal
	return layout.Inset{Left: 13, Right: 18, Top: 2, Bottom: 2}.Layout(gtx, func(gtx C) D {
		row := func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			bg := p.Panel
			if c != nil {
				bg = mix(p.Panel, p.Hover, u.hover(gtx, c))
			}
			return background(gtx, bg, 10, func(gtx C) D {
				return vcenter(gtx, gtx.Dp(76.3), func(gtx C) D {
					return layout.Inset{Left: 11, Right: 14}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(pic),
							layout.Rigid(layout.Spacer{Width: 15}.Layout),
							layout.Flexed(1, u.label(17, title, p.Text, labelOpts{weight: weight, maxLines: 1}).Layout),
						)
					})
				})
			})
		}
		if c == nil {
			return row(gtx)
		}
		return clickable(gtx, c, row)
	})
}

// openCommunityHome shows a community's home page over the list.
func (u *UI) openCommunityHome(id string) {
	u.commun.home = id
	u.commun.homeList.Axis = layout.Vertical
	u.commun.homeList.Position = layout.Position{}
}

// communityByID finds one of your communities.
func (u *UI) communityByID(id string) *model.Community {
	for _, c := range u.communities {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// layoutCommunityHome is a community's home, as WhatsApp Web's left pane
// shows it: ← and its name, its announcements, then every group you're
// in under "Groups you're in".
func (u *UI) layoutCommunityHome(gtx C, c *model.Community) D {
	p := u.pal
	back := u.btn("community:home:back")
	if back.Clicked(gtx) {
		u.commun.home = ""
	}
	menu := u.btn("community:home:menu")
	if menu.Clicked(gtx) {
		u.ctx = ctxMenu{kind: ctxCommunityHome, chatID: c.ID, at: u.mouse}
	}
	var entries []communityEntry
	if ch := u.chatByID(c.Announcements); ch != nil {
		entries = append(entries, communityEntry{kind: entryGroup, community: c, chat: ch, announce: true})
	}
	var groups []communityEntry
	for _, id := range c.Groups {
		if ch := u.chatByID(id); ch != nil {
			groups = append(groups, communityEntry{kind: entryGroup, community: c, chat: ch})
		}
	}
	rows := []layout.Widget{}
	for _, e := range entries {
		rows = append(rows, func(gtx C) D { return u.layoutCommunityEntry(gtx, e) })
	}
	if len(groups) > 0 {
		rows = append(rows, func(gtx C) D {
			return u.sectionLabel(gtx, "Groups you're in", layout.Inset{Left: 27, Top: 20, Bottom: 10}, labelOpts{maxLines: 1})
		})
		for _, e := range groups {
			rows = append(rows, func(gtx C) D { return u.layoutCommunityEntry(gtx, e) })
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return vcenter(gtx, gtx.Dp(68), func(gtx C) D {
				return layout.Inset{Left: 12, Right: 16}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, back, icBack, 40, 24, p.IconStrong) }),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(1, u.label(17, c.Name, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, menu, icMenu, 40, 24, p.IconStrong) }),
					)
				})
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &u.commun.homeList, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
		}),
	)
}

// communityHomeItems is the community home's ⋮: its info (the
// announcements' info until the app has a community info page).
func (u *UI) communityHomeItems(id string) []menuItem {
	c := u.communityByID(id)
	if c == nil {
		return nil
	}
	var items []menuItem
	if u.chatByID(c.Announcements) != nil {
		items = append(items, menuItem{key: "comm-info", ic: icInfo, label: "Community info", run: func() {
			if ch := u.chatByID(c.Announcements); ch != nil {
				u.open(ch)
				u.openInfo(ch.ID)
			}
		}})
	}
	return items
}
