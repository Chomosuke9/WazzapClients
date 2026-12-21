package ui

import (
	"fmt"
	"image"
	"slices"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
)

// pollOptionH is an option row's height, in dp: the rows are all one
// height so that a drag can tell where an option would drop.
const pollOptionH = 64

func optKey(ed *widget.Editor) string { return fmt.Sprintf("%p", ed) }

// pollOptions draws the poll's options as WhatsApp Web does: each with an
// emoji button and a handle that drags it to another place.
func (u *UI) pollOptions(gtx C) D {
	pl := &u.dialog.poll
	p := u.pal
	dr := &pl.drag
	rowH := gtx.Dp(pollOptionH)
	n := len(pl.options)
	for i, ed := range pl.options {
		tag := u.btn("pollopt:h:" + optKey(ed))
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
			if !ok {
				break
			}
			e, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			switch {
			case e.Kind == pointer.Press && e.Buttons.Contain(pointer.ButtonPrimary) && !dr.on && u.dialog.isOpen():
				*dr = packDrag{on: true, id: optKey(ed), from: i, startY: u.mouse.Y}
			case (e.Kind == pointer.Release || e.Kind == pointer.Cancel) && dr.on && dr.id == optKey(ed):
				u.dropPollOption(rowH)
			}
		}
	}
	if dr.on {
		if dr.from >= n || optKey(pl.options[dr.from]) != dr.id {
			dr.on = false
		} else {
			dr.dy = u.mouse.Y - dr.startY
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	t := -1
	if dr.on {
		t = packDragTarget(*dr, n, rowH)
	}
	w := gtx.Constraints.Max.X
	for j, ed := range pl.options {
		off := 0
		if dr.on {
			off = packShift(*dr, j, t, rowH)
		}
		off = int(u.follows.step(gtx, "pollopt:"+optKey(ed), float32(off), durSlide))
		if dr.on && j == dr.from {
			continue
		}
		o := op.Offset(image.Pt(0, j*rowH+off)).Push(gtx.Ops)
		u.pollOptionRow(gtx, ed, w, rowH, false)
		o.Pop()
	}
	if dr.on {
		// The dragged option, lifted above the others.
		o := op.Offset(image.Pt(0, packDragY(*dr, n, rowH))).Push(gtx.Ops)
		r := image.Rect(gtx.Dp(8), 0, w-gtx.Dp(8), rowH)
		fillRRect(gtx, r.Add(image.Pt(0, gtx.Dp(2))).Inset(-gtx.Dp(2)), gtx.Dp(14), p.Shadow)
		fillRRect(gtx, r, gtx.Dp(12), p.Dialog)
		fillRRect(gtx, r, gtx.Dp(12), faded(p.Hover, 0.6))
		u.pollOptionRow(gtx, pl.options[dr.from], w, rowH, true)
		o.Pop()
	}
	return D{Size: image.Pt(w, n*rowH)}
}

// pollOptionRow is one option: its field, emoji button and handle.
func (u *UI) pollOptionRow(gtx C, ed *widget.Editor, w, rowH int, lifted bool) {
	p := u.pal
	gtx.Constraints = layout.Exact(image.Pt(w, rowH))
	key := optKey(ed)
	emoji := u.btn("pollopt:e:" + key)
	if emoji.Clicked(gtx) && !lifted {
		u.openPicker(pickField, nil)
		u.picker.field = ed
	}
	layout.Inset{Left: 24, Right: 16}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		fg := gtx
		fg.Constraints.Min.Y = 0
		m := op.Record(gtx.Ops)
		dims := layout.Flex{Alignment: layout.Middle}.Layout(fg,
			layout.Flexed(1, func(gtx C) D {
				e := u.editor(ed, "Add text")
				e.TextSize = 15.5
				e.Color = p.Text
				e.HintColor = p.TextSecondary
				return layout.Inset{Right: 8}.Layout(gtx, e.Layout)
			}),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, emoji, icEmoji, 34, 24, p.TextSecondary) }),
			layout.Rigid(func(gtx C) D {
				box := gtx.Dp(36)
				centerIn(gtx, box, iconW(icDragHandle, 24, p.TextSecondary))
				if lifted || !u.dialog.poll.drag.on {
					ar := clip.Rect{Max: image.Pt(box, box)}.Push(gtx.Ops)
					if lifted {
						pointer.CursorGrabbing.Add(gtx.Ops)
					} else {
						pointer.CursorGrab.Add(gtx.Ops)
					}
					event.Op(gtx.Ops, u.btn("pollopt:h:"+key))
					ar.Pop()
				}
				return D{Size: image.Pt(box, box)}
			}),
		)
		call := m.Stop()
		y := (rowH - dims.Size.Y) / 2
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
		// The underline, green while the field is focused.
		line, col := max(1, gtx.Dp(1)), p.Divider
		if gtx.Focused(ed) {
			line, col = gtx.Dp(2), p.Green
		}
		bottom := min(rowH, y+dims.Size.Y+gtx.Dp(10))
		fillRect(gtx, image.Rect(0, bottom-line, gtx.Constraints.Max.X-gtx.Dp(8), bottom), col)
		return D{Size: image.Pt(gtx.Constraints.Max.X, rowH)}
	})
}

// dropPollOption puts the dragged option at its place.
func (u *UI) dropPollOption(rowH int) {
	pl := &u.dialog.poll
	dr := pl.drag
	pl.drag = packDrag{}
	n := len(pl.options)
	if dr.from >= n {
		return
	}
	t := packDragTarget(dr, n, rowH)
	// The options keep where they are on screen and glide to their slots.
	for j, ed := range pl.options {
		key := "pollopt:" + optKey(ed)
		if j == dr.from {
			u.follows.snap(key, float32(packDragY(dr, n, rowH)-t*rowH))
			continue
		}
		if sh := packShift(dr, j, t, rowH); sh != 0 {
			u.follows.snap(key, u.follows.value(key)-float32(sh))
		}
	}
	if t == dr.from {
		return
	}
	ed := pl.options[dr.from]
	pl.options = slices.Insert(slices.Delete(pl.options, dr.from, dr.from+1), t, ed)
}
