package ui

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

// layoutSidebar draws the chat list column: header, search, filter chips
// and the scrollable list of chats. Select chats has its bar in place of
// the search and chips, and the Archived page a note.
func (u *UI) layoutSidebar(gtx C) D {
	u.sidebar.visible = u.filteredChats()
	u.stepArchivedRow()
	u.stepLockedRow()
	u.sidebar.order.update(gtx, u.sidebar.visible, u.rowHeight(gtx))
	menuID := ""
	if u.ctx.isOpen() && u.ctx.kind == ctxChat {
		menuID = u.ctx.chatID
	}
	u.sidebar.menuSel.step(gtx, menuID, durSwitch)
	u.sidebar.pick.anim.step(gtx, u.sidebar.pick.on, durGrow)
	search, chips := u.layoutSearch, u.layoutChips
	none := func(gtx C) D { return D{} }
	switch {
	case u.sidebar.pick.on:
		search, chips = u.layoutPickBar, none
	case u.sidebar.showArchived:
		search, chips = u.layoutArchivedNote, none
	case u.sidebar.showLocked:
		search, chips = u.layoutLockedNote, none
	}
	d := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.layoutSidebarHeader),
		layout.Rigid(search),
		layout.Rigid(chips),
		layout.Rigid(u.layoutBanner),
		layout.Rigid(u.layoutLinkBar),
		layout.Rigid(u.layoutAwayBar),
		layout.Rigid(u.layoutGhostBar),
		layout.Flexed(1, u.layoutChatList),
	)
	u.layoutCatchUp(gtx)
	return d
}

func (u *UI) layoutSidebarHeader(gtx C) D {
	p := u.pal
	h := gtx.Dp(68)
	if u.sidebar.showArchived || u.sidebar.showLocked {
		title := "Archived"
		if u.sidebar.showLocked {
			title = "Locked chats"
		}
		return vcenter(gtx, h, func(gtx C) D {
			return layout.Inset{Left: 10, Right: 16}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.sidebar.back, icBack, 40, 24, p.Icon) }),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Flexed(1, u.label(19, title, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
				)
			})
		})
	}
	return vcenter(gtx, h, func(gtx C) D {
		return layout.Inset{Left: 21, Right: 21}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				// WhatsApp titles its chat list with its name; ours is the app's.
				layout.Flexed(1, u.label(23.5, appName, p.Text, labelOpts{weight: font.Bold, maxLines: 1}).Layout),
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.sidebar.menu, icMenu, 40, 25, p.IconStrong) }),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx C) D {
					return clickable(gtx, &u.sidebar.newChat, func(gtx C) D {
						sz := gtx.Dp(42)
						col := mix(p.Green, rgb(0xffffff), 0.1*u.hover(gtx, &u.sidebar.newChat))
						fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, col)
						return centerIn(gtx, sz, iconW(icNewChat, 22, p.OnGreen))
					})
				}),
			)
		})
	})
}

func (u *UI) layoutSearch(gtx C) D {
	p := u.pal
	return layout.Inset{Left: 23, Right: 23, Bottom: 11}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, p.Search, 22, func(gtx C) D {
			return vcenter(gtx, gtx.Dp(43), func(gtx C) D {
				return layout.Inset{Left: 14, Right: 8}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconW(icSearch, 22, p.TextSecondary)),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(1, func(gtx C) D {
							hint := "Search or start a new chat"
							switch u.sidebar.filter {
							case filterCommunities:
								hint = "Search community chats"
							case filterUnread:
								hint = "Search unread chats"
							case filterFavorites:
								hint = "Search favourite chats"
							case filterGroups:
								hint = "Search group chats"
							}
							e := u.editor(&u.sidebar.search, hint)
							e.TextSize = 15.5
							e.Color = p.Text
							e.HintColor = p.TextSecondary
							return e.Layout(gtx)
						}),
						layout.Rigid(func(gtx C) D {
							if u.sidebar.search.Text() == "" {
								return D{}
							}
							c := u.btn("search:clear")
							if c.Clicked(gtx) {
								u.clearListSearch()
							}
							return u.iconButton(gtx, c, icClose, 32, 20, p.TextSecondary)
						}),
					)
				})
			})
		})
	})
}

// chip draws one filter pill; active (0 to 1) chips are green.
func (u *UI) chip(gtx C, c *widget.Clickable, active float32, w layout.Widget) D {
	p := u.pal
	bg := mix(p.Chip, p.Hover, u.hover(gtx, c)*(1-active))
	bg = mix(bg, p.ChipActive, active)
	border := mix(p.ChipBorder, p.ChipActiveBorder, active)
	return clickable(gtx, c, func(gtx C) D {
		m := op.Record(gtx.Ops)
		dims := vcenter(gtx, gtx.Dp(34), w)
		call := m.Stop()
		borderRRect(gtx, image.Rectangle{Max: dims.Size}, dims.Size.Y/2, bg, border)
		call.Add(gtx.Ops)
		return dims
	})
}

func (u *UI) filteredChats() []*model.Chat {
	q := strings.ToLower(u.listQuery())
	out := u.sidebar.visible[:0] // reused every frame
	for _, c := range u.chats {
		// Locked chats show only on their page, never in the search.
		if c.Locked != u.sidebar.showLocked {
			continue
		}
		// The search finds archived chats too, as WhatsApp's does.
		if c.Archived != u.sidebar.showArchived && q == "" && !u.sidebar.showLocked {
			continue
		}
		filter := u.sidebar.filter
		if u.sidebar.showArchived || u.sidebar.showLocked {
			filter = filterAll // those pages have no chips
		}
		switch filter {
		case filterUnread:
			if c.Unread == 0 && c != u.selected {
				continue
			}
		case filterFavorites:
			if !c.Favorite {
				continue
			}
		case filterGroups:
			if !c.IsGroup {
				continue
			}
		case filterCommunities:
			if u.inCommunity[c.ID] == nil {
				continue
			}
		case filterList:
			if !u.inOpenList(c.ID) {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(u.listName(c)), q) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (u *UI) layoutChatList(gtx C) D {
	q := u.listQuery()
	u.runListSearch(q)
	if q != "" {
		return u.layoutFindList(gtx, q)
	}
	chats := u.sidebar.visible
	first := u.listRow(0)
	if len(chats) == 0 && first == 0 && !u.sidebar.showArchived && !u.sidebar.showLocked {
		if d, ok := u.layoutFilterEmpty(gtx); ok {
			return d
		}
	}
	u.listRows.begin(gtx, u, &u.sidebar.list)
	n := first + len(chats)
	hs := slices.Grow(u.sidebar.heights[:0], n)[:n]
	u.sidebar.heights = hs
	defer func() {
		u.listRows.end(gtx, u.sidebar.list.Position, n, func(i int) string {
			if i < first {
				return ""
			}
			return chats[i-first].ID
		}, func(i int) int { return hs[i] })
	}()
	return u.scrollList(gtx, &u.sidebar.list, n, func(gtx C, i int) D {
		d := u.layoutListRow(gtx, i, first, chats)
		hs[i] = d.Size.Y
		return d
	})
}

// layoutListRow lays out row i of the chat list: the Archived or Locked
// chats row first, if any, then the chats.
func (u *UI) layoutListRow(gtx C, i, first int, chats []*model.Chat) D {
	if i < first {
		if i == 0 && u.sidebar.archivedRow {
			return u.layoutArchivedRow(gtx)
		}
		return u.layoutLockedRow(gtx)
	}
	o := &u.sidebar.order
	c := chats[i-first]
	dy, a, moving := o.at(c.ID)
	if !moving {
		sel := max(u.sidebar.openSel.of(c.ID), u.sidebar.menuSel.of(c.ID))
		// Select chats moves the avatar over and shows a checkbox, and
		// starts while the list may be scrolling.
		pick := int(u.sidebar.pick.anim.v*1e4) * 2
		if u.sidebar.pick.on {
			pick++
		}
		k := u.listRows.key(gtx, u, rowKey{id: c.ID, band: [2]int{int(sel * 1e4), pick}})
		d := u.listRows.row(gtx, u, k, func(gtx C) D { return u.layoutChatRow(gtx, c) })
		o.measured(c.ID, d.Size.Y)
		return d
	}
	row := record(gtx, func(gtx C) D { return u.layoutChatRow(gtx, c) })
	o.measured(c.ID, row.size.Y)
	withOpacity(gtx, a, func() { row.at(gtx, 0, dy) })
	return D{Size: row.size}
}

// listRow is the row of the list that the i-th chat shown is at.
func (u *UI) listRow(i int) int {
	if u.sidebar.archivedRow {
		i++
	}
	if u.chatLock.row {
		i++
	}
	return i
}

// stepArchivedRow works out whether the list begins with the Archived row:
// under All, outside select mode, while there are archived chats and the
// rail has no button for them. What the list is scrolled to stays where it
// is when the row comes or goes.
func (u *UI) stepArchivedRow() {
	s := &u.sidebar
	if u.listQuery() != "" {
		return // the results have rows of their own
	}
	any, unread := false, 0
	for _, c := range u.chats {
		if !c.Archived {
			continue
		}
		any = true
		if c.Unread != 0 && !c.Muted {
			unread++
		}
	}
	s.archivedNew = unread
	on := any && !u.rail.archive && !s.showArchived && !s.pick.on && s.filter == filterAll
	if on == s.archivedRow {
		return
	}
	s.archivedRow = on
	pos := &s.list.Position
	switch {
	case on && (pos.First > 0 || pos.Offset > 0):
		pos.First++
	case !on && pos.First > 0:
		pos.First--
	case !on:
		pos.Offset = 0
	}
}

// openArchived shows the Archived page, from the list's row or the rail.
func (u *UI) openArchived() {
	u.newChat.step = ncNone
	u.leaveLocked()
	u.endChatSelect()
	u.setPage(pageChats)
	u.setListHidden(false)
	u.sidebar.showArchived = true
	u.sidebar.list.Position = layout.Position{}
}

// layoutArchivedRow is the list's first row, which opens the Archived
// page, with the number of archived chats that are unread.
func (u *UI) layoutArchivedRow(gtx C) D {
	p := u.pal
	c := &u.sidebar.archived
	return layout.Inset{Left: 13, Right: 18, Top: 2, Bottom: 2}.Layout(gtx, func(gtx C) D {
		return clickable(gtx, c, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			bg := mix(p.Panel, p.Hover, u.hover(gtx, c))
			return background(gtx, u.rowBg(bg), 10, func(gtx C) D {
				return vcenter(gtx, gtx.Dp(54), func(gtx C) D {
					return layout.Inset{Left: 12, Right: 14}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return centerIn(gtx, gtx.Dp(52), iconW(icArchive, 22, p.Icon)) }),
							layout.Rigid(layout.Spacer{Width: 16}.Layout),
							layout.Flexed(1, u.label(17, "Archived", p.TextSecondary, labelOpts{maxLines: 1}).Layout),
							layout.Rigid(func(gtx C) D {
								if u.sidebar.archivedNew == 0 {
									return D{}
								}
								return u.label(13.2, itoa(u.sidebar.archivedNew), p.TextSecondary, labelOpts{maxLines: 1}).Layout(gtx)
							}),
						)
					})
				})
			})
		})
	})
}

// layoutArchivedNote is the Archived page's explanation. WhatsApp's goes
// on with where to change that on the phone, which this app doesn't follow.
func (u *UI) layoutArchivedNote(gtx C) D {
	return layout.Inset{Left: 23, Right: 23, Bottom: 8}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				// WhatsApp's whole note, its path in bold.
				f, bold := font.Font{Typeface: u.th.Face}, font.Font{Typeface: u.th.Face, Weight: font.Bold}
				col := u.pal.TextSecondary
				return u.layoutSpansLH(gtx, []styledtext.SpanStyle{
					{Font: f, Size: 14.5, Color: col, Content: "These chats stay archived when new messages are received. To change this experience, go to "},
					{Font: bold, Size: 14.5, Color: col, Content: "Settings > Chats"},
					{Font: f, Size: 14.5, Color: col, Content: " on your phone."},
				}, nil, 20, nil, nil)
			}),
			layout.Rigid(layout.Spacer{Height: 16}.Layout),
			layout.Rigid(func(gtx C) D {
				// A light rule, as WhatsApp draws it under the note.
				d := D{Size: image.Pt(gtx.Constraints.Max.X, max(1, gtx.Dp(1)))}
				fillRect(gtx, image.Rectangle{Max: d.Size}, withAlpha(u.pal.Text, 0x55))
				return d
			}),
		)
	})
}

// chatOrder slides chat rows to their new places when a message reorders
// the list. Rows that moved by one place slide there; a chat that jumped
// up fades in at its new place while the rows above it make room.
type chatOrder struct {
	prev    []string       // chat IDs as drawn last frame
	shift   map[string]int // moving rows: their old place, in px from the new one
	pending bool           // the order may have changed since the last frame
	anim    tween
	// Rows differ in height (a community's groups are taller), so each
	// row's last drawn height is kept, in px at metric. Rows not drawn
	// yet are guessed.
	heights map[string]int
	metric  unit.Metric
}

func (o *chatOrder) measured(id string, h int) {
	if o.heights == nil {
		o.heights = make(map[string]int)
	}
	o.heights[id] = h
}

func (o *chatOrder) height(id string, guess func(id string) int) int {
	if h, ok := o.heights[id]; ok {
		return h
	}
	return guess(id)
}

// rowHeight returns the height of a chat row not drawn yet, from the
// sizes chatRow lays it out at.
func (u *UI) rowHeight(gtx C) func(id string) int {
	return func(id string) int {
		if cm := u.inCommunity[id]; cm != nil && cm.Announcements != id {
			return gtx.Dp(96.5) + gtx.Dp(2)*2
		}
		return gtx.Dp(76.3) + gtx.Dp(2)*2
	}
}

// fadeInRow is the shift of a row that fades in instead of sliding.
const fadeInRow = 1 << 20

// update notices a new order of the visible chats and advances the slide.
func (o *chatOrder) update(gtx C, visible []*model.Chat, guess func(id string) int) {
	if gtx.Metric != o.metric {
		// The window moved to a display with another scale.
		o.metric = gtx.Metric
		clear(o.heights)
	}
	if o.pending && len(o.prev) > 0 {
		was := make(map[string]int, len(o.prev))
		wasY := make(map[string]int, len(o.prev))
		y := 0
		for i, id := range o.prev {
			was[id], wasY[id] = i, y
			y += o.height(id, guess)
		}
		if o.shift == nil {
			o.shift = make(map[string]int)
		}
		clear(o.shift)
		y = 0
		for i, c := range visible {
			switch j, ok := was[c.ID]; {
			case !ok || j-i > 1:
				o.shift[c.ID] = fadeInRow
			case j != i:
				o.shift[c.ID] = wasY[c.ID] - y
			}
			y += o.height(c.ID, guess)
		}
		if len(o.shift) > 0 {
			o.anim.snap(false)
		}
	}
	o.pending = false
	o.prev = o.prev[:0]
	for _, c := range visible {
		o.prev = append(o.prev, c.ID)
	}
	if len(o.shift) > 0 && o.anim.step(gtx, true, durSlide) >= 1 {
		clear(o.shift)
	}
}

// at returns where a row is drawn while rows move: its offset from its
// place in px and its opacity.
func (o *chatOrder) at(id string) (dy int, alpha float32, moving bool) {
	s, ok := o.shift[id]
	if !ok {
		return 0, 1, false
	}
	e := easeOut(o.anim.v)
	if s == fadeInRow {
		return 0, e, true
	}
	return int(float32(s) * (1 - e)), 1, true
}

func (u *UI) rowClick(c *model.Chat) *widget.Clickable {
	cl, ok := u.sidebar.rows[c.ID]
	if !ok {
		cl = new(widget.Clickable)
		u.sidebar.rows[c.ID] = cl
	}
	return cl
}

// listName is the name the chat list shows for c: WhatsApp lists a
// community's announcements under the community's name and picture.
func (u *UI) listName(c *model.Chat) string {
	if cm := u.inCommunity[c.ID]; cm != nil && cm.Announcements == c.ID {
		return cm.Name
	}
	return c.Name
}

func (u *UI) layoutChatRow(gtx C, c *model.Chat) D {
	defer u.emojiIn(emojiList)()
	click := u.rowClick(c)
	if gtx.Focused(click) {
		u.kb.chat = c.ID
	}
	chev := u.btn("rowmenu:" + c.ID)
	if chev.Clicked(gtx) {
		u.openChatMenu(c)
	}
	o := rowOpts{
		click: click,
		sel:   max(u.sidebar.openSel.of(c.ID), u.sidebar.menuSel.of(c.ID)),
		// The chevron's button covers part of the row, so the row counts
		// as hovered while the chevron is.
		hovered:  chev.Hovered(),
		verified: isBotChat(c), // Meta AI's badge, as in WhatsApp
	}
	// Select mode moves the avatar over for a checkbox.
	pick := &u.sidebar.pick
	selV := easeOut(pick.anim.v)
	if selV > 0 {
		o.avatarW = unit.Dp(12 + 36*selV)
	}
	box := u.btn("pickbox:" + c.ID)
	o.hovered = o.hovered || pick.on && box.Hovered()
	shown := c
	if cm := u.inCommunity[c.ID]; cm != nil {
		if c.ID == cm.Announcements {
			ann := *c
			ann.Name = u.listName(c)
			shown = &ann
			o.avatar = func(gtx C) D { return u.avatarOf(gtx, cm.ID, avatarCommunity, 52) }
		} else {
			o.community = cm
		}
	}
	// A ringed picture opens the status updates its ring stands for.
	ring := u.btn("rowring:" + c.ID)
	var rung *model.StatusThread
	if o.avatar == nil && o.community == nil && !pick.on {
		rung = u.listStatus(c)
	}
	if rung != nil {
		if noFocus(ring).Clicked(gtx) {
			u.status.viewer.show(rung)
		}
		o.hovered = o.hovered || ring.Hovered()
	}
	dims := u.chatRow(gtx, shown, o)
	if rung != nil && selV == 0 {
		s := gtx.Dp(52)
		t := op.Offset(image.Pt(gtx.Dp(13)+gtx.Dp(12), (dims.Size.Y-s)/2)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Exact(image.Pt(s, s))
		clickable(cg, noFocus(ring), func(gtx C) D { return D{Size: gtx.Constraints.Max} })
		t.Pop()
	}
	if selV > 0 {
		u.pickBox(gtx, box, c.ID, dims.Size.Y, selV)
	}
	if pick.on {
		return dims
	}
	if u.rightClick(gtx, "chat:"+c.ID, dims.Size) {
		u.openChatMenu(c)
	}
	if click.Hovered() || chev.Hovered() {
		// The row's chevron (drawn with the row's indicators) opens the
		// menu. A community group's row has them on its middle line.
		s := gtx.Dp(30)
		y := gtx.Dp(53)
		if o.community != nil {
			y = dims.Size.Y / 2
		}
		t := op.Offset(image.Pt(dims.Size.X-gtx.Dp(18+14)-s+gtx.Dp(4), y-s/2)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Exact(image.Pt(s, s))
		clickable(cg, chev, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
		t.Pop()
	}
	return dims
}

// rowOpts adapts the chat row to the Channels and Communities pages.
type rowOpts struct {
	click    *widget.Clickable
	sel      float32       // selected highlight, 0 to 1
	avatar   layout.Widget // replaces the chat's round avatar
	avatarW  unit.Dp       // left edge of the avatar within the row (default 12)
	textGap  unit.Dp       // space between avatar and text (default 16)
	verified bool          // blue badge after the name
	hovered  bool          // hovered through a button drawn over the row
	// community is the community a group belongs to: the row shows its
	// picture and name above the group's.
	community *model.Community
}

// chatRow draws one row of the chat list: avatar, name and time, then the
// last message preview with indicators.
func (u *UI) chatRow(gtx C, c *model.Chat, o rowOpts) D {
	p := u.pal
	click := o.click
	last := c.Last
	if n := c.Notice; n != nil && (last == nil || !n.Time.Before(last.Time)) {
		last = n
	}
	avatar := o.avatar
	timer := avatar == nil // Channels and Communities pass their own
	if avatar == nil {
		avatar = func(gtx C) D {
			if t := u.listStatus(c); t != nil {
				return u.ringedAvatar(gtx, t, c.ID, c.Name, 52)
			}
			return u.avatar(gtx, c.ID, c.Name, c.IsGroup, 52)
		}
	}
	left, gap := o.avatarW, o.textGap
	if left == 0 {
		left = 12
	}
	if gap == 0 {
		gap = 16
	}

	return layout.Inset{Left: 13, Right: 18, Top: 2, Bottom: 2}.Layout(gtx, func(gtx C) D {
		return clickable(gtx, click, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			defer u.hiding(gtx, secretPreviews, "row:"+c.ID, click.Hovered() || o.hovered)()
			hover := u.hoverOn(gtx, click, click.Hovered() || o.hovered)
			bg := mix(mix(p.Panel, p.Hover, hover), p.Selected, o.sel)
			h := gtx.Dp(76.3)
			text := func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.layoutRowTitle(gtx, c, o.verified) }),
					layout.Rigid(layout.Spacer{Height: 3}.Layout),
					layout.Rigid(func(gtx C) D { return u.layoutRowPreview(gtx, c, last, hover) }),
				)
			}
			if cm := o.community; cm != nil {
				h = gtx.Dp(96.5)
				avatar = func(gtx C) D { return u.communityGroupAvatar(gtx, c, cm, bg) }
				text = func(gtx C) D { return u.layoutCommunityRowText(gtx, c, cm, o.verified, hover) }
			}
			if timer && o.community == nil {
				pic := avatar
				avatar = func(gtx C) D {
					d := pic(gtx)
					r := d.Size.X / 2
					u.timerBadge(gtx, c, image.Pt(r, r), r, bg)
					return d
				}
			}
			return background(gtx, u.rowBg(bg), 10, func(gtx C) D {
				return vcenter(gtx, h, func(gtx C) D {
					return layout.Inset{Left: left, Right: 14}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(avatar),
							layout.Rigid(layout.Spacer{Width: gap}.Layout),
							layout.Flexed(1, text),
						)
					})
				})
			})
		})
	})
}

// nameWithBadge draws a name that truncates before a trailing verified
// badge, which always stays visible.
func (u *UI) nameWithBadge(gtx C, name string, size unit.Sp, col color.NRGBA, verified bool, opts ...labelOpts) D {
	if !verified {
		return u.label(size, name, col, opts...).Layout(gtx)
	}
	badge := gtx.Dp(22)
	ngtx := gtx
	ngtx.Constraints.Min.X = 0
	ngtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-badge)
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.label(size, name, col, opts...).Layout(ngtx) }),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 4}.Layout(gtx, iconW(icVerified, 18, u.pal.Verified))
		}),
	)
}

func (u *UI) layoutRowTitle(gtx C, c *model.Chat, verified bool) D {
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return u.layoutRowName(gtx, c, verified) }),
		layout.Rigid(layout.Spacer{Width: 6}.Layout),
		layout.Rigid(func(gtx C) D { return u.layoutRowTime(gtx, c) }),
	)
}

// layoutRowName draws a chat row's name.
func (u *UI) layoutRowName(gtx C, c *model.Chat, verified bool) D {
	defer u.as(secretNames)()
	p := u.pal
	if q := u.listQuery(); q != "" && u.page == pageChats && !verified && !c.Self {
		// The chat list's search: the part of the name that matches in
		// green, as WhatsApp marks it.
		return u.matchedName(gtx, c.Name, q, 17.5)
	}
	if !c.Self {
		return u.nameWithBadge(gtx, c.Name, 17.5, p.Text, verified)
	}
	// "Name (You)": the name truncates, the suffix never does.
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			gtx.Constraints.Min.X = 0
			return u.label(17.5, c.Name, p.Text).Layout(gtx)
		}),
		layout.Rigid(u.label(17.5, " (You)", p.Text).Layout),
	)
}

// layoutRowTime draws when a chat row's last message came, green while
// the chat is unread.
func (u *UI) layoutRowTime(gtx C, c *model.Chat) D {
	defer u.unhidden()()
	p := u.pal
	col := p.TextSecondary
	if c.Unread != 0 {
		col = p.Green
	}
	var ts string
	if c.Last != nil {
		ts = listTime(c.Last.Time, u.now())
	}
	return u.label(13.2, ts, col).Layout(gtx)
}

// communityGroupAvatar is the picture of a group in a community, as the
// chat list shows it: the community's rounded square with the group's
// own picture over its bottom-right corner, cut out of it by a ring of
// the row's background bg.
func (u *UI) communityGroupAvatar(gtx C, c *model.Chat, cm *model.Community, bg color.NRGBA) D {
	box := gtx.Dp(52)
	u.avatarOf(gtx, cm.ID, avatarCommunity, 33)
	const d = unit.Dp(34)
	dpx := gtx.Dp(d)
	fillCircle(gtx, image.Pt(box-dpx/2, box-dpx/2), dpx/2+gtx.Dp(2.5), bg)
	t := op.Offset(image.Pt(box-dpx, box-dpx)).Push(gtx.Ops)
	u.avatarOf(gtx, c.ID, avatarGroup, d)
	t.Pop()
	u.timerBadge(gtx, c, image.Pt(box-dpx/2, box-dpx/2), dpx/2, bg)
	return D{Size: image.Pt(box, box)}
}

// layoutCommunityRowText is the text of a community group's row: the
// community's name and the time, the group's name and the indicators,
// then the last message.
func (u *UI) layoutCommunityRowText(gtx C, c *model.Chat, cm *model.Community, verified bool, chev float32) D {
	p := u.pal
	line := func(w layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx C) D { return vcenter(gtx, gtx.Dp(24), w) })
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		line(func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Flexed(1, u.labelOf(secretNames, 15.3, cm.Name, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(func(gtx C) D { return u.layoutRowTime(gtx, c) }),
			)
		}),
		layout.Rigid(layout.Spacer{Height: 3}.Layout),
		line(func(gtx C) D {
			row := []layout.FlexChild{layout.Flexed(1, func(gtx C) D { return u.layoutRowName(gtx, c, verified) })}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, append(row, u.rowIndicators(c, chev)...)...)
		}),
		layout.Rigid(layout.Spacer{Height: 3}.Layout),
		line(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, u.previewParts(c, c.Last)...)
		}),
	)
}

// mediaIcon is the small glyph shown before media previews.
func mediaIcon(m model.Media) *icon.Icon {
	switch m {
	case model.MediaImage:
		return icImage
	case model.MediaVideo, model.MediaGIF:
		return icVideo
	case model.MediaVoice:
		return icMic
	case model.MediaAudio:
		return icHeadphones
	case model.MediaDocument:
		return icDocument
	case model.MediaSticker, model.MediaStickerPack:
		return icSticker
	case model.MediaLocation:
		return icLocation
	case model.MediaContact:
		return icContact
	case model.MediaPoll:
		return pollIcon
	case model.MediaEventInvite:
		return calendarIcon
	}
	return nil
}

// mediaLabel is the preview text for a message without caption.
func mediaLabel(m *model.Message) string {
	if m.Kind == model.KindViewOnce {
		return viewOnceLabel(m)
	}
	if m.StatusMention != nil && m.Text == "" {
		return statusMentionNote(m.StatusMention)
	}
	if m.Text != "" && m.Media != model.MediaVoice && m.Media != model.MediaAudio {
		return m.Text
	}
	switch m.Media {
	case model.MediaImage:
		return "Photo"
	case model.MediaVideo:
		if m.Round {
			return "Video note"
		}
		return "Video"
	case model.MediaGIF:
		return "GIF"
	case model.MediaVoice, model.MediaAudio:
		if m.Duration > 0 {
			return fmt.Sprintf("%d:%02d", m.Duration/60, m.Duration%60)
		}
		if m.Media == model.MediaVoice {
			return "Voice message"
		}
		return "Audio"
	case model.MediaDocument:
		return "Document"
	case model.MediaSticker:
		return "Sticker"
	case model.MediaLocation:
		return "Location"
	case model.MediaContact:
		return "Contact"
	case model.MediaPoll:
		return "Poll"
	case model.MediaEventInvite:
		return "Event"
	case model.MediaStickerPack:
		return "Sticker pack"
	}
	return m.Text
}

// shortName is how the chat list prefixes group previews: first names for
// saved contacts, full "~push name" or phone number otherwise.
func shortName(name string) string {
	if strings.HasPrefix(name, "~") || strings.HasPrefix(name, "+") {
		return name
	}
	if i := strings.IndexByte(name, ' '); i > 0 {
		return name[:i]
	}
	return name
}

// layoutRowPreview draws the second line of a chat row: last message preview
// followed by muted / pinned / unread indicators, and the menu chevron while
// the row is hovered (chev, 0 to 1).
func (u *UI) layoutRowPreview(gtx C, c *model.Chat, last *model.Message, chev float32) D {
	parts := u.previewParts(c, last)
	// Indicators are rigid children of the outer row, so Flex sizes them
	// first and the preview gets whatever width is left.
	row := []layout.FlexChild{layout.Flexed(1, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, parts...)
	})}
	row = append(row, u.rowIndicators(c, chev)...)
	return vcenter(gtx, gtx.Dp(22), func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
	})
}

// previewParts lays out the last message preview: sender, receipt or
// media glyph, then the text.
func (u *UI) previewParts(c *model.Chat, last *model.Message) []layout.FlexChild {
	p := u.pal
	var children []layout.FlexChild
	small := func(ic *icon.Icon, col color.NRGBA, size unit.Dp, right unit.Dp) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Inset{Right: right}.Layout(gtx, iconW(ic, size, col))
		})
	}
	const size = unit.Sp(15.3)

	switch {
	case len(c.Typing) > 0:
		parts := secretPreviews
		if c.IsGroup {
			parts |= secretNames // it says who
		}
		children = append(children, layout.Flexed(1, u.labelOf(parts, size, typingText(c), p.Green, labelOpts{maxLines: 1}).Layout))
	case u.drafts[c.ID].listed():
		children = append(children, layout.Rigid(u.label(size, "Draft: ", p.Green).Layout))
		ic, txt := draftPreview(u.drafts[c.ID])
		if ic != nil {
			children = append(children, small(ic, p.TextSecondary, 18, 4))
		}
		children = append(children, layout.Flexed(1, u.labelOf(secretPreviews.withMentions(txt), size, previewText(txt), p.TextSecondary, labelOpts{maxLines: 1}).Layout))
	case last == nil:
		children = append(children, layout.Flexed(1, layout.Spacer{}.Layout))
	default:
		// An unread chat's preview is in the text's color, like WhatsApp's.
		fg := p.TextSecondary
		if c.Unread != 0 {
			fg = p.Text
		}
		if c.IsGroup && !last.FromMe && last.Sender != "" && last.Kind != model.KindSystem {
			children = append(children,
				layout.Rigid(u.labelOf(secretNames|secretPreviews, size, shortName(last.Sender), fg).Layout),
				layout.Rigid(u.label(size, ": ", fg).Layout),
			)
		}
		if last.FromMe && last.Kind != model.KindDeleted && last.Kind != model.KindSystem && last.Call == nil {
			ic, col := receiptIcon(last.Receipt, p, false)
			children = append(children, small(ic, col, 18, 3))
			if c.IsGroup {
				// A group's: "✓✓ You: 🖼 Photo", like WhatsApp's.
				children = append(children, layout.Rigid(u.label(size, "You: ", fg).Layout))
			}
		}
		txt := last.Text
		parts := secretPreviews.withMentions(txt)
		if last.Kind == model.KindSystem || last.Kind == model.KindDeleted && last.DeletedBy != "" {
			parts |= secretNames // "Alice added Bob"
		}
		if last == c.Notice {
			// WhatsApp's preview words it short: "Your security code with
			// Dani changed", without the chat's "Click to learn more."
			txt = strings.TrimSuffix(strings.TrimSuffix(txt, " Click to learn more."), ".")
		} else if last.Kind == model.KindSystem {
			// WhatsApp's list words a group event as a sentence: "You left.",
			// `You created the group "Test 2".`
			txt = withStop(txt)
		}
		italic := false
		if !last.Revoked.IsZero() && last.Kind != model.KindDeleted {
			children = append(children, small(icBlock, p.Danger, 17, 4))
		}
		switch {
		case last.Kind == model.KindDeleted:
			children = append(children, small(icBlock, p.TextSecondary, 17, 4))
			txt, italic = last.DeletedNote(), true
		case last.Kind == model.KindUnsupported:
			children = append(children, small(icUnsupported, p.TextSecondary, 17, 4))
			txt, italic = "This message couldn't load", true
		case last.Kind == model.KindWaiting && last.Restricted:
			children = append(children, small(icShield, p.TextSecondary, 17, 4))
			txt, italic = "Sent while restricted chat was on", true
		case last.Kind == model.KindWaiting:
			children = append(children, small(icClock, p.TextSecondary, 17, 4))
			txt, italic = "Waiting for this message. This may take a while.", true
		case last.LocationRequest:
			children = append(children, small(mediaIcon(model.MediaLocation), p.TextSecondary, 17, 4))
			txt = "Location request"
		case last.Call != nil:
			col := p.TextSecondary
			if last.Call.Missed(last.FromMe) {
				col = p.Danger
			}
			children = append(children, small(callIcon(last.Call, last.FromMe), col, 18, 4))
			txt = last.Call.Title(last.FromMe)
		case last.Kind == model.KindViewOnce:
			children = append(children, layout.Rigid(func(gtx C) D { return u.viewOnceBadge(gtx, last, 18, p.TextSecondary) }),
				layout.Rigid(layout.Spacer{Width: 4}.Layout))
			txt = mediaLabel(last)
		case last.StatusMention != nil:
			txt = "@ " + statusMentionNote(last.StatusMention)
		case last.Media != model.MediaNone:
			col := p.TextSecondary
			if last.Media == model.MediaVoice && !last.FromMe && c.Unread > 0 {
				col = p.Green
			}
			children = append(children, small(mediaIcon(last.Media), col, 18, 4))
			txt = mediaLabel(last)
		}
		children = append(children, layout.Flexed(1, u.labelOf(parts, size, previewText(txt), fg, labelOpts{maxLines: 1, italic: italic}).Layout))
	}
	return children
}

// rowIndicators are a chat row's muted, pinned and unread indicators, in
// WhatsApp's order, and the menu chevron while the row is hovered (chev,
// 0 to 1).
func (u *UI) rowIndicators(c *model.Chat, chev float32) []layout.FlexChild {
	p := u.pal
	var row []layout.FlexChild
	indicator := func(w layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx C) D { return layout.Inset{Left: 8}.Layout(gtx, w) })
	}
	if c.Muted {
		row = append(row, indicator(iconW(icMuted, 20, p.TextSecondary)))
	}
	if c.Pinned {
		row = append(row, indicator(iconW(icPin, 20, p.TextSecondary)))
	}
	if c.Unread > 0 && c.Mentioned {
		row = append(row, indicator(u.mentionMark))
	}
	if c.Unread > 0 {
		row = append(row, indicator(func(gtx C) D { return u.badge(gtx, c.Unread) }))
	} else if c.Unread < 0 {
		// Marked as unread: an empty green badge.
		row = append(row, indicator(func(gtx C) D {
			s := gtx.Dp(21)
			fillCircle(gtx, image.Pt(s/2, s/2), s/2, p.Green)
			return D{Size: image.Pt(s, s)}
		}))
	}
	if chev > 0 {
		// The chevron slides in, pushing the indicators aside.
		row = append(row, layout.Rigid(func(gtx C) D {
			full := record(gtx, func(gtx C) D { return layout.Inset{Left: 8}.Layout(gtx, iconW(icChevron, 22, p.TextSecondary)) })
			w := lerpInt(0, full.size.X, chev)
			defer clip.Rect{Max: image.Pt(w, full.size.Y)}.Push(gtx.Ops).Pop()
			withOpacity(gtx, chev, func() { full.at(gtx, 0, 0) })
			return D{Size: image.Pt(w, full.size.Y)}
		}))
	}
	return row
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func receiptIcon(r model.Receipt, p *Palette, out bool) (*icon.Icon, color.NRGBA) {
	col := p.TextSecondary
	if out {
		col = p.MetaOut
	}
	switch r {
	case model.Failed:
		return icFailed, p.Danger
	case model.Pending:
		return icClock, col
	case model.Sent:
		return icTick, col
	case model.Delivered:
		return icTicks, col
	default:
		if out && p.TickReadOut.A != 0 {
			return icTicks, p.TickReadOut
		}
		return icTicks, p.TickRead
	}
}

// mix blends a toward b by t (0–1).
func mix(a, b color.NRGBA, t float32) color.NRGBA {
	l := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*t) }
	return color.NRGBA{R: l(a.R, b.R), G: l(a.G, b.G), B: l(a.B, b.B), A: l(a.A, b.A)}
}

// matchedName draws a one-line name with the first part matching q (any
// case) in green, the rest in the text's color; it truncates at the end.
func (u *UI) matchedName(gtx C, name, q string, size unit.Sp) D {
	p := u.pal
	rs, qs := []rune(name), []rune(strings.ToLower(q))
	low := []rune(strings.ToLower(name))
	at := -1
	if len(low) == len(rs) {
		for i := 0; i+len(qs) <= len(low); i++ {
			if string(low[i:i+len(qs)]) == string(qs) {
				at = i
				break
			}
		}
	}
	if at < 0 || len(qs) == 0 {
		return u.label(size, name, p.Text, labelOpts{maxLines: 1}).Layout(gtx)
	}
	before, match, after := string(rs[:at]), string(rs[at:at+len(qs)]), string(rs[at+len(qs):])
	gtx.Constraints.Min.X = 0
	var kids []layout.FlexChild
	if before != "" {
		kids = append(kids, layout.Rigid(u.label(size, before, p.Text, labelOpts{maxLines: 1}).Layout))
	}
	kids = append(kids, layout.Rigid(u.label(size, match, p.Green, labelOpts{maxLines: 1}).Layout))
	if after != "" {
		kids = append(kids, layout.Flexed(1, func(gtx C) D {
			gtx.Constraints.Min.X = 0
			return u.label(size, after, p.Text, labelOpts{maxLines: 1}).Layout(gtx)
		}))
	}
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx, kids...)
}
