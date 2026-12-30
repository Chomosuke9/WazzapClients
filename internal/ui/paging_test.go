package ui

import (
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// longChat serves the demo data with a long history in one chat.
type longChat struct {
	*mock.Backend
	id   string
	msgs []*model.Message
	pins []*model.Message
}

func (b *longChat) PinnedMessages(chatID string) []*model.Message {
	if chatID != b.id {
		return b.Backend.PinnedMessages(chatID)
	}
	return b.pins
}

func (b *longChat) Messages(chatID string, limit int) []*model.Message {
	if chatID != b.id {
		return b.Backend.Messages(chatID, limit)
	}
	return slices.Clone(b.msgs[max(0, len(b.msgs)-limit):])
}

func (b *longChat) MessagesBefore(chatID, id string, limit int) []*model.Message {
	i := b.index(id)
	if chatID != b.id || i < 0 {
		return b.Backend.MessagesBefore(chatID, id, limit)
	}
	return slices.Clone(b.msgs[max(0, i-limit):i])
}

func (b *longChat) MessagesFrom(chatID, id string, limit int) []*model.Message {
	i := b.index(id)
	if chatID != b.id || i < 0 {
		return b.Backend.MessagesFrom(chatID, id, limit)
	}
	return slices.Clone(b.msgs[i:min(len(b.msgs), i+limit)])
}

func (b *longChat) FirstUnread(chatID string, n int) string {
	if chatID != b.id {
		return b.Backend.FirstUnread(chatID, n)
	}
	id, _, _ := model.Unread(b.msgs, "", n)
	return id
}

func (b *longChat) UnreadMentions(chatID, meID string, n int) []string {
	if chatID != b.id {
		return b.Backend.UnreadMentions(chatID, meID, n)
	}
	_, ids, _ := model.Unread(b.msgs, meID, n)
	return ids
}

func (b *longChat) index(id string) int {
	return slices.IndexFunc(b.msgs, func(m *model.Message) bool { return m.ID == id })
}

// asyncChat is a longChat whose pages load off the UI goroutine.
type asyncChat struct{ *longChat }

func (asyncChat) PagesAsync() bool { return true }

// TestMessagePaging scrolls a long chat to its start and back, and checks
// that pages load at either end, the view stays put while they do, and no
// more than maxLoaded messages stay loaded.
func TestMessagePaging(t *testing.T) {
	t.Run("sync", func(t *testing.T) { testMessagePaging(t, false) })
	t.Run("async", func(t *testing.T) { testMessagePaging(t, true) })
}

func testMessagePaging(t *testing.T, async bool) {
	const n = 1000
	b := &longChat{Backend: mock.New(), id: "rina"}
	var backend model.Backend = b
	if async {
		backend = asyncChat{b}
	}
	start := testNow().Add(-48 * time.Hour)
	for i := range n {
		b.msgs = append(b.msgs, &model.Message{
			ID: fmt.Sprintf("long-%d", i), ChatID: b.id, FromMe: i%3 == 0,
			Text: fmt.Sprintf("message %d", i), Time: start.Add(time.Duration(i) * 2 * time.Minute),
		})
	}
	u := New(backend)
	u.Start(func() {})
	u.SelectID(b.id)
	now := testNow()
	var ops op.Ops
	var r input.Router
	frame := func() {
		if p := u.conv.page; p != nil {
			// The page loads while the frames go on; let it be here
			// by the next one, as it is when a list scrolls at a
			// human pace.
			<-p.done
		}
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Now: now, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1100, 700))})
		r.Frame(&ops)
		now = now.Add(time.Second)
	}
	// wheel turns the wheel one notch and lays out frames until the list has
	// eased all of it in.
	wheel := func(dy float32) {
		r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(800, 350), Scroll: f32.Pt(0, dy)})
		frame()
		for i := 0; i < 10 && u.wheels[&u.conv.list.List] != nil; i++ {
			frame()
		}
	}
	// shownBelow is the first message on screen at least top px from the
	// top, and its distance from it. A notch then keeps it on screen, where
	// shownAt can find it: only the rows on screen have known heights.
	shownBelow := func(top int) (string, int) {
		pos := u.conv.list.Position
		y := -pos.Offset
		for j, r := range u.conv.rows[pos.First:] {
			if r.msg != nil && y >= top {
				return r.msg.ID, y
			}
			y += u.conv.heights[pos.First+j]
		}
		return "", 0
	}
	// shownAt is where message id is on screen; ok is false when it wasn't
	// laid out.
	shownAt := func(id string) (y int, ok bool) {
		pos := u.conv.list.Position
		is := func(j int) bool { r := u.conv.rows[j]; return r.msg != nil && r.msg.ID == id }
		y = -pos.Offset
		for j := pos.First; j < len(u.conv.rows); j++ {
			if is(j) {
				return y, true
			}
			h, ok := u.conv.heights[j]
			if !ok {
				break
			}
			y += h
		}
		y = -pos.Offset
		for j := pos.First - 1; j >= 0; j-- {
			h, ok := u.conv.heights[j]
			if !ok {
				break
			}
			if y -= h; is(j) {
				return y, true
			}
		}
		return 0, false
	}
	// scroll turns the wheel by dy a notch at a time while more is true, and
	// returns how many pages loaded. Each notch is eased in fully, so the
	// list moves the same distance each time, paging or not.
	scroll := func(dy float32, more func() bool) (pages int) {
		step := 0
		for i := 0; i < 1000 && more(); i++ {
			id, y := shownBelow(200)
			ver := u.msgsVer
			wheel(dy)
			y2, ok := shownAt(id)
			switch {
			case u.msgsVer == ver:
				if ok && step == 0 {
					step = y2 - y
				}
			case step == 0:
				t.Fatal("paged before scrolling")
			default:
				pages++
				if !ok || y2 != y+step {
					t.Fatalf("page %d moved %s from y=%d to %d (shown %v), want %d", pages, id, y, y2, ok, y+step)
				}
			}
			if len(u.msgs) > maxLoaded {
				t.Fatalf("%d messages loaded", len(u.msgs))
			}
		}
		return pages
	}

	// Up to the start of the chat.
	pages := scroll(-150, func() bool { return u.conv.olderMore || u.conv.list.Position.First > 0 })
	if u.msgs[0].ID != "long-0" || u.conv.rows[0].kind != rowEncryption || !u.conv.newerMore {
		t.Fatalf("at the top: first %s, row 0 kind %v, newerMore %v", u.msgs[0].ID, u.conv.rows[0].kind, u.conv.newerMore)
	}
	if pages != (n-messagePage)/messagePage {
		t.Fatalf("%d pages loaded on the way up", pages)
	}

	// A new message isn't inserted past the loaded end...
	in := &model.Message{ID: "new-in", ChatID: b.id, Text: "hi", Time: testNow()}
	u.upsertMessage(in)
	if slices.Contains(u.msgs, in) {
		t.Fatal("a new message was added to the old messages")
	}

	// ...and shows after scrolling back down to the newest.
	b.msgs = append(b.msgs, in)
	if pages := scroll(150, func() bool { return u.conv.newerMore || u.conv.list.Position.BeforeEnd }); pages != (n+1-maxLoaded+messagePage-1)/messagePage { // n+1: with the new one
		t.Fatalf("%d pages loaded on the way down", pages)
	}
	if last := u.msgs[len(u.msgs)-1]; last != in || !u.conv.list.ScrollToEnd {
		t.Fatalf("at the bottom: last %s, ScrollToEnd %v", last.ID, u.conv.list.ScrollToEnd)
	}

	// Jumping to an old message loads the messages around it.
	u.jumpTo("long-5")
	for range 3 {
		frame()
	}
	if u.msgs[0].ID != "long-0" || !u.conv.newerMore || u.conv.flash != "long-5" {
		t.Fatalf("after jumping: first %s, newerMore %v", u.msgs[0].ID, u.conv.newerMore)
	}
	if pos := u.conv.list.Position; pos.First > 10 {
		t.Fatalf("after jumping, list at %+v", pos)
	}

	// Sending from there goes back to the newest messages.
	out := &model.Message{ID: "new-out", ChatID: b.id, FromMe: true, Text: "yo", Time: testNow()}
	u.upsertMessage(out)
	if last := u.msgs[len(u.msgs)-1]; last != out || u.conv.newerMore {
		t.Fatalf("after sending: last %s, newerMore %v", last.ID, u.conv.newerMore)
	}
}

// TestJumpSettles jumps to the middle of a long chat and checks that the
// pages around it load and then stop. With few messages kept loaded, or
// many of them in one row, each page used to drop what the other end was
// about to load, over and over, and the scrollbar kept moving up and down.
func TestJumpSettles(t *testing.T) {
	for _, tc := range []struct {
		name   string
		loaded int
		album  int // pictures in a row of the chat, 0 for text
		gap    int // messages between the breaks that end a run of photos, 0 for none
	}{{"200 kept", 200, 0, 0}, {"400 kept", 400, 0, 0}, {"albums", 400, 10, 0}, {"photos", 400, 0, 50}} {
		t.Run(tc.name, func(t *testing.T) {
			const n = 3000
			b := &longChat{Backend: mock.New(), id: "rina"}
			start := testNow().Add(-n * time.Minute)
			for i := range n {
				m := &model.Message{ID: fmt.Sprintf("long-%d", i), ChatID: b.id, FromMe: i%3 == 0,
					Text: fmt.Sprintf("message %d", i), Time: start.Add(time.Duration(i) * time.Minute)}
				if tc.album > 0 {
					m.FromMe, m.Text, m.Kind, m.Media, m.Album = false, "", model.KindImage, model.MediaImage, fmt.Sprintf("album-%d", i/tc.album)
				}
				if tc.gap > 0 { // photos in a row show as one grid (autoAlbums)
					m.FromMe, m.Text, m.Kind, m.Media = false, "", model.KindImage, model.MediaImage
					m.Time = start.Add(time.Duration(i)*time.Minute - time.Duration((n-i)/tc.gap)*10*time.Minute)
				}
				b.msgs = append(b.msgs, m)
			}
			u := New(asyncChat{b})
			u.Start(func() {})
			u.SelectID(b.id)
			old := perf.loadedMsgs
			perf.loadedMsgs = tc.loaded
			defer func() { perf.loadedMsgs = old }()
			now := testNow()
			var ops op.Ops
			var r input.Router
			frame := func() {
				ops.Reset()
				u.Layout(layout.Context{Ops: &ops, Now: now, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
					Constraints: layout.Exact(image.Pt(1100, 700))})
				r.Frame(&ops)
				now = now.Add(16 * time.Millisecond)
				if p := u.conv.page; p != nil {
					<-p.done
				}
			}
			for range 10 {
				frame()
			}
			u.jumpTo("long-1500")
			for range 100 {
				frame()
			}
			ver, top := u.msgsVer, u.bar(&u.conv.list).top
			for range 60 {
				frame()
				if got := u.bar(&u.conv.list).top; got != top {
					t.Fatalf("the thumb still moves: %d, then %d", top, got)
				}
			}
			if u.msgsVer != ver {
				t.Fatalf("%d more pages loaded with nothing scrolling", u.msgsVer-ver)
			}
			if u.conv.flash != "long-1500" {
				t.Fatalf("jumped to %q", u.conv.flash)
			}
			// Few rows hold them all, but memory goes by the messages.
			if most := tc.loaded + messagePage; len(u.msgs) > most {
				t.Fatalf("%d messages stay loaded, want at most %d", len(u.msgs), most)
			}
			// Nor on the way to the start of the chat, which can be reached.
			for i := 0; u.conv.olderMore; i++ {
				if i == 1000 {
					t.Fatalf("stuck at %s", u.msgs[0].ID)
				}
				pos := &u.conv.list.Position
				pos.First, pos.Offset, pos.BeforeEnd = 0, 0, true
				frame()
				if len(u.msgs) > tc.loaded+2*messagePage {
					t.Fatalf("%d messages loaded on the way up", len(u.msgs))
				}
			}
			t.Logf("%d messages, %d rows loaded", len(u.msgs), len(u.rows(u.selected)))
		})
	}
}
