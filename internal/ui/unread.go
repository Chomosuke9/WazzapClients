package ui

import (
	"image"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Opening a chat with unread messages shows "N unread messages" above the
// first of them and scrolls there, like WhatsApp, instead of to the newest
// message. The divider stays until another chat opens or you send one.

// unreadDivider is where the open chat's divider goes.
type unreadDivider struct {
	chat, id string // the chat and its first unread message
	n        int    // unread messages, as counted when the chat opened
}

// unreadAbove is the room left above the divider when the chat opens at it,
// to show what came before.
const unreadAbove unit.Dp = 48

// unreadWait is how long opening a chat waits for its first unread message:
// one of an account on this computer is mostly found by then, so the chat
// opens at it. Otherwise it opens at the newest and goes there once it's
// found. It used to page back to it, a trip to the other computer for each
// hundred messages, and with thousands unread the window stood still for
// seconds.
var unreadWait = 60 * time.Millisecond

// unreadLoad looks for the oldest unread message of a chat that isn't among
// the loaded ones, and loads those around it.
type unreadLoad struct {
	chat     string
	n        int
	around   msgsAround
	found    chan struct{} // closed once around is read
	mentions chan []string // those for you, in a group; they take longer
	placed   bool
}

// showUnread puts the divider above the oldest of the newest n incoming
// messages of the open chat, which shows its newest messages, and
// scrolls to it.
func (u *UI) showUnread(n int) {
	c := u.selected
	u.conv.unread, u.conv.finding = unreadDivider{}, nil
	if n <= 0 || u.conv.newerMore {
		return
	}
	id, mentions, left := model.Unread(u.msgs, u.meID, n)
	if left == 0 || !u.conv.olderMore {
		if c.IsGroup {
			u.conv.float.mentions = mentions
		}
		u.placeUnread(id, n)
		return
	}
	f := &unreadLoad{chat: c.ID, n: n, found: make(chan struct{}), mentions: make(chan []string, 1)}
	b, me, group, wake := u.backend, u.meID, c.IsGroup, u.wake
	find := func(wake func()) {
		if id := b.FirstUnread(f.chat, n); id != "" {
			f.around = loadAround(b, f.chat, id)
		}
		close(f.found)
		wake()
		if group {
			f.mentions <- b.UnreadMentions(f.chat, me, n)
			wake()
		}
	}
	u.conv.finding = f
	if !b.PagesAsync() || wake == nil {
		find(func() {})
		u.takeUnread(c)
		return
	}
	go find(wake)
	t := time.NewTimer(unreadWait)
	defer t.Stop()
	select {
	case <-f.found:
		u.takeUnread(c)
	case <-t.C:
	}
}

// takeUnread takes in what the open chat's unreadLoad found.
func (u *UI) takeUnread(c *model.Chat) {
	f := u.conv.finding
	if f == nil || u.selected == nil || f.chat != c.ID {
		return
	}
	if !f.placed {
		select {
		case <-f.found:
		default:
			return
		}
		f.placed = true
		if !c.IsGroup {
			u.conv.finding = nil
		}
		if len(f.around.msgs) > 0 {
			if u.conv.newerMore || u.conv.glide.pending || u.conv.glide.active || u.conv.scrollTo == nil && !u.atNewest() {
				// You went elsewhere meanwhile: it only shows when you get there.
				u.conv.unread = unreadDivider{chat: c.ID, id: f.around.id, n: f.n}
				u.msgsVer++
			} else {
				u.showAround(f.around)
				u.placeUnread(f.around.id, f.n)
			}
		}
	}
	select {
	case ids := <-f.mentions:
		u.conv.float.mentions, u.conv.finding = ids, nil
	default:
	}
}

// atNewest reports whether the list is at the open chat's end.
func (u *UI) atNewest() bool { return !u.conv.newerMore && !u.conv.list.Position.BeforeEnd }

// placeUnread puts the divider above message id, which is loaded, and scrolls
// to it.
func (u *UI) placeUnread(id string, n int) {
	if id == "" {
		return
	}
	c := u.selected
	u.conv.unread = unreadDivider{chat: c.ID, id: id, n: n}
	u.msgsVer++
	for i, r := range u.rows(c) {
		if r.kind == rowUnread {
			u.conv.scrollTo = &layout.Position{First: i, BeforeEnd: true}
			u.conv.scrollAbove = unreadAbove
			break
		}
	}
}

// clearUnread takes the divider away.
func (u *UI) clearUnread() {
	u.conv.finding = nil
	if u.conv.unread.id != "" {
		u.conv.unread = unreadDivider{}
		u.msgsVer++
	}
}

// unreadRow reports whether the divider goes above message m of chat c.
func (u *UI) unreadRow(c *model.Chat, m *model.Message) bool {
	d := &u.conv.unread
	return d.id != "" && d.id == m.ID && d.chat == c.ID
}

// unreadChip draws the divider's "N unread messages": a pill on a band
// across the whole conversation, like WhatsApp's. Gio blends in linear
// space, so the band's alpha (UnreadBand) is picked to look like
// WhatsApp's CSS one over the chat background: white at 25% in light
// mode, black at 20% in dark.
func (u *UI) unreadChip(gtx C, n int) D {
	p := u.pal
	txt := itoa(n) + " unread messages"
	if n == 1 {
		txt = "1 unread message"
	}
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	chip := record(cgtx, func(gtx C) D {
		return u.card(gtx, 18, p.DateChip, func(gtx C) D {
			return layout.Inset{Left: 18, Right: 18, Top: 8, Bottom: 9}.Layout(gtx,
				u.label(14.5, txt, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout)
		})
	})
	pad := gtx.Dp(6)
	size := image.Pt(gtx.Constraints.Max.X, chip.size.Y+2*pad)
	fillRect(gtx, image.Rectangle{Max: size}, p.UnreadBand)
	chip.at(gtx, (size.X-chip.size.X)/2, pad)
	return D{Size: size}
}
