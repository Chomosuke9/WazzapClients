package ui

import (
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The Media panel: photos and videos, documents and links from every
// chat (the rail's Media button); one chat's are a page of its info panel
// (infomedia.go), like WhatsApp Desktop's. It slides up over the window;
// pages of 60 load as it scrolls.

// galleryPage is how many messages a page of the panel loads.
const galleryPage = 60

type galleryState struct {
	open   bool
	anim   tween
	chatID string // "" for every chat
	name   string // the chat's name, for the subtitle
	keys   string // what its messages' buttons' keys start with
	tab    model.GalleryKind
	tabX   follower // the tab underline sliding between tabs
	oldest bool
	// from and largest are the sort menu's Sent by and Largest.
	from    model.GalleryFrom
	largest bool

	searching bool
	query     widget.Editor
	ran       string // the query the list shows

	list   galleryList
	lines  []galleryLine // this frame's (galleryLines), reused
	scroll widget.List

	selecting bool
	picked    []*model.Message
}

// galleryTabs are the panel's tabs.
var galleryTabs = []struct {
	kind  model.GalleryKind
	label string
}{{model.GalleryMedia, "Media"}, {model.GalleryDocs, "Docs"}, {model.GalleryLinks, "Links"}}

// openGallery opens the panel on a chat's media, or every chat's when
// chatID is "".
func (u *UI) openGallery(chatID, name string) {
	g := &u.gallery
	if !g.open || g.chatID != chatID || g.tab == model.GalleryStarred {
		*g = galleryState{chatID: chatID, name: name, anim: g.anim}
	}
	g.open = true
	g.query.SingleLine = true
	g.scroll.Axis = layout.Vertical
	u.ctx = ctxMenu{}
	u.loadGallery()
}

func (u *UI) closeGallery() {
	g := &u.gallery
	g.open, g.selecting, g.picked, g.searching = false, false, nil, false
}

// loadGallery asks for the first page of the panel's tab.
func (u *UI) loadGallery() {
	g := &u.gallery
	g.ran = g.query.Text()
	g.scroll.Position = layout.Position{}
	q := model.GalleryQuery{Kind: g.tab, ChatID: g.chatID, Oldest: g.oldest, From: g.from, Largest: g.largest, Limit: galleryPage}
	if g.searching {
		q.Text = g.ran
	}
	g.list.start(u.backend, q)
}

// galleryKey names a message in the panel's buttons and selection.
func galleryKey(m *model.Message) string { return m.ChatID + "/" + m.ID }

func (g *galleryState) pickedAt(m *model.Message) int {
	for i, x := range g.picked {
		if x.ChatID == m.ChatID && x.ID == m.ID {
			return i
		}
	}
	return -1
}

// galleryClick opens a message, or picks it in select mode.
func (u *UI) galleryClick(g *galleryState, m *model.Message) {
	if g.selecting {
		if i := g.pickedAt(m); i >= 0 {
			g.picked = append(g.picked[:i:i], g.picked[i+1:]...)
		} else {
			g.picked = append(g.picked, m)
		}
		return
	}
	switch g.tab {
	case model.GalleryMedia:
		var items []*model.Message
		in := false
		for _, x := range g.list.msgs {
			if x.Kind == model.KindImage || x.Media == model.MediaImage || x.ID == m.ID {
				// The tile clicked always goes in: one of another kind (a
				// GIF, a video note) left out found no picture to open on,
				// and the click did nothing (group info's thumbnails).
				items = append(items, x)
				in = in || x.ID == m.ID
			}
		}
		if !in {
			items = append(items, m)
		}
		if g.chatID == "" || !g.oldest {
			// The viewer goes oldest to newest, left to right.
			for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
				items[i], items[j] = items[j], items[i]
			}
		}
		u.openViewerOn(items, m)
	case model.GalleryDocs:
		u.openDocument(m)
	case model.GalleryLinks:
		if l := firstLink(m.Text); l != "" {
			u.openLink(l)
		}
	}
}

// firstLink returns the first web link in s.
func firstLink(s string) string {
	loc := linkRe.FindStringIndex(s)
	if loc == nil {
		return ""
	}
	return trimLink(s[loc[0]:loc[1]])
}

// galleryUpdate handles the panel's buttons before it's drawn.
func (u *UI) galleryUpdate(gtx C) {
	g := &u.gallery
	if u.rail.media.Clicked(gtx) {
		if g.open && g.chatID == "" && g.tab != model.GalleryStarred {
			u.closeGallery()
		} else {
			u.openGallery("", "")
		}
	}
	if !g.open {
		return
	}
	if u.btn("gal:close").Clicked(gtx) {
		u.closeGallery()
	}
	if noFocus(u.btn("gal:scrim")).Clicked(gtx) {
		u.closeGallery()
	}
	for _, t := range galleryTabs {
		if u.btn("gal:tab:"+itoa(int(t.kind))).Clicked(gtx) && g.tab != t.kind {
			g.tab = t.kind
			g.picked = nil
			u.loadGallery()
		}
	}
	if u.btn("gal:search").Clicked(gtx) {
		g.searching = !g.searching
		if g.searching {
			u.requestFocus(&g.query)
		} else {
			g.query.SetText("")
		}
		u.loadGallery()
	}
	if g.searching && g.query.Text() != g.ran {
		u.loadGallery()
	}
	if u.btn("gal:sort").Clicked(gtx) {
		u.ctx = ctxMenu{kind: ctxGallerySort, at: u.mouse}
	}
	if u.btn("gal:select").Clicked(gtx) {
		g.selecting = !g.selecting
		g.picked = nil
	}
	if len(g.picked) > 0 {
		picked := append([]*model.Message(nil), g.picked...)
		if u.btn("gal:forward").Clicked(gtx) {
			u.openForward(picked)
			g.selecting, g.picked = false, nil
		}
		if u.btn("gal:save").Clicked(gtx) {
			u.backend.SaveMedia(picked...)
			g.selecting, g.picked = false, nil
		}
		if u.btn("gal:delete").Clicked(gtx) {
			u.confirmDelete(picked)
			g.selecting, g.picked = false, nil
		}
	}
}

// gallerySortItems is the sort button's menu.
func (u *UI) gallerySortItems() []menuItem {
	g := &u.gallery
	from := func(f model.GalleryFrom) func() {
		return func() {
			if g.from != f {
				g.from = f
				u.loadGallery()
			}
		}
	}
	order := func(oldest, largest bool) func() {
		return func() {
			if g.oldest != oldest || g.largest != largest {
				g.oldest, g.largest = oldest, largest
				u.loadGallery()
			}
		}
	}
	// WhatsApp Web's sort menu: Sent by, then Sort by.
	return []menuItem{
		{label: "Sent by", note: true},
		{key: "from-all", label: "All", tick: g.from == model.GalleryAll, run: from(model.GalleryAll)},
		{key: "from-you", label: "You", tick: g.from == model.GalleryMine, run: from(model.GalleryMine)},
		{key: "from-others", label: "Others", tick: g.from == model.GalleryOthers, run: from(model.GalleryOthers)},
		{divider: true},
		{label: "Sort by", note: true},
		{key: "newest", label: "Newest", tick: !g.oldest && !g.largest, run: order(false, false)},
		{key: "oldest", label: "Oldest", tick: g.oldest && !g.largest, run: order(true, false)},
		{key: "largest", label: "Largest", tick: g.largest, run: order(false, true)},
	}
}

// layoutGallery draws the panel over the window.
func (u *UI) layoutGallery(gtx C) {
	g := &u.gallery
	v := g.anim.step(gtx, g.open, durDialog)
	if v == 0 && !g.open {
		if g.list.msgs != nil {
			// Closed: let its pictures go.
			for _, m := range g.list.msgs {
				u.images.forget("m:" + m.ChatID + "/" + m.ID)
				u.images.forget("t:" + m.ChatID + "/" + m.ID)
			}
			g.list = galleryList{}
		}
		return
	}
	p := u.pal
	e := easeOut(v)
	sz := gtx.Constraints.Max
	if !g.open {
		var done func()
		gtx, done = fadeOut(gtx)
		defer done()
		fillRect(gtx, image.Rectangle{Max: sz}, faded(p.Scrim, e))
	} else {
		sg := gtx
		sg.Constraints = layout.Exact(sz)
		focusTrap(gtx)
		clickable(sg, noFocus(u.btn("gal:scrim")), func(gtx C) D { return fill(gtx, faded(p.Scrim, e)) })
	}
	// A card floating in the middle, as WhatsApp Web's (about three
	// quarters of the window's width); it slides up, as a fade would need
	// a window-sized layer.
	mx := max(gtx.Dp(12), min(sz.X*12/100, (sz.X-gtx.Dp(720))/2))
	my := max(gtx.Dp(12), min(sz.Y*8/100, (sz.Y-gtx.Dp(480))/2))
	r := image.Rect(mx, my, sz.X-mx, sz.Y-my)
	dy := int(float32(sz.Y) * (1 - e))
	defer op.Offset(image.Pt(r.Min.X, r.Min.Y+dy)).Push(gtx.Ops).Pop()
	pg := gtx
	pg.Constraints = layout.Exact(r.Size())
	fillRRect(pg, image.Rectangle{Max: r.Size()}.Add(image.Pt(0, gtx.Dp(4))).Inset(-gtx.Dp(3)), gtx.Dp(17), p.Shadow)
	fillRRect(pg, image.Rectangle{Max: r.Size()}, gtx.Dp(14), p.Panel)
	// Swallow clicks on the panel so they don't reach the scrim.
	noFocus(u.btn("gal:panel")).Layout(pg, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	layout.Flex{Axis: layout.Vertical}.Layout(pg,
		layout.Rigid(u.galleryHeader),
		layout.Flexed(1, func(gtx C) D {
			// The list stops above the rounded corners, so nothing needs
			// clipping to them.
			return layout.Inset{Bottom: 14}.Layout(gtx, u.galleryBody)
		}),
	)
}

// The header's tabs: as wide as galleryTabW, narrower where the title and
// the buttons leave less, and in a row of their own below galleryTabMinW.
const (
	galleryTabW    unit.Dp = 136
	galleryTabMinW unit.Dp = 64
)

// galleryHeader is the title, the tabs (or the search field) and the
// buttons, or the selection's actions in select mode.
func (u *UI) galleryHeader(gtx C) D {
	g := &u.gallery
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	h := gtx.Dp(72) // the title's row
	w := gtx.Constraints.Max.X
	titleW := min(gtx.Dp(260), w/4)
	title, sub := "Media", ""
	for _, t := range galleryTabs {
		if t.kind == g.tab {
			sub = t.label + " from all chats"
		}
	}
	if g.chatID != "" {
		title, sub = "Media, links and docs", g.name
	}
	starred := g.tab == model.GalleryStarred
	if starred {
		title, sub = "Starred messages", "From all chats"
	}
	if g.selecting {
		title, sub = "Select items", "Click items to select them"
		if n := len(g.picked); n > 0 {
			title = itoa(n) + " selected"
		}
	}
	// The tabs get a row of their own where they don't fit beside the title
	// at its widest and the most buttons there are (five, for a selection), so
	// that picking something doesn't move them.
	n := len(galleryTabs)
	stacked := !starred || g.searching
	if stacked {
		most := w - gtx.Dp(20) - 5*gtx.Dp(52) - gtx.Dp(16)
		stacked = most-gtx.Dp(30)-titleW-gtx.Dp(16) < n*gtx.Dp(galleryTabMinW)
	}
	if stacked {
		// Nothing but the buttons is beside the title then.
		titleW = max(0, w-gtx.Dp(30)-gtx.Dp(20)-5*gtx.Dp(52))
	}
	tl := record(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = titleW
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.label(17, title, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(u.label(14.5, sub, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
		)
	})
	tl.at(gtx, gtx.Dp(30), (h-tl.size.Y)/2)

	// The buttons, from the right.
	type btn struct {
		key string
		ic  *icon.Icon
		on  bool
	}
	btns := []btn{{"close", icClose, false}, {"select", icCheckBox, g.selecting}, {"sort", icSort, false}, {"search", icSearch, g.searching}}
	if starred {
		// Starred rows have no selection.
		btns = []btn{{"close", icClose, false}, {"sort", icSort, false}, {"search", icSearch, g.searching}}
	}
	if len(g.picked) > 0 {
		btns = []btn{{"close", icClose, false}, {"select", icCheckBox, true}, {"delete", icDelete, false},
			{"save", icDownload, false}, {"forward", icForward, false}}
	}
	x := w - gtx.Dp(20)
	for _, b := range btns {
		x -= gtx.Dp(44)
		col := p.IconStrong
		if b.on {
			col = p.Green
		}
		t := op.Offset(image.Pt(x, (h-gtx.Dp(40))/2)).Push(gtx.Ops)
		u.iconButton(gtx, u.btn("gal:"+b.key), b.ic, 40, 25, col)
		t.Pop()
		x -= gtx.Dp(8)
	}

	// The tabs (or the search field) in the middle, or in the row below:
	// between from and to across, and top and bottom down.
	from, to := gtx.Dp(30)+tl.size.X+gtx.Dp(16), x-gtx.Dp(8)
	top, bottom := 0, h
	if stacked {
		from, to = gtx.Dp(12), w-gtx.Dp(12)
		top, bottom = h-gtx.Dp(8), h+gtx.Dp(44)
	}
	tw := max(0, min(gtx.Dp(galleryTabW), (to-from)/n))
	left := max(from, min((w-tw*n)/2, to-tw*n))
	if g.searching {
		if stacked {
			left = from
		}
		sw := min(gtx.Dp(420), to-left)
		t := op.Offset(image.Pt(left, (top+bottom-gtx.Dp(40))/2)).Push(gtx.Ops)
		sg := gtx
		sg.Constraints = layout.Exact(image.Pt(max(0, sw), gtx.Dp(40)))
		u.searchField(sg, &g.query, "Search")
		t.Pop()
	} else if !starred {
		cur := 0
		for i, t := range galleryTabs {
			c := u.btn("gal:tab:" + itoa(int(t.kind)))
			on := g.tab == t.kind
			if on {
				cur = i
			}
			col := p.TextSecondary
			if on {
				col = p.Text
			}
			func() {
				defer op.Offset(image.Pt(left+i*tw, top)).Push(gtx.Ops).Pop()
				tg := gtx
				tg.Constraints = layout.Exact(image.Pt(tw, bottom-top))
				clickable(tg, c, func(gtx C) D {
					if a := u.hover(gtx, c); a > 0 {
						fillRect(gtx, image.Rectangle{Max: gtx.Constraints.Max}, faded(p.Hover, a*0.6))
					}
					return layout.Center.Layout(gtx, u.label(17, t.label, col, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
				})
			}()
		}
		ux := g.tabX.step(gtx, float32(left+cur*tw), durSwitch)
		fillRect(gtx, image.Rect(int(ux), bottom-gtx.Dp(3), int(ux)+tw, bottom), p.Green)
	}
	fillRect(gtx, image.Rect(0, bottom-1, w, bottom), p.Divider)
	return D{Size: image.Pt(w, bottom)}
}

// galleryLine is a line of the panel's list: a heading, or the messages
// from from to to (a row of the grid, or one message).
type galleryLine struct {
	title, sub string
	from, to   int
}

// galleryLines splits the loaded messages into lines of cols, under a
// heading per period. What's from today has none at the top, as on
// WhatsApp, and starred messages have none at all.
func (g *galleryState) galleryLines(cols int, now time.Time) []galleryLine {
	g.lines = g.lines[:0]
	msgs := g.list.msgs
	for i := 0; i < len(msgs); {
		end := len(msgs)
		if g.tab != model.GalleryStarred && !g.largest { // biggest first has no dates to head
			per := periodOf(msgs[i].Time, now)
			for end = i + 1; end < len(msgs) && per.has(msgs[end].Time); {
				end++
			}
			if i > 0 || per.title != "Today" {
				g.lines = append(g.lines, galleryLine{title: per.title, sub: dateRange(per.from, per.to.AddDate(0, 0, -1))})
			}
		}
		for ; i < end; i += cols {
			g.lines = append(g.lines, galleryLine{from: i, to: min(i+cols, end)})
		}
		i = end
	}
	return g.lines
}

// galleryPeriod is the time a heading stands for: the days from from until
// to (not included).
type galleryPeriod struct {
	title    string
	from, to time.Time
}

func (p galleryPeriod) has(t time.Time) bool {
	return !t.Before(p.from) && (t.Before(p.to) || p.title == "Today")
}

// periodOf is the heading t belongs under, as in WhatsApp's Media panel:
// yesterday, the days a week back, the rest of this month, then a month
// each.
func periodOf(t, now time.Time) galleryPeriod {
	t = t.In(now.Location())
	midnight := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	}
	y, m, d := now.Date()
	today, yesterday, week := midnight(y, m, d), midnight(y, m, d-1), midnight(y, m, d-7)
	switch month := midnight(y, m, 1); {
	case !t.Before(today):
		return galleryPeriod{"Today", today, midnight(y, m, d+1)}
	case !t.Before(yesterday):
		return galleryPeriod{"Yesterday", yesterday, today}
	case !t.Before(week):
		return galleryPeriod{"Last week", week, yesterday}
	case !t.Before(month):
		return galleryPeriod{"This month", month, week}
	}
	from, to := midnight(t.Year(), t.Month(), 1), midnight(t.Year(), t.Month()+1, 1)
	if to.After(week) {
		to = week // its last days are in "Last week"
	}
	return galleryPeriod{t.Month().String(), from, to}
}

// dateRange formats the days a to b: "24 November 2026", "18 – 23 November
// 2026".
func dateRange(a, b time.Time) string {
	const day = "2 January 2006"
	switch {
	case sameDay(a, b):
		return b.Format(day)
	case a.Year() != b.Year():
		return a.Format(day) + " – " + b.Format(day)
	case a.Month() != b.Month():
		return a.Format("2 January") + " – " + b.Format(day)
	}
	return a.Format("2") + " – " + b.Format(day)
}

// galleryHeading is a period over its messages.
func (u *UI) galleryHeading(gtx C, l galleryLine) D {
	p := u.pal
	in := layout.Inset{Left: 30, Right: 30, Top: 24, Bottom: 10}
	if u.gallery.tab == model.GalleryMedia {
		in.Left = 12
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return in.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.label(16, l.title, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 3}.Layout),
			layout.Rigid(u.label(14, l.sub, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
		)
	})
}

// galleryBody lists the tab's messages under their dates: a grid of
// pictures, or rows of documents or links.
func (u *UI) galleryBody(gtx C) D {
	defer u.mediaGallery.track(gtx, u)
	g := &u.gallery
	p := u.pal
	l := &g.list
	sz := gtx.Constraints.Max
	if len(l.msgs) == 0 {
		txt := map[model.GalleryKind]string{model.GalleryMedia: "No media", model.GalleryDocs: "No documents",
			model.GalleryLinks: "No links", model.GalleryStarred: "No starred messages"}[g.tab]
		if l.loading {
			txt = "Loading…"
		} else if g.searching && g.ran != "" {
			txt = "No results found"
		}
		gtx.Constraints.Min = sz
		return layout.Center.Layout(gtx, u.label(16, txt, p.TextSecondary).Layout)
	}
	cols := 1
	if g.tab == model.GalleryMedia {
		cols = galleryColumns(gtx, sz.X)
	}
	lines := g.galleryLines(cols, u.now())
	gtx.Constraints.Min = sz
	if g.tab == model.GalleryDocs || g.tab == model.GalleryLinks {
		// WhatsApp Web's table: its column names stay over the rows.
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.galleryTableHead(gtx, g.tab) }),
			layout.Flexed(1, func(gtx C) D { return u.galleryLinesList(gtx, g, lines, cols) }),
		)
	}
	return u.galleryLinesList(gtx, g, lines, cols)
}

// galleryColumns is how many tiles go in a row w wide: tiles of about 190dp,
// as WhatsApp's, but five in a narrow panel too, as on WhatsApp Web (150dp
// each in one of 760dp), as long as they're no smaller than 120dp.
func galleryColumns(gtx C, w int) int {
	return max(2, (w+gtx.Dp(95))/gtx.Dp(190), min(5, w/gtx.Dp(120)))
}

// galleryLinesList is the panel's scrolling lines: headings, tiles and
// table rows.
func (u *UI) galleryLinesList(gtx C, g *galleryState, lines []galleryLine, cols int) D {
	l := &g.list
	n := len(lines)
	return u.scrollList(gtx, &g.scroll, n, func(gtx C, i int) D {
		if i == n-1 {
			l.next(u.backend) // the last row is in view: load the next page
		}
		ln := lines[i]
		if ln.title != "" {
			return u.galleryHeading(gtx, ln)
		}
		switch g.tab {
		case model.GalleryStarred:
			return u.starredRow(gtx, l.msgs[ln.from], true)
		case model.GalleryDocs, model.GalleryLinks:
			return u.galleryTableRow(gtx, g, l.msgs[ln.from])
		}
		gap := gtx.Dp(3)
		w := gtx.Constraints.Max.X
		tile := (w - (cols-1)*gap) / cols
		for c := range cols {
			k := ln.from + c
			if k >= ln.to {
				break
			}
			func() {
				defer op.Offset(image.Pt(c*(tile+gap), 0)).Push(gtx.Ops).Pop()
				tg := gtx
				tg.Constraints = layout.Exact(image.Pt(tile, tile))
				u.galleryTile(tg, g, l.msgs[k])
			}()
		}
		return D{Size: image.Pt(w, tile+gap)}
	})
}

// galleryWho names who sent a message, for the panel: you, the group
// member, or the person you chat with.
func (u *UI) galleryWho(m *model.Message) string {
	switch {
	case m.FromMe:
		return "You"
	case m.Sender != "":
		return plainText(m.Sender)
	}
	if c := u.chatByID(m.ChatID); c != nil {
		return c.Name
	}
	return ""
}

// galleryTile is one picture or video of the grid.
func (u *UI) galleryTile(gtx C, g *galleryState, m *model.Message) D {
	p := u.pal
	sz := gtx.Constraints.Max
	c := u.btn(g.keys + "gal:m:" + galleryKey(m))
	if c.Clicked(gtx) {
		u.galleryClick(g, m)
		if !g.selecting {
			u.viewer.origin = u.viewerOrigin(gtx, c, sz)
		}
	}
	// A chat's own page shows no names, as WhatsApp Web's: they're all
	// from one chat.
	bare := g.keys == "info:"
	video := m.Media == model.MediaVideo || m.Media == model.MediaGIF
	return clickable(gtx, c, func(gtx C) D {
		r := image.Rectangle{Max: sz}
		img := u.messageImage(m, sz.X)
		func() {
			defer clip.Rect(r).Push(gtx.Ops).Pop()
			switch {
			case img != nil && img.state == imgReady:
				paintCover(gtx, img.op, img.size, r)
			case m.ImageA != 0 || m.ImageB != 0:
				u.gradientImage(gtx, r, m.ImageA, m.ImageB)
			default:
				fillRect(gtx, r, p.Hover)
				t := op.Offset(image.Pt(sz.X/2-gtx.Dp(24), sz.Y/2-gtx.Dp(24))).Push(gtx.Ops)
				drawIcon(gtx, icImage, 48, p.TextSecondary)
				t.Pop()
			}
			// A shade at the bottom for the sender's name.
			if !bare || video {
				sh := gtx.Dp(64)
				paint.LinearGradientOp{
					Stop1: f32.Pt(0, float32(sz.Y-sh)), Color1: color.NRGBA{},
					Stop2: f32.Pt(0, float32(sz.Y)), Color2: color.NRGBA{A: 0xa0},
				}.Add(gtx.Ops)
				paint.PaintOp{}.Add(gtx.Ops)
			}
			if a := u.hover(gtx, c); a > 0 {
				fillRect(gtx, r, faded(argb(0x000000, 0x30), a))
			}
		}()
		white := rgb(0xffffff)
		gtx.Constraints.Min = image.Point{}
		name := record(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = sz.X - gtx.Dp(24)
			return u.label(15.5, u.galleryWho(m), white, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout(gtx)
		})
		y := sz.Y - name.size.Y - gtx.Dp(8)
		if bare {
			y = sz.Y - gtx.Dp(4)
		} else {
			name.at(gtx, gtx.Dp(12), y)
		}
		if m.Media == model.MediaVideo || m.Media == model.MediaGIF {
			kind := record(gtx, func(gtx C) D {
				label := clock(m.Duration)
				if m.Media == model.MediaGIF {
					label = "GIF"
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(iconW(icVideo, 20, white)),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(u.label(13, label, white, labelOpts{maxLines: 1}).Layout),
				)
			})
			kind.at(gtx, gtx.Dp(12), y-kind.size.Y-gtx.Dp(2))
		}
		if (m.Media == model.MediaVideo || m.Media == model.MediaGIF) && !u.fileReady(m) {
			// Not downloaded yet: WhatsApp's round ⬇ over the tile.
			d := gtx.Dp(44)
			ctr := image.Pt(sz.X/2, sz.Y/2)
			fillCircle(gtx, ctr, d/2, argb(0x000000, 0x80))
			t := op.Offset(ctr.Sub(image.Pt(gtx.Dp(12), gtx.Dp(12)))).Push(gtx.Ops)
			drawIcon(gtx, icDownload, 24, white)
			t.Pop()
		}
		if g.selecting {
			box := icCheckBoxEmpty
			if g.pickedAt(m) >= 0 {
				box = icCheckBox
				fillRect(gtx, r, withAlpha(p.Green, 0x40))
			}
			fillCircle(gtx, image.Pt(gtx.Dp(22), gtx.Dp(22)), gtx.Dp(14), argb(0x000000, 0x60))
			t := op.Offset(image.Pt(gtx.Dp(10), gtx.Dp(10))).Push(gtx.Ops)
			drawIcon(gtx, box, 24, white)
			t.Pop()
		}
		return D{Size: sz}
	})
}

// galleryRow is a document or a link, with who sent it and when.
func (u *UI) galleryRow(gtx C, g *galleryState, m *model.Message) D {
	p := u.pal
	c := u.btn(g.keys + "gal:m:" + galleryKey(m))
	if c.Clicked(gtx) {
		u.galleryClick(g, m)
	}
	title, sub := m.FileName, docInfo(m)
	pic := func(gtx C) D {
		ext := fileExt(m)
		sz := gtx.Dp(44)
		fillRRect(gtx, image.Rect(0, 0, sz, sz), gtx.Dp(8), fileColor(ext))
		if ext == "" {
			return centerIn(gtx, sz, iconW(icDocumentFill, 24, rgb(0xffffff)))
		}
		return centerIn(gtx, sz, u.label(11.5, ext, rgb(0xffffff), labelOpts{weight: font.Bold, maxLines: 1}).Layout)
	}
	if g.tab == model.GalleryLinks {
		title = firstLink(m.Text)
		sub = strings.Join(strings.Fields(plainText(m.Text)), " ")
		pic = func(gtx C) D {
			sz := gtx.Dp(44)
			fillRRect(gtx, image.Rect(0, 0, sz, sz), gtx.Dp(8), p.Hover)
			return centerIn(gtx, sz, iconW(icLink, 24, p.TextSecondary))
		}
	}
	if title == "" {
		title = plainText(m.Text)
	}
	where := u.galleryWho(m)
	if ch := u.chatByID(m.ChatID); ch != nil && g.chatID == "" && ch.Name != where {
		where += " · " + ch.Name
	}
	return clickable(gtx, c, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		bg := mix(p.Panel, p.Hover, u.hover(gtx, c))
		if g.selecting && g.pickedAt(m) >= 0 {
			bg = mix(p.Panel, p.Green, 0.18)
		}
		return background(gtx, bg, 0, func(gtx C) D {
			return layout.Inset{Left: 30, Right: 30, Top: 12, Bottom: 12}.Layout(gtx, func(gtx C) D {
				children := []layout.FlexChild{}
				if g.selecting {
					box, col := icCheckBoxEmpty, p.TextSecondary
					if g.pickedAt(m) >= 0 {
						box, col = icCheckBox, p.Green
					}
					children = append(children, layout.Rigid(iconW(box, 24, col)), layout.Rigid(layout.Spacer{Width: 18}.Layout))
				}
				children = append(children,
					layout.Rigid(pic),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Flexed(1, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(u.label(16, title, p.Text, labelOpts{maxLines: 1}).Layout),
							layout.Rigid(layout.Spacer{Height: 3}.Layout),
							layout.Rigid(u.label(14, sub, p.TextSecondary, labelOpts{maxLines: 2}).Layout),
						)
					}),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(260))
						return layout.Flex{Axis: layout.Vertical, Alignment: layout.End}.Layout(gtx,
							layout.Rigid(u.label(14, where, p.TextSecondary, labelOpts{maxLines: 1, align: text.End}).Layout),
							layout.Rigid(layout.Spacer{Height: 3}.Layout),
							layout.Rigid(u.label(13, listTime(m.Time, u.now()), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
						)
					}),
				)
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
			})
		})
	})
}
