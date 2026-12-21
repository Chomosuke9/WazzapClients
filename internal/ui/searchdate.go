package ui

import (
	"image"
	"image/color"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
)

// The date button left of a chat's search field, like WhatsApp's: it
// opens a month's calendar, and a day jumps the chat to that day's first
// message. Days after today can't be picked.

// calendarSearchGlyph draws the date button's picture: a calendar with a
// magnifier at its corner, drawn here.
func calendarSearchGlyph(gtx C, px int, col, bg color.NRGBA) {
	u := func(v float32) int { return int(v*float32(px)/24 + 0.5) }
	line := max(1, u(1.8))
	body := image.Rect(u(3), u(5), u(19), u(20))
	borderRRectW(gtx, body, u(2.5), bg, col, line)
	fillRect(gtx, image.Rect(body.Min.X, u(9), body.Max.X, u(9)+line), col)
	fillRect(gtx, image.Rect(u(7), u(3), u(7)+line, u(7)), col)
	fillRect(gtx, image.Rect(u(15)-line, u(3), u(15), u(7)), col)
	// The magnifier, over the calendar's corner.
	c, r := image.Pt(u(17), u(17)), u(4.2)
	fillCircle(gtx, c, r+line, bg)
	fillCircle(gtx, c, r, col)
	fillCircle(gtx, c, r-line, bg)
	for i := range u(3.5) {
		x, y := c.X+r-u(1)+i, c.Y+r-u(1)+i
		fillRect(gtx, image.Rect(x, y, x+line+1, y+line+1), col)
	}
}

// borderRRectW is borderRRect with a border w px wide.
func borderRRectW(gtx C, r image.Rectangle, radius int, bg, border color.NRGBA, w int) {
	fillRRect(gtx, r, radius, border)
	fillRRect(gtx, r.Inset(w), max(radius-w, 0), bg)
}

// searchDateButton is the button that opens the calendar.
func (u *UI) searchDateButton(gtx C) D {
	p := u.pal
	s := &u.search
	b := u.btn("search:date")
	if b.Clicked(gtx) {
		s.dateOpen = !s.dateOpen
		if s.dateOpen {
			now := u.now()
			s.month = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		}
	}
	sz := gtx.Dp(40)
	return clickable(gtx, b, func(gtx C) D {
		if h := max(u.hover(gtx, b), boolF(s.dateOpen)); h > 0 {
			fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, faded(p.Hover, h))
		}
		bg := p.Panel
		if s.dateOpen {
			bg = p.Hover
		}
		g := gtx.Dp(24)
		t := op.Offset(image.Pt((sz-g)/2, (sz-g)/2)).Push(gtx.Ops)
		calendarSearchGlyph(gtx, g, p.IconStrong, bg)
		t.Pop()
		return D{Size: image.Pt(sz, sz)}
	})
}

func boolF(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// pickSearchDate jumps the chat to the first message of day d.
func (u *UI) pickSearchDate(d time.Time) {
	s := &u.search
	s.dateOpen = false
	id, _ := u.backend.MessageAt(s.chatID, d)
	if id == "" {
		return
	}
	if s.covers {
		s.open = false
	}
	u.jumpTo(id)
}

// layoutSearchDate draws the calendar under the date button, over the
// panel, while it's open; a click beside it closes it.
func (u *UI) layoutSearchDate(gtx C) {
	p := u.pal
	s := &u.search
	v := easeOut(s.dateIn.step(gtx, s.dateOpen && s.open, popDur(s.dateOpen)))
	if v == 0 {
		return
	}
	if u.btn("search:datescrim").Clicked(gtx) {
		s.dateOpen = false
	}
	sg := gtx
	sg.Constraints = layout.Exact(gtx.Constraints.Max)
	clickable(sg, u.btn("search:datescrim"), func(gtx C) D { return D{Size: gtx.Constraints.Max} })

	now := u.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if u.btn("search:prevmonth").Clicked(gtx) {
		s.month = s.month.AddDate(0, -1, 0)
	}
	if u.btn("search:nextmonth").Clicked(gtx) && s.month.AddDate(0, 1, 0).Compare(today) <= 0 {
		s.month = s.month.AddDate(0, 1, 0)
	}
	w := min(gtx.Constraints.Max.X-gtx.Dp(16), gtx.Dp(300))
	cell := (w - gtx.Dp(16)) / 7
	x0, y0 := gtx.Dp(8), gtx.Dp(108)
	pgtx := gtx
	t := op.Offset(image.Pt(x0, y0)).Push(pgtx.Ops)
	defer t.Pop()
	pg := pgtx
	pg.Constraints = layout.Constraints{Max: image.Pt(w, gtx.Constraints.Max.Y)}
	panel := record(pg, func(gtx C) D {
		return layout.Inset{Left: 8, Right: 8, Top: 10, Bottom: 10}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = w - gtx.Dp(16)
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Flexed(1, u.label(15, s.month.Format("January 2006"), p.Text, labelOpts{maxLines: 1}).Layout),
						layout.Rigid(func(gtx C) D {
							return u.iconButton(gtx, u.btn("search:prevmonth"), icChevronLeft, 32, 22, p.IconStrong)
						}),
						layout.Rigid(func(gtx C) D {
							col := p.IconStrong
							if s.month.AddDate(0, 1, 0).After(today) {
								col = p.TextSecondary
							}
							return u.iconButton(gtx, u.btn("search:nextmonth"), icChevronRight, 32, 22, col)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 8}.Layout),
				layout.Rigid(func(gtx C) D {
					days := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
					for i, d := range days {
						l := record(gtx, u.label(12.5, d, p.TextSecondary, labelOpts{maxLines: 1}).Layout)
						l.at(gtx, i*cell+(cell-l.size.X)/2, 0)
					}
					return D{Size: image.Pt(7*cell, gtx.Dp(22))}
				}),
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Rigid(func(gtx C) D {
					start := s.month.AddDate(0, 0, -int(s.month.Weekday()))
					rowH := gtx.Dp(36)
					for i := range 42 {
						d := start.AddDate(0, 0, i)
						if i >= 35 && d.Month() != s.month.Month() {
							break
						}
						x, y := (i%7)*cell, (i/7)*rowH
						in := d.Month() == s.month.Month()
						future := d.After(today)
						col := p.Text
						if !in || future {
							col = p.TextSecondary
						}
						b := u.btn("search:day:" + d.Format("20060102"))
						if b.Clicked(gtx) && !future {
							u.pickSearchDate(d)
						}
						t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
						cg := gtx
						cg.Constraints = layout.Exact(image.Pt(cell, rowH))
						clickable(cg, b, func(gtx C) D {
							mid := image.Pt(cell/2, rowH/2)
							r := min(cell, rowH)/2 - gtx.Dp(2)
							switch {
							case d.Equal(today):
								fillCircle(gtx, mid, r, p.Green)
								col = p.OnGreen
							case !future:
								if h := u.hover(gtx, b); h > 0 {
									fillCircle(gtx, mid, r, faded(p.Hover, h))
								}
							}
							gtx.Constraints.Min = image.Point{}
							l := record(gtx, u.label(14, itoa(d.Day()), col, labelOpts{maxLines: 1, align: text.Middle}).Layout)
							l.at(gtx, (cell-l.size.X)/2, (rowH-l.size.Y)/2)
							return D{Size: image.Pt(cell, rowH)}
						})
						t.Pop()
					}
					rows := 6
					if start.AddDate(0, 0, 35).Month() != s.month.Month() {
						rows = 5
					}
					return D{Size: image.Pt(7*cell, rows*rowH)}
				}),
			)
		})
	})
	withOpacity(pgtx, v, func() {
		borderRRect(pgtx, image.Rectangle{Max: panel.size}, gtx.Dp(10), p.Popup, p.PopupBorder)
		// Clicks on the panel stay in it.
		cg := pgtx
		cg.Constraints = layout.Exact(panel.size)
		noFocus(u.btn("search:datepanel")).Layout(cg, func(gtx C) D { return D{Size: panel.size} })
		panel.at(pgtx, 0, 0)
	})
}
