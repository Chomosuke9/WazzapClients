package ui

import (
	"image"
	"math"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A carousel's cards, under their message: a row that scrolls sideways, by
// its arrows, a touchpad or Shift and the wheel. The sizes are WhatsApp
// Web's: every card is as wide, its picture cropped to one height, and as
// tall as the tallest, the buttons at the bottom.

const (
	cardWidth = 336 // dp
	cardPicH  = 146 // dp, of a card that wide
	cardGap   = 4   // dp, between cards and under the message
)

// cardScroll is where a carousel's row is scrolled to.
type cardScroll struct {
	to    int      // px scrolled, once the glide ends
	glide follower // what shows
	first int      // the card it starts at
	seek  int      // the card to scroll to at the next layout, plus 1
}

// show scrolls to card i.
func (s *cardScroll) show(i int) { s.seek = i + 1 }

// carouselRow draws a carousel's cards in a row from y, w wide, pad from
// its ends, with arrows (their keys after prefix) while there are more
// cards that way. live cards take clicks. It returns where the row ends.
func (u *UI) carouselRow(gtx C, prefix string, s *cardScroll, c *model.Chat, cards []*model.Message, pad, y, w int, live bool) int {
	cardW := max(1, min(gtx.Dp(cardWidth), w-2*pad))
	pitch := cardW + gtx.Dp(cardGap)
	end := max(0, 2*pad+len(cards)*pitch-gtx.Dp(cardGap)-w) // scrolled all the way

	// Each card is laid out once, then drawn as tall as the tallest: laying
	// it out again would take its clicks and text selection twice.
	draw := make([]func(gtx C, h int), len(cards))
	rowH := 0
	for i, cm := range cards {
		bgtx := gtx
		if !live {
			cm.ChatID, cm.Time, cm.FromMe = c.ID, u.now(), true
			if trimSpace(cm.Text) == "" && cm.Kind == model.KindText {
				cm.Text = "Card " + itoa(i+1)
			}
			bgtx = gtx.Disabled()
		}
		var size image.Point
		size, draw[i] = u.recordBubble(bgtx, c, cm, false, cardW, true)
		rowH = max(rowH, size.Y)
	}

	// The arrows go to the next card's edge.
	to := s.to
	if s.seek > 0 {
		to = (s.seek - 1) * pitch
		s.seek = 0
	}
	prev, next := u.btn(prefix+"pprev"), u.btn(prefix+"pnext")
	for prev.Clicked(gtx) {
		to = (to - 1) / pitch * pitch
	}
	for next.Clicked(gtx) {
		to = (to/pitch + 1) * pitch
	}
	s.to = min(max(to, 0), end)
	// Only sideways: up and down go on to the list.
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: s, Kinds: pointer.Scroll, ScrollX: pointer.ScrollRange{Min: -s.to, Max: end - s.to}})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Scroll && e.Scroll.X != 0 {
			s.to = min(max(s.to+int(math.Round(float64(e.Scroll.X))), 0), end)
			s.glide.snap(float32(s.to))
		}
	}
	off := min(int(s.glide.step(gtx, float32(s.to), durSlide)), end)
	s.first = min((s.to+pitch/2)/pitch, len(cards)-1)

	func() {
		area := image.Rect(0, y, w, y+rowH)
		defer clip.Rect(area).Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, s)
		for i := range cards {
			x := pad + i*pitch - off
			if x+cardW <= 0 || x >= w {
				continue
			}
			t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
			draw[i](gtx, rowH)
			t.Pop()
		}
	}()

	arrow := func(key string, cx int, turn float32) {
		sz := gtx.Dp(40)
		defer op.Offset(image.Pt(cx-sz/2, y+(rowH-sz)/2)).Push(gtx.Ops).Pop()
		bt := u.btn(key)
		clickable(gtx, bt, func(gtx C) D {
			fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(u.pal.CardArrow, u.pal.CardArrowHover, u.hover(gtx, bt)))
			ctr := f32.Pt(float32(sz)/2, float32(sz)/2)
			defer op.Affine(f32.Affine2D{}.Rotate(ctr, turn)).Push(gtx.Ops).Pop()
			return centerIn(gtx, sz, iconW(icChevron, 24, u.pal.CardArrowIcon))
		})
	}
	if s.to > 0 {
		arrow(prefix+"pprev", gtx.Dp(30), math.Pi/2)
	}
	if s.to < end {
		arrow(prefix+"pnext", w-gtx.Dp(30), -math.Pi/2)
	}
	return y + rowH
}

// layoutCarousel draws the cards of m, a message of chat c, in a row w
// wide, or up to full, past the margin, when they don't fit in it.
func (u *UI) layoutCarousel(gtx C, c *model.Chat, m *model.Message, w, full int) D {
	s := u.conv.cards[m.ID]
	if s == nil {
		if u.conv.cards == nil {
			u.conv.cards = map[string]*cardScroll{}
		}
		s = new(cardScroll)
		u.conv.cards[m.ID] = s
	}
	x, rowW := 0, len(m.Cards)*gtx.Dp(cardWidth+cardGap)-gtx.Dp(cardGap)
	switch {
	case rowW > w:
		rowW = full
	case m.FromMe:
		x = w - rowW
	}
	defer op.Offset(image.Pt(x, 0)).Push(gtx.Ops).Pop()
	h := u.carouselRow(gtx, "cards:"+m.ID+":", s, c, m.Cards, 0, 0, rowW, true)
	return D{Size: image.Pt(x+rowW, h)}
}

// cardParent is the loaded message whose carousel m is a card of, or nil.
func (u *UI) cardParent(m *model.Message) *model.Message {
	id, _, ok := model.SplitCard(m.ID)
	if !ok {
		return nil
	}
	for _, p := range u.msgs {
		if p.ID == id && p.ChatID == m.ChatID {
			return p
		}
	}
	return nil
}

// actedOn is the message that what's done to m is done to: m, or the
// carousel m is a card of, nil when that isn't loaded.
func (u *UI) actedOn(m *model.Message) *model.Message {
	if _, _, ok := model.SplitCard(m.ID); ok {
		return u.cardParent(m)
	}
	return m
}

// cardPictures are the cards of m that the viewer pages through.
func cardPictures(m *model.Message) []*model.Message {
	var out []*model.Message
	for _, c := range m.Cards {
		if c.Kind == model.KindImage {
			out = append(out, c)
		}
	}
	return out
}
