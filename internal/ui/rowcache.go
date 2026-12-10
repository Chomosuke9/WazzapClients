package ui

import (
	"image"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
)

// While a list scrolls, its rows that didn't change aren't laid out
// again. Each row is laid out into an op.Ops of its own, and a row that
// can be reused is replayed with op.CallOp.AddRaster, which also lets
// Gio's renderer draw it from a picture it keeps (see Gio's patch,
// gpu/retain.go). Laying out the open chat's rows and the chat list's,
// and the renderer drawing them, were most of a scrolling frame: with
// them reused, a frame of the 96k-message group scrolling took 2.5 ms
// instead of 5.
//
// A row's layout does a few things besides drawing, which a replay leaves
// out, and it reads state that may change without the row knowing. So a
// row is replayed only when all of these hold, and laid out live
// otherwise:
//
//   - the list is being scrolled: the mouse wheel or touchpad scrolled
//     in the last second and the list moved in the last reuseWindow, or
//     its scrollbar's thumb is being dragged. Only then is a frame mostly
//     the same rows moved, and nothing stays stale once it stops. A list
//     that moves by itself (a chat opening, a jump to a message, a new
//     message coming in) lays its rows out;
//   - no pointer button is held but on the thumb (a drag selects text);
//   - nothing but the pointer moving or scrolling came since it was laid
//     out (input.Inputs: keys, typing, clicks, focus), no backend event
//     (u.rowGen) and no background work finished (u.notified: pictures
//     decoded, emojis, transcripts, translations);
//   - what it was laid out from is the same (rowKey: its size and place
//     in a run, the palette, privacy mode's veil, select mode, the
//     minute, for times like "Yesterday");
//   - laying it out asked for no redraw (it animates, or will at a time)
//     and deferred nothing (a menu or picker drawn from it, whose input
//     its layout handles);
//   - the pointer isn't near it (hover);
//   - the keyboard isn't moving through the list: a focused row reads
//     its keys while laid out.
//
// Settings > Performance > Reuse rows while scrolling turns it off.

// reuseWindow is how long after a list last moved its rows may be reused.
const reuseWindow = 300 * time.Millisecond

// hotMargin is how near the pointer a row is laid out live: more than a
// fast fling moves a list in a frame.
const hotMargin = 64

// rowCache keeps the rows of one list.
type rowCache struct {
	recs  map[string]*rowRec
	frame int
	// gen and reuse are this frame's: the state rows were laid out in,
	// and whether rows may be replayed at all.
	gen   uint64
	reuse bool
	// moved is when the list last moved, from its position.
	moved time.Time
	at    layout.Position
	// ptr is the pointer over the list, in its coordinates, and down
	// whether a button is held.
	tag   int
	ptr   image.Point
	ptrIn bool
	down  bool
}

// rowRec is a row's last layout.
type rowRec struct {
	ops  op.Ops
	call op.CallOp
	dims D
	key  rowKey
	gen  uint64
	// still reports that laying it out asked for no redraw and deferred
	// nothing.
	still bool
	// y and h are where the row was in the list when last drawn.
	y, h int
	seen int
	// images and emojis are the keys of the pictures it drew from
	// u.images and u.emojiImgs, marked as drawn when it's replayed.
	images, emojis []string
}

// rowKey is what a row was laid out from, besides its own data.
type rowKey struct {
	id                       string
	kind                     rowKind
	first                    bool
	n                        int
	width, maxBubble, margin int
	in                       layout.Inset
	band                     [2]int
	metric                   unit.Metric
	pal                      *Palette
	privacy, sel             float32
	minute                   int64
}

// begin starts a frame of list l.
func (c *rowCache) begin(gtx C, u *UI, l *widget.List) {
	c.frame++
	if c.recs == nil {
		c.recs = make(map[string]*rowRec)
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.tag,
			Kinds: pointer.Move | pointer.Drag | pointer.Press | pointer.Release | pointer.Enter | pointer.Leave | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Cancel:
			// Another handler took the pointer (a drag): it's still here,
			// and its button still held, but this hears no more of it until
			// it moves again with the buttons up.
			continue
		case pointer.Leave:
			c.ptrIn = false
		default:
			c.ptrIn = true
		}
		c.ptr = e.Position.Round()
		c.down = e.Buttons != 0
	}
	c.gen = u.rowGen + u.notified.Load() + input.Inputs()
	fi := gtx.Source.Focus()
	keyboard := fi.Tag != nil && fi.Keyboard && !isEditor(fi.Tag)
	thumb := u.bar(l).dragging
	scrolling := thumb || gtx.Now.Sub(u.scrollInput) < time.Second && gtx.Now.Sub(c.moved) < reuseWindow
	c.reuse = reuseRows && !gtx.Now.IsZero() && scrolling && (!c.down || thumb) && !keyboard
}

// key fills in what every row of the frame shares.
func (c *rowCache) key(gtx C, u *UI, k rowKey) rowKey {
	k.width, k.metric, k.pal = gtx.Constraints.Max.X, gtx.Metric, u.pal
	k.privacy, k.sel = u.privacy.v, u.conv.selV
	if !gtx.Now.IsZero() {
		k.minute = gtx.Now.Unix() / 60
	}
	return k
}

// row lays out a row with lay, or replays its last layout.
func (c *rowCache) row(gtx C, u *UI, k rowKey, lay layout.Widget) D {
	rec := c.recs[k.id]
	if rec == nil {
		rec = new(rowRec)
		c.recs[k.id] = rec
	}
	hot := c.ptrIn && rec.seen == c.frame-1 && c.ptr.Y >= rec.y-hotMargin && c.ptr.Y < rec.y+rec.h+hotMargin
	if c.reuse && !hot && rec.still && rec.key == k && rec.gen == c.gen {
		rec.call.AddRaster(gtx.Ops)
		rec.seen = c.frame
		u.images.touch(rec.images)
		u.emojiImgs.touch(rec.emojis)
		return rec.dims
	}
	rec.ops.Reset()
	g := gtx
	g.Ops = &rec.ops
	inv, def := input.Invalidations(), op.Defers()
	rec.images, rec.emojis = rec.images[:0], rec.emojis[:0]
	prevI, prevE := u.images.collect(&rec.images), u.emojiImgs.collect(&rec.emojis)
	m := op.Record(&rec.ops)
	d := lay(g)
	rec.call = m.Stop()
	u.images.collect(prevI)
	u.emojiImgs.collect(prevE)
	rec.still = input.Invalidations() == inv && op.Defers() == def
	rec.key, rec.gen, rec.dims, rec.seen = k, c.gen, d, c.frame
	if rec.still && !hot {
		rec.call.AddRaster(gtx.Ops)
	} else {
		rec.call.Add(gtx.Ops)
	}
	return d
}

// end notes where the rows drawn are, from the list's position pos (n
// rows, id naming each), and tracks the pointer over the list. Call it
// after the list is laid out, with its gtx.
func (c *rowCache) end(gtx C, pos layout.Position, n int, id func(i int) string) {
	if pos.First != c.at.First || pos.Offset != c.at.Offset {
		c.moved, c.at = gtx.Now, pos
	}
	y := -pos.Offset
	for i := pos.First; i < n && y < gtx.Constraints.Max.Y; i++ {
		rec := c.recs[id(i)]
		if rec == nil || rec.seen != c.frame {
			break
		}
		rec.y, rec.h = y, rec.dims.Size.Y
		y += rec.h
	}
	if c.frame%600 == 0 {
		for k, rec := range c.recs {
			if c.frame-rec.seen > 600 {
				delete(c.recs, k)
			}
		}
	}
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &c.tag)
}

// convRowID names a row of the open chat in its rowCache.
func convRowID(r convRow) string {
	if r.msg != nil {
		return r.msg.ID
	}
	return "date:" + r.date
}
