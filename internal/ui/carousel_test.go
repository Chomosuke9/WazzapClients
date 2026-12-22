package ui

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// carouselTest is a chat whose last message is a carousel of n cards, the
// first with a long text.
func carouselTest(t *testing.T, n int) (*slashTest, *model.Message) {
	st := newSlashTest(t, "rina")
	d := model.InteractiveDraft{Type: model.IxTypeCarousel, Body: "Pick one"}
	for i := range n {
		c := model.IxCard{Body: "Card", Header: model.IxHeader{Kind: model.IxHeaderImage, File: "a.jpg"},
			Buttons: []model.IxButton{{Kind: model.IxQuickReply, Label: "Yes", ID: "y" + itoa(i)}}}
		if i == 0 {
			c.Body = strings.Repeat("A long text that wraps. ", 12)
		}
		d.Cards = append(d.Cards, c)
	}
	m := st.b.SendInteractive("rina", d)
	st.u.upsertMessage(m)
	for range 60 {
		st.frame() // it slides in
	}
	m = st.u.msgs[len(st.u.msgs)-1]
	if len(m.Cards) != n {
		t.Fatalf("%d cards", len(m.Cards))
	}
	return st, m
}

// find moves the pointer over the window until it's on cl.
func (st *slashTest) find(cl *widget.Clickable) (f32.Point, bool) {
	for y := float32(690); y > 60; y -= 14 {
		for x := float32(1090); x > 400; x -= 14 {
			p := f32.Pt(x, y)
			st.r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p})
			st.frame()
			if cl.Hovered() {
				return p, true
			}
		}
	}
	return f32.Point{}, false
}

func (st *slashTest) clickAt(p f32.Point) {
	st.r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
	st.frame()
	st.frame()
}

// TestCarouselScroll pages through a carousel with its arrow, clicked fast,
// and scrolls it sideways: each used to fail or reply to the message.
func TestCarouselScroll(t *testing.T) {
	st, m := carouselTest(t, 5)
	s := st.u.conv.cards[m.ID]
	next := st.u.btn("cards:" + m.ID + ":pnext")
	p, ok := st.find(next)
	if !ok {
		t.Fatal("no arrow to the next cards")
	}
	const pitch = cardWidth + cardGap
	st.clickAt(p)
	st.clickAt(p)
	if s.to != 2*pitch {
		t.Errorf("two clicks on the arrow scrolled to %d, not %d", s.to, 2*pitch)
	}
	if st.u.conv.reply != nil {
		t.Error("two clicks on the arrow replied to the message")
	}
	for range 5 {
		st.clickAt(p)
	}
	end := s.to
	if end <= 2*pitch || end >= 4*pitch {
		t.Errorf("the arrow scrolled to %d", end) // the last card at the row's end
	}
	for range 60 {
		st.frame()
	}
	scroll := func(d f32.Point) {
		st.r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: p, Scroll: d})
		st.frame()
		st.frame()
	}
	scroll(f32.Pt(-50, 0))
	if s.to != end-50 {
		t.Errorf("scrolled sideways by -50 from %d to %d", end, s.to)
	}
	scroll(f32.Pt(0, -50))
	if s.to != end-50 {
		t.Error("scrolling up moved the cards sideways")
	}
}

// TestCarouselFits checks that a row that fits has no arrows.
func TestCarouselFits(t *testing.T) {
	st, m := carouselTest(t, 1)
	for _, k := range []string{"pprev", "pnext"} {
		if _, ok := st.find(st.u.btn("cards:" + m.ID + ":" + k)); ok {
			t.Errorf("%s shows though every card does", k)
		}
	}
}

// TestCarouselPicture opens a card's picture in the viewer, among the
// carousel's: stars go to the message, as a card isn't one.
func TestCarouselPicture(t *testing.T) {
	st, m := carouselTest(t, 3)
	p, ok := st.find(st.u.btn("img:" + m.Cards[1].ID))
	if !ok {
		t.Fatal("no picture to click")
	}
	st.clickAt(p)
	v := &st.u.viewer
	if !v.open || v.msgID != m.Cards[1].ID || len(v.items) != 3 {
		t.Fatalf("the viewer: open %v on %q of %d", v.open, v.msgID, len(v.items))
	}
	st.u.btn("vw:star").Click()
	st.frame()
	st.u.applyEvents()
	if got := st.u.msgs[len(st.u.msgs)-1]; got.ID != m.ID || !got.Starred {
		t.Error("the star didn't go to the carousel")
	}
	st.u.btn("vw:next").Click()
	st.frame()
	if v.msgID != m.Cards[2].ID {
		t.Errorf("the next picture is %q", v.msgID)
	}
	st.frame()
}

// TestCardHeight checks that a picture's shape doesn't change its card's
// height.
func TestCardHeight(t *testing.T) {
	st, m := carouselTest(t, 2)
	thumb := func(w, h int) []byte {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	size := func(id string, pic []byte) image.Point {
		c := *m.Cards[1]
		c.ID, c.Thumb = c.ID+id, pic
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(600, 600))}
		for range 200 {
			if e := st.u.clearImage(&c, cardWidth-6); e != nil && e.state == imgReady {
				sz, _ := st.u.recordBubble(gtx, st.u.selected, &c, false, cardWidth, true)
				return sz
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("the picture never decoded")
		return image.Point{}
	}
	if a, b := size("w", thumb(400, 100)), size("t", thumb(100, 400)); a != b || a.X != cardWidth {
		t.Errorf("a wide picture's card is %v, a tall one's %v", a, b)
	}
}

// TestCarouselForward forwards a carousel: its cards belong to the copy.
func TestCarouselForward(t *testing.T) {
	st, m := carouselTest(t, 2)
	st.b.Forward([]*model.Message{m}, []string{"budi"})
	ms := st.b.Messages("budi", 1)
	cp := ms[len(ms)-1]
	if len(cp.Cards) != 2 {
		t.Fatalf("%d cards", len(cp.Cards))
	}
	for i, c := range cp.Cards {
		if c.ChatID != "budi" || c.ID != model.CardID(cp.ID, i) {
			t.Errorf("card %d is %s/%s", i, c.ChatID, c.ID)
		}
		if m.Cards[i].ChatID != "rina" {
			t.Errorf("the original's card %d moved to %s", i, m.Cards[i].ChatID)
		}
	}
}
