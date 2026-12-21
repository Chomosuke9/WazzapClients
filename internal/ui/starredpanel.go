package ui

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/text"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Starred messages from every chat, in the left panel like WhatsApp Web's:
// a header with ← and ⋮ (Unstar all), a search field, then the messages.

// openStarred opens Starred messages over the chat list (the ⋮ menu's
// "Starred messages").
func (u *UI) openStarred() {
	nc := &u.newChat
	u.newChatPage()
	if nc.step == ncNone || nc.listing() {
		nc.start(nil)
	}
	nc.step, nc.base = ncStarred, ncStarred
	nc.starSearch.SingleLine = true
	nc.starSearch.SetText("")
	nc.slist.Axis = layout.Vertical
	nc.slist.Position = layout.Position{}
	nc.unstarring = false
	u.loadStarredPage()
}

// loadStarredPage asks for the first page of the starred messages that
// match the search.
func (u *UI) loadStarredPage() {
	nc := &u.newChat
	nc.starRan = trimSpace(nc.starSearch.Text())
	nc.slist.Position = layout.Position{}
	nc.starred.start(u.backend, model.GalleryQuery{Kind: model.GalleryStarred, Text: nc.starRan, Limit: galleryPage})
}

// starredPageLoaded goes on with Unstar all, a page at a time.
func (u *UI) starredPageLoaded() {
	nc := &u.newChat
	if !nc.unstarring {
		return
	}
	for _, m := range nc.starred.msgs {
		u.backend.Star(m, false)
	}
	if nc.starred.more {
		nc.starred.next(u.backend)
		return
	}
	nc.unstarring = false
	u.loadStarredPage()
}

// starredMenuItems is the page's ⋮ menu.
func (u *UI) starredMenuItems() []menuItem {
	return []menuItem{{key: "starred:unstarall", ic: icStar, label: "Unstar all", run: u.confirmUnstarAll}}
}

// confirmUnstarAll asks before unstarring every message.
func (u *UI) confirmUnstarAll() {
	u.dialog = dialogState{kind: dialogConfirm, stacked: true,
		title: "Unstar all messages?",
		buttons: []dialogButton{
			{label: "Unstar all", danger: true, run: func() {
				nc := &u.newChat
				nc.unstarring = true
				// Start over from the first page, without the search.
				nc.starSearch.SetText("")
				nc.starred.start(u.backend, model.GalleryQuery{Kind: model.GalleryStarred, Limit: galleryPage})
			}},
			{label: "Cancel", flat: true},
		},
	}
}

// updateStarredPanel handles the page's header and search.
func (u *UI) updateStarredPanel(gtx C) {
	nc := &u.newChat
	if nc.step != ncStarred {
		return
	}
	if u.btn("starred:menu").Clicked(gtx) {
		u.ctx = ctxMenu{kind: ctxStarred, at: u.mouse}
	}
	for {
		if _, ok := nc.starSearch.Update(gtx); !ok {
			break
		}
	}
	if q := trimSpace(nc.starSearch.Text()); q != nc.starRan && !nc.unstarring {
		u.loadStarredPage()
	}
}

// starGlyph is the empty page's picture: a star in a green ring.
func (u *UI) starGlyph(gtx C) D {
	p := u.pal
	sz := gtx.Dp(78)
	c := image.Pt(sz/2, sz/2)
	fillCircle(gtx, c, sz/2, p.Green)
	fillCircle(gtx, c, sz/2-gtx.Dp(5), mix(p.Green, rgb(0x000000), 0.15))
	fillCircle(gtx, c, sz/2-gtx.Dp(7), p.Green)
	ic := record(gtx, iconW(icStar, 40, rgb(0x0b141a)))
	ic.at(gtx, c.X-ic.size.X/2, c.Y-ic.size.Y/2)
	return D{Size: image.Pt(sz, sz)}
}

// layoutStarredPanel draws the page.
func (u *UI) layoutStarredPanel(gtx C) D {
	nc := &u.newChat
	p := u.pal
	u.updateStarredPanel(gtx)
	s := &nc.starred
	menu := func(gtx C, px int, col color.NRGBA) { iconW(icMenu, 24, col)(gtx) }
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeaderBtn(gtx, "Starred messages", "starred:menu", menu) }),
		layout.Rigid(func(gtx C) D { return u.ncSearch(gtx, &nc.starSearch, "Search") }),
		layout.Flexed(1, func(gtx C) D {
			if len(s.msgs) == 0 {
				if s.loading || nc.unstarring {
					return u.ncNote(gtx, "Loading…")
				}
				if nc.starRan != "" {
					return u.ncNote(gtx, "No results found for '"+nc.starRan+"'")
				}
				return layout.Center.Layout(gtx, func(gtx C) D {
					return layout.Inset{Left: 32, Right: 32}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(u.starGlyph),
							layout.Rigid(layout.Spacer{Height: 40}.Layout),
							layout.Rigid(u.label(24, "No starred messages", p.Text, labelOpts{align: text.Middle, maxLines: 1}).Layout),
							layout.Rigid(layout.Spacer{Height: 14}.Layout),
							layout.Rigid(func(gtx C) D {
								l := u.label(15, "Use WhatsApp on your phone to see older chats and messages.", p.TextSecondary, labelOpts{align: text.Middle})
								l.MaxLines = 0
								return l.Layout(gtx)
							}),
						)
					})
				})
			}
			return u.scrollList(gtx, &nc.slist, len(s.msgs), func(gtx C, i int) D {
				if i == len(s.msgs)-1 && !nc.unstarring {
					s.next(u.backend) // the last row is in the list: load more
				}
				return u.starredRow(gtx, s.msgs[i], true)
			})
		}),
	)
}
