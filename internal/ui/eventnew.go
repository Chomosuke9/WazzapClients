package ui

import (
	"image"
	"image/color"
	"slices"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The attach menu's Event: the "Create event" dialog, laid out like the
// poll dialog. The event goes out as an EventMessage; answering one isn't
// possible (hypermeow can't send the answer), so the card only counts the
// answers others send.

// newEventState is the event being written.
type newEventState struct {
	name, desc, place widget.Editor
	date, time        widget.Editor // the start: eventDate and the system's clock, local time
	ends              bool
	endDate, endTime  widget.Editor
	guests            bool // "Allow guests"
	list              widget.List
	tall              bool // too tall for the window: it scrolls
}

func (u *UI) openNewEvent() {
	u.dialog = dialogState{kind: dialogEvent}
	ev := &u.dialog.event
	ev.list.Axis = layout.Vertical
	for _, ed := range []*widget.Editor{&ev.name, &ev.place, &ev.date, &ev.time, &ev.endDate, &ev.endTime} {
		ed.SingleLine, ed.Submit = true, true
	}
	start := eventStart(u.now().Local())
	ev.date.SetText(eventDate(start))
	ev.time.SetText(daytime.Format(start))
	u.requestFocus(&ev.name)
}

// eventStart is the start WhatsApp Web suggests: tomorrow, at the next
// half hour.
func eventStart(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day()+1, now.Hour(), (now.Minute()/30+1)*30, 0, 0, now.Location())
}

// eventDate writes a day as WhatsApp Web's event dialog does, its month
// spelled out, in the order of the system's locale: "21 December 2026",
// "December 21, 2026" where months come first, and "2026-12-21" where the
// year does.
func eventDate(t time.Time) string {
	switch localeDate.order {
	case "mdy":
		return t.Format("January 2, 2006")
	case "ymd":
		return t.Format("2006-01-02")
	}
	return t.Format("2 January 2006")
}

// eventDateForms are the ways a date may be typed in the dialog.
var eventDateForms = []string{"2 January 2006", "2 Jan 2006", "January 2, 2006", "Jan 2, 2006", "January 2 2006",
	"2006-01-02", "2006/1/2"}

// eventTimeForms are the ways a time may be typed.
var eventTimeForms = []string{"15:04", "15.04", "3:04 PM", "3:04PM", "3:04 pm", "3:04pm", "3 PM", "3PM", "3 pm", "3pm"}

// parseLocal reads a date and time typed in the dialog: the date written
// out (eventDate), as an ISO date or as the locale's short date, the time
// on a 24-hour or a 12-hour clock.
func parseLocal(date, clock *widget.Editor, loc *time.Location) (time.Time, bool) {
	ds, ts := trimSpace(date.Text()), trimSpace(clock.Text())
	forms := append(slices.Clone(eventDateForms), localeDate.layout())
	for _, df := range forms {
		d, err := time.ParseInLocation(df, ds, loc)
		if err != nil {
			continue
		}
		for _, tf := range eventTimeForms {
			if c, err := time.Parse(tf, ts); err == nil {
				return time.Date(d.Year(), d.Month(), d.Day(), c.Hour(), c.Minute(), 0, 0, loc), true
			}
		}
		return time.Time{}, false
	}
	return time.Time{}, false
}

// event returns the event to send, and whether the start (and the end, if
// set) is valid. ok is false while it lacks a name or a valid time.
func (ev *newEventState) event(now time.Time) (e model.NewEvent, startOK, endOK, ok bool) {
	e = model.NewEvent{Name: trimSpace(ev.name.Text()), Description: trimSpace(ev.desc.Text()),
		Place: trimSpace(ev.place.Text()), AllowGuests: ev.guests}
	e.Start, startOK = parseLocal(&ev.date, &ev.time, now.Location())
	startOK = startOK && e.Start.After(now.Add(-time.Minute))
	endOK = true
	if ev.ends {
		e.End, endOK = parseLocal(&ev.endDate, &ev.endTime, now.Location())
		endOK = endOK && e.End.After(e.Start)
	}
	return e, startOK, endOK, e.Name != "" && startOK && endOK
}

// newEventPanel is the "Create event" dialog.
func (u *UI) newEventPanel(gtx C) D {
	d := &u.dialog
	ev := &d.event
	p := u.pal
	if u.btn("event:close").Clicked(gtx) {
		u.closeDialog()
	}
	if u.btn("event:guests").Clicked(gtx) {
		ev.guests = !ev.guests
	}
	now := u.now().Local()
	if u.btn("event:ends").Clicked(gtx) {
		if ev.ends = !ev.ends; ev.ends {
			// Two hours after the start, as WhatsApp suggests.
			start, ok := parseLocal(&ev.date, &ev.time, now.Location())
			if !ok {
				start = now
			}
			end := start.Add(2 * time.Hour)
			ev.endDate.SetText(eventDate(end))
			ev.endTime.SetText(daytime.Format(end))
		}
	}
	// Enter moves to the next one-line field.
	fields := []*widget.Editor{&ev.name, &ev.date, &ev.time}
	if ev.ends {
		fields = append(fields, &ev.endDate, &ev.endTime)
	}
	fields = append(fields, &ev.place)
	for i, ed := range fields {
		for {
			e, ok := ed.Update(gtx)
			if !ok {
				break
			}
			if _, ok := e.(widget.SubmitEvent); ok && i+1 < len(fields) {
				u.requestFocus(fields[i+1])
			}
		}
	}
	e, startOK, endOK, ok := ev.event(now)
	if u.btn("event:send").Clicked(gtx) && ok && d.isOpen() && u.selected != nil {
		if m := u.backend.SendEvent(u.selected.ID, e); m != nil {
			u.upsertMessage(m)
			u.scrollMessages(layout.Position{})
		}
		u.closeDialog()
	}

	// Compact: as tall as what it holds, as WhatsApp Web's is, scrolling
	// only when the window is too short for it.
	w := min(gtx.Dp(520), gtx.Constraints.Max.X-gtx.Dp(32))
	maxH := gtx.Constraints.Max.Y - gtx.Dp(48)
	heading := func(s string) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 12}.Layout(gtx,
				u.label(14.5, s, p.TextSecondary, labelOpts{maxLines: 1}).Layout)
		}
	}
	when := func(date, clock *widget.Editor, bad bool) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Bottom: 4}.Layout(gtx, func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(3, func(gtx C) D { return u.iconLine(gtx, date, "Date", bad, eventCalendarGlyph) }),
					layout.Rigid(layout.Spacer{Width: 24}.Layout),
					layout.Flexed(2, func(gtx C) D { return u.iconLine(gtx, clock, "Time", bad, iconAt(icClock)) }),
				)
			})
		}
	}
	rows := []layout.Widget{
		layout.Spacer{Height: 8}.Layout,
		func(gtx C) D { return u.emojiField(gtx, "event:emoji:name", &ev.name, "Event name") },
		layout.Spacer{Height: 16}.Layout,
		func(gtx C) D { return u.descBoxField(gtx, "event:emoji:desc", &ev.desc, "Description (optional)") },
		heading("Start date and time"),
		when(&ev.date, &ev.time, !startOK),
	}
	if ev.ends {
		rows = append(rows, heading("End date and time"), when(&ev.endDate, &ev.endTime, !endOK))
	}
	rows = append(rows,
		func(gtx C) D { return u.eventEndRow(gtx, ev.ends) },
		func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
				return u.iconLine(gtx, &ev.place, "Location (optional)", false, iconAt(icLocation))
			})
		},
		layout.Spacer{Height: 8}.Layout,
		// Kept from WhatsApp's phones (WhatsApp Web hasn't it).
		func(gtx C) D { return u.pollSwitch(gtx, "event:guests", "Allow guests", ev.guests) },
	)
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, maxH)}
	header := record(gtx, func(gtx C) D { return u.formHeader(gtx, "event:close", "Create event") })
	send := record(gtx, func(gtx C) D { return u.formSendGrey(gtx, "event:send", ok) })
	room := maxH - header.size.Y - send.size.Y
	body := record(gtx, func(gtx C) D {
		gtx.Constraints.Max.Y = room
		if ev.tall {
			gtx.Constraints.Min.Y = room
			return u.scrollList(gtx, &ev.list, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
		}
		gtx.Constraints.Max.Y = 1 << 20
		children := make([]layout.FlexChild, len(rows))
		for i, r := range rows {
			children[i] = layout.Rigid(r)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	if !ev.tall && body.size.Y > room {
		ev.tall = true // too tall for the window: it scrolls from the next frame
		gtx.Execute(op.InvalidateCmd{})
	} else if ev.tall && header.size.Y+send.size.Y+gtx.Dp(560) < maxH {
		ev.tall = false
		gtx.Execute(op.InvalidateCmd{})
	}
	h := min(maxH, header.size.Y+body.size.Y+send.size.Y)
	defer clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(16)).Push(gtx.Ops).Pop()
	header.at(gtx, 0, 0)
	func() {
		defer clip.Rect{Min: image.Pt(0, header.size.Y), Max: image.Pt(w, h-send.size.Y)}.Push(gtx.Ops).Pop()
		body.at(gtx, 0, header.size.Y)
	}()
	send.at(gtx, 0, h-send.size.Y)
	return D{Size: image.Pt(w, h)}
}

// formSendGrey is formSend that turns grey, as WhatsApp Web's event
// dialog's does, until the form is ready.
func (u *UI) formSendGrey(gtx C, key string, ok bool) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Inset{Top: 8, Bottom: 16, Right: 20}.Layout(gtx, func(gtx C) D {
		return layout.E.Layout(gtx, func(gtx C) D {
			c := u.btn(key)
			bg, fg := p.Green, p.OnGreen
			if !ok {
				bg, fg = p.Hover, p.TextSecondary
			}
			return clickable(gtx, c, func(gtx C) D {
				sz := gtx.Dp(60)
				fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(bg, p.Text, 0.1*u.hover(gtx, c)*b2f(ok)))
				return centerIn(gtx, sz, iconW(icSend, 26, fg))
			})
		})
	})
}

// lineGlyph draws a small picture px wide in col.
type lineGlyph func(gtx C, px int, col color.NRGBA)

func iconAt(ic *icon.Icon) lineGlyph {
	return func(gtx C, px int, col color.NRGBA) { iconW(ic, gtx.Metric.PxToDp(px), col)(gtx) }
}

// eventCalendarGlyph is a small calendar, drawn here.
func eventCalendarGlyph(gtx C, px int, col color.NRGBA) {
	u := func(v float32) int { return int(v*float32(px)/24 + 0.5) }
	line := max(1, u(1.8))
	body := image.Rect(u(3), u(5), u(21), u(21))
	fillRect(gtx, image.Rect(body.Min.X, body.Min.Y, body.Max.X, body.Min.Y+line), col)
	fillRect(gtx, image.Rect(body.Min.X, body.Max.Y-line, body.Max.X, body.Max.Y), col)
	fillRect(gtx, image.Rect(body.Min.X, body.Min.Y, body.Min.X+line, body.Max.Y), col)
	fillRect(gtx, image.Rect(body.Max.X-line, body.Min.Y, body.Max.X, body.Max.Y), col)
	fillRect(gtx, image.Rect(body.Min.X, u(9), body.Max.X, u(9)+line), col)
	fillRect(gtx, image.Rect(u(7), u(3), u(7)+line, u(7)), col)
	fillRect(gtx, image.Rect(u(17)-line, u(3), u(17), u(7)), col)
	for r := range 3 {
		for c := range 4 {
			x, y := u(6)+c*u(3.4), u(11.5)+r*u(3)
			fillRect(gtx, image.Rect(x, y, x+u(1.6), y+u(1.6)), col)
		}
	}
}

// iconLine is pollLine with a picture at its end, as WhatsApp Web's event
// fields have (a calendar, a clock, a pin).
func (u *UI) iconLine(gtx C, ed *widget.Editor, hint string, bad bool, g lineGlyph) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	px := gtx.Dp(22)
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				e := u.editor(ed, hint)
				e.TextSize = 15.5
				e.Color = p.Text
				e.HintColor = p.TextSecondary
				return e.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				g(gtx, px, p.TextSecondary)
				return D{Size: image.Pt(px, px)}
			}),
		)
	})
	m.Stop().Add(gtx.Ops)
	line, col := max(1, gtx.Dp(1)), p.Divider
	switch {
	case gtx.Focused(ed):
		line, col = gtx.Dp(2), p.Green
	case bad:
		line, col = gtx.Dp(2), p.Danger
	}
	fillRect(gtx, image.Rect(0, dims.Size.Y-line, dims.Size.X, dims.Size.Y), col)
	return dims
}

// descBoxField is a filled box of a few lines with an emoji button in its
// corner, as WhatsApp Web's event description is.
func (u *UI) descBoxField(gtx C, key string, ed *widget.Editor, hint string) D {
	p := u.pal
	b := u.btn(key)
	if b.Clicked(gtx) {
		u.openPicker(pickField, nil)
		u.picker.field = ed
	}
	return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
		w := gtx.Constraints.Max.X
		h := gtx.Dp(96)
		r := image.Rect(0, 0, w, h)
		fillRRect(gtx, r, gtx.Dp(8), p.Search)
		line, col := max(1, gtx.Dp(1)), p.Divider
		if gtx.Focused(ed) {
			line, col = gtx.Dp(2), p.Green
		}
		fillRect(gtx, image.Rect(gtx.Dp(2), h-line, w-gtx.Dp(2), h), col)
		eg := gtx
		eg.Constraints = layout.Exact(image.Pt(w-gtx.Dp(12+44), h-gtx.Dp(20)))
		t := op.Offset(image.Pt(gtx.Dp(12), gtx.Dp(10))).Push(gtx.Ops)
		e := u.editor(ed, hint)
		e.TextSize = 15.5
		e.Color = p.Text
		e.HintColor = p.TextSecondary
		e.Layout(eg)
		t.Pop()
		bg := gtx
		bg.Constraints = layout.Constraints{}
		t = op.Offset(image.Pt(w-gtx.Dp(42), gtx.Dp(6))).Push(gtx.Ops)
		u.iconButton(bg, b, icEmoji, 34, 24, p.TextSecondary)
		t.Pop()
		return D{Size: r.Max}
	})
}

// eventEndRow adds the event's end, or takes it out again.
func (u *UI) eventEndRow(gtx C, ends bool) D {
	p := u.pal
	ic, label := icAdd, "Add end time"
	if ends {
		ic, label = icClose, "Remove end time"
	}
	c := u.btn("event:ends")
	return clickable(gtx, c, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, mix(p.Dialog, p.Hover, u.hover(gtx, c)), 0, func(gtx C) D {
			return vcenter(gtx, gtx.Dp(44), func(gtx C) D {
				return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconW(ic, 20, p.Text)),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Flexed(1, u.label(15, label, p.Text, labelOpts{maxLines: 1}).Layout),
					)
				})
			})
		})
	})
}
