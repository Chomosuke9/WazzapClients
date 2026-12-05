package icon

import "gioui.org/f32"

// Icons made of two Material Symbols.
var (
	// ExtensionQuestion is the puzzle piece with a question mark in its
	// hollow middle: the Extra features page's ethically gray ones.
	ExtensionQuestion = Extension.With(QuestionMark, f32.Pt(0.5, 0.48), 0.46)

	// A call's icons, as WhatsApp's phones draw them: a call to you has
	// an arrow down and left (↙), one of yours up and right (↗); a video
	// call's is cut out of the camera.
	PhoneIn  = PhoneCallbackFill
	PhoneOut = CallFill.With(callArrow.turned(), callArrowAt, 1)
	VideoIn  = VideocamFill.Cut(callArrow.turned(), f32.Pt(0.41, 0.5), 1.15)
	VideoOut = VideocamFill.Cut(callArrow, f32.Pt(0.41, 0.5), 1.15)

	// callArrow is phone_callback's arrow (↙), centered, and callArrowAt
	// where it was.
	callArrow, callArrowAt = PhoneCallbackFill.part(1).centered()
)

// With returns ic with inner drawn inside it: inner scaled by scale around
// its center and moved to at, all in the unit square. inner should sit in
// a hollow of ic, since overlapping outlines don't cut each other.
func (ic *Icon) With(inner *Icon, at f32.Point, scale float32) *Icon {
	move := func(p f32.Point) f32.Point {
		return f32.Pt((p.X-0.5)*scale+at.X, (p.Y-0.5)*scale+at.Y)
	}
	out := &Icon{segs: make([]seg, 0, len(ic.segs)+len(inner.segs))}
	out.segs = append(out.segs, ic.segs...)
	for _, s := range inner.segs {
		out.segs = append(out.segs, seg{op: s.op, a: move(s.a), b: move(s.b)})
	}
	return out
}

// Cut returns ic with inner cut out of it, placed as With places it.
// inner is mirrored across the diagonal from its top left (x and y
// swapped), which winds its outline the other way, so that it cuts: give
// the mirror image of the shape to cut (↗ cuts a ↙).
func (ic *Icon) Cut(inner *Icon, at f32.Point, scale float32) *Icon {
	t := &Icon{segs: make([]seg, len(inner.segs))}
	for i, s := range inner.segs {
		t.segs[i] = seg{op: s.op, a: f32.Pt(s.a.Y, s.a.X), b: f32.Pt(s.b.Y, s.b.X)}
	}
	return ic.With(t, at, scale)
}

// part returns the i-th outline of ic (from 0).
func (ic *Icon) part(i int) *Icon {
	out := &Icon{}
	n := -1
	for _, s := range ic.segs {
		if s.op == 'M' {
			n++
		}
		if n == i {
			out.segs = append(out.segs, s)
		}
	}
	return out
}

// centered returns ic moved so that the middle of its bounds is the unit
// square's, and where that middle was.
func (ic *Icon) centered() (*Icon, f32.Point) {
	lo, hi := f32.Pt(1, 1), f32.Pt(0, 0)
	for _, s := range ic.segs {
		pts := []f32.Point{s.a, s.b}
		switch s.op {
		case 'Z':
			continue
		case 'M', 'L':
			pts = pts[:1]
		}
		for _, p := range pts {
			lo = f32.Pt(min(lo.X, p.X), min(lo.Y, p.Y))
			hi = f32.Pt(max(hi.X, p.X), max(hi.Y, p.Y))
		}
	}
	mid := lo.Add(hi).Mul(0.5)
	d := f32.Pt(0.5, 0.5).Sub(mid)
	out := &Icon{segs: make([]seg, len(ic.segs))}
	for i, s := range ic.segs {
		out.segs[i] = seg{op: s.op, a: s.a.Add(d), b: s.b.Add(d)}
	}
	return out, mid
}

// turned returns ic turned half a turn around the unit square's middle.
func (ic *Icon) turned() *Icon {
	turn := func(p f32.Point) f32.Point { return f32.Pt(1-p.X, 1-p.Y) }
	out := &Icon{segs: make([]seg, len(ic.segs))}
	for i, s := range ic.segs {
		out.segs[i] = seg{op: s.op, a: turn(s.a), b: turn(s.b)}
	}
	return out
}
