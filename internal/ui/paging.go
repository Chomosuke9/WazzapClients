package ui

import (
	"slices"
	"sync"

	"gioui.org/layout"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The open chat's messages load a page at a time as the list nears an end
// of the loaded ones. At most perf.loadedMsgs (maxLoaded by default) stay
// loaded: a page loaded at one end drops messages from the other, but none
// so near the screen that the other end would load them again (spare).
const (
	messagePage = 100
	maxLoaded   = 400
	loadAhead   = 30 // rows from an end of the list at which the next page loads
)

// loadLatest loads the newest page of the open chat and scrolls to it.
func (u *UI) loadLatest() {
	c := u.selected
	u.msgs, u.conv.olderMore = more(u.backend.Messages(c.ID, messagePage+1), messagePage, true)
	u.msgsVer++
	u.conv.newerMore = false
	u.conv.list.ScrollToEnd = true
	u.conv.scrollTo = &layout.Position{}
	u.conv.glide = glide{}
	u.loadPins(c.ID)
}

// reloadMessages loads the open chat's messages again, keeping the same
// stretch of the chat loaded.
func (u *UI) reloadMessages() {
	c := u.selected
	switch {
	case len(u.msgs) > 0 && u.conv.newerMore:
		ms := u.backend.MessagesFrom(c.ID, u.msgs[0].ID, len(u.msgs))
		if len(ms) == 0 {
			u.loadLatest()
			return
		}
		u.msgs = ms
	default:
		n := max(len(u.msgs), messagePage)
		u.msgs, u.conv.olderMore = more(u.backend.Messages(c.ID, n+1), n, true)
	}
	u.msgsVer++
	u.loadPins(c.ID)
}

// pageMessages loads the next page when the list, as laid out last frame,
// is near an end of the loaded messages. A dragged scrollbar waits for its
// release (convscroll.go). With a backend that reads pages on another
// goroutine (PagesAsync) the page loads ahead, from further off, and is
// added once it's here: a page took up to 22 ms to read, which stopped a
// scrolling list for a few frames every hundred messages.
func (u *UI) pageMessages(c *model.Chat) {
	if len(u.msgs) == 0 || u.conv.scrollTo != nil || u.bar(&u.conv.list).dragging {
		return
	}
	async := u.backend.PagesAsync() && u.wake != nil
	if async && u.conv.page != nil {
		p := u.conv.page
		select {
		case <-p.done:
			u.conv.page = nil
			u.addPage(c, p)
		default:
			return // still loading
		}
	}
	var p *pageLoad
	switch {
	case u.conv.olderMore && u.nearEnd(c, false):
		p = &pageLoad{chat: c.ID, edge: u.msgs[0].ID, older: true}
	case u.conv.newerMore && u.nearEnd(c, true):
		p = &pageLoad{chat: c.ID, edge: u.msgs[len(u.msgs)-1].ID}
	default:
		return
	}
	if !async {
		p.load(u.backend)
		u.addPage(c, p)
		return
	}
	p.done = make(chan struct{})
	u.conv.page = p
	b, wake := u.backend, u.wake
	go func() {
		p.load(b)
		close(p.done)
		wake()
	}()
}

// asyncAhead is loadAhead for pages that load off the UI goroutine: far
// enough from the end that the page is here before a quick scroll gets
// there.
const asyncAhead = 80

// pageAhead is how many rows from an end of the list the next page loads.
func (u *UI) pageAhead() int {
	if u.backend.PagesAsync() && u.wake != nil {
		return asyncAhead
	}
	return loadAhead
}

// nearEnd reports whether the list is so near the end of the loaded messages
// (or their start) that the next page there loads. Rows alone don't tell
// once as many as may stay are loaded: a chat of photos can hold a day in a
// row, and thousands loaded for the few rows ahead. Then a page of messages
// past the screen is enough, or a row cut off by the screen's edge.
func (u *UI) nearEnd(c *model.Chat, end bool) bool {
	pos := u.conv.list.Position
	if end && pos.First+pos.Count <= len(u.rows(c))-u.pageAhead() || !end && pos.First >= u.pageAhead() {
		return false
	}
	if len(u.msgs) < perf.loadedMsgs {
		return true
	}
	n := u.beyond(c, end)
	cut := pos.Offset > 0
	if end {
		cut = pos.OffsetLast < 0
	}
	return n < messagePage && (n > 0 || !cut)
}

// beyond is how many loaded messages come after those on screen, or before.
func (u *UI) beyond(c *model.Chat, end bool) int {
	rows := u.rows(c)
	pos := u.conv.list.Position
	i, step := pos.First, 1
	if end {
		i, step = min(pos.First+pos.Count, len(rows))-1, -1
	}
	for ; i >= 0 && i < len(rows); i += step {
		m := rows[i].msg
		if m == nil {
			continue
		}
		if g := rows[i].group; end && len(g) > 0 {
			m = g[len(g)-1]
		}
		k := slices.IndexFunc(u.msgs, func(x *model.Message) bool { return x.ID == m.ID })
		switch {
		case k < 0:
			return 0
		case end:
			return len(u.msgs) - 1 - k
		}
		return k
	}
	return 0
}

// spare is how many messages can go from the end of the loaded ones (or
// from their start) without that end's next page loading at once. Dropping
// more, the two ends loaded what the other had dropped over and over, and
// the scrollbar kept moving: after a jump into a chat with 200 messages
// kept, or with 400 in few rows (albums).
func (u *UI) spare(c *model.Chat, end bool) int {
	// As nearEnd: enough rows past the screen, or a page of messages.
	return max(u.spareRows(c, end), u.beyond(c, end)-messagePage)
}

// spareRows is spare going by the rows alone.
func (u *UI) spareRows(c *model.Chat, end bool) int {
	rows := u.rows(c)
	pos := u.conv.list.Position
	i, step := pos.First-u.pageAhead(), -1
	if end {
		i, step = pos.First+pos.Count+u.pageAhead(), 1
	}
	for ; i >= 0 && i < len(rows); i += step {
		if rows[i].msg == nil {
			continue
		}
		k := slices.IndexFunc(u.msgs, func(m *model.Message) bool { return m.ID == rows[i].msg.ID })
		switch {
		case k < 0:
			return 0
		case end:
			return len(u.msgs) - 1 - k
		}
		return k
	}
	return 0
}

// pageLoad is a page of the open chat being loaded: the messages before
// (older) or after the loaded message edge.
type pageLoad struct {
	chat, edge string
	older      bool
	done       chan struct{} // closed once loaded, when loaded off the UI goroutine
	msgs       []*model.Message
}

func (p *pageLoad) load(b model.Backend) {
	if p.older {
		p.msgs = b.MessagesBefore(p.chat, p.edge, messagePage+1)
	} else {
		p.msgs = b.MessagesFrom(p.chat, p.edge, messagePage+2)
	}
}

// addPage adds a loaded page to the open chat's messages, if it still
// goes on from one of their ends.
func (u *UI) addPage(c *model.Chat, p *pageLoad) {
	if len(u.msgs) == 0 || p.chat != c.ID {
		return
	}
	if p.older {
		if !u.conv.olderMore || u.msgs[0].ID != p.edge {
			return
		}
		var older []*model.Message
		older, u.conv.olderMore = more(p.msgs, messagePage, true)
		msgs := append(older, u.msgs...)
		if drop := min(len(msgs)-perf.loadedMsgs, u.spare(c, true)); drop > 0 {
			msgs = slices.Clone(msgs[:len(msgs)-drop]) // let the dropped ones go
			u.conv.newerMore = true
		}
		u.setMsgs(c, msgs)
		return
	}
	if !u.conv.newerMore || u.msgs[len(u.msgs)-1].ID != p.edge {
		return
	}
	newer := p.msgs
	if len(newer) == 0 {
		// The last loaded message is gone from the store.
		u.loadLatest()
		return
	}
	newer, u.conv.newerMore = more(newer[1:], messagePage, false)
	msgs := append(u.msgs[:len(u.msgs):len(u.msgs)], newer...)
	if drop := min(len(msgs)-perf.loadedMsgs, u.spare(c, false)); drop > 0 {
		msgs = slices.Clone(msgs[drop:])
		u.conv.olderMore = true
	}
	u.setMsgs(c, msgs)
}

// setMsgs replaces the loaded messages, keeping the first message on screen
// where it is.
func (u *UI) setMsgs(c *model.Chat, msgs []*model.Message) {
	l := &u.conv.list
	old := u.rows(c)
	first := l.Position.First
	anchor := slices.IndexFunc(old[min(first, len(old)):], func(r convRow) bool { return r.msg != nil })
	// y is the anchor's distance from the list's top, if the rows above it
	// were laid out last frame.
	y, known := -l.Position.Offset, true
	for j := first; j < first+anchor && known; j++ {
		h, ok := u.conv.heights[j]
		y, known = y+h, ok
	}
	u.msgs = msgs
	u.msgsVer++
	u.bar(l).glide()
	// The list sticks to its end only when that is the newest message.
	l.ScrollToEnd = !u.conv.newerMore
	if anchor < 0 {
		return
	}
	anchor += first
	id := old[anchor].msg.ID
	for k, r := range u.rows(c) {
		if !r.has(id) {
			continue
		}
		if known {
			l.Position.First, l.Position.Offset = k, -y
		} else {
			l.Position.First = max(0, k-(anchor-first))
		}
		shift := k - anchor
		if g := &u.conv.glide; g.pending || g.active {
			g.first = max(0, g.first+shift)
		}
		heights := make(map[int]int, len(u.conv.heights))
		for i, h := range u.conv.heights {
			heights[i+shift] = h
		}
		u.conv.heights = heights
		break
	}
	if w := u.wheels[&l.List]; w != nil {
		w.at = l.Position // not a jump: keep easing the wheel
	}
}

// msgsAround are the messages around one, id.
type msgsAround struct {
	id                   string
	msgs                 []*model.Message // none when id isn't stored
	olderMore, newerMore bool
}

// loadAround reads the messages around message id of a chat, those before
// and those after at the same time where the backend can.
func loadAround(b model.Backend, chat, id string) msgsAround {
	a := msgsAround{id: id}
	var before []*model.Message
	older := func() {
		before, a.olderMore = more(b.MessagesBefore(chat, id, messagePage/2+1), messagePage/2, true)
	}
	var wg sync.WaitGroup
	if b.PagesAsync() {
		wg.Go(older)
	}
	from, newer := more(b.MessagesFrom(chat, id, messagePage/2+1), messagePage/2, false)
	wg.Wait()
	if len(from) == 0 {
		return msgsAround{id: id}
	}
	if !b.PagesAsync() {
		older()
	}
	a.msgs, a.newerMore = append(before, from...), newer
	return a
}

// loadAround loads the messages around message id and returns its row, or
// -1 when it isn't stored.
func (u *UI) loadAround(id string) int {
	return u.showAround(loadAround(u.backend, u.selected.ID, id))
}

// showAround has a take the place of the open chat's loaded messages, and
// returns the row of its message, or -1 when there's none.
func (u *UI) showAround(a msgsAround) int {
	if len(a.msgs) == 0 {
		return -1
	}
	u.msgs = a.msgs
	u.msgsVer++
	u.conv.olderMore, u.conv.newerMore = a.olderMore, a.newerMore
	u.conv.list.ScrollToEnd = !u.conv.newerMore
	clear(u.conv.heights) // by row index, of the old rows
	for i, r := range u.rows(u.selected) {
		if r.has(a.id) {
			// Set while the list may be laying out; see scrollMessages.
			u.conv.scrollTo = &layout.Position{First: max(0, i-2), BeforeEnd: true}
			return i
		}
	}
	return -1
}

// more trims msgs, fetched with one extra message, to n and reports whether
// it had the extra one: the oldest when older is true, else the newest.
func more(msgs []*model.Message, n int, older bool) ([]*model.Message, bool) {
	if len(msgs) <= n {
		return msgs, false
	}
	if older {
		return msgs[len(msgs)-n:], true
	}
	return msgs[:n], true
}
