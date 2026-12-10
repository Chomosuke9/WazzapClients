package ui

import (
	"image"
	"image/color"
	"math"
	"math/rand"
	"sync"

	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"golang.org/x/image/vector"

	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// wallpaper is the doodle pattern behind conversations. The tile is
// rasterized once per color and scale, then repeated, so a frame costs a
// handful of image draws.
type wallpaper struct {
	key  wallKey
	tile paint.ImageOp
	size int
}

type wallKey struct {
	bg, col color.NRGBA
	size    int
}

// The doodle pattern, like WhatsApp's: line drawings of everyday things,
// a few big ones among many middling and small ones, packed close together
// at random, each turned a little, with rings, dots and sparkles in every
// gap left. Every doodle is drawn with the same line, about 1 dp (see
// icon.Doodles). It is laid out once, in dp, on a square tile that repeats
// seamlessly, so every place that shows doodles (a chat, an announcement's
// replies, a channel post's status card, the theme page's wallpaper
// swatches) shows the same pattern.
const (
	doodleTile  = 480 // dp, the side of the repeating tile
	doodleGap   = 3   // dp between doodles
	doodleTurn  = 0.6 // radians either way
	doodleLineW = 1.0 // dp, the line of the rings and sparkles
)

// doodleSizes are the doodles' sizes, biggest first: each is thrown at
// the tile until count of it land or misses in a row miss.
var doodleSizes = []struct {
	glyphs       *[]*icon.Icon
	min, max     float32 // dp, the glyph box's side
	count, tries int
}{
	{&icon.DoodlesBig, 60, 72, 6, 200},
	{&icon.Doodles, 40, 48, 60, 400},
	{&icon.DoodlesSmall, 28, 34, 60, 400},
	{&icon.DoodlesTiny, 19, 23, 70, 400},
	{&icon.DoodlesMicro, 14, 16, 1000, 600},
}

type doodleKind uint8

const (
	doodleGlyph doodleKind = iota
	doodleRing
	doodleDot
	doodleSparkle
)

// doodleItem is one thing on the tile, in dp from its top left corner.
type doodleItem struct {
	x, y, r float32 // center and bounding radius
	kind    doodleKind
	ic      *icon.Icon
	size    float32 // the glyph box's side
	angle   float32
}

var doodleLayout = sync.OnceValue(layoutDoodles)

// layoutDoodles throws darts at the tile: a doodle lands where it keeps
// doodleGap from every other (across the tile's edges too, since it
// repeats). The big ones go first, then ever smaller ones and the fillers
// in what's left.
func layoutDoodles() []doodleItem {
	rng := rand.New(rand.NewSource(7))
	const T = doodleTile
	var items []doodleItem
	fits := func(x, y, r float32) bool {
		for _, o := range items {
			dx := math.Abs(float64(x - o.x))
			dy := math.Abs(float64(y - o.y))
			dx = math.Min(dx, T-dx)
			dy = math.Min(dy, T-dy)
			if d := float32(math.Hypot(dx, dy)); d < r+o.r+doodleGap {
				return false
			}
		}
		return true
	}
	turn := func() float32 { return (rng.Float32()*2 - 1) * doodleTurn }
	for _, sz := range doodleSizes {
		glyphs := *sz.glyphs
		// Each glyph is shuffled in turn, so the tile shows them all before
		// any comes twice and neighbours rarely match.
		order := rng.Perm(len(glyphs))
		n := 0
		for miss := 0; miss < sz.tries && n < sz.count; {
			ic := glyphs[order[n%len(order)]]
			size := sz.min + (sz.max-sz.min)*rng.Float32()
			// The whole outline, turned any way, is within r of the center.
			r := size * ic.Reach()
			x, y := rng.Float32()*T, rng.Float32()*T
			if !fits(x, y, r) {
				miss++
				continue
			}
			items = append(items, doodleItem{x: x, y: y, r: r, size: size, ic: ic, angle: turn()})
			n, miss = n+1, 0
		}
	}
	dots := 0
	for miss := 0; miss < 2000; {
		it := doodleItem{x: rng.Float32() * T, y: rng.Float32() * T, angle: turn()}
		switch k := rng.Intn(10); {
		case k < 6:
			it.kind, it.r = doodleRing, 2.5+3*rng.Float32()
		case k < 9:
			it.kind, it.r = doodleSparkle, 4+3*rng.Float32()
		default:
			it.kind, it.r = doodleDot, 1.1+0.4*rng.Float32()
		}
		// A few dots: they'd fill every gap the others leave.
		if it.kind == doodleDot && dots >= 24 || !fits(it.x, it.y, it.r) {
			miss++
			continue
		}
		if it.kind == doodleDot {
			dots++
		}
		items = append(items, it)
		miss = 0
	}
	return items
}

// layout fills the area with bg and, with doodles, the doodle pattern.
func (wp *wallpaper) layout(gtx C, bg, doodle color.NRGBA, doodles bool) D {
	sz := gtx.Constraints.Max
	if !doodles {
		*wp = wallpaper{} // lets the tile go
		fillRect(gtx, image.Rectangle{Max: sz}, bg)
		return D{Size: sz}
	}

	// The tile is opaque, bg included: the GPU fills every pixel of a
	// draw, and on a big window a bg fill under the tiles cost as much as
	// the tiles themselves.
	size := gtx.Dp(doodleTile)
	k := wallKey{bg, doodle, size}
	if wp.key != k {
		wp.key = k
		img := renderDoodles(size, size, float32(size)/doodleTile, doodle)
		flatten(img, bg)
		wp.tile, wp.size = paint.NewImageOp(img), size
	}
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	for y := 0; y < sz.Y; y += wp.size {
		for x := 0; x < sz.X; x += wp.size {
			t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
			wp.tile.Add(gtx.Ops)
			c := clip.Rect{Max: image.Pt(wp.size, wp.size)}.Push(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			c.Pop()
			t.Pop()
		}
	}
	return D{Size: sz}
}

// renderDoodles draws the doodle pattern in col on a transparent w x h
// picture (premultiplied), px pixels to a dp, from the tile's top left.
func renderDoodles(w, h int, px float32, col color.NRGBA) *image.RGBA {
	z := vector.NewRasterizer(w, h)
	tile := doodleTile * px
	// Copies of the tile from one before the picture's top left (for what
	// crosses into it) to as many as cover it.
	nx, ny := int(float32(w)/tile)+1, int(float32(h)/tile)+1
	for _, it := range doodleLayout() {
		for j := -1; j <= ny; j++ {
			for i := -1; i <= nx; i++ {
				dx, dy := float32(i)*tile, float32(j)*tile
				cx, cy, r := it.x*px+dx, it.y*px+dy, it.r*px+1
				if cx+r < 0 || cy+r < 0 || cx-r > float32(w) || cy-r > float32(h) {
					continue
				}
				switch it.kind {
				case doodleGlyph:
					s := it.size * px
					it.ic.Rasterize(z, cx-s/2, cy-s/2, s, it.angle)
				case doodleRing:
					circle(z, cx, cy, it.r*px, false)
					circle(z, cx, cy, (it.r-doodleLineW)*px, true)
				case doodleSparkle:
					sparkle(z, cx, cy, it.r*px, it.angle, false)
					sparkle(z, cx, cy, (it.r-1.6*doodleLineW)*px, it.angle, true)
				default:
					circle(z, cx, cy, it.r*px, false)
				}
			}
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	z.Draw(img, img.Bounds(), image.NewUniform(col), image.Point{})
	return img
}

// wallSwatches are boxes of doodles smaller than a chat: the theme
// page's swatches and the previews of a chat (the member tag's). Those not
// drawn in a frame are let go at its end.
type wallSwatches struct {
	m     map[wallSwatchKey]*wallSwatch
	frame int64
}

type wallSwatchKey struct {
	col     color.NRGBA
	w, h    int
	px, rad int // px: pixels to 1000 dp of doodle
}

type wallSwatch struct {
	op   paint.ImageOp
	seen int64
}

// wallSwatchScale is how much smaller than in a chat a swatch's doodles
// are: the swatch is a chat seen from afar.
const wallSwatchScale = 0.6

// wallBox draws a chat's background in p's colors, its doodles too unless
// p is plain, in a box of sz whose corners are rounded by rad. The doodles
// are scale times the size they are in a chat.
func (u *UI) wallBox(gtx C, sz image.Point, rad int, p *Palette, scale float32) {
	fillRRect(gtx, image.Rectangle{Max: sz}, rad, p.ChatBg)
	if !p.Plain {
		u.drawDoodles(gtx, sz, rad, p.Doodle, scale)
	}
}

// drawDoodles draws the doodles in col, scale times their size in a
// chat, over a box of sz whose corners are rounded by rad.
func (u *UI) drawDoodles(gtx C, sz image.Point, rad int, col color.NRGBA, scale float32) {
	if sz.X <= 0 || sz.Y <= 0 {
		return
	}
	s := &u.wallSwatches
	if s.m == nil {
		s.m = map[wallSwatchKey]*wallSwatch{}
	}
	k := wallSwatchKey{col: col, w: sz.X, h: sz.Y, px: int(float32(gtx.Dp(1000))*scale + 0.5), rad: rad}
	e := s.m[k]
	if e == nil {
		img := renderDoodles(sz.X, sz.Y, float32(k.px)/1000, col)
		roundCorners(img, rad)
		e = &wallSwatch{op: paint.NewImageOp(img)}
		s.m[k] = e
	}
	e.seen = s.frame
	e.op.Add(gtx.Ops)
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	paint.PaintOp{}.Add(gtx.Ops)
}

// endFrameSwatches lets go of the swatches this frame didn't draw.
func (u *UI) endFrameSwatches() {
	s := &u.wallSwatches
	for k, e := range s.m {
		if e.seen != s.frame {
			delete(s.m, k)
		}
	}
	s.frame++
}

// roundCorners clears what's outside a rectangle with corners rounded by
// rad from a premultiplied picture.
func roundCorners(img *image.RGBA, rad int) {
	b := img.Bounds()
	if rad <= 0 {
		return
	}
	r := float64(rad)
	for y := 0; y < min(rad, b.Dy()); y++ {
		for x := 0; x < min(rad, b.Dx()); x++ {
			// Coverage of this pixel by the corner's circle, roughly.
			d := math.Hypot(r-float64(x)-0.5, r-float64(y)-0.5)
			c := min(max(r-d+0.5, 0), 1)
			if c >= 1 {
				continue
			}
			for _, p := range []image.Point{{x, y}, {b.Dx() - 1 - x, y}, {x, b.Dy() - 1 - y}, {b.Dx() - 1 - x, b.Dy() - 1 - y}} {
				i := img.PixOffset(b.Min.X+p.X, b.Min.Y+p.Y)
				for j := range 4 {
					img.Pix[i+j] = uint8(float64(img.Pix[i+j]) * c)
				}
			}
		}
	}
}

// flatten puts img on an opaque bg. It blends in linear light, as Gio
// does on the GPU: the tile looks as the doodles did drawn over a bg fill.
func flatten(img *image.RGBA, bg color.NRGBA) {
	var dec [256]float64
	for i := range dec {
		dec[i] = srgbToLinear(float64(i) / 255)
	}
	// Linear light to sRGB in steps fine enough for 8 bits near black,
	// where the curve is steepest, worked out for the few steps used.
	const steps = 1<<16 - 1
	enc := make([]int16, steps+1)
	for i := range enc {
		enc[i] = -1
	}
	under := [3]float64{dec[bg.R], dec[bg.G], dec[bg.B]}
	px := img.Pix
	for i := 0; i < len(px); i += 4 {
		// Premultiplied, as Gio's sRGB texture decodes it.
		k := 1 - float64(px[i+3])/255
		for c := range 3 {
			j := int(min(dec[px[i+c]]+k*under[c], 1)*steps + 0.5)
			if enc[j] < 0 {
				enc[j] = int16(linearToSRGB(float64(j)/steps)*255 + 0.5)
			}
			px[i+c] = uint8(enc[j])
		}
		px[i+3] = 0xff
	}
}

func srgbToLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func linearToSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// circle adds a circle contour to z; reverse winding cuts a hole.
func circle(z *vector.Rasterizer, cx, cy, r float32, reverse bool) {
	const steps = 16
	dir := float32(1)
	if reverse {
		dir = -1
	}
	z.MoveTo(cx+r, cy)
	for i := 1; i <= steps; i++ {
		a := dir * float32(i) * 2 * math.Pi / steps
		z.LineTo(cx+r*float32(math.Cos(float64(a))), cy+r*float32(math.Sin(float64(a))))
	}
	z.ClosePath()
}

// sparkle adds a four-pointed star's contour to z, its points r from its
// center and its sides curving in; reverse winding cuts a hole.
func sparkle(z *vector.Rasterizer, cx, cy, r, angle float32, reverse bool) {
	pt := func(a, d float32) (float32, float32) {
		a += angle
		return cx + d*float32(math.Cos(float64(a))), cy + d*float32(math.Sin(float64(a)))
	}
	step := float32(math.Pi / 2)
	if reverse {
		step = -step
	}
	z.MoveTo(pt(0, r))
	for i := 1; i <= 4; i++ {
		// The control point near the center pulls the side in.
		qx, qy := pt(float32(i)*step-step/2, r*0.12)
		x, y := pt(float32(i)*step, r)
		z.QuadTo(qx, qy, x, y)
	}
	z.ClosePath()
}
