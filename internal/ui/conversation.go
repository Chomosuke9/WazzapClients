package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/textdirection"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

type rowKind int

const (
	rowDate rowKind = iota
	rowEncryption
	rowMessage
	rowTyping    // someone typing, after the newest message
	rowNote      // a slash command's note, which only you see (slash.go)
	rowUnread    // "N unread messages", above the first of them (unread.go)
	rowScheduled // "You scheduled a message", when you did (scheduled.go)
	rowSystem    // a system message: "Alice added Bob" (system.go)
)

// convRow is one entry of the message list: a day separator, the
// encryption notice, or a message.
type convRow struct {
	kind rowKind
	date string
	msg  *model.Message
	note *localNote
	// first marks the first message of a run from the same sender. It gets
	// the bubble tail (and, in groups, the sender's name and avatar).
	first bool
	// group holds a run of stickers from one sender (msg is the first), laid
	// out side by side (stickerrow.go), or with album set the pictures of
	// an album, in one grid (album.go). Nil for a single message.
	group []*model.Message
	album bool
	// job is a rowScheduled's message.
	job *model.Scheduled
}

// has reports whether the row shows message id, or a picture of album id.
func (r convRow) has(id string) bool {
	if r.msg == nil {
		return false
	}
	if r.msg.ID == id || r.msg.Album == id && id != "" {
		return true
	}
	return slices.ContainsFunc(r.group, func(m *model.Message) bool { return m.ID == id })
}

// rows rebuilds the flattened message list when the loaded messages change.
func (u *UI) rows(c *model.Chat) []convRow {
	jobsVer := u.sched.ver
	if u.conv.rowsFor == c && u.conv.rowsVer == u.msgsVer && u.conv.rowsJobs == jobsVer {
		return u.conv.rows
	}
	now := u.now()
	var rows []convRow
	if !u.conv.olderMore {
		rows = append(rows, convRow{kind: rowEncryption}) // the start of the chat
	}
	var prev *model.Message
	ann := u.announcementsOf(c) != nil
	// Notes go between the messages by time, after any that came earlier.
	// Ones older than the loaded messages wait for their page, unless the
	// chat's start is loaded (messages can be dated ahead of this clock).
	notes := u.slash.chatNotes(c.ID)
	// So do the notes of the messages you scheduled, at the time you
	// scheduled them; one whose time isn't known goes after the newest.
	jobs := u.scheduledNotes(c)
	var last time.Time // of the last row with a day
	addJob := func(s *model.Scheduled) {
		if t := s.Created; !t.IsZero() && (last.IsZero() || !sameDay(last, t)) {
			rows = append(rows, convRow{kind: rowDate, date: dateChip(t, now)})
			last = t
		}
		rows = append(rows, convRow{kind: rowScheduled, job: s, first: true})
	}
	albums := map[string]int{} // the row of each album's grid
	for _, m := range u.msgs {
		// A picture of an album joins its grid, whatever came in between.
		if i, ok := albums[m.Album]; ok && !ann && !u.unreadRow(c, m) && joinsAlbum(rows[i].msg, m) {
			r := &rows[i]
			if r.group == nil {
				r.group, r.album = []*model.Message{r.msg}, true
			}
			r.group = append(r.group, m)
			if i == len(rows)-1 {
				prev = m
			}
			continue
		}
		for len(notes) > 0 && notes[0].at.Before(m.Time) {
			if prev != nil || !u.conv.olderMore {
				rows = append(rows, convRow{kind: rowNote, note: notes[0], first: true})
			}
			notes = notes[1:]
		}
		for len(jobs) > 0 && !jobs[0].Created.IsZero() && jobs[0].Created.Before(m.Time) {
			if prev != nil || !u.conv.olderMore {
				addJob(jobs[0])
			}
			jobs = jobs[1:]
		}
		newDay := last.IsZero() || !sameDay(last, m.Time)
		if newDay {
			rows = append(rows, convRow{kind: rowDate, date: dateChip(m.Time, now)})
		}
		last = m.Time
		if m.Kind == model.KindSystem {
			if m.Text != "" {
				rows = append(rows, convRow{kind: rowSystem, msg: m})
			}
			// The message after it starts a run of its own.
			prev = m
			continue
		}
		// Announcements each have a card of their own. A run goes on, however
		// long the sender waited, until someone else writes or the day changes.
		first := ann || newDay || prev == nil || rows[len(rows)-1].kind == rowScheduled || prev.Kind == model.KindSystem || prev.FromMe != m.FromMe || prev.SenderID != m.SenderID
		if u.unreadRow(c, m) {
			rows = append(rows, convRow{kind: rowUnread})
			first = true
		}
		// A sticker joins the stickers its sender sent just before.
		if last := &rows[len(rows)-1]; !first && m.Time.Sub(prev.Time) <= 10*time.Minute && last.kind == rowMessage && groupsSticker(m) && groupsSticker(last.msg) && !ann {
			if last.group == nil {
				last.group = []*model.Message{last.msg}
			}
			last.group = append(last.group, m)
			prev = m
			continue
		}
		rows = append(rows, convRow{kind: rowMessage, msg: m, first: first})
		if albumMember(m) {
			albums[m.Album] = len(rows) - 1
		}
		prev = m
	}
	if !u.conv.newerMore {
		for _, n := range notes {
			rows = append(rows, convRow{kind: rowNote, note: n, first: true})
		}
		for _, s := range jobs {
			addJob(s)
		}
	}
	if !ann {
		rows = autoAlbums(rows)
	}
	u.conv.rows, u.conv.rowsFor, u.conv.rowsVer, u.conv.rowsJobs = rows, c, u.msgsVer, jobsVer
	return rows
}

func (u *UI) layoutConversation(gtx C) D {
	c := u.selected
	// The chat's theme colors its wallpaper and your bubbles.
	if tp := u.chatPalette(c); tp != u.pal {
		old := u.pal
		u.pal = tp
		defer func() { u.pal = old }()
	}
	u.conv.selV = u.conv.selAnim.step(gtx, u.conv.selecting, durGrow)
	pinned := u.conv.pins.shown()
	// The send view covers the conversation; once it's all in, the chat
	// underneath isn't drawn at all.
	sv := u.sendViewStep(gtx)
	u.conv.editorElsewhere = sv > 0
	if sv >= 1 {
		if !u.conv.sendWide {
			u.layoutSendPane(gtx, c, sv)
			u.layoutDropHint(gtx)
		}
		return D{Size: gtx.Constraints.Max}
	}
	d := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.layoutConvHeader(gtx, c) }),
		layout.Rigid(func(gtx C) D {
			if pinned == nil {
				return D{}
			}
			return u.layoutPinnedBanner(gtx, pinned)
		}),
		layout.Rigid(func(gtx C) D {
			if !isBotChat(c) {
				return D{}
			}
			return u.metaAIBanner(gtx)
		}),
		layout.Flexed(1, func(gtx C) D {
			sz := gtx.Constraints.Max
			u.layoutWallpaper(gtx)

			// The composer floats over the wallpaper; the list ends above it.
			m := op.Record(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Constraints{Min: image.Pt(sz.X, 0), Max: sz}
			var cd D
			who := u.sendBlocked(c)
			base := func(gtx C) D {
				if who != "" && !u.conv.selecting && u.conv.selV == 0 {
					return u.layoutSendBlocked(gtx, who)
				}
				return u.layoutComposer(gtx)
			}
			// In ghost mode the ghost bar takes the composer's place.
			ghost := u.ghostMode() && !u.conv.selecting && u.conv.selV == 0
			switch gv := u.ghostFx.compose.step(gtx, ghost, durGhost); {
			case isChannelID(c.ID) && u.channelFooter(c) != nil:
				// Only a channel's admins post; others may follow it here.
				cd = u.channelFooter(c)(cgtx)
			case gv > 0:
				cd = u.layoutGhostSwap(cgtx, gv, ghost, base)
			default:
				cd = base(cgtx)
			}
			composer := m.Stop()

			lgtx := gtx
			lgtx.Constraints = layout.Exact(image.Pt(sz.X, max(0, sz.Y-cd.Size.Y)))
			u.layoutMessages(lgtx, c)

			t := op.Offset(image.Pt(0, sz.Y-cd.Size.Y)).Push(gtx.Ops)
			composer.Add(gtx.Ops)
			t.Pop()
			if u.picker.shown() && u.picker.mode == pickComposer && sv == 0 {
				// Deferred so it draws (and takes clicks) above everything.
				m := op.Record(gtx.Ops)
				u.layoutPicker(gtx, image.Pt(gtx.Dp(12), sz.Y-cd.Size.Y+gtx.Dp(4)), sz.X-gtx.Dp(24))
				op.Defer(gtx.Ops, m.Stop())
			}
			return D{Size: sz}
		}),
	)
	if sv > 0 && !u.conv.sendWide {
		u.layoutSendPane(gtx, c, sv)
	}
	u.layoutDropHint(gtx)
	return d
}

// layoutSendPane is the send view under the chat's header, which stays
// (without input) as WhatsApp Web keeps it.
func (u *UI) layoutSendPane(gtx C, c *model.Chat, sv float32) {
	sz := gtx.Constraints.Max
	hg := gtx.Disabled()
	hg.Constraints = layout.Constraints{Min: image.Pt(sz.X, 0), Max: sz}
	head := record(hg, func(gtx C) D { return u.layoutConvHeader(gtx, c) })
	head.at(gtx, 0, 0)
	sg := gtx
	sg.Constraints = layout.Exact(image.Pt(sz.X, max(0, sz.Y-head.size.Y)))
	t := op.Offset(image.Pt(0, head.size.Y)).Push(gtx.Ops)
	u.layoutSendView(sg, sv)
	t.Pop()
}

func (u *UI) layoutConvHeader(gtx C, c *model.Chat) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return background(gtx, p.Panel, 0, func(gtx C) D {
		return vcenter(gtx, gtx.Dp(64), func(gtx C) D {
			return layout.Inset{Left: 17, Right: 16}.Layout(gtx, func(gtx C) D {
				sub := u.presence(c)
				if ch := u.channelByID(c.ID); ch != nil {
					sub = followers(ch.Followers)
				}
				// Announcements go by their community's name and picture.
				cm := u.announcementsOf(c)
				if cm != nil {
					sub = "Announcements"
				}
				if t := typingText(c); t != "" {
					sub = t
				}
				if c.Self {
					sub = "Message yourself"
				}
				if sub == "" && !isBotChat(c) { // WhatsApp's Meta AI header has none
					sub = "click here for contact info"
					if c.IsGroup {
						sub = "click here for group info"
					}
				}
				name := c.Name
				if c.Self {
					name += " (You)"
				}
				if cm != nil {
					name = cm.Name
				}
				calls := func(C) D { return D{} }
				gap := unit.Dp(12) // beside the divider
				divider := func(gtx C) D {
					h := gtx.Dp(24)
					fillRect(gtx, image.Rect(0, 0, max(1, gtx.Dp(1)), h), p.Divider)
					return D{Size: image.Pt(max(1, gtx.Dp(1)), h)}
				}
				if cm != nil {
					// No calls in announcements; their community's groups instead.
					calls = func(gtx C) D { return u.layoutCommunityButton(gtx, cm) }
					divider = func(C) D { return D{} }
				}
				if !c.IsGroup {
					gap, divider = 4, func(C) D { return D{} }
					calls = func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.conv.video, icVideo, 40, 27, p.IconStrong) }),
							layout.Rigid(layout.Spacer{Width: 8}.Layout),
							layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("conv:voice"), icCallLine, 40, 26, p.IconStrong) }),
						)
					}
					if u.btn("conv:voice").Clicked(gtx) {
						u.startCall(c, false)
					}
				}
				if c.IsGroup && cm == nil {
					// WhatsApp Web's group header has no call button. It's here
					// since nothing else calls a group; it opens the call card.
					divider = func(C) D { return D{} }
					if !c.Left {
						gap = 4
						calls = func(gtx C) D { return u.iconButton(gtx, &u.conv.video, icVideo, 40, 27, p.IconStrong) }
					}
				}
				if isChannelID(c.ID) || c.Self || isBotChat(c) {
					// Nobody calls a channel, themselves or an agent.
					calls = func(C) D { return D{} }
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						return clickable(gtx, &u.conv.header, func(gtx C) D {
							defer u.hiding(gtx, secretNames, "header", u.conv.header.Hovered())()
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx C) D {
									if isChannelID(c.ID) {
										return u.avatarOf(gtx, c.ID, avatarChannel, 41)
									}
									if cm != nil {
										return u.avatarOf(gtx, cm.ID, avatarCommunity, 41)
									}
									d := u.avatar(gtx, c.ID, c.Name, c.IsGroup, 41)
									r := d.Size.X / 2
									u.timerBadge(gtx, c, image.Pt(r, r), r, p.Panel)
									return d
								}),
								layout.Rigid(layout.Spacer{Width: 16}.Layout),
								layout.Flexed(1, func(gtx C) D {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(func(gtx C) D {
											if isBotChat(c) {
												// Meta AI, with WhatsApp's verified badge.
												return u.nameWithBadge(gtx, name, 17, p.Text, true, labelOpts{weight: font.SemiBold, maxLines: 1})
											}
											return u.label(17, name, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout(gtx)
										}),
										layout.Rigid(layout.Spacer{Height: 1}.Layout),
										layout.Rigid(u.label(14, sub, p.TextSecondary).Layout),
									)
								}),
							)
						})
					}),
					layout.Rigid(calls),
					layout.Rigid(layout.Spacer{Width: gap}.Layout),
					layout.Rigid(divider),
					layout.Rigid(layout.Spacer{Width: gap}.Layout),
					layout.Rigid(func(gtx C) D {
						if isChannelID(c.ID) {
							return u.channelHeaderButton(gtx, c)
						}
						return u.iconButton(gtx, &u.conv.search, icSearch, 40, 26, p.IconStrong)
					}),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.conv.menu, icMenu, 40, 26, p.IconStrong) }),
				)
			})
		})
	})
}

// isAgentID reports whether id is a chat with one of Meta's AI agents.
func isAgentID(id string) bool { return strings.HasSuffix(id, "@bot") }

// isBotChat reports whether c is a chat with an AI bot (Meta AI), under
// its bot JID or the LID the backend recognised as one (Chat.Bot).
func isBotChat(c *model.Chat) bool { return c != nil && (c.Bot || isAgentID(c.ID)) }

func dp(gtx C, px int) unit.Dp { return unit.Dp(float32(px) / gtx.Metric.PxPerDp) }

// flashTime is how long a message stays highlighted after a jump to it.
const flashTime = 1500 * time.Millisecond

// glide scrolls the message list smoothly to a row: the list is put where
// the row is now (or a screen away, when it isn't on screen) and the
// offset eases to zero.
type glide struct {
	first   int // the row that ends at the top
	pending bool
	active  bool
	from    float32 // starting offset in px
	start   time.Time
}

// glideFrom returns the list offset that shows row i where it is now, from
// the rows laid out last frame, or one screen away in its direction.
func (u *UI) glideFrom(i, screen int) int {
	pos := u.conv.list.Position
	y := -pos.Offset // of row i, from the top of the list
	known := true
	for j := pos.First; j < i && known; j++ {
		h, ok := u.conv.heights[j]
		y, known = y+h, ok
	}
	for j := i; j < pos.First && known; j++ {
		h, ok := u.conv.heights[j]
		y, known = y-h, ok
	}
	switch {
	case !known && i < pos.First, known && y < -screen:
		y = -screen
	case !known, y > screen:
		y = screen
	}
	return -y
}

// appearing lays out a new message's row growing from nothing at the
// bottom. The bubble is revealed from its top down as the rows above make
// room, like WhatsApp. A message that replaces the typing bubble grows from
// the room the bubble took instead, so the chat moves only once, while
// ghost draws the bubble leaving: its growing in played backward.
func (u *UI) appearing(gtx C, id string, w layout.Widget, ghost func(gtx C, v float32)) D {
	k := animKey{id: id, tag: tagAppear}
	v := u.anims.fade(gtx, k, true, durAppear, durAppear)
	takeover := u.conv.takeover == id
	from := 0
	if takeover {
		from = u.conv.takeoverH
	}
	if v >= 1 {
		u.anims.stop(k)
		if takeover {
			u.conv.takeover = ""
		}
	}
	dims := growRow(gtx, from, easeOut(v), w)
	if g := 1 - 2*v; takeover && g > 0 {
		// Twice as fast, so it's gone before the message shows clearly.
		ghost(gtx, g)
	}
	return dims
}

// growRow lays out a row growing from height from (in px) to its full
// height as e goes from 0 to 1, revealed from its top down and faded in.
func growRow(gtx C, from int, e float32, w layout.Widget) D {
	full := record(gtx, w)
	// At least 1px: the list drops a trailing child of no height when it
	// trims to the viewport, and would then stop following the end.
	h := max(1, lerpInt(from, full.size.Y, e))
	defer clip.Rect{Max: image.Pt(full.size.X, h)}.Push(gtx.Ops).Pop()
	withOpacity(gtx, e, func() { full.at(gtx, 0, 0) })
	return D{Size: image.Pt(full.size.X, h)}
}

func (u *UI) layoutMessages(gtx C, c *model.Chat) D {
	defer u.mediaChat.track(gtx, u)
	seek := u.dragMessages(gtx, c)
	u.takeUnread(c)
	u.pageMessages(c)
	rows := u.rows(c)
	// The typing bubble grows in and shrinks away like a message, instead
	// of popping in and out. Opening a chat shows it as it is.
	typing := len(c.Typing) > 0 && !u.conv.newerMore
	if u.conv.typingFor != c.ID {
		u.conv.typingFor = c.ID
		u.conv.typingAnim.snap(typing)
		u.conv.typists = u.conv.typists[:0]
	}
	if typing {
		u.syncTypists(c.Typing, u.conv.typingAnim.v == 0)
	}
	// WhatsApp often says they stopped typing just before their message
	// arrives. Keep the bubble a moment, so the message can take its place
	// (see insertMessage) instead of the chat moving down and up again.
	shown := typing
	if typing || gtx.Now.IsZero() {
		u.conv.typingSeen = gtx.Now
	} else if left := typingGrace - gtx.Now.Sub(u.conv.typingSeen); left > 0 && u.conv.typingAnim.on {
		shown = true
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
	}
	typingV := u.conv.typingAnim.step(gtx, shown, durAppear)
	u.conv.typingH = 0
	u.noteMessageRows(rows)
	msgRows := len(rows)
	if typingV > 0 {
		// After the newest message: above the scheduled ones.
		at := len(rows)
		for at > 0 && rows[at-1].kind == rowScheduled {
			at--
		}
		rows = slices.Insert(rows[:len(rows):len(rows)], at, convRow{kind: rowTyping, first: true})
		if at < msgRows {
			msgRows = len(rows) // the last scheduled message keeps the bottom space
		}
	}
	width := gtx.Constraints.Max.X
	margin := max(gtx.Dp(12), min(gtx.Dp(63), width*13/100))
	maxBubble := min(width*69/100, width-2*margin)

	if seek {
		u.seekTo(rows, gtx.Constraints.Max.Y)
	}
	if p := u.conv.scrollTo; p != nil {
		u.conv.list.Position = *p
		u.conv.list.Position.Offset -= gtx.Dp(u.conv.scrollAbove)
		u.conv.scrollTo, u.conv.scrollAbove = nil, 0
	}
	if g := &u.conv.glide; g.pending {
		g.pending, g.active = false, true
		g.from, g.start = float32(u.glideFrom(g.first, gtx.Constraints.Max.Y)), gtx.Now
	}
	if g := &u.conv.glide; g.active {
		t := float32(1)
		if !gtx.Now.IsZero() && perf.animations {
			t = min(1, float32(gtx.Now.Sub(g.start))/float32(durScroll))
		}
		// BeforeEnd keeps the list from snapping back to the newest message.
		u.conv.list.Position = layout.Position{First: g.first, Offset: int(g.from * (1 - easeInOut(t))), BeforeEnd: true}
		g.active = t < 1
		if g.active {
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	if u.conv.heights == nil {
		u.conv.heights = make(map[int]int)
	}
	clear(u.conv.heights)
	gtx.Constraints.Min = gtx.Constraints.Max
	defer func() {
		if u.conv.scrollTo != nil {
			gtx.Execute(op.InvalidateCmd{}) // requested while laying out
		}
		u.pruneLeaving(c.ID)
	}()
	u.convRows.begin(gtx, u, &u.conv.list)
	dims := u.messageList(gtx, rows, func(gtx C, i int) D {
		r := rows[i]
		in := convInset(rows, i, msgRows)
		in.Left, in.Right = dp(gtx, margin), dp(gtx, margin)
		if r.kind == rowUnread {
			in.Left, in.Right = 0, 0 // its band goes across the whole conversation
		}
		// A selected message's band reaches halfway into the space on
		// either side, so the bands of neighbours that are both selected
		// meet without a gap or an overlap.
		top := gtx.Dp(in.Top)
		u.conv.band = [2]int{top - top/2, gtx.Dp(2)}
		if i+1 < len(rows) {
			u.conv.band[1] = gtx.Dp(in.Bottom) + gtx.Dp(convInset(rows, i+1, msgRows).Top)/2
		}
		row := func(gtx C) D {
			return in.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				switch {
				case r.kind == rowDate:
					return layout.N.Layout(gtx, func(gtx C) D { return u.layoutDayChip(gtx, i, in.Top, r.date) })
				case r.kind == rowEncryption:
					return layout.N.Layout(gtx, func(gtx C) D { return u.encryptionNotice(gtx, maxBubble) })
				case r.kind == rowUnread:
					return u.unreadChip(gtx, u.conv.unread.n)
				case r.kind == rowSystem:
					return layout.N.Layout(gtx, func(gtx C) D { return u.layoutSystem(gtx, c, r.msg, maxBubble) })
				case r.kind == rowTyping:
					return u.layoutTyping(gtx, c.IsGroup, margin, typingV)
				case r.kind == rowNote:
					return u.layoutNote(gtx, r.note, maxBubble)
				case r.kind == rowScheduled:
					return layout.N.Layout(gtx, func(gtx C) D { return u.layoutScheduledNote(gtx, c, r.job, maxBubble) })
				case r.album:
					d := u.layoutAlbumRow(gtx, c, r, maxBubble, margin)
					u.focusMessage(gtx, r.msg.ID, image.Rectangle{Max: d.Size})
					return d
				case r.group != nil:
					d := u.layoutStickerRow(gtx, c, r, maxBubble, margin)
					u.focusMessage(gtx, r.msg.ID, image.Rectangle{Max: d.Size})
					return d
				default:
					return u.layoutMessageRow(gtx, c, r, maxBubble, margin)
				}
			})
		}
		var dims D
		switch {
		case r.kind == rowNote && r.note.gone:
			dims = u.leavingNote(gtx, r.note, row)
		case r.kind == rowNote && u.anims.running(animKey{id: r.note.id, tag: tagAppear}):
			dims = u.appearing(gtx, r.note.id, row, func(C, float32) {})
		case r.kind == rowMessage && u.anims.running(animKey{id: r.msg.ID, tag: tagAppear}):
			dims = u.appearing(gtx, r.msg.ID, row, func(gtx C, v float32) {
				// Where the typing row drew it: below the space the newest
				// message kept for it (see the insets above).
				defer op.Offset(image.Pt(margin, gtx.Dp(10))).Push(gtx.Ops).Pop()
				withOpacity(gtx, easeOut(v), func() { u.layoutTyping(gtx, c.IsGroup, margin, v) })
			})
		case r.kind == rowTyping && typingV < 1:
			dims = growRow(gtx, 0, easeOut(typingV), row)
		case r.msg != nil:
			// A day chip's row isn't reused: laying it out hands the chip
			// to layoutFloats, which draws it over the list.
			k := u.convRows.key(gtx, u, rowKey{id: convRowID(r), kind: r.kind, first: r.first, n: len(r.group),
				maxBubble: maxBubble, margin: margin, in: in, band: u.conv.band})
			dims = u.convRows.row(gtx, u, k, row)
		default:
			dims = row(gtx)
		}
		if r.kind == rowTyping {
			// With the newest message's bottom space, which goes to the
			// message that takes the bubble's place.
			u.conv.typingH = dims.Size.Y + gtx.Dp(8)
		}
		u.conv.heights[i] = dims.Size.Y
		u.conv.scroll.laidOut(&u.conv.list.List, i, dims.Size.Y)
		return dims
	})
	u.convRows.end(gtx, u.conv.list.Position, len(rows), func(i int) string { return convRowID(rows[i]) },
		func(i int) int { return u.conv.heights[i] })
	u.layoutFloats(gtx, c, rows)
	return dims
}

// convInset is the space above and below row i of the conversation.
// msgRows is how many rows are messages (the typing row comes after).
func convInset(rows []convRow, i, msgRows int) layout.Inset {
	var in layout.Inset
	switch r := rows[i]; {
	case r.kind == rowDate, r.kind == rowEncryption, r.kind == rowUnread, r.kind == rowSystem, r.kind == rowScheduled:
		in.Top, in.Bottom = 10, 6
	case r.kind == rowTyping:
		// The newest message keeps its bottom space, so the gap above
		// the bubble doesn't jump as it grows in.
		in.Top, in.Bottom = 2, 8
	case r.msg != nil && isChannelID(r.msg.ChatID):
		// A channel's updates stand apart, their pills under them.
		in.Top = 16
	case r.first:
		in.Top = 10
	default:
		in.Top = 2
	}
	if i == 0 {
		in.Top += 10
	}
	if i == msgRows-1 {
		in.Bottom += 8
	}
	return in
}

// selBand is the band a selected row of height h highlights, across the
// whole width w and its margins (see u.conv.band).
func (u *UI) selBand(margin, w, h int) image.Rectangle {
	return image.Rect(-margin, -u.conv.band[0], w+margin, h+u.conv.band[1])
}

// layoutTyping draws the bubble with three bouncing dots that shows
// someone is typing, with the avatars of everyone typing in groups. v is
// how far it has grown in: the bubble pops up from its bottom corner as it
// does.
func (u *UI) layoutTyping(gtx C, group bool, margin int, v float32) D {
	p := u.pal
	w, h := gtx.Dp(58), gtx.Dp(34)
	defer pushFx(gtx, 1, scaleAt(image.Pt(0, h), lerp(0.6, 1, easeOutBack(v)))).Pop()
	bx := 0
	if group {
		bx = u.layoutTypists(gtx, -min(gtx.Dp(40), margin))
	}
	defer op.Offset(image.Pt(bx, 0)).Push(gtx.Ops).Pop()
	u.paintBubble(gtx, w, h, p.BubbleIn, false, true)
	// Each dot rises and falls in turn, then all rest: a wave.
	const period, step, rise = 1300 * time.Millisecond, 160 * time.Millisecond, 520 * time.Millisecond
	var t time.Duration
	if !gtx.Now.IsZero() && perf.animations { // otherwise the dots rest
		t = time.Duration(gtx.Now.UnixNano())
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second / 30)})
	}
	r, gap, amp := gtx.Dp(3.5), gtx.Dp(5), float32(gtx.Dp(4))
	x0 := (w - 6*r - 2*gap) / 2
	for i := range 3 {
		ph := (t - time.Duration(i)*step) % period
		if ph < 0 {
			ph += period
		}
		y := 0
		if ph < rise {
			y = int(amp * float32(math.Sin(math.Pi*float64(ph)/float64(rise))))
		}
		fillCircle(gtx, image.Pt(x0+r+i*(2*r+gap), h/2-y), r, p.MetaIn)
	}
	return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// selColor highlights the selected messages' rows, in the accent's color.
func (u *UI) selColor() color.NRGBA { return withAlpha(u.pal.Green, 0x26) }

// flashColor highlights the message just jumped to.
func (u *UI) flashColor() color.NRGBA { return withAlpha(u.pal.Green, 0x30) }

func withAlpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}

// layoutMessageRow draws one message with its interactions: the hover
// chevron and right-click menu, selection, and the flash after jumping to
// it from a reply.
func (u *UI) layoutMessageRow(gtx C, c *model.Chat, r convRow, maxW, margin int) D {
	p := u.pal
	m := r.msg
	w := gtx.Constraints.Max.X
	sel := u.conv.selecting
	ann := u.announcementsOf(c) != nil
	channel := isChannelID(c.ID)
	switch {
	case ann:
		maxW = annWidth(gtx, w)
	case channel:
		maxW = postWidth(gtx, w)
	}
	rowKey := "row:" + m.ID
	if sel && u.btn(rowKey).Clicked(gtx) {
		if u.conv.picked[m.ID] {
			delete(u.conv.picked, m.ID)
		} else {
			u.conv.picked[m.ID] = true
		}
	}
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Max: image.Pt(w, gtx.Constraints.Max.Y)}
	// Privacy mode shows the message under the pointer, or being used.
	reveal := u.hovered[m.ID] || u.btn("chev:"+m.ID).Hovered() || (u.ctx.isOpen() && u.ctx.msg == m) || u.textSel.id == m.ID
	reveal = reveal || u.hovered["cards:"+m.ID]
	unhide := u.hiding(gtx, secretMessages, "msg:"+m.ID, reveal)
	bubble := record(cgtx, func(gtx C) D { return u.layoutMessage(gtx, c, r, maxW) })
	cardH := u.conv.cardH
	// A carousel's cards go under the message, across the whole row and
	// into the margin beside it, as in WhatsApp Web.
	var cards part
	if len(m.Cards) > 0 && m.Kind != model.KindDeleted {
		cards = record(gtx, func(gtx C) D { return u.layoutCarousel(gtx, c, m, w, w+max(0, margin-gtx.Dp(14))) })
	}
	x := 0
	switch {
	case ann, channel:
		x = (w - bubble.size.X) / 2 // down the middle, whoever sent it
	case m.FromMe:
		x = w - bubble.size.X
	}
	h := bubble.size.Y
	focus := image.Rectangle{Min: image.Pt(x, 0), Max: image.Pt(x+bubble.size.X, h)}
	cardsY := h + gtx.Dp(cardGap)
	if cards.size.Y > 0 {
		h = cardsY + cards.size.Y
		focus = image.Rect(0, 0, w, h)
	}
	band := image.Rect(-margin, -gtx.Dp(2), w+margin, h+gtx.Dp(2))
	if u.conv.flash != "" && r.has(u.conv.flash) {
		u.drawFlash(gtx, band)
	}
	if sel && u.conv.picked[m.ID] {
		fillRect(gtx, u.selBand(margin, w, h), u.selColor())
	}
	bubble.at(gtx, x, 0)
	if cards.size.Y > 0 {
		cards.at(gtx, 0, cardsY)
		if !sel {
			// Not in the area below: two quick clicks on an arrow would
			// count as a double click, which replies.
			t := op.Offset(image.Pt(0, cardsY)).Push(gtx.Ops)
			u.hoverArea(gtx, "cards:"+m.ID, cards.size)
			if u.rightClick(gtx, "cards:"+m.ID, cards.size) {
				u.openMessageMenu(m)
			}
			t.Pop()
		}
	}
	u.focusMessage(gtx, m.ID, focus)
	if c.IsGroup && r.first && !m.FromMe && !ann {
		// The sender's avatar sits in the left margin, level with the bubble.
		sz := gtx.Dp(29)
		t := op.Offset(image.Pt(x-min(gtx.Dp(40), margin), 0)).Push(gtx.Ops)
		u.avatar(gtx, m.SenderID, m.Sender, false, dp(gtx, sz))
		u.senderButton(gtx, m, image.Point{}, image.Pt(sz, sz))
		t.Pop()
	}
	unhide()
	if !sel {
		t := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		// Buttons beside the bubble (sidebuttons.go); announcements
		// have their Forward instead.
		hovered, side := u.sideHover(gtx, c, m, bubble.size, x, w, margin, !ann)
		// A double click beside the bubble replies too, as in WhatsApp; a
		// right click only on it opens its menu.
		right, at, double := u.pressArea(gtx, m.ID, image.Rect(-margin-x, 0, w+margin-x, bubble.size.Y))
		if right && !at.In(image.Rectangle{Max: bubble.size}) {
			right = false
		}
		if right {
			u.openMessageMenu(m)
		}
		// A double click on the text selects a word instead.
		if double && m.Kind != model.KindDeleted && (u.textSel.id != m.ID || u.textSel.clicks < 2) && u.sendBlocked(c) == "" {
			u.startReply(m)
		}
		chev := u.btn("chev:" + m.ID)
		if chev.Clicked(gtx) {
			u.openChevronMenu(m)
		}
		// The chevron covers part of the bubble's hover area, so it keeps
		// itself visible while it is hovered. It fades and slides in.
		show := (hovered || chev.Hovered() || (u.ctx.isOpen() && u.ctx.msg == m)) && m.Kind != model.KindSticker && !isRound(m) && u.jumbo(c, m) == nil
		if cv := smooth(u.anims.fade(gtx, animKey{p: chev, tag: tagShow}, show, durHoverIn, durHoverOut)); cv > 0 {
			bg := p.BubbleIn
			if m.FromMe {
				bg = p.BubbleOut
			}
			fg := p.MetaIn
			if m.Kind == model.KindImage && !ann {
				bg, fg = argb(0x000000, 0x60), rgb(0xffffff)
			}
			ct := op.Offset(image.Pt(bubble.size.X-gtx.Dp(26+5), gtx.Dp(4))).Push(gtx.Ops)
			fx := pushFx(gtx, cv, moveBy(float32(gtx.Dp(6))*(1-cv), 0))
			u.chevronButton(gtx, chev, bg, fg)
			fx.Pop()
			ct.Pop()
		}
		if ann && m.Kind != model.KindDeleted && m.Kind != model.KindUnsupported && m.Kind != model.KindWaiting && m.Kind != model.KindSticker && !isRound(m) {
			// Announcements offer a forward button beside them, when there's room.
			if bx := bubble.size.X + gtx.Dp(sideBtnGap); x+bx+gtx.Dp(sideBtn) <= w+margin {
				ft := op.Offset(image.Pt(bx, 0)).Push(gtx.Ops)
				u.forwardButton(gtx, m, cardH)
				ft.Pop()
			}
		}
		u.layoutSideButtons(gtx, m, side, bubble.size, hovered)
		t.Pop()
	}
	if sel {
		// The whole row toggles, with the space around it.
		t := op.Offset(image.Pt(-margin, -u.conv.band[0])).Push(gtx.Ops)
		rg := gtx
		rg.Constraints = layout.Exact(u.selBand(margin, w, h).Size())
		clickable(rg, u.btn(rowKey), func(gtx C) D { return D{Size: gtx.Constraints.Max} })
		t.Pop()
	}
	return D{Size: image.Pt(w, h)}
}

// drawFlash highlights band, the row of the message just jumped to. The
// highlight fades in quickly and out slowly.
func (u *UI) drawFlash(gtx C, band image.Rectangle) {
	const in, out = 200 * time.Millisecond, 600 * time.Millisecond
	left := u.conv.flashUntil.Sub(u.now())
	if left <= 0 {
		u.conv.flash = ""
		return
	}
	if !perf.animations {
		fillRect(gtx, band, u.flashColor())
		gtx.Execute(op.InvalidateCmd{At: u.conv.flashUntil})
		return
	}
	a := min(1, float32(flashTime-left)/float32(in), float32(left)/float32(out))
	fillRect(gtx, band, faded(u.flashColor(), smooth(a)))
	if left > out && flashTime-left > in {
		gtx.Execute(op.InvalidateCmd{At: u.conv.flashUntil.Add(-out)})
	} else {
		gtx.Execute(op.InvalidateCmd{})
	}
}

func (u *UI) systemChip(gtx C, txt string) D {
	p := u.pal
	gtx.Constraints.Min = image.Point{}
	return u.card(gtx, 8, p.DateChip, func(gtx C) D {
		return layout.Inset{Left: 11, Right: 11, Top: 4, Bottom: 5}.Layout(gtx,
			u.label(13, txt, p.DateChipText, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
	})
}

func (u *UI) encryptionNotice(gtx C, maxW int) D {
	p := u.pal
	gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, max(maxW, gtx.Dp(300)))
	gtx.Constraints.Min.X = 0
	return u.card(gtx, 8, p.Encryption, func(gtx C) D {
		return layout.Inset{Left: 12, Right: 12, Top: 6, Bottom: 7}.Layout(gtx, func(gtx C) D {
			txt := "🔒 Messages and calls are end-to-end encrypted. Only people in this chat can read, listen to, or share them."
			switch c := u.selected; {
			case c == nil:
			case isChannelID(c.ID):
				// WhatsApp's note in a channel: its updates aren't encrypted.
				txt = "🔒 This channel has added privacy for your profile and phone number."
			case c.Self:
				txt = "🔒 Messages to yourself are end-to-end encrypted. No one else, not even WhatsApp, can read, listen to, or share them."
			case isAgentID(c.ID):
				txt = "Messages in this chat are sent through a secure Meta service."
			case c.Bot:
				// WhatsApp's note at the top of a Meta AI chat.
				txt = "Messages are generated by AI. Some may be inaccurate or inappropriate."
			}
			l := u.label(12.5, txt, p.EncryptionText, labelOpts{align: text.Middle})
			l.MaxLines = 0
			return l.Layout(gtx)
		})
	})
}

// card draws w on a rounded rectangle. Light mode adds WhatsApp's 1px shadow.
func (u *UI) card(gtx C, radius unit.Dp, bg color.NRGBA, w layout.Widget) D {
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()
	r := gtx.Dp(radius)
	rect := image.Rectangle{Max: dims.Size}
	if !u.dark {
		fillRRect(gtx, rect.Add(image.Pt(0, 1)), r, argb(0x0b141a, 0x21))
	}
	fillRRect(gtx, rect, r, bg)
	call.Add(gtx.Ops)
	return dims
}

// nbspWidth returns the advance of a non-breaking space at the given size.
// Bubbles pad their text with NBSPs so the timestamp can sit on the last line
// when it fits (the same trick WhatsApp Web uses with an inline spacer).
func (u *UI) nbspWidth(gtx C, size unit.Sp) float32 {
	px := gtx.Sp(size)
	if w, ok := u.conv.nbsp[px]; ok {
		return w
	}
	const n = 20
	measure := func(s string) int {
		m := op.Record(gtx.Ops)
		gtx := gtx
		gtx.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
		d := u.label(size, s, color.NRGBA{}).Layout(gtx)
		m.Stop()
		return d.Size.X
	}
	spaces := make([]rune, n)
	for i := range spaces {
		spaces[i] = '\u00a0'
	}
	w := float32(measure("x"+string(spaces)+"x")-measure("xx")) / n
	if w <= 0 {
		w = float32(gtx.Sp(size)) * 0.27
	}
	if u.conv.nbsp == nil {
		u.conv.nbsp = make(map[int]float32)
	}
	u.conv.nbsp[px] = w
	return w
}

// deletedTag is the meta of a message kept with Keep deleted messages,
// and the name after it: the group admin's who deleted it, rather than its
// sender.
func deletedTag(m *model.Message) (tag, name string) {
	switch {
	case m.DeletedBy != "":
		return "Deleted by", plainText(m.DeletedBy)
	case m.DeletedByMe || m.FromMe:
		return "Deleted by you", ""
	}
	return "Deleted", ""
}

func (u *UI) layoutMeta(gtx C, m *model.Message, col color.NRGBA, tickCol *color.NRGBA) D {
	secretName := u.secretOf(secretNames)
	defer u.unhidden()()
	gtx.Constraints.Min = image.Point{}
	var children []layout.FlexChild
	if m.Starred {
		children = append(children,
			layout.Rigid(iconW(icStarFill, 14, col)),
			layout.Rigid(layout.Spacer{Width: 3}.Layout))
	}
	if m.Pinned && m.Kind != model.KindDeleted {
		// Pinned, as WhatsApp Web marks it beside the time.
		children = append(children,
			layout.Rigid(iconW(icPinFill, 13, col)),
			layout.Rigid(layout.Spacer{Width: 3}.Layout))
	}
	if m.Kept && m.Kind != model.KindDeleted {
		// Kept in a disappearing chat.
		children = append(children,
			layout.Rigid(iconW(icKept, 13, col)),
			layout.Rigid(layout.Spacer{Width: 3}.Layout))
	}
	if !m.Revoked.IsZero() && m.Kind != model.KindDeleted {
		// Kept with Keep deleted messages (extras.go).
		tag, name := deletedTag(m)
		children = append(children,
			layout.Rigid(iconW(icBlock, 14, u.pal.Danger)),
			layout.Rigid(layout.Spacer{Width: 2}.Layout),
			layout.Rigid(u.label(12.5, tag, u.pal.Danger).Layout))
		if name != "" {
			// Cut short rather than push the time out, and hidden in
			// privacy mode.
			l := u.label(12.5, name, u.pal.Danger)
			l.hide = secretName
			children = append(children,
				layout.Rigid(layout.Spacer{Width: 3}.Layout),
				layout.Flexed(1, func(gtx C) D {
					gtx.Constraints.Min.X = 0
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(120))
					return l.Layout(gtx)
				}))
		}
		children = append(children, layout.Rigid(layout.Spacer{Width: 4}.Layout))
	}
	// A bot's answer streams in as edits; WhatsApp doesn't mark it edited.
	if !m.Edited.IsZero() && m.Kind != model.KindDeleted && (m.FromMe || !isBotChat(u.chatByID(m.ChatID))) {
		children = append(children,
			layout.Rigid(u.label(12.5, "Edited", col).Layout),
			layout.Rigid(layout.Spacer{Width: 4}.Layout))
	}
	if s := u.translateMeta(m); s != "" {
		children = append(children,
			layout.Rigid(u.label(12.5, s, col).Layout),
			layout.Rigid(layout.Spacer{Width: 4}.Layout))
	}
	channel := isChannelID(m.ChatID)
	if channel && u.ownsChannel(m.ChatID) && m.Kind != model.KindDeleted {
		// Its admins see how many saw each update, as on WhatsApp:
		// "👁 28 • 10:35".
		children = append(children,
			layout.Rigid(iconW(icVisibilityFill, 14, col)),
			layout.Rigid(layout.Spacer{Width: 4}.Layout),
			layout.Rigid(u.label(12.5, compactCount(m.Views)+" • ", col).Layout))
	}
	children = append(children, layout.Rigid(u.label(12.5, daytime.Format(m.Time), col).Layout))
	// A channel's updates have no receipts: one that went shows one tick.
	if m.FromMe && m.Kind != model.KindDeleted && m.Call == nil {
		r := m.Receipt
		if channel && r != model.Pending && r != model.Failed {
			r = model.Sent
		}
		ic, tc := receiptIcon(r, u.pal, true)
		if m.Receipt != model.Read && m.Receipt != model.Failed {
			tc = col
			if tickCol != nil {
				tc = *tickCol
			}
		}
		children = append(children,
			layout.Rigid(layout.Spacer{Width: 3}.Layout),
			layout.Rigid(iconW(ic, 17, tc)),
		)
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

type part struct {
	call op.CallOp
	size image.Point
}

func record(gtx C, w layout.Widget) part {
	m := op.Record(gtx.Ops)
	d := w(gtx)
	return part{m.Stop(), d.Size}
}

func (p part) at(gtx C, x, y int) {
	t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	p.call.Add(gtx.Ops)
	t.Pop()
}

// layoutMessage draws a bubble (or a sticker) plus its reaction pill, and
// an announcement's replies beside that.
// A carousel's cards aren't part of it (layoutMessageRow).
func (u *UI) layoutMessage(gtx C, c *model.Chat, r convRow, maxW int) D {
	m := r.msg
	// A reaction that changes while the chat is open pops in.
	pop := animKey{id: m.ID, tag: tagPop}
	key := reactionKey(m)
	if old, ok := u.conv.reactions[m.ID]; !ok || old != key {
		if ok && key != "" {
			u.anims.start(pop)
		}
		if u.conv.reactions == nil {
			u.conv.reactions = make(map[string]string)
		}
		u.conv.reactions[m.ID] = key
	}
	var dims D
	ann := u.announcementsOf(c) != nil
	sticker := m.Kind == model.KindSticker || isRound(m)
	switch {
	case sticker && ann:
		dims = u.layoutAnnSticker(gtx, m, maxW)
	case sticker:
		dims = u.layoutStickerMessage(gtx, c, m, r.first, maxW)
	case u.jumbo(c, m) != nil:
		dims = u.layoutJumboMessage(gtx, c, m, u.jumbo(c, m), r.first, maxW)
	default:
		dims = u.layoutBubble(gtx, c, m, r.first, maxW)
	}
	u.conv.cardH = dims.Size.Y
	bubble := dims.Size
	var replies part
	out := m.FromMe
	switch {
	case ann:
		replies = u.repliesPill(gtx, m)
	case isChannelID(c.ID):
		// A channel's pills start at the card's left, the forward one
		// after the reactions.
		replies, out = u.forwardsPill(gtx, m), false
	}
	dims = u.reactionPill(gtx, dims, []*model.Message{m}, out, ann && sticker, replies, pop)
	return u.stickerReactions(gtx, []*model.Message{m}, bubble, dims, m.FromMe)
}

// layoutBubble draws one message bubble, sized to its content.
func (u *UI) layoutBubble(gtx C, c *model.Chat, m *model.Message, tail bool, maxW int) D {
	size, draw := u.recordBubble(gtx, c, m, tail, maxW, false)
	draw(gtx, size.Y)
	return D{Size: size}
}

// recordBubble lays a bubble out, and returns its size and what draws it at
// that height or a greater one, its buttons staying at the bottom. A
// carousel's card is as wide as it may be, its picture of one height
// whatever its shape, and has no time or ticks: the message over it does.
func (u *UI) recordBubble(gtx C, c *model.Chat, m *model.Message, tail bool, maxW int, card bool) (image.Point, func(gtx C, h int)) {
	p := u.pal
	out := m.FromMe
	bg, quoteBg, textCol, metaCol, secondary := p.BubbleIn, p.QuoteIn, p.Text, p.MetaIn, p.TextSecondary
	if out {
		bg, quoteBg, textCol, metaCol, secondary = p.BubbleOut, p.QuoteOut, p.TextOut, p.MetaOut, p.SecondaryOut
	}
	// A whisper's local record is drawn as yours, tinted apart from a plain
	// message and headed by who it went to.
	whisper := len(m.Whisper) > 0 && m.Kind != model.KindDeleted
	if whisper {
		bg = mix(bg, whisperTint, 0.18)
		quoteBg = mix(quoteBg, whisperTint, 0.18)
	}
	isImg := m.Kind == model.KindImage
	// An unopened view once message is a card, framed like a picture.
	voCard := m.Kind == model.KindViewOnce && !m.Opened
	// So is a call (calls.go).
	callCard := m.Call != nil && m.Kind == model.KindText
	framed := isImg || voCard || callCard
	footerText, buttons := m.Footer, m.Buttons
	if m.Kind == model.KindDeleted || m.Kind == model.KindUnsupported || m.Kind == model.KindWaiting {
		footerText, buttons = "", nil
	}
	if cb := cardButtons(m); len(cb) > 0 {
		buttons = append(slices.Clip(buttons), cb...)
	}
	for i := range buttons {
		if u.btn("mbtn:" + m.ID + ":" + itoa(i)).Clicked(gtx) {
			if i < len(m.Buttons) {
				u.pressButton(m, i)
			} else {
				u.pressCardButton(m, buttons[i])
			}
		}
	}

	// An announcement's card is as wide as it may be, headed by its
	// sender; a channel's update is the same card without the header.
	ann := u.announcementsOf(c) != nil || isChannelID(c.ID)
	if ann {
		tail = false
	}
	padL, padR, padT, padB := gtx.Dp(9), gtx.Dp(8), gtx.Dp(6), gtx.Dp(8)
	if framed {
		padL, padR, padT, padB = gtx.Dp(3), gtx.Dp(3), gtx.Dp(3), gtx.Dp(3)
	}
	inner := maxW - padL - padR
	if hasLinkCard(m) && wideLink(m) && !ann {
		// A big link picture sets the bubble's width, and the text wraps
		// to it; a long text would otherwise stretch the picture with it.
		inner = min(inner, gtx.Dp(wideLinkW))
	}
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Max: image.Pt(inner, 1<<20)}

	// Timestamp and receipt ticks.
	metaOnImage := isImg && m.Text == "" && footerText == ""
	var tickCol *color.NRGBA
	if metaOnImage {
		white := rgb(0xffffff)
		metaCol, tickCol = white, &white
	}
	meta := record(cgtx, func(gtx C) D {
		if card {
			return D{}
		}
		return u.layoutMeta(gtx, m, metaCol, tickCol)
	})

	// Measure natural widths first; the quote and image stretch to the widest part.
	contentW := 0
	var sender, senderPhone, body part
	hasSender := c.IsGroup && !out && tail && m.Sender != ""
	phoneGap := gtx.Dp(16)
	if hasSender {
		sgtx := cgtx
		if m.SenderPhone != "" {
			// Someone you haven't saved: their number at the line's other
			// end, as on WhatsApp. The name gives way first.
			senderPhone = record(cgtx, func(gtx C) D {
				return u.labelOf(secretNames, 13, m.SenderPhone, secondary, labelOpts{maxLines: 1}).Layout(gtx)
			})
			sgtx.Constraints.Max.X = max(0, sgtx.Constraints.Max.X-senderPhone.size.X-phoneGap)
		}
		sender = record(sgtx, func(gtx C) D { return u.layoutSenderName(gtx, m, p.BubbleIn) })
		contentW = max(contentW, sender.size.X)
		if senderPhone.size.X > 0 {
			contentW = max(contentW, sender.size.X+phoneGap+senderPhone.size.X)
		}
	}
	var head part
	headX := gtx.Dp(9) - padL // the header lines up with text
	if ann && !isChannelID(c.ID) && (out || m.Sender != "") {
		hgtx := cgtx
		hgtx.Constraints.Max.X = inner - 2*headX
		hgtx.Constraints.Min.X = hgtx.Constraints.Max.X
		head = record(hgtx, func(gtx C) D { return u.layoutAnnHeader(gtx, m) })
	}
	if ann || card {
		contentW = inner
	} else if len(m.Cards) > 0 {
		contentW = min(inner, gtx.Dp(cardWidth)-padL-padR) // as wide as its cards
	}

	imgW, imgH := 0, 0
	textInset := 0 // horizontal inset of text inside image bubbles
	var img *imgEntry
	if isImg {
		imgW = min(inner, gtx.Dp(330))
		maxPx := gtx.Dp(330)
		if ann {
			imgW, maxPx = inner, inner
		}
		imgH = imgW * 3 / 4
		img = u.messageImage(m, maxPx)
		// Sized by the picture itself, in privacy mode too: a blurred one
		// is a few pixels, and only roughly its shape.
		if pic := u.clearImage(m, maxPx); pic != nil && pic.state == imgReady {
			ratio := float32(pic.size.Y) / float32(pic.size.X)
			imgH = int(float32(imgW) * min(max(ratio, 0.4), 1.4))
		}
		if card {
			imgW = inner
			imgH = imgW * cardPicH / (cardWidth - 6)
		}
		contentW = max(contentW, imgW)
		textInset = gtx.Dp(6)
	}

	// Read the click before the card lays out its button, but open only
	// after measuring it so the viewer can grow from the clicked bounds.
	voButton := u.btn("vo:" + m.ID)
	voClicked := voButton.Clicked(gtx)
	textSize := unit.Sp(15.7)
	if big := bigEmojiSize(m); big > 0 {
		textSize = big
		defer u.emojiIn(emojiAlone)()
	}
	text := m.Text
	italic := false
	var lead layout.Widget // icon before the text (media types, deleted)
	var voc part           // an unopened view once message's card
	switch {
	case m.Kind == model.KindDeleted:
		text, textCol, italic = m.DeletedNote(), secondary, true
		lead = iconW(icBlock, 19, secondary)
		if m.DeletedBy != "" {
			defer u.as(secretNames | secretMessages)() // it says by whom
		}
	case m.Kind == model.KindUnsupported:
		text, textCol, italic = "This message couldn't load. Open the message on your phone to view it.", secondary, true
		lead = iconW(icUnsupported, 19, secondary)
	case m.Kind == model.KindWaiting && m.Restricted:
		// Restricted says how it came, not that restricted chat is still on.
		text, textCol, italic = "This message was sent while restricted chat was on, so it didn't come to linked devices. "+
			"Your phone should send it once restricted chat is off.", secondary, true
		lead = iconW(icShield, 19, secondary)
	case m.Kind == model.KindWaiting:
		text, textCol, italic = "Waiting for this message. This may take a while.", secondary, true
		lead = iconW(icClock, 19, secondary)
	case m.LocationRequest:
		text, textCol, italic = locationRequestText(m), secondary, true
		lead = iconW(mediaIcon(model.MediaLocation), 20, secondary)
	case voCard:
		text, textInset = "", gtx.Dp(6)
		voc = record(cgtx, func(gtx C) D { return u.layoutViewOnceCard(gtx, m, 0, meta.size, bg, secondary) })
		contentW = max(contentW, voc.size.X)
	case callCard:
		text, textInset = "", gtx.Dp(6)
		voc = record(cgtx, func(gtx C) D { return u.layoutCallCard(gtx, m, 0, meta.size, bg, textCol, secondary) })
		contentW = max(contentW, voc.size.X)
	case m.Kind == model.KindViewOnce:
		text, textCol, italic = u.viewOnceText(gtx, m), secondary, true
		lead = func(gtx C) D {
			defer op.Offset(image.Pt(0, gtx.Dp(2))).Push(gtx.Ops).Pop() // level with the text
			if m.Zap {
				return u.viewOnceBadge(gtx, m, 20, secondary)
			}
			return u.viewOnceRingIcon(gtx, 20, secondary, false)
		}
	case hasAttachment(m):
		text = attachmentCaption(m) // under the document card or player
	case !isImg && m.Media != model.MediaNone:
		lead = iconW(mediaIcon(m.Media), 20, secondary)
		text = mediaLabel(m)
		if m.Media == model.MediaVoice {
			text = "Voice message · " + mediaLabel(m)
		}
	}
	if lead == nil && !voCard && !callCard {
		text = u.shownText(m, text) // its translation, when it shows one
	}
	offer, pay := m.Offer, m.Payment
	if m.Kind != model.KindText && !isImg {
		offer, pay = nil, nil // deleted, or not shown
	}
	var payCard part // a payment's card, over its text
	if pay != nil {
		payCard = record(cgtx, func(gtx C) D { return u.layoutPayment(gtx, pay, 0, bg, textCol, secondary) })
		contentW = max(contentW, min(inner, max(payCard.size.X-gtx.Dp(offerOut)*2, gtx.Dp(240))))
	}
	var offHead, offCard part // an offer's card, under the message's header
	if offer != nil {
		u.offerClicked(gtx, m)
		if rest, ok := strings.CutPrefix(text, "*"+offer.Header+"*"); ok && offer.Header != "" {
			text = strings.TrimPrefix(rest, "\n")
			offHead = record(cgtx, u.label(textSize, offer.Header, textCol, labelOpts{weight: font.Medium, maxLines: 4}).Layout)
			contentW = max(contentW, offHead.size.X+2*textInset)
		}
		offCard = record(cgtx, func(gtx C) D { return u.layoutOffer(gtx, offer, 0, bg, textCol, secondary) })
		contentW = max(contentW, min(inner, max(offCard.size.X-gtx.Dp(offerOut)*2, gtx.Dp(240))))
	}
	var att part // document card or audio player
	if hasAttachment(m) {
		cols := bubbleColors{bg: bg, card: quoteBg, text: textCol, secondary: secondary}
		att = record(cgtx, func(gtx C) D { return u.layoutAttachment(gtx, c, m, inner, meta.size.X, meta.size.Y, cols) })
		contentW = max(contentW, att.size.X)
	}
	leadW := 0
	if lead != nil {
		leadW = gtx.Dp(25)
	}
	var (
		bodyOpts     richOpts
		bodyGtx      C
		bodyHasRTL   bool
		bodyLastRTL  bool
		bodyDeferred bool
		metaBelow    bool
	)
	if text != "" {
		nbsp := u.nbspWidth(gtx, textSize)
		prefix := ""
		if leadW > 0 {
			indent := make([]rune, int(float32(leadW)/nbsp)+1)
			for i := range indent {
				indent[i] = '\u00a0'
			}
			prefix = string(indent)
		}
		tgtx := cgtx
		if isImg {
			tgtx.Constraints.Max.X = imgW - 2*textInset
		}
		o := richOpts{italic: italic, prefix: prefix}
		if lead == nil {
			text = u.textOpts(gtx, c, m, text, &o)
		}
		plainBody := displayText(plainText(text))
		bodyLastRTL = textdirection.LastParagraphDirection(plainBody, gtx.Locale.Direction) == system.RTL
		bodyHasRTL = bodyLastRTL || hasRTLParagraph(plainBody, gtx.Locale.Direction)
		if footerText == "" && !bodyLastRTL && !card {
			// The meta sits at the end of the last line, or of the footer.
			o.suffix = u.metaSpacer(gtx, textSize, meta.size.X)
		}
		bodyOpts, bodyGtx = o, tgtx
		// When the bubble has RTL text and elements below that may widen
		// contentW, probe width without consuming pointer/selection events
		// so the final right-aligned pass registers them at the true position.
		bodyDeferred = bodyHasRTL && (m.Quote != nil || hasLinkCard(m) || m.StatusMention != nil || offer != nil || pay != nil || len(buttons) > 0 || footerText != "" || isImg || contentW > 2*textInset)
		if bodyDeferred {
			probe := o
			probe.sel, probe.links, probe.more = "", "", nil
			body = record(tgtx, func(gtx C) D {
				return u.layoutRich(gtx, text, textSize, textCol, secondary, probe)
			})
		} else {
			body = record(tgtx, func(gtx C) D {
				return u.layoutRich(gtx, text, textSize, textCol, secondary, o)
			})
		}
		contentW = max(contentW, body.size.X+2*textInset)
	} else if !isImg {
		contentW = max(contentW, meta.size.X)
	}

	// A business message's footer, with the meta at its end. A bot's
	// footer once held a 39 KB menu of 755 lines: laid out whole on every
	// frame it showed, it took 250 ms a frame. WhatsApp's API allows 60
	// characters, so cut it where a message's text gets "Read more".
	var footer part
	if cut, more := readMore(footerText, 0); more {
		footerText = cut + "…"
	}
	if footerText != "" {
		const size = unit.Sp(13)
		nbsp := u.nbspWidth(gtx, size)
		spacer := strings.Repeat(" ", int(float32(meta.size.X+gtx.Dp(8))/nbsp)+1)
		plain := font.Font{Typeface: typeface}
		st := styledtext.Text(u.th.Shaper,
			styledtext.SpanStyle{Font: plain, Size: size, Color: secondary, Content: footerText},
			styledtext.SpanStyle{Font: plain, Size: size, Color: secondary, Content: " " + spacer})
		st.LineHeight, st.LineHeightScale = 18, 1
		fgtx := cgtx
		if isImg {
			fgtx.Constraints.Max.X = imgW - 2*textInset
		}
		footer = record(fgtx, func(gtx C) D { return st.Layout(gtx, nil) })
		contentW = max(contentW, footer.size.X+2*textInset)
	}

	// Buttons span the bubble below its content, one per row.
	btnH := gtx.Dp(44)
	var btnLabels []part
	for _, b := range buttons {
		lgtx := cgtx
		lgtx.Constraints.Max.X = max(0, inner-gtx.Dp(26))
		lb := record(lgtx, u.label(15, b.Label, p.BubbleButton, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		btnLabels = append(btnLabels, lb)
		contentW = max(contentW, min(inner, lb.size.X+gtx.Dp(26+32)))
	}
	if len(buttons) > 0 {
		contentW = max(contentW, min(inner, gtx.Dp(240)))
	}

	var whis part
	if whisper {
		whis = record(cgtx, func(gtx C) D { return u.whisperHeader(gtx, m.Whisper, secondary, inner-2*textInset) })
		contentW = max(contentW, whis.size.X+2*textInset)
	}

	var fwd part
	if m.Forwarded && m.Kind != model.KindDeleted {
		fwd = record(cgtx, func(gtx C) D {
			return u.forwardedLabel(gtx, m, textCol, secondary)
		})
		contentW = max(contentW, fwd.size.X+2*textInset)
	}

	var link part
	if hasLinkCard(m) {
		lw := min(inner, max(contentW, gtx.Dp(320)))
		if wideLink(m) {
			lw = min(inner, max(contentW, gtx.Dp(wideLinkW)))
		}
		link = record(cgtx, func(gtx C) D { return u.layoutLinkCard(gtx, m, lw, 7, quoteBg, textCol, secondary) })
		contentW = max(contentW, link.size.X)
	}

	var smc part // a status mention's card
	if m.StatusMention != nil {
		sw := min(inner, max(contentW, u.statusMentionWidth(cgtx, c, m)))
		smc = record(cgtx, func(gtx C) D { return u.layoutStatusMentionCard(gtx, c, m, sw, quoteBg, textCol, secondary) })
		contentW = max(contentW, smc.size.X)
	}
	var quote part
	if m.Quote != nil {
		qm := u.quotedMessage(m.Quote)
		qw := min(inner, max(contentW, gtx.Dp(180)))
		quote = record(cgtx, func(gtx C) D { return u.layoutQuote(gtx, m.ChatID, m.Quote, quoteBg, secondary, qw, qm) })
		contentW = max(contentW, quote.size.X)
		if quote.size.X < contentW {
			quote = record(cgtx, func(gtx C) D { return u.layoutQuote(gtx, m.ChatID, m.Quote, quoteBg, secondary, contentW, qm) })
		}
	}
	if voc.size.X > 0 && voc.size.X < contentW {
		if callCard {
			voc = record(cgtx, func(gtx C) D { return u.layoutCallCard(gtx, m, contentW, meta.size, bg, textCol, secondary) })
		} else {
			voc = record(cgtx, func(gtx C) D { return u.layoutViewOnceCard(gtx, m, contentW, meta.size, bg, secondary) })
		}
	}
	if voClicked {
		size := voc.size
		if size == (image.Point{}) {
			// Replay opens from the compact "Opened" label instead.
			size = image.Pt(contentW-2*textInset, body.size.Y)
		}
		u.openViewOnce(m)
		if u.viewer.open && u.viewer.viewOnce && u.viewer.msgID == m.ID && u.viewer.anim.at.IsZero() {
			u.viewer.origin = u.viewerOrigin(gtx, voButton, size)
		}
	}
	if smc.size.X > 0 && smc.size.X < contentW {
		smc = record(cgtx, func(gtx C) D { return u.layoutStatusMentionCard(gtx, c, m, contentW, quoteBg, textCol, secondary) })
	}
	if u.btn("smention:"+m.ID).Clicked(gtx) && m.StatusMention != nil {
		u.openMentionedStatus(m)
	}
	if link.size.X > 0 && link.size.X < contentW {
		link = record(cgtx, func(gtx C) D { return u.layoutLinkCard(gtx, m, contentW, 7, quoteBg, textCol, secondary) })
	}
	if text != "" && bodyHasRTL {
		singleLineH := gtx.Sp(max(22, textSize*1.3)) + gtx.Dp(4)
		inlineRTL := bodyLastRTL && footerText == "" && lead == nil && !isImg &&
			body.size.Y <= singleLineH &&
			body.size.X+gtx.Dp(8)+meta.size.X <= bodyGtx.Constraints.Max.X &&
			contentW <= body.size.X+gtx.Dp(8)+meta.size.X+2*textInset
		if inlineRTL {
			contentW = max(contentW, body.size.X+gtx.Dp(8)+meta.size.X+2*textInset)
			if bodyDeferred {
				body = record(bodyGtx, func(gtx C) D {
					return u.layoutRich(gtx, text, textSize, textCol, secondary, bodyOpts)
				})
			}
		} else {
			if bodyLastRTL && footerText == "" && !card {
				metaBelow = true
			}
			minBodyW := max(0, contentW-2*textInset)
			if bodyDeferred || minBodyW > body.size.X {
				agtx := bodyGtx
				agtx.Constraints.Min.X = min(minBodyW, agtx.Constraints.Max.X)
				body = record(agtx, func(gtx C) D {
					return u.layoutRich(gtx, text, textSize, textCol, secondary, bodyOpts)
				})
			}
		}
	}
	u.quoteClicked(gtx, m)
	if cl := u.btn("img:" + m.ID); cl.Clicked(gtx) {
		if parent := u.cardParent(m); parent != nil {
			u.openViewerOn(cardPictures(parent), m)
		} else {
			u.openViewer(m)
		}
		u.viewer.origin = u.viewerOrigin(gtx, cl, image.Pt(imgW, imgH))
	}

	// Place everything, then paint the bubble behind it.
	macro := op.Record(gtx.Ops)
	y := 0
	if head.size.Y > 0 {
		top := gtx.Dp(12) - padT
		head.at(gtx, headX, top)
		y = top + head.size.Y + gtx.Dp(6)
		if framed {
			y += gtx.Dp(5)
		}
	}
	if hasSender {
		sx := 0
		if framed {
			sx = textInset
			y += gtx.Dp(3)
		}
		sender.at(gtx, sx, y)
		u.senderButton(gtx, m, image.Pt(sx, y), sender.size)
		if senderPhone.size.X > 0 {
			senderPhone.at(gtx, contentW-sx-senderPhone.size.X, y+(sender.size.Y-senderPhone.size.Y)/2)
		}
		y += sender.size.Y + gtx.Dp(2)
		if framed {
			y += gtx.Dp(3)
		}
	}
	if whisper {
		wx := 0
		if framed {
			wx = textInset
		}
		whis.at(gtx, wx, y)
		y += whis.size.Y + gtx.Dp(4)
	}
	if m.Forwarded && m.Kind != model.KindDeleted {
		fx := 0
		if framed {
			fx = textInset
			y += gtx.Dp(2)
		}
		fwd.at(gtx, fx, y)
		y += fwd.size.Y + gtx.Dp(3)
	}
	if m.Quote != nil {
		quote.at(gtx, 0, y)
		func() {
			t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			defer t.Pop()
			qg := gtx
			qg.Constraints = layout.Exact(quote.size)
			clickable(qg, u.btn("quote:"+m.ID), func(gtx C) D { return D{Size: quote.size} })
		}()
		y += quote.size.Y + gtx.Dp(5)
	}
	if link.size.Y > 0 {
		link.at(gtx, 0, y)
		y += link.size.Y + gtx.Dp(5)
	}
	if smc.size.Y > 0 {
		smc.at(gtx, 0, y)
		func() {
			defer op.Offset(image.Pt(0, y)).Push(gtx.Ops).Pop()
			sg := gtx
			sg.Constraints = layout.Exact(smc.size)
			clickable(sg, u.btn("smention:"+m.ID), func(gtx C) D { return D{Size: smc.size} })
		}()
		y += smc.size.Y + gtx.Dp(4)
	}
	if att.size.Y > 0 {
		att.at(gtx, 0, y)
		y += att.size.Y
		if text == "" && footerText == "" {
			meta.at(gtx, contentW-meta.size.X, y-meta.size.Y)
		} else {
			y += gtx.Dp(4)
		}
	}
	if voc.size.Y > 0 {
		voc.at(gtx, 0, y)
		y += voc.size.Y
		meta.at(gtx, contentW-meta.size.X-gtx.Dp(8), y-meta.size.Y-gtx.Dp(5))
	}
	if isImg {
		var metaSz image.Point
		if metaOnImage {
			metaSz = meta.size.Add(image.Pt(gtx.Dp(7), 0))
		}
		pill := u.layoutPicture(gtx, image.Rect(0, y, imgW, y+imgH), m, u.gifImage(m, img, max(imgW, imgH)), metaSz)
		func() {
			t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			defer t.Pop()
			ig := gtx
			ig.Constraints = layout.Exact(image.Pt(imgW, imgH))
			clickable(ig, u.btn("img:"+m.ID), func(gtx C) D { return D{Size: gtx.Constraints.Max} })
		}()
		pill.at(gtx, 0, 0)
		y += imgH
		if metaOnImage {
			meta.at(gtx, imgW-meta.size.X-gtx.Dp(7), y-meta.size.Y-gtx.Dp(5))
		} else {
			y += gtx.Dp(5)
		}
	}
	if offer != nil {
		if offHead.size.Y > 0 {
			offHead.at(gtx, textInset, y)
			y += offHead.size.Y + gtx.Dp(6)
		}
		// The card runs closer to the bubble's edges than its text.
		out := gtx.Dp(offerOut)
		if framed {
			out = 0
		}
		offCard = record(cgtx, func(gtx C) D { return u.layoutOffer(gtx, offer, contentW+2*out, bg, textCol, secondary) })
		offCard.at(gtx, -out, y)
		func() {
			defer op.Offset(image.Pt(-out, y)).Push(gtx.Ops).Pop()
			og := gtx
			og.Constraints = layout.Exact(offCard.size)
			clickable(og, u.btn("offer:"+m.ID), func(gtx C) D { return D{Size: offCard.size} })
		}()
		y += offCard.size.Y + gtx.Dp(8)
	}
	if pay != nil {
		out := gtx.Dp(offerOut)
		if framed {
			out = 0
		}
		payCard = record(cgtx, func(gtx C) D { return u.layoutPayment(gtx, pay, contentW+2*out, bg, textCol, secondary) })
		payCard.at(gtx, -out, y)
		y += payCard.size.Y + gtx.Dp(8)
	}
	if text != "" {
		body.at(gtx, textInset, y)
		if lead != nil {
			t := op.Offset(image.Pt(textInset, y)).Push(gtx.Ops)
			lead(gtx)
			t.Pop()
		}
		if m.Kind == model.KindViewOnce {
			t := op.Offset(image.Pt(textInset, y)).Push(gtx.Ops)
			vg := gtx
			vg.Constraints = layout.Exact(image.Pt(contentW-2*textInset, body.size.Y))
			clickable(vg, u.btn("vo:"+m.ID), func(gtx C) D { return D{Size: gtx.Constraints.Max} })
			t.Pop()
		}
		y += body.size.Y
		if footerText == "" {
			if metaBelow {
				y += meta.size.Y - gtx.Dp(2)
			}
			meta.at(gtx, contentW-meta.size.X-textInset, y-meta.size.Y+gtx.Dp(4))
			if isImg {
				y += gtx.Dp(5)
			}
		}
	}
	switch {
	case footerText != "":
		y += gtx.Dp(2)
		footer.at(gtx, textInset, y)
		y += footer.size.Y
		meta.at(gtx, contentW-meta.size.X-textInset, y-meta.size.Y+gtx.Dp(3))
		if isImg {
			y += gtx.Dp(5)
		}
	case text == "" && !isImg && att.size.Y == 0 && voc.size.Y == 0:
		meta.at(gtx, contentW-meta.size.X, y)
		y += meta.size.Y
	}
	content := macro.Stop()
	w := contentW + padL + padR
	btnsY := y + padB
	macro = op.Record(gtx.Ops)
	if len(buttons) > 0 {
		line := max(1, gtx.Dp(1))
		for i, lb := range btnLabels {
			top := i * btnH
			fillRect(gtx, image.Rect(-padL, top, w-padL, top+line), p.BubbleLine)
			ic := icReply
			switch buttons[i].Kind {
			case model.ButtonURL:
				ic = icOpenInNew
			case model.ButtonCopy:
				ic = icCopy
			case model.ButtonList:
				ic = icList
			case model.ButtonCall:
				ic = icCall
			case model.ButtonPhone:
				switch buttons[i].Value {
				case "send_location":
					ic = icLocation
				case "form_message", "review_and_pay", "review_order": // words alone, as on phones
					ic = nil
				default:
					ic = icInfo
				}
			case model.ButtonReply:
			default:
				ic = nil // the card buttons are words alone
			}
			if h := u.hover(gtx, u.btn("mbtn:"+m.ID+":"+itoa(i))); h > 0 {
				rr := clip.RRect{Rect: image.Rect(-padL, top+line, w-padL, top+btnH)}
				if i == len(btnLabels)-1 {
					rr.SE, rr.SW = gtx.Dp(8), gtx.Dp(8) // the bubble's corners
				}
				paintRRect(gtx, rr, faded(p.BubbleLine, h))
			}
			iconW := gtx.Dp(26)
			if ic == nil {
				iconW = 0
			}
			rowW := lb.size.X + iconW
			x := -padL + (w-rowW)/2
			if ic != nil {
				it := op.Offset(image.Pt(x, top+(btnH-gtx.Dp(20))/2)).Push(gtx.Ops)
				drawIcon(gtx, ic, 20, p.BubbleButton)
				it.Pop()
			}
			lb.at(gtx, x+iconW, top+(btnH-lb.size.Y)/2)
			func() {
				t := op.Offset(image.Pt(-padL, top)).Push(gtx.Ops)
				defer t.Pop()
				bg := gtx
				bg.Constraints = layout.Exact(image.Pt(w, btnH))
				clickable(bg, u.btn("mbtn:"+m.ID+":"+itoa(i)), func(gtx C) D { return D{Size: gtx.Constraints.Max} })
			}()
		}
		y += len(buttons) * btnH
	}
	btns := macro.Stop()

	size := image.Pt(w, y+padT+padB)
	return size, func(gtx C, h int) {
		u.paintBubble(gtx, w, h, bg, out, tail)
		defer op.Offset(image.Pt(padL, padT)).Push(gtx.Ops).Pop()
		content.Add(gtx.Ops)
		defer op.Offset(image.Pt(0, btnsY+h-size.Y)).Push(gtx.Ops).Pop()
		btns.Add(gtx.Ops)
	}
}

// textOpts sets in o how text, what message m of chat c says (or a part
// of it), is selected, clicked and cut short, and returns it cut.
func (u *UI) textOpts(gtx C, c *model.Chat, m *model.Message, text string, o *richOpts) string {
	if !u.conv.selecting {
		o.sel, o.links, o.mentions = m.ID, m.ID, m
	}
	if !m.FromMe {
		o.pills = pillMe
		if c.IsGroup && strings.ContainsRune(text, model.MentionAdmins) && u.amAdmin(c.ID) {
			o.pills |= pillAdmin
		}
	}
	more := u.btn("more:" + m.ID)
	if more.Clicked(gtx) {
		if u.conv.expanded == nil {
			u.conv.expanded = make(map[string]int)
		}
		u.conv.expanded[m.ID]++
	}
	if cut, ok := readMore(text, u.conv.expanded[m.ID]); ok {
		text, o.more = cut, more
	}
	return text
}

// metaSpacer is what follows a text of size to leave room for meta, meta px
// wide, at the end of its last line.
func (u *UI) metaSpacer(gtx C, size unit.Sp, meta int) string {
	n := int(float32(meta+gtx.Dp(8))/u.nbspWidth(gtx, size)) + 1
	return " " + strings.Repeat("\u00a0", n)
}

func hasRTLParagraph(s string, fallback system.TextDirection) bool {
	for _, line := range strings.Split(s, "\n") {
		if textdirection.ParagraphDirection(line, fallback) == system.RTL {
			return true
		}
	}
	return false
}

// paintBubble paints the bubble body and its tail (plus a 1px shadow in light mode).
// senderButton makes a group message's sender name (or picture) open
// their contact info.
func (u *UI) senderButton(gtx C, m *model.Message, at, size image.Point) {
	if m.SenderID == "" || u.conv.selecting {
		return
	}
	c := u.btn("sender:" + m.ID)
	if c.Clicked(gtx) {
		u.openContact(m.SenderID, m.Sender)
	}
	t := op.Offset(at).Push(gtx.Ops)
	sg := gtx
	sg.Constraints = layout.Exact(size)
	clickable(sg, c, func(gtx C) D { return D{Size: size} })
	t.Pop()
}

func (u *UI) paintBubble(gtx C, w, h int, bg color.NRGBA, out, tail bool) {
	r := gtx.Dp(8)
	rr := clip.RRect{Rect: image.Rect(0, 0, w, h), NW: r, NE: r, SW: r, SE: r}
	if tail {
		if out {
			rr.NE = 0
		} else {
			rr.NW = 0
		}
	}
	if !u.dark {
		shadow := rr
		shadow.Rect = shadow.Rect.Add(image.Pt(0, 1))
		paintRRect(gtx, shadow, argb(0x0b141a, 0x21))
	}
	paintRRect(gtx, rr, bg)
	if !tail {
		return
	}
	// The tail is a small curved triangle hanging off the top corner.
	tw, th := float32(gtx.Dp(8)), float32(gtx.Dp(13))
	var path clip.Path
	path.Begin(gtx.Ops)
	if out {
		x := float32(w)
		path.MoveTo(f32.Pt(x-1, 0))
		path.LineTo(f32.Pt(x+tw-2, 0))
		path.QuadTo(f32.Pt(x+tw, 0), f32.Pt(x+tw-1.2, 1.6))
		path.LineTo(f32.Pt(x, th))
		path.LineTo(f32.Pt(x-1, th))
	} else {
		path.MoveTo(f32.Pt(1, 0))
		path.LineTo(f32.Pt(-tw+2, 0))
		path.QuadTo(f32.Pt(-tw, 0), f32.Pt(-tw+1.2, 1.6))
		path.LineTo(f32.Pt(0, th))
		path.LineTo(f32.Pt(1, th))
	}
	path.Close()
	paint.FillShape(gtx.Ops, bg, clip.Outline{Path: path.End()}.Op())
}

// forwardedLabel draws "Forwarded" above a forwarded message's content,
// or "Forwarded many times" with a double arrow, like WhatsApp; and under
// it the name of the channel a post was forwarded from.
func (u *UI) forwardedLabel(gtx C, m *model.Message, text, secondary color.NRGBA) D {
	ic, txt := icForwardOne, "Forwarded"
	if m.ForwardedMany {
		ic, txt = icForward, "Forwarded many times"
	}
	row := func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(iconW(ic, 16, secondary)),
			layout.Rigid(layout.Spacer{Width: 4}.Layout),
			layout.Rigid(u.label(13, txt, secondary, labelOpts{italic: true, maxLines: 1}).Layout),
		)
	}
	name := ""
	if o := m.FromChannel; o != nil {
		name = first(o.Name, u.channelName(o.ID))
	}
	if name == "" {
		return row(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(row),
		layout.Rigid(layout.Spacer{Height: 2}.Layout),
		layout.Rigid(u.labelOf(secretNames, 14, name, text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
	)
}

// channelName is the name of a channel you follow or are suggested, or "".
func (u *UI) channelName(id string) string {
	if ch := u.channelByID(id); ch != nil {
		return ch.Name
	}
	return ""
}

// quoteStatus follows the poster's name in the quote of a status update.
const quoteStatus = " · Status"

// quoteTexts are a quote's two lines: who wrote what it quotes, and its
// text or what it is.
func (u *UI) quoteTexts(q *model.Quote) (name, txt string) {
	name = plainText(q.Sender)
	if name == "" {
		name = "You"
	}
	if q.Status {
		name += quoteStatus
	}
	txt = q.Text
	// A quote shows two or three lines. The whole quoted text was parsed
	// for them every frame: 250 KB of garbage a frame for a reply to a
	// long menu.
	if len(txt) > 4*quoteRunes {
		if i := runeOffset(txt, quoteRunes); i < len(txt) {
			txt = txt[:i]
		}
	}
	switch {
	case q.ViewOnce:
		txt = viewOnceLabel(&model.Message{Kind: model.KindViewOnce, Media: q.Media})
	case q.Media != model.MediaNone:
		txt = mediaLabel(&model.Message{Media: q.Media, Text: q.Text, Round: q.Round})
	}
	return name, txt
}

// layoutQuote draws a quoted message: a colored bar, the author and a
// snippet, plus the quoted picture's thumbnail when it's loaded (qm).
func (u *UI) layoutQuote(gtx C, chat string, q *model.Quote, bg, secondary color.NRGBA, width int, qm *model.Message) D {
	defer u.emojiIn(emojiQuotes)()
	p := u.pal
	name, txt := u.quoteTexts(q)
	who := strings.TrimSuffix(name, quoteStatus)
	col := u.senderColor(chat, q.SenderID, who)
	if who == "You" {
		col = p.Green
	}
	gtx.Constraints.Min.X = width
	gtx.Constraints.Max.X = width
	m := op.Record(gtx.Ops)
	right := unit.Dp(10)
	// A photo's quote shows it at the right, and so does a link's with a
	// picture, as WhatsApp's do.
	thumb := qm != nil && (qm.Kind == model.KindImage ||
		hasLinkCard(qm) && (len(qm.Thumb) > 0 || qm.ImageA != 0 || qm.ImageB != 0))
	if thumb {
		right = 66 // room for the thumbnail
	}
	dims := layout.Inset{Left: 12, Right: right, Top: 6, Bottom: 7}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.labelOf(secretNames, 13, name, col, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 1}.Layout),
			layout.Rigid(func(gtx C) D {
				children := []layout.FlexChild{}
				if ic := mediaIcon(q.Media); ic != nil {
					children = append(children, layout.Rigid(func(gtx C) D {
						return layout.Inset{Right: 4}.Layout(gtx, iconW(ic, 16, secondary))
					}))
				}
				// One line, cut with an ellipsis, as WhatsApp's.
				children = append(children, layout.Flexed(1, u.labelOf(secretMessages.withMentions(txt), 13.5, plainText(txt), secondary, labelOpts{maxLines: 1}).Layout))
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
			}),
		)
	})
	call := m.Stop()
	dims.Size.X = width
	r := gtx.Dp(7)
	defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, r).Push(gtx.Ops).Pop()
	fillRect(gtx, image.Rectangle{Max: dims.Size}, bg)
	fillRect(gtx, image.Rect(0, 0, gtx.Dp(4), dims.Size.Y), col)
	call.Add(gtx.Ops)
	if thumb {
		s := dims.Size.Y
		tr := image.Rect(width-s, 0, width, s)
		if img := u.messageImage(qm, s*2); img != nil && img.state == imgReady {
			paintCover(gtx, img.op, img.size, tr)
		} else if qm.ImageA != 0 || qm.ImageB != 0 {
			u.gradientImage(gtx, tr, qm.ImageA, qm.ImageB)
		}
	}
	return dims
}

// messageImage returns the best available picture for an image message:
// the downloaded media, or the embedded thumbnail while that loads.
func (u *UI) messageImage(m *model.Message, maxPx int) *imgEntry {
	if u.blurred() {
		return u.blurredImage(m)
	}
	return u.clearImage(m, maxPx)
}

// clearImage is messageImage out of privacy mode.
func (u *UI) clearImage(m *model.Message, maxPx int) *imgEntry {
	b := u.backend
	if (m.Media == model.MediaImage && u.photoWanted(m)) || m.Media == model.MediaSticker || wideLink(m) {
		get := u.images.get
		switch {
		case perf.sharpPhotos && m.Media == model.MediaImage:
			get = u.images.getWide // tall photos too fill their place unscaled
		case m.Media == model.MediaImage:
			// A portrait photo fills its bubble's width, as WhatsApp's do:
			// decoded only to its longest side, it would be scaled up and
			// look soft. Up to twice as tall as wide, then softer.
			get = func(key string, w int, load func() []byte) *imgEntry { return u.images.getWideUpTo(key, w, 2, load) }
		}
		full := get("m:"+m.ChatID+"/"+m.ID, maxPx, func() []byte { return b.MediaData(m.ChatID, m.ID) })
		if full.state == imgReady {
			return full
		}
	}
	if len(m.Thumb) > 0 {
		thumb := m.Thumb
		return u.images.get("t:"+m.ChatID+"/"+m.ID, maxPx, func() []byte { return thumb })
	}
	return nil
}

// photoWanted reports whether a picture's bubble shows the picture itself,
// downloading it if needed: always unless Settings > Chats turned photos
// off or its download was canceled, and then once it was downloaded (by
// its pill, or opening it in the viewer).
func (u *UI) photoWanted(m *model.Message) bool {
	return (u.autoPhotos || m.FromMe) && !u.transfers.stopped[fileKey(m)] || u.fileReady(m)
}

// blurredImage is messageImage in privacy mode: the thumbnail, or the
// picture when there is none, blurred. Nil while it loads.
func (u *UI) blurredImage(m *model.Message) *imgEntry {
	b := u.backend
	thumb := m.Thumb
	full := m.Media == model.MediaImage || m.Media == model.MediaSticker || wideLink(m)
	if len(thumb) == 0 && !full {
		return nil
	}
	chat, id := m.ChatID, m.ID
	e := u.images.getBlurred("m:"+chat+"/"+id, func() []byte {
		if len(thumb) > 0 {
			return thumb
		}
		return b.MediaData(chat, id)
	})
	if e.state != imgReady {
		return nil
	}
	return e
}

// paintPicture paints a picture preview in r: the image, the demo
// gradient, or a neutral placeholder.
func (u *UI) paintPicture(gtx C, r image.Rectangle, m *model.Message, img *imgEntry) {
	defer clip.UniformRRect(r, gtx.Dp(6)).Push(gtx.Ops).Pop()
	switch {
	case img != nil && img.state == imgReady:
		paintCover(gtx, img.op, img.size, r)
	case m.ImageA != 0 || m.ImageB != 0:
		u.gradientImage(gtx, r, m.ImageA, m.ImageB)
	default:
		fillRect(gtx, r, u.pal.Hover)
		isz := gtx.Dp(48)
		t := op.Offset(r.Min.Add(r.Size().Div(2)).Sub(image.Pt(isz/2, isz/2))).Push(gtx.Ops)
		drawIcon(gtx, icImage, 48, u.pal.TextSecondary)
		t.Pop()
	}
}

// layoutImage draws a picture preview in r, outside a chat's bubbles
// (those have layoutPicture). Videos get a play button and duration.
func (u *UI) layoutImage(gtx C, r image.Rectangle, m *model.Message, img *imgEntry) {
	u.paintPicture(gtx, r, m, img)
	if m.Media != model.MediaVideo && m.Media != model.MediaGIF || img != nil && img.live {
		return
	}
	playButton(gtx, r.Min.Add(r.Size().Div(2)), gtx.Dp(26), argb(0x000000, 0x80))
	if m.Duration > 0 {
		d := record(gtx, u.label(11.5, fmt.Sprintf("%d:%02d", m.Duration/60, m.Duration%60), rgb(0xffffff)).Layout)
		d.at(gtx, r.Min.X+gtx.Dp(8), r.Max.Y-d.size.Y-gtx.Dp(6))
	}
}

// playButton draws a round play button centered on c.
func playButton(gtx C, c image.Point, rad int, bg color.NRGBA) {
	fillCircle(gtx, c, rad, bg)
	var tri clip.Path
	tri.Begin(gtx.Ops)
	s := float32(rad) * 0.45
	cf := f32.Pt(float32(c.X), float32(c.Y))
	tri.MoveTo(cf.Add(f32.Pt(-s*0.6, -s)))
	tri.LineTo(cf.Add(f32.Pt(s, 0)))
	tri.LineTo(cf.Add(f32.Pt(-s*0.6, s)))
	tri.Close()
	paint.FillShape(gtx.Ops, rgb(0xffffff), clip.Outline{Path: tri.End()}.Op())
}

// quotedMessage returns the loaded message a reply quotes (an album's
// first picture), or nil.
func (u *UI) quotedMessage(q *model.Quote) *model.Message {
	if q.Status || q.ID == "" {
		return nil
	}
	for _, x := range u.msgs {
		if x.ID == q.ID || q.Album && x.Album == q.ID {
			return x
		}
	}
	return nil
}

// quoteClicked handles a click on the quote of m: it jumps to the message
// it quotes, or opens the status update it replies to.
func (u *UI) quoteClicked(gtx C, m *model.Message) {
	q := m.Quote
	if !u.btn("quote:"+m.ID).Clicked(gtx) || q == nil || q.ID == "" {
		return
	}
	if q.Status {
		u.openStatus(q.ID)
		return
	}
	id := q.ID
	if q.Album && u.quotedMessage(q) == nil && u.selected != nil {
		// Not loaded: the album's own ID is no message's.
		if first := u.backend.AlbumMessage(u.selected.ID, id); first != "" {
			id = first
		}
	}
	u.jumpFrom(m, id)
}

// layoutStickerMessage draws a sticker. A sticker that replies to a
// message sits in a bubble, under the quote and above its time, like
// WhatsApp.
func (u *UI) layoutStickerMessage(gtx C, c *model.Chat, m *model.Message, tail bool, maxW int) D {
	if m.Quote == nil {
		side := gtx.Dp(stickerDp)
		if isRound(m) {
			side = min(gtx.Dp(roundVideoDp), maxW)
		}
		if !(c.IsGroup && !m.FromMe && tail && m.Sender != "") {
			return u.layoutSticker(gtx, m, side)
		}
		// The first of a sender's run in a group is headed by their name.
		head := u.stickerHeader(gtx, m, side, maxW)
		st := record(gtx, func(gtx C) D { return u.layoutSticker(gtx, m, side) })
		head.at(gtx, 0, 0)
		x, y := stickerUnderHeader(gtx, head, st.size.X)
		st.at(gtx, x, y)
		return D{Size: image.Pt(max(head.size.X, x+st.size.X), y+st.size.Y)}
	}
	p := u.pal
	out := m.FromMe
	bg, quoteBg, metaCol, secondary := p.BubbleIn, p.QuoteIn, p.MetaIn, p.TextSecondary
	if out {
		bg, quoteBg, metaCol, secondary = p.BubbleOut, p.QuoteOut, p.MetaOut, p.SecondaryOut
	}
	u.quoteClicked(gtx, m)
	pad, inset := gtx.Dp(3), gtx.Dp(8)
	sz := gtx.Dp(stickerDp) // as one sent alone
	if isRound(m) {
		sz = gtx.Dp(roundVideoDp)
	}
	sz = min(sz, maxW-2*pad-2*inset)
	// The inner width: room for the quote to be read.
	w := min(max(sz+2*inset, gtx.Dp(216)), maxW-2*pad)
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Max: image.Pt(w, 1<<20)}
	var sender part
	hasSender := c.IsGroup && !out && tail && m.Sender != ""
	if hasSender {
		sender = record(cgtx, func(gtx C) D { return u.layoutSenderName(gtx, m, p.BubbleIn) })
	}
	quote := record(cgtx, func(gtx C) D {
		return u.layoutQuote(gtx, m.ChatID, m.Quote, quoteBg, secondary, w, u.quotedMessage(m.Quote))
	})
	meta := record(cgtx, func(gtx C) D { return u.layoutMeta(gtx, m, metaCol, nil) })

	content := op.Record(gtx.Ops)
	y := 0
	if hasSender {
		sender.at(gtx, gtx.Dp(6), gtx.Dp(3))
		u.senderButton(gtx, m, image.Pt(gtx.Dp(6), gtx.Dp(3)), sender.size)
		y += sender.size.Y + gtx.Dp(6)
	}
	quote.at(gtx, 0, y)
	func() {
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		defer t.Pop()
		qg := gtx
		qg.Constraints = layout.Exact(quote.size)
		clickable(qg, u.btn("quote:"+m.ID), func(gtx C) D { return D{Size: quote.size} })
	}()
	y += quote.size.Y + gtx.Dp(6)
	t := op.Offset(image.Pt((w-sz)/2, y)).Push(gtx.Ops)
	u.drawSticker(gtx, m, sz, !out)
	t.Pop()
	y += sz + gtx.Dp(4)
	meta.at(gtx, w-meta.size.X-gtx.Dp(5), y)
	y += meta.size.Y + gtx.Dp(2)
	call := content.Stop()

	bw, bh := w+2*pad, y+2*pad
	u.paintBubble(gtx, bw, bh, bg, out, tail)
	t = op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	t.Pop()
	return D{Size: image.Pt(bw, bh)}
}

// stickerHeader records the bubble over a group sticker that starts its
// sender's run: their name, in a bubble with the tail, as wide as the
// sticker (sz) and a margin, like WhatsApp.
func (u *UI) stickerHeader(gtx C, m *model.Message, sz, maxW int) part {
	p := u.pal
	padX, padY := gtx.Dp(9), gtx.Dp(8)
	ngtx := gtx
	ngtx.Constraints = layout.Constraints{Max: image.Pt(max(0, maxW-2*padX), 1<<20)}
	name := record(ngtx, func(gtx C) D { return u.layoutSenderName(gtx, m, p.BubbleIn) })
	w := min(maxW, max(name.size.X+2*padX, sz+gtx.Dp(24)))
	h := name.size.Y + 2*padY
	return record(gtx, func(gtx C) D {
		u.paintBubble(gtx, w, h, p.BubbleIn, false, true)
		name.at(gtx, padX, padY)
		u.senderButton(gtx, m, image.Pt(padX, padY), name.size)
		return D{Size: image.Pt(w, h)}
	})
}

// stickerUnderHeader is where a sticker sw wide goes under its header:
// a little below it, its right edge just inside the header's.
func stickerUnderHeader(gtx C, head part, sw int) (x, y int) {
	return max(0, head.size.X-sw-gtx.Dp(4)), head.size.Y + gtx.Dp(8)
}

// layoutSticker draws a sticker or video note, sz across, without a bubble,
// with the time on a chip under its corner, colored like the sender's
// bubbles.
func (u *UI) layoutSticker(gtx C, m *model.Message, sz int) D {
	p := u.pal
	u.drawSticker(gtx, m, sz, !m.FromMe)
	bg, metaCol := p.BubbleIn, p.MetaIn
	if m.FromMe {
		bg, metaCol = p.BubbleOut, p.MetaOut
	}
	meta := record(gtx, func(gtx C) D {
		return u.card(gtx, 8, bg, func(gtx C) D {
			return layout.Inset{Left: 6, Right: 6, Top: 2, Bottom: 3}.Layout(gtx, func(gtx C) D {
				return u.layoutMeta(gtx, m, metaCol, nil)
			})
		})
	})
	y := sz + gtx.Dp(2)
	x := sz - meta.size.X
	if x < 0 && !m.FromMe { // a long one ("Deleted by Alice") grows to the right
		x = 0
	}
	meta.at(gtx, x, y)
	return D{Size: image.Pt(sz, y+meta.size.Y)}
}

// stickerDp is a sticker's size in a chat, alone or in a reply.
const stickerDp unit.Dp = 150

// stickerPicture draws a sticker (or its placeholder) in an sz square.
func (u *UI) stickerPicture(gtx C, m *model.Message, sz int) {
	u.paintSticker(gtx, m, sz, false)
}

// drawSticker is stickerPicture for a chat: a Lottie sticker in someone
// else's message (theirs) is mirrored, its effect too, as on WhatsApp: it
// faces the middle of the chat from either side. One with a sound has a
// button that plays it.
func (u *UI) drawSticker(gtx C, m *model.Message, sz int, theirs bool) {
	if isRound(m) {
		u.roundPicture(gtx, m, sz)
		return
	}
	if img := u.paintSticker(gtx, m, sz, theirs); img != nil && m.Sound {
		u.stickerSound(gtx, m, sz, img.animated)
	}
}

// paintSticker draws a sticker, and returns its picture, or its
// placeholder and nil.
func (u *UI) paintSticker(gtx C, m *model.Message, sz int, theirs bool) *imgEntry {
	img := u.messageImage(m, sz*2)
	if img == nil || img.state != imgReady {
		fillRRect(gtx, image.Rect(0, 0, sz, sz), gtx.Dp(12), argb(0x808080, 0x30))
		return nil
	}
	pic, size := img.op, img.size
	key := stickerKey(m)
	playing := img.animated && !u.blurred() && (u.autoplays(m) || u.players.forced[key])
	if playing {
		b, chat, id := u.backend, m.ChatID, m.ID
		if f, ok := u.stickerFrame(key, sz*2, func() []byte { return b.MediaData(chat, id) }); ok {
			pic, size = f, f.Size()
		}
	}
	// Stickers keep their aspect ratio inside the square.
	s := min(float32(sz)/float32(size.X), float32(sz)/float32(size.Y))
	w, h := int(float32(size.X)*s), int(float32(size.Y)*s)
	dst := image.Rect((sz-w)/2, (sz-h)/2, (sz-w)/2+w, (sz-h)/2+h)
	p := u.players.m[key]
	lottie := m.Lottie || p != nil && p.lottie.Load()
	paintCoverFlip(gtx, pic, size, dst, theirs && lottie)
	if img.animated && !u.conv.selecting {
		u.stickerClick(gtx, m, sz)
	}
	if p = u.players.m[key]; playing && p != nil && lottie {
		u.stickerEffect(gtx, m, sz, theirs)
	}
	return img
}

// gradientImage stands in for photos in demo data.
func (u *UI) gradientImage(gtx C, r image.Rectangle, a, b uint32) {
	// PaintOp fills the whole clip: a quote's thumbnail would cover the quote.
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	paint.LinearGradientOp{
		Stop1: f32.Pt(float32(r.Min.X), float32(r.Min.Y)), Color1: rgb(a),
		Stop2: f32.Pt(float32(r.Max.X), float32(r.Max.Y)), Color2: rgb(b),
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	if u.blurred() {
		return // privacy mode: the colors and nothing more
	}
	w, h := r.Dx(), r.Dy()
	fillCircle(gtx, image.Pt(r.Min.X+w*3/4, r.Min.Y+h/4), h/8, argb(0xffffff, 0xb0))
	var path clip.Path
	path.Begin(gtx.Ops)
	path.MoveTo(f32.Pt(float32(r.Min.X), float32(r.Max.Y)))
	path.LineTo(f32.Pt(float32(r.Min.X), float32(r.Min.Y+h*3/4)))
	path.QuadTo(f32.Pt(float32(r.Min.X+w/4), float32(r.Min.Y+h/2)), f32.Pt(float32(r.Min.X+w/2), float32(r.Min.Y+h*3/4)))
	path.QuadTo(f32.Pt(float32(r.Min.X+w*3/4), float32(r.Min.Y+h)), f32.Pt(float32(r.Max.X), float32(r.Min.Y+h*5/8)))
	path.LineTo(f32.Pt(float32(r.Max.X), float32(r.Max.Y)))
	path.Close()
	paint.FillShape(gtx.Ops, argb(0x0b3d2e, 0x90), clip.Outline{Path: path.End()}.Op())
	paint.LinearGradientOp{
		Stop1: f32.Pt(0, float32(r.Max.Y-gtx.Dp(40))), Color1: color.NRGBA{},
		Stop2: f32.Pt(0, float32(r.Max.Y)), Color2: color.NRGBA{A: 0x70},
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// layoutEmpty is the Chats page's right pane with no chat open: like
// WhatsApp's, only its four quick actions.
func (u *UI) layoutEmpty(gtx C) D {
	p := u.pal
	type quick struct {
		key, label string
		ic         *icon.Icon
		glyph      func(gtx C) D
		run        func()
	}
	actions := []quick{
		{key: "doc", label: "Send document", ic: icDocument, run: func() { u.pickFiles("", "Send document", nil) }},
		{key: "contact", label: "Add contact", ic: icPersonAdd, run: u.openManageContacts},
		{key: "invite", label: "Invite a friend", ic: icMail, run: u.inviteFriend},
	}
	if !u.hideMetaAI {
		actions = append(actions, quick{key: "metaai", label: "Ask Meta AI", glyph: func(gtx C) D { return u.metaAIIcon(gtx, 26) }, run: u.openMetaAI})
	}
	for _, a := range actions {
		if u.btn("home:" + a.key).Clicked(gtx) {
			a.run()
			gtx.Execute(op.InvalidateCmd{}) // it may change what's drawn already
		}
	}
	dims := fill(gtx, p.EmptyPane)
	gtx.Constraints.Min = gtx.Constraints.Max
	layout.Center.Layout(gtx, func(gtx C) D {
		children := make([]layout.FlexChild, 0, 2*len(actions))
		for i, a := range actions {
			if i > 0 {
				children = append(children, layout.Rigid(layout.Spacer{Width: 18}.Layout))
			}
			children = append(children, layout.Rigid(func(gtx C) D {
				c := u.btn("home:" + a.key)
				return clickable(gtx, c, func(gtx C) D {
					semantic.LabelOp(a.label).Add(gtx.Ops)
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							sz := gtx.Dp(58)
							fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(p.Hover, p.Text, 0.08*u.hover(gtx, c)))
							if a.glyph != nil {
								return centerIn(gtx, sz, a.glyph)
							}
							return centerIn(gtx, sz, iconW(a.ic, 26, p.IconStrong))
						}),
						layout.Rigid(layout.Spacer{Height: 10}.Layout),
						layout.Rigid(u.label(14, a.label, p.Text, labelOpts{maxLines: 1}).Layout),
					)
				})
			}))
		}
		return layout.Flex{Alignment: layout.Start}.Layout(gtx, children...)
	})
	return dims
}

// metaAIGlyph is our own mark for Meta AI: a ring in its colours (no
// WhatsApp art is bundled).
func metaAIGlyph(gtx C, size unit.Dp) D {
	px := float32(gtx.Dp(size))
	c := f32.Pt(px/2, px/2)
	w := px / 7
	strokeArc(gtx, c, px/2-w, 0, 2*math.Pi, w, color.NRGBA{R: 0x00, G: 0x8c, B: 0xff, A: 0xff})
	strokeArc(gtx, c, px/2-w, -math.Pi/2, math.Pi, w, color.NRGBA{R: 0xa3, G: 0x3b, B: 0xff, A: 0xff})
	return D{Size: image.Pt(int(px), int(px))}
}

// metaAIJID is Meta AI's bot JID (hypermeow's types.NewMetaAIJID), the
// chat it answers in now. Its older phone number (13135550002, kept under
// the LID it maps to) no longer answers: a chat with it keeps only its
// history.
const metaAIJID = "867051314767696@bot"

// metaAIChat is the ID of Meta AI's chat: what the backend files metaAIJID
// under, or metaAIJID itself (the backend leaves bot JIDs as they are). It's
// asked again only when Meta AI is opened.
func (u *UI) metaAIChat() string {
	if u.metaAIID == "" || u.metaAIID == metaAIJID {
		u.metaAIID = metaAIJID
		if id := u.backend.ChatID(metaAIJID); id != "" {
			u.metaAIID = id
		}
	}
	return u.metaAIID
}

// isMetaAIChat reports whether c is Meta AI's chat, under either ID.
func (u *UI) isMetaAIChat(c *model.Chat) bool {
	return c != nil && (c.ID == metaAIJID || c.ID == u.metaAIID)
}

// metaAIIcon is Meta AI's profile picture, which WhatsApp serves for its
// chat (none is bundled), or our own mark until it's here.
func (u *UI) metaAIIcon(gtx C, size unit.Dp) D {
	if u.metaAIID == "" {
		u.metaAIChat()
	}
	if u.avatarImage(u.metaAIID) != nil {
		return u.avatarOf(gtx, u.metaAIID, avatarPerson, size)
	}
	return metaAIGlyph(gtx, size)
}

// openMetaAI opens the chat with Meta AI.
func (u *UI) openMetaAI() {
	u.metaAIID = ""
	id := u.metaAIChat()
	if !u.openChatByID(id) && !u.openChatByID(metaAIJID) {
		u.openDirect(id, "Meta AI")
	}
}

// inviteFriend opens a new email inviting someone to WhatsApp.
func (u *UI) inviteFriend() {
	if !openMail("Let's chat on WhatsApp", "Let's chat on WhatsApp! It's a fast, simple, and secure app we can use to message and call each other for free. Get it at https://whatsapp.com/dl/") {
		u.toast("Couldn't open your email app.")
	}
}

// openManageContacts is WhatsApp's "Manage contacts from web": contacts
// are added on the phone.
func (u *UI) openManageContacts() {
	p := u.pal
	u.dialog = dialogState{kind: dialogConfirm, stacked: true,
		title: "Manage contacts from web",
		body: "On your phone, turn on WhatsApp contacts to start managing contacts from web. " +
			"Go to WhatsApp > Settings > Privacy > Contacts.",
		art: func(gtx C) D {
			w, h := gtx.Dp(76), gtx.Dp(92)
			white, black := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, color.NRGBA{A: 0xff}
			ink := mix(p.Green, black, 0.35)
			fillRRect(gtx, image.Rect(gtx.Dp(10), gtx.Dp(4), w+gtx.Dp(10), h+gtx.Dp(4)), gtx.Dp(10), mix(white, color.NRGBA{R: 0xf5, G: 0xe6, B: 0xd8, A: 0xff}, 0.6))
			fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(10), mix(p.Green, white, 0.8))
			ic := record(gtx, iconW(icon.AccountCircle, 36, ink))
			ic.at(gtx, (w-ic.size.X)/2, gtx.Dp(14))
			for i, lw := range []int{44, 36, 24} {
				y := gtx.Dp(58 + unit.Dp(i*9))
				fillRRect(gtx, image.Rect((w-gtx.Dp(unit.Dp(lw)))/2, y, (w+gtx.Dp(unit.Dp(lw)))/2, y+gtx.Dp(3)), gtx.Dp(2), ink)
			}
			return D{Size: image.Pt(w+gtx.Dp(10), h+gtx.Dp(4))}
		},
		buttons: []dialogButton{{label: "OK", primary: true}},
	}
}

// quoteRunes is more of a quoted text than a quote ever shows.
const quoteRunes = 300

// runeOffset is the byte offset of the n-th rune of s, or len(s).
func runeOffset(s string, n int) int {
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	return len(s)
}
