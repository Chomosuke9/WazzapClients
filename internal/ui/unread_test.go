package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestOpenChatStaysRead checks that messages arriving in the open chat
// don't leave an unread badge, unless the window is away.
func TestOpenChatStaysRead(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	var ops op.Ops
	frame := func() {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Now: testNow(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1100, 700))})
	}
	frame()
	arrive := func(n int) *model.Chat {
		// The backend's chat update, counted before the chat was marked read.
		c := *u.selected
		c.Unread = n
		u.upsertChat(&c)
		frame()
		return u.chatByID(c.ID)
	}
	if c := arrive(2); c.Unread != 0 {
		t.Errorf("open chat shows %d unread", c.Unread)
	}
	u.away = true
	if c := arrive(1); c.Unread != 1 {
		t.Errorf("away: open chat shows %d unread, want 1", c.Unread)
	}
	u.away = false
	frame()
	if c := u.chatByID("rina"); c.Unread != 0 {
		t.Errorf("back: open chat shows %d unread", c.Unread)
	}
	// Idle with the window in front: away too, until the next input.
	idle := idleAfter
	u.idle = func() time.Duration { return idle }
	if c := arrive(1); c.Unread != 1 {
		t.Errorf("idle: open chat shows %d unread, want 1", c.Unread)
	}
	idle = 0
	frame()
	if c := u.chatByID("rina"); c.Unread != 0 {
		t.Errorf("back from idle: open chat shows %d unread", c.Unread)
	}
}

// TestOpenChannelStaysRead checks the same for a channel, whose open chat
// is a copy of the channel.
func TestOpenChannelStaysRead(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.page = pageChannels
	u.applyEvents()
	if len(u.channels) == 0 {
		t.Skip("no demo channels")
	}
	ch := u.channels[0]
	u.open(channelChat(ch))
	ch.Unread = 3 // a new post arrived
	u.markSeen()
	if ch.Unread != 0 {
		t.Errorf("open channel shows %d unread", ch.Unread)
	}
}

// TestUnreadDivider checks that opening a chat with unread messages puts
// "N unread messages" above the first of them and scrolls there, and that
// sending a message takes it away.
func TestUnreadDivider(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("work") // 3 unread
	c := u.selected
	rows := u.rows(c)
	at := -1
	for i, r := range rows {
		if r.kind == rowUnread {
			at = i
		}
	}
	if at < 0 || at+1 >= len(rows) {
		t.Fatal("no divider")
	}
	if u.conv.unread.n != 3 {
		t.Errorf("divider counts %d, want 3", u.conv.unread.n)
	}
	// The newest 3 incoming messages are below it.
	in := 0
	for _, r := range rows[at+1:] {
		if r.kind == rowMessage && !r.msg.FromMe {
			in++
		}
	}
	if in != 3 || !rows[at+1].first {
		t.Errorf("%d incoming messages below the divider (first %v), want 3", in, rows[at+1].first)
	}
	if p := u.conv.scrollTo; p == nil || p.First != at {
		t.Errorf("scrolls to %+v, want row %d", p, at)
	}

	u.upsertMessage(u.backend.Send(c.ID, model.Draft{Text: "on it"}))
	for _, r := range u.rows(c) {
		if r.kind == rowUnread {
			t.Error("the divider stayed after sending")
		}
	}

	u.SelectID("budi") // nothing unread
	for _, r := range u.rows(u.selected) {
		if r.kind == rowUnread {
			t.Error("a divider in a read chat")
		}
	}
}

// farChat is a chat whose first unread message takes its time to be found.
type farChat struct {
	asyncChat
	gate chan struct{}
}

func (b farChat) FirstUnread(chatID string, n int) string {
	<-b.gate
	return b.asyncChat.FirstUnread(chatID, n)
}

// TestUnreadThousands opens a chat with thousands unread while the backend
// takes its time, as another computer's does: the window doesn't wait, and
// goes to the first unread message once that's found, unless you went
// elsewhere.
func TestUnreadThousands(t *testing.T) {
	const all, unread = 5000, 4000
	was := unreadWait
	unreadWait = 0
	t.Cleanup(func() { unreadWait = was })
	for _, how := range []string{"stays", "scrolls", "sends", "leaves", "scrolls here"} {
		t.Run(how, func(t *testing.T) {
			b := &longChat{Backend: mock.New(), id: "work"}
			for i := range all {
				m := &model.Message{ID: "m" + itoa(i), ChatID: b.id, Text: "message " + itoa(i), Time: testNow().Add(time.Duration(i-all) * time.Minute)}
				if i == all-unread+300 { // past the screen: one that shows no longer counts
					m.Text = string(model.MentionNotifies) + "@You\u2069 look"
				}
				b.msgs = append(b.msgs, m)
			}
			far := farChat{asyncChat{b}, make(chan struct{})}
			if how == "scrolls here" {
				close(far.gate) // found at once, as on this computer
				unreadWait = 5 * time.Second
				defer func() { unreadWait = 0 }()
			}
			u := New(far)
			woke := make(chan struct{}, 100)
			u.Start(func() {})
			u.wake = func() { woke <- struct{}{} }
			c := u.chatByID(b.id)
			if c == nil {
				u.applyEvents()
				c = u.chatByID(b.id)
			}
			var ops op.Ops
			frame := func() {
				ops.Reset()
				u.Layout(layout.Context{Ops: &ops, Now: testNow(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1100, 700))})
			}
			c.Unread = unread
			u.open(c)
			first := "m" + itoa(all-unread)
			divider := func() int {
				for i, r := range u.rows(u.selected) {
					if r.kind == rowUnread {
						return i
					}
				}
				return -1
			}
			if how == "scrolls here" {
				if i := divider(); i < 0 || u.conv.scrollTo == nil || u.conv.scrollTo.First != i {
					t.Errorf("it opened elsewhere, though the message was found at once")
				}
				return
			}
			frame()
			if divider() >= 0 || u.msgs[len(u.msgs)-1].ID != "m"+itoa(all-1) {
				t.Fatal("it didn't open at the newest message")
			}
			switch how {
			case "scrolls":
				u.conv.list.Position.First, u.conv.list.Position.BeforeEnd = 20, true
				frame()
			case "sends":
				u.clearUnread()
			case "leaves":
				u.SelectID("rina")
			}
			close(far.gate)
			<-woke
			if how != "sends" {
				select {
				case <-woke: // the mentions
				case <-time.After(5 * time.Second):
					t.Fatal("no mentions")
				}
			}
			frame()
			frame()
			newest := u.msgs[len(u.msgs)-1].ID
			switch how {
			case "stays":
				if i := divider(); i < 0 || u.conv.unread.id != first || u.conv.unread.n != unread {
					t.Errorf("divider at row %d, %+v", i, u.conv.unread)
				} else if p := u.conv.list.Position; i < p.First || i >= p.First+p.Count {
					t.Errorf("the divider at row %d isn't on screen (%d and on)", i, p.First)
				}
				if m := u.conv.float.mentions; len(m) != 1 || m[0] != "m"+itoa(all-unread+300) {
					t.Errorf("mentions %q", m)
				}
			case "scrolls":
				if newest != "m"+itoa(all-1) || u.conv.unread.id != first {
					t.Errorf("it moved away from where you were, to %s; divider %+v", newest, u.conv.unread)
				}
			case "sends":
				if newest != "m"+itoa(all-1) || u.conv.unread.id != "" {
					t.Error("it went to the unread ones after you sent a message")
				}
			case "leaves":
				if u.selected.ID != "rina" || u.conv.unread.id == first {
					t.Error("it shows in another chat")
				}
			}
		})
	}
}
