package icon

import (
	"math"

	"gioui.org/f32"
)

// StickerSmiley is the composer's button for the expressions panel:
// WhatsApp's smiley with its bottom right corner peeled off, like a sticker. Material Symbols has no such glyph, so
// it's drawn from strokes in the unit square.
var StickerSmiley = stickerSmiley()

func stickerSmiley() *Icon {
	// In the box the face fills, (0,0) to (1,1).
	const (
		lo, size = 0.1, 0.8
		r        = 0.27  // the corners' radius
		w        = 0.088 // stroke width, about Material Symbols' weight 500
	)
	pt := func(u, v float64) f32.Point { return f32.Pt(float32(lo+size*u), float32(lo+size*v)) }
	arc := func(pts []f32.Point, cu, cv, rad, from, to float64) []f32.Point {
		for i := 0; i <= 8; i++ {
			a := (from + (to-from)*float64(i)/8) * math.Pi / 180
			pts = append(pts, pt(cu+rad*math.Cos(a), cv+rad*math.Sin(a)))
		}
		return pts
	}
	// A rounded square whose bottom right corner is cut off from A to B
	// (peeled), and the peeled corner folded back over the face (the
	// triangle A, B, fold).
	a, b, fold := pt(1, 0.52), pt(0.5, 1), pt(0.67, 0.69)
	var face []f32.Point
	face = append(face, b)
	face = arc(face, r, 1-r, r, 90, 180)
	face = arc(face, r, r, r, 180, 270)
	face = arc(face, 1-r, r, r, 270, 360)
	face = append(face, a)

	ic := &Icon{}
	stroke(ic, face, w*size)
	stroke(ic, []f32.Point{a, fold, b, a}, w*size)
	polygon(ic, []f32.Point{a, b, fold})
	// An open smile: the lower half of an ellipse.
	var mouth []f32.Point
	for d := 0.0; d <= 180.01; d += 10 {
		x := d * math.Pi / 180
		mouth = append(mouth, pt(0.44+0.19*math.Cos(x), 0.56+0.17*math.Sin(x)))
	}
	polygon(ic, mouth)
	disc(ic, pt(0.31, 0.33), 0.065*size)
	disc(ic, pt(0.62, 0.33), 0.065*size)
	return ic
}

// SoundBars marks a sticker with a sound: six bars, their sizes and
// places those in the round badge of a phone's, as parts of its width.
var SoundBars = soundBars()

func soundBars() *Icon {
	const w = 0.061
	ic := &Icon{}
	for i, h := range []float64{0.18, 0.425, 0.637, 0.333, 0.515, 0.227} {
		x := float32(0.5 + 0.106*(float64(i)-2.5))
		d := float32(h-w) / 2
		stroke(ic, []f32.Point{f32.Pt(x, 0.5-d), f32.Pt(x, 0.5+d)}, w)
	}
	return ic
}

// Fork is a path that splits in two: the flow editor's If / Otherwise.
var Fork = fork()

func fork() *Icon {
	const w = 0.088
	ic := &Icon{}
	mid := f32.Pt(0.36, 0.5)
	stroke(ic, []f32.Point{f32.Pt(0.13, 0.5), mid}, w)
	for _, dy := range []float32{-0.24, 0.24} {
		end := f32.Pt(0.86, 0.5+dy)
		stroke(ic, []f32.Point{mid, f32.Pt(0.56, end.Y), end}, w)
		stroke(ic, []f32.Point{f32.Pt(end.X-0.13, end.Y-0.13), end, f32.Pt(end.X-0.13, end.Y+0.13)}, w)
	}
	return ic
}

// Diamond and DiamondFill are the sticker picker's premium button, off
// and on: WhatsApp's premium mark, a cut diamond around a star, and the
// same filled, the star cut out of it. Its proportions are the phone's.
var Diamond, DiamondFill = diamond(false), diamond(true)

func diamond(fill bool) *Icon {
	const w = 0.085 // the outline's width
	// The outline's middle line, clockwise.
	gem := []f32.Point{f32.Pt(0.214, 0.186), f32.Pt(0.5, 0.17), f32.Pt(0.786, 0.186),
		f32.Pt(0.873, 0.38), f32.Pt(0.5, 0.822), f32.Pt(0.127, 0.38)}
	var star []f32.Point
	for i := range 10 {
		a, l := float64(i)*math.Pi/5, 0.187
		if i%2 == 1 {
			l *= 0.52
		}
		star = append(star, f32.Pt(float32(0.5+l*math.Sin(a)), float32(0.437-l*math.Cos(a))))
	}
	// One shape outside and one inside: strokes, which overlap at the
	// corners, left bumps there.
	var outer, inner []f32.Point
	for i, p := range gem {
		a, b := gem[(i+len(gem)-1)%len(gem)], gem[(i+1)%len(gem)]
		// The directions out of the sides before and after the corner.
		from := math.Atan2(float64(p.Y-a.Y), float64(p.X-a.X)) - math.Pi/2
		turn := math.Remainder(math.Atan2(float64(b.Y-p.Y), float64(b.X-p.X))-math.Pi/2-from, 2*math.Pi)
		at := func(angle, r float64) f32.Point {
			return p.Add(f32.Pt(float32(r*math.Cos(angle)), float32(r*math.Sin(angle))))
		}
		for k := range 9 {
			outer = append(outer, at(from+turn*float64(k)/8, w/2))
		}
		inner = append(inner, at(from+turn/2, -w/2/math.Cos(turn/2)))
	}
	ic := &Icon{}
	polygon(ic, outer)
	if fill {
		hole(ic, star)
		return ic
	}
	hole(ic, inner)
	polygon(ic, star)
	return ic
}

// polygon adds pts as a closed outline, always turned the same way: the
// rasterizer adds up the windings, so outlines that overlap merge.
func polygon(ic *Icon, pts []f32.Point) { outline(ic, pts, false) }

// hole cuts the closed outline pts out of the one polygon it's in, by
// turning the other way.
func hole(ic *Icon, pts []f32.Point) { outline(ic, pts, true) }

func outline(ic *Icon, pts []f32.Point, back bool) {
	var area float32
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		area += p.X*q.Y - q.X*p.Y
	}
	if (area < 0) != back {
		rev := make([]f32.Point, len(pts))
		for i, p := range pts {
			rev[len(pts)-1-i] = p
		}
		pts = rev
	}
	ic.segs = append(ic.segs, seg{op: 'M', a: pts[0]})
	for _, p := range pts[1:] {
		ic.segs = append(ic.segs, seg{op: 'L', a: p})
	}
	ic.segs = append(ic.segs, seg{op: 'Z'})
}

// stroke adds the stroke along the line pts: a bar per segment and a
// disc on every point, which rounds the joins and the ends.
func stroke(ic *Icon, pts []f32.Point, w float32) {
	for i, p := range pts {
		disc(ic, p, w/2)
		if i == 0 {
			continue
		}
		q := pts[i-1]
		v := p.Sub(q)
		l := float32(math.Hypot(float64(v.X), float64(v.Y)))
		n := f32.Pt(-v.Y/l*w/2, v.X/l*w/2)
		polygon(ic, []f32.Point{q.Add(n), p.Add(n), p.Sub(n), q.Sub(n)})
	}
}

// disc adds a filled circle.
func disc(ic *Icon, c f32.Point, r float32) {
	var pts []f32.Point
	for d := 0; d < 360; d += 15 {
		a := float64(d) * math.Pi / 180
		pts = append(pts, f32.Pt(c.X+r*float32(math.Cos(a)), c.Y+r*float32(math.Sin(a))))
	}
	polygon(ic, pts)
}
