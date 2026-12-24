package ui

import (
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"golang.org/x/image/vector"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The flow editor's canvas: its blocks (flowblocks.go), placed by dragging,
// and the wires pulled between them. One input area covers all of it and
// finds what's under the pointer itself (hit), as the photo editor's does:
// blocks lie over each other and over wires, which are no rectangles.
//
// Places on the canvas are in dp. pan is the one at the view's top left, and
// k how many px a dp takes at the zoom. The zoom goes in steps, so text is
// shaped at a few sizes only and stays sharp.

const (
	flowGrid = 20 // blocks come to rest on it
	flowGap  = 60 // between a block and the next one
	flowStub = 26 // from a free path's dot to its +
	flowPlus = 9  // the +'s radius
	flowDot  = 5  // a dot's
	// maxFlowUndo is how many steps Undo goes back.
	maxFlowUndo = 100
)

// flowZooms are the zooms, in percent, and flowNormal where 100 is.
var flowZooms = [...]int{50, 60, 70, 80, 90, 100, 110, 125, 150}

const flowNormal = 5

// flowLink is a wire, from a block's port-th path to another block.
type flowLink struct{ from, port, to int }

// flowState is what Undo brings back.
type flowState struct {
	blocks []*flowBlock // the last one lies on top
	links  []flowLink
}

func (s flowState) clone() flowState {
	c := flowState{links: slices.Clone(s.links), blocks: make([]*flowBlock, len(s.blocks))}
	for i, b := range s.blocks {
		c.blocks[i] = b.clone()
	}
	return c
}

// flowForm is a flow being made and its editor's state, which stay while
// the app runs (UI.flows).
type flowForm struct {
	flowState
	last       int // the last block's ID
	undo, redo []flowState
	doing      event.Tag // what the newest step to undo was done with (step)
	doneAt     time.Time
	name       widget.Editor
	sel        int      // the block selected, 0 for none
	wire       flowLink // the wire selected; from is 0 for none
	fields     flowFields

	input   int       // the canvas's event tag, by its address
	pan     f32.Point // the place at the view's top left, in dp
	zoom    int       // which of flowZooms
	dp, k   float32   // px to a dp of the window, and of the canvas
	view    image.Rectangle
	whole   bool // show all of the flow once the view's size is known
	drag    flowDrag
	over    flowHit
	inside  bool // the pointer is on the canvas
	press   time.Duration
	pressed int       // the block pressed last, for a double click
	edgeAt  time.Time // when a drag at the edge last moved the canvas
	wheelX  wheelScroll
	wheelY  wheelScroll
	pinch   float32 // Ctrl and a touchpad's scroll, until it makes a step
	slides  map[int]*flowSlide
	wires   map[flowWireKey]*flowWire
	frame   int64
	now     time.Time // this frame's
	lines   memo[flowLineKey, bool]
	dots    flowDots
	pick    flowPick
	menu    bool // the menu of blocks was open in the last frame

	id       string // the bot's, "" until it's saved
	key      string // its place in flowKept.saved, "" for a new one
	on       bool   // it runs
	dirty    bool   // changed since it was saved
	was      string // its name then
	writing  int    // the block whose message the builder is open for
	snippets []model.Snippet
	asked    bool // for the snippets

	hideList, hideForm bool
	search             widget.Editor
	list, form         widget.List
	trying             bool // the right panel shows Try it, not the block's form
	try                flowTry
}

// flowSlide is a block gliding to its place from where it was.
type flowSlide struct {
	from f32.Point
	t    tween
}

type flowDragKind uint8

const (
	flowStill flowDragKind = iota
	flowPanning
	flowMoving  // a block
	flowPulling // a wire, from a block's path
	flowAdding  // a new block, from the list
)

type flowDrag struct {
	kind     flowDragKind
	from, at f32.Point // where the press was and the pointer is, in px of the view
	moved    bool
	block    int // the block moving, or whose path is pulled
	port     int
	grab     f32.Point // moving: from the block's top left to the pointer; panning: pan at the press
	add      flowKind
}

// flowPick is where the block picked in the menu goes: after a block's
// path, or on its own.
type flowPick struct {
	from, port int
	at         image.Point
}

// Making and changing a flow.

func newFlowForm() *flowForm {
	f := &flowForm{zoom: flowNormal, dp: 1, k: 1, slides: map[int]*flowSlide{}, wires: map[flowWireKey]*flowWire{},
		lines: memo[flowLineKey, bool]{limit: 400}}
	oneLine(&f.name, &f.search, &f.try.say)
	f.list.Axis, f.form.Axis, f.try.list.Axis = layout.Vertical, layout.Vertical, layout.Vertical
	f.try.list.ScrollToEnd = true
	return f
}

func (f *flowForm) block(id int) *flowBlock {
	for _, b := range f.blocks {
		if b.id == id {
			return b
		}
	}
	return nil
}

// link is the wire from a block's port-th path. Each leads to one block.
func (f *flowForm) link(from, port int) (flowLink, bool) {
	for _, l := range f.links {
		if l.from == from && l.port == port {
			return l, true
		}
	}
	return flowLink{}, false
}

// ways is how many paths b has.
func (b *flowBlock) ways() int {
	switch b.kind {
	case flowButtons:
		return len(b.lines)
	case flowChoose:
		return len(b.lines) + 1
	case flowRandom:
		return max(b.num, 2)
	case flowInteractive:
		if n := len(b.msg.Answers()); n > 0 {
			return n + 1 // No answer
		}
	case flowAsk, flowIf, flowHours, flowRepeat, flowWeb:
		return 2
	}
	return 1
}

// free is b's first path that leads nowhere yet, -1 for none.
func (f *flowForm) free(b *flowBlock) int {
	for i := range b.ways() {
		if _, ok := f.link(b.id, i); !ok {
			return i
		}
	}
	return -1
}

// loose reports whether b has no wires at all.
func (f *flowForm) loose(b *flowBlock) bool {
	return !slices.ContainsFunc(f.links, func(l flowLink) bool { return l.from == b.id || l.to == b.id })
}

// problem is what keeps b from doing its work: what it needs, or that
// nothing leads to it, or on from it. "" when it's ready.
func (f *flowForm) problem(b *flowBlock) string {
	if s := b.missing(); s != "" {
		return s
	}
	if b.starts() {
		if _, ok := f.link(b.id, 0); !ok {
			return "Nothing happens after it yet"
		}
	} else if !slices.ContainsFunc(f.links, func(l flowLink) bool { return l.to == b.id }) {
		return "Nothing leads to it yet"
	}
	return ""
}

// push keeps the flow as it is, for Undo.
func (f *flowForm) push() {
	if f.undo = append(f.undo, f.flowState.clone()); len(f.undo) > maxFlowUndo {
		f.undo = slices.Delete(f.undo, 0, 1)
	}
	f.redo, f.doing, f.dirty = nil, nil, true
}

// step is push for what's done bit by bit, such as typing in a field: all
// of it, up to a pause, is one step to undo.
func (f *flowForm) step(with event.Tag) {
	if with == nil || with != f.doing || f.now.Sub(f.doneAt) > time.Second {
		f.push()
	}
	f.doing, f.doneAt = with, f.now
}

// back goes a step back, or forward again.
func (f *flowForm) back(forward bool) {
	from, to := &f.undo, &f.redo
	if forward {
		from, to = to, from
	}
	n := len(*from)
	if n == 0 {
		return
	}
	was := f.flowState
	*to = append(*to, was)
	f.flowState = (*from)[n-1]
	*from = (*from)[:n-1]
	f.doing, f.drag, f.dirty = nil, flowDrag{}, true
	for _, b := range was.blocks {
		if n := f.block(b.id); n != nil && n.at != b.at {
			f.slide(b.id, f.at(b))
		}
	}
	b := f.block(f.sel)
	if b == nil {
		f.sel, f.fields.id = 0, 0
	} else {
		f.fields.load(b)
	}
	if !slices.Contains(f.links, f.wire) {
		f.wire = flowLink{}
	}
}

// add puts a new block at a place.
func (f *flowForm) add(k flowKind, at image.Point) *flowBlock {
	b := newFlowBlock(k)
	f.last++
	b.id, b.at = f.last, at
	f.blocks = append(f.blocks, b)
	return b
}

// connect leads a block's path to another block, instead of where it led.
func (f *flowForm) connect(from, port, to int) bool {
	a, b := f.block(from), f.block(to)
	if a == nil || b == nil || a == b || b.starts() || port < 0 || port >= a.ways() {
		return false
	}
	f.links = slices.DeleteFunc(f.links, func(l flowLink) bool { return l.from == from && l.port == port })
	f.links = append(f.links, flowLink{from, port, to})
	return true
}

func (f *flowForm) cut(l flowLink) {
	f.links = slices.DeleteFunc(f.links, func(o flowLink) bool { return o == l })
	f.wire = flowLink{}
}

// insert puts b into the middle of a wire, and moves what follows out of
// its way.
func (f *flowForm) insert(l flowLink, b *flowBlock) {
	next := f.block(l.to)
	if next == nil || b.starts() || !f.connect(l.from, l.port, b.id) {
		return
	}
	f.connect(b.id, 0, l.to)
	by := b.at.X + flowW + flowGap - next.at.X
	if a := f.block(l.from); by <= 0 || next.at.X <= a.at.X {
		return // there's room, or it leads back
	}
	after, from := map[int]bool{l.to: true}, next.at.X
	for todo := []int{l.to}; len(todo) > 0; {
		id := todo[0]
		todo = todo[1:]
		for _, o := range f.links {
			if o.from == id && !after[o.to] && o.to != b.id && o.to != l.from {
				after[o.to] = true
				todo = append(todo, o.to)
			}
		}
	}
	for _, o := range f.blocks {
		if after[o.id] && o.at.X >= from {
			f.slide(o.id, f.at(o))
			o.at.X += (by + flowGrid - 1) / flowGrid * flowGrid
		}
	}
}

// remove takes a block out. With one way on from it, what led to it leads
// there instead.
func (f *flowForm) remove(id int) {
	b := f.block(id)
	if b == nil {
		return
	}
	next := 0
	if l, ok := f.link(id, 0); ok && !b.forks() {
		next = l.to
	}
	var links []flowLink
	for _, l := range f.links {
		if l.from == id || l.to == id && (next == 0 || next == l.from) {
			continue
		}
		if l.to == id {
			l.to = next
		}
		links = append(links, l)
	}
	f.links = links
	f.blocks = slices.DeleteFunc(f.blocks, func(o *flowBlock) bool { return o == b })
	f.wire = flowLink{}
	if f.sel == id {
		f.sel, f.fields.id = 0, 0
	}
	if f.drag.block == id {
		f.drag = flowDrag{} // it was held, or a wire from it
	}
	delete(f.slides, id)
}

// dropLine takes out one of a block's words or buttons. A button's wire
// goes with it, and the buttons after it keep theirs.
func (f *flowForm) dropLine(b *flowBlock, i int) {
	f.push()
	b.lines = slices.Delete(slices.Clone(b.lines), i, i+1)
	if b.kind == flowButtons || b.kind == flowChoose {
		var links []flowLink
		for _, l := range f.links {
			if l.from == b.id && l.port == i {
				continue
			}
			if l.from == b.id && l.port > i {
				l.port--
			}
			links = append(links, l)
		}
		f.links, f.wire = links, flowLink{}
	}
	f.fields.load(b)
}

// choose selects a block, and puts it on top of the others.
func (f *flowForm) choose(id int) {
	if id != f.sel {
		f.form.Position, f.doing = layout.Position{}, nil
	}
	f.sel, f.wire, f.trying = id, flowLink{}, false
	if i := slices.IndexFunc(f.blocks, func(b *flowBlock) bool { return b.id == id }); i >= 0 {
		b := f.blocks[i]
		f.blocks = append(slices.Delete(slices.Clone(f.blocks), i, i+1), b)
	}
}

// deselect leaves nothing selected.
func (f *flowForm) deselect() {
	f.sel, f.fields.id, f.wire = 0, 0, flowLink{}
	f.form.Position = layout.Position{}
}

// slide glides a block to its place from where it's shown now.
func (f *flowForm) slide(id int, from f32.Point) { f.slides[id] = &flowSlide{from: from} }

// at is where b is shown: under the pointer that drags it, on its way or at
// its place.
func (f *flowForm) at(b *flowBlock) f32.Point {
	to := layout.FPt(b.at)
	if d := &f.drag; d.kind == flowMoving && d.block == b.id && d.moved {
		return f.place(d.at).Sub(d.grab)
	}
	if s := f.slides[b.id]; s != nil {
		return s.from.Add(to.Sub(s.from).Mul(easeOut(s.t.v)))
	}
	return to
}

// spot is a free place for b at at, or under what's there.
func (f *flowForm) spot(b *flowBlock, at image.Point) image.Point {
	size := b.size()
	for range 200 {
		r := image.Rectangle{Min: at, Max: at.Add(size)}.Inset(-flowGrid / 2)
		i := slices.IndexFunc(f.blocks, func(o *flowBlock) bool {
			return o != b && r.Overlaps(image.Rectangle{Min: o.at, Max: o.at.Add(o.size())})
		})
		if i < 0 {
			break
		}
		at.Y = f.blocks[i].at.Y + f.blocks[i].height() + flowGrid
	}
	return at
}

func flowSnap(v float32) int { return int(math.Round(float64(v)/flowGrid)) * flowGrid }

// settle is where b comes to rest when it's let go at p: level with a block
// it's connected to when it nearly is, so the wire between them is
// straight, and on the grid otherwise.
func (f *flowForm) settle(b *flowBlock, p f32.Point) image.Point {
	at := image.Pt(flowSnap(p.X), flowSnap(p.Y))
	for _, l := range f.links {
		y := 0
		switch o := f.block(l.from); {
		case l.to == b.id && o != nil:
			y = o.at.Y + o.out(l.port).Y - b.in().Y
		case l.from == b.id && f.block(l.to) != nil:
			y = f.block(l.to).at.Y + b.in().Y - b.out(l.port).Y
		default:
			continue
		}
		if abs32(float32(y)-p.Y) < 12 {
			at.Y = y
			break
		}
	}
	return at
}

// addNext adds a block after the selected one (follow). A start, or a block
// with none selected, goes on its own.
func (f *flowForm) addNext(k flowKind) *flowBlock {
	f.push()
	s := f.block(f.sel)
	b := f.add(k, image.Point{})
	mid := f.place(layout.FPt(f.view.Size()).Mul(0.5)).Sub(f32.Pt(flowW/2, flowHead))
	switch {
	case b.starts():
		// Under the flow's other starts.
		low := math.MinInt
		for _, o := range f.blocks {
			if o != b && o.starts() && o.at.Y > low {
				low, b.at = o.at.Y, image.Pt(o.at.X, o.at.Y+o.height()+2*flowGrid)
			}
		}
		if low == math.MinInt {
			b.at = image.Pt(flowSnap(mid.X), flowSnap(mid.Y))
		}
		b.at = f.spot(b, b.at)
	case s == nil:
		b.at = f.spot(b, image.Pt(flowSnap(mid.X), flowSnap(mid.Y)))
	default:
		f.follow(b, s, -1)
	}
	f.choose(b.id)
	return b
}

// follow puts b, which has no wires, after s: on its port-th path or, when
// that leads somewhere, on the first that doesn't. In between when s has
// only the one.
func (f *flowForm) follow(b, s *flowBlock, port int) {
	if _, used := f.link(s.id, port); used || port < 0 {
		port = f.free(s)
	}
	switch {
	case port >= 0:
		b.at = f.spot(b, f.after(s, port))
		f.connect(s.id, port, b.id)
	case !s.forks():
		l, _ := f.link(s.id, 0)
		b.at = f.after(s, 0)
		f.insert(l, b)
		b.at = f.spot(b, b.at)
	default:
		b.at = f.spot(b, f.after(s, 0))
	}
}

// after is the place beside a block, level with one of its paths.
func (f *flowForm) after(b *flowBlock, port int) image.Point {
	return b.at.Add(image.Pt(flowW+flowGap, b.out(port).Y-flowHead/2))
}

// tidy lays the flow out from left to right: each block a column after the
// last one that leads to it, its paths under each other.
func (f *flowForm) tidy() {
	if len(f.blocks) == 0 {
		return
	}
	next := map[int][]flowLink{}
	led := map[int]bool{}
	for _, l := range f.links {
		next[l.from] = append(next[l.from], l)
		led[l.to] = true
	}
	for _, ls := range next {
		slices.SortFunc(ls, func(a, b flowLink) int { return a.port - b.port })
	}
	// The starts from top to bottom, then what nothing leads to, then the
	// rest: loops on their own.
	roots := slices.Clone(f.blocks)
	rank := func(b *flowBlock) int {
		switch {
		case b.starts():
			return 0
		case !led[b.id]:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(roots, func(a, b *flowBlock) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		if a.at.Y != b.at.Y {
			return a.at.Y - b.at.Y
		}
		return a.id - b.id
	})
	// Wires that lead back to a block on the way to them don't count.
	back, state := map[flowLink]bool{}, map[int]int{}
	var order []int
	var visit func(id int)
	visit = func(id int) {
		state[id] = 1
		for _, l := range next[id] {
			switch state[l.to] {
			case 0:
				visit(l.to)
			case 1:
				back[l] = true
			}
		}
		state[id] = 2
		order = append(order, id)
	}
	for _, b := range roots {
		if state[b.id] == 0 {
			visit(b.id)
		}
	}
	col := map[int]int{}
	for _, id := range slices.Backward(order) {
		for _, l := range next[id] {
			if !back[l] {
				col[l.to] = max(col[l.to], col[id]+1)
			}
		}
	}
	placed := map[int]bool{}
	to := map[int]image.Point{}
	var place func(id, top int) int // returns the next free row
	place = func(id, top int) int {
		placed[id] = true
		to[id] = image.Pt(col[id]*(flowW+flowGap), top)
		low := top + (f.block(id).height()+2*flowGrid-1)/flowGrid*flowGrid + flowGrid
		row := top
		for _, l := range next[id] {
			if !placed[l.to] && !back[l] {
				row = place(l.to, row)
			}
		}
		return max(low, row)
	}
	row := 0
	for _, b := range roots {
		if !placed[b.id] {
			row = place(b.id, row)
		}
	}
	if !slices.ContainsFunc(f.blocks, func(b *flowBlock) bool { return b.at != to[b.id] }) {
		return // it's tidy
	}
	f.push()
	for _, b := range f.blocks {
		if b.at != to[b.id] {
			f.slide(b.id, f.at(b))
			b.at = to[b.id]
		}
	}
}

// The view.

func (f *flowForm) rescale() { f.k = f.dp * float32(flowZooms[f.zoom]) / 100 }

// place is where a point of the view lies on the canvas.
func (f *flowForm) place(p f32.Point) f32.Point { return f.pan.Add(p.Div(f.k)) }

// px is where a place on the canvas lies in the view. The canvas moves by
// whole px, so what's on it keeps its shape while it does.
func (f *flowForm) px(p f32.Point) image.Point {
	r := func(v float32) int { return nearest(float64(v * f.k)) }
	return image.Pt(r(p.X)-r(f.pan.X), r(p.Y)-r(f.pan.Y))
}

// nearest rounds a half up, below zero too: math.Round takes -0.5 and 0.5
// two apart, which left a gap between tiles.
func nearest(v float64) int { return int(math.Floor(v + 0.5)) }

// zoomTo zooms to a step, keeping the place under a point of the view.
func (f *flowForm) zoomTo(step int, at f32.Point) {
	step = min(max(step, 0), len(flowZooms)-1)
	if step == f.zoom {
		return
	}
	p := f.place(at)
	f.zoom = step
	f.rescale()
	f.pan = p.Sub(at.Div(f.k))
}

// showAll zooms and moves the canvas to show the whole flow, at 100% at
// most, or its beginning when that's too much. The blocks glide there from
// where they're seen now.
func (f *flowForm) showAll(size image.Point) {
	was := make(map[int]f32.Point, len(f.blocks))
	if f.frame > 1 {
		for _, b := range f.blocks {
			was[b.id] = f.at(b).Sub(f.pan).Mul(f.k)
		}
	}
	f.zoom = flowNormal
	f.rescale()
	var all image.Rectangle
	for _, b := range f.blocks {
		r := image.Rectangle{Min: b.at, Max: b.at.Add(b.size())}
		if f.free(b) >= 0 {
			r.Max.X += flowStub + 2*flowPlus
		}
		all = all.Union(r)
	}
	// The tools lie over its bottom.
	room := image.Pt(size.X-int(40*f.dp), size.Y-int(100*f.dp))
	for f.zoom > 0 && (float32(all.Dx())*f.k > float32(room.X) || float32(all.Dy())*f.k > float32(room.Y)) {
		f.zoom--
		f.rescale()
	}
	mid := layout.FPt(all.Min.Add(all.Max)).Mul(0.5)
	f.pan = mid.Sub(f32.Pt(float32(size.X)/2, float32(size.Y)/2-22*f.dp).Div(f.k))
	if edge := 20 * f.dp / f.k; f.zoom == 0 {
		f.pan = f32.Pt(min(f.pan.X, float32(all.Min.X)-edge), min(f.pan.Y, float32(all.Min.Y)-edge))
	}
	f.wheelX, f.wheelY = wheelScroll{}, wheelScroll{}
	clear(f.slides)
	for _, b := range f.blocks {
		if p, ok := was[b.id]; ok {
			f.slide(b.id, f.place(p))
		}
	}
}

// Wires.

// flowCurve is a wire's shape in px, from its dot at the origin to the
// block it leads to: a curve or, back to a block on the left, a way around.
type flowCurve struct {
	to   image.Point
	back bool
	low  int // the height of the way around
	unit int // px to 100 dp of the canvas: how big its bends are
}

type flowWireKey struct {
	flowCurve
	w int
}

// flowWire is a wire's shape recorded once: Gio strokes it anew, and
// uploads it, whenever its path is.
type flowWire struct {
	ops   op.Ops
	parts []clip.Op
	seen  int64
}

// curve is a wire's shape, and where it starts in the view.
func (f *flowForm) curve(l flowLink) (image.Point, flowCurve, bool) {
	a, b := f.block(l.from), f.block(l.to)
	if a == nil || b == nil || l.port >= a.ways() {
		return image.Point{}, flowCurve{}, false
	}
	pa, pb := f.at(a), f.at(b)
	start := f.px(pa.Add(layout.FPt(a.out(l.port))))
	c := flowCurve{to: f.px(pb.Add(layout.FPt(b.in()))).Sub(start), unit: int(100*f.k + 0.5)}
	// Blocks gliding to their places have the wire they'll have there, or
	// it would go around them for a few frames as they pass each other.
	gap := float32(c.to.X) / f.k
	if f.slides[a.id] != nil || f.slides[b.id] != nil {
		gap = float32(b.at.X + b.in().X - a.at.X - a.out(l.port).X)
	}
	if gap >= 30 {
		return start, c, true
	}
	// Between the two when there's room there, or else under both.
	c.back = true
	endA, endB := pa.Y+float32(a.height()), pb.Y+float32(b.height())
	low := max(endA, endB) + 24
	if pb.Y-endA >= 40 {
		low = (endA + pb.Y) / 2
	} else if pa.Y-endB >= 40 {
		low = (endB + pa.Y) / 2
	}
	c.low = f.px(f32.Pt(0, low)).Y - start.Y
	return start, c, true
}

// bends are the corners of the way around, and cubic a curve's points.
func (c flowCurve) bends() []f32.Point {
	g, to, low := float32(c.unit)*0.22, layout.FPt(c.to), float32(c.low)
	return []f32.Point{{}, {X: g}, {X: g, Y: low}, {X: to.X - g, Y: low}, {X: to.X - g, Y: to.Y}, to}
}

func (c flowCurve) cubic() [4]f32.Point {
	to := layout.FPt(c.to)
	d := max(to.X/2, float32(c.unit)*0.28)
	if to.X < 0 { // the wire being pulled, to the left
		d = min(max(-to.X/2, float32(c.unit)*0.5), float32(c.unit)*1.2)
	}
	return [4]f32.Point{{}, {X: d}, {X: to.X - d, Y: to.Y}, to}
}

func cubicAt(p [4]f32.Point, t float32) f32.Point {
	r := 1 - t
	return p[0].Mul(r * r * r).Add(p[1].Mul(3 * r * r * t)).Add(p[2].Mul(3 * r * t * t)).Add(p[3].Mul(t * t * t))
}

// points is the wire as a line of points, to measure from.
func (c flowCurve) points() []f32.Point {
	if c.back {
		return c.bends()
	}
	p, out := c.cubic(), make([]f32.Point, 17)
	for i := range out {
		out[i] = cubicAt(p, float32(i)/16)
	}
	return out
}

// middle is the point half way along.
func (c flowCurve) middle() f32.Point {
	if !c.back {
		return cubicAt(c.cubic(), 0.5)
	}
	b := c.bends()
	return b[2].Add(b[3]).Mul(0.5)
}

// box is what the wire fits in.
func (c flowCurve) box() image.Rectangle {
	var r image.Rectangle
	for _, p := range c.points() {
		q := p.Round()
		r = r.Union(image.Rectangle{Min: q, Max: q.Add(image.Pt(1, 1))})
	}
	return r
}

// distance is how far p is from the wire.
func (c flowCurve) distance(p f32.Point) float32 {
	pts, best := c.points(), float32(math.MaxFloat32)
	for i := 1; i < len(pts); i++ {
		a, d := pts[i-1], pts[i].Sub(pts[i-1])
		t, v := float32(0), p.Sub(a)
		if l := d.X*d.X + d.Y*d.Y; l > 0 {
			t = min(max((v.X*d.X+v.Y*d.Y)/l, 0), 1)
		}
		e := v.Sub(d.Mul(t))
		best = min(best, float32(math.Hypot(float64(e.X), float64(e.Y))))
	}
	return best
}

// parts strokes the wire w px wide, in pieces. Gio renders a path in a
// texture as big as the box around it, which it keeps: one path for a long
// wire took a screenful.
func (c flowCurve) parts(o *op.Ops, w int) []clip.Op {
	var out []clip.Op
	half := f32.Point{}
	if w%2 == 1 {
		half = f32.Pt(0.5, 0.5) // on whole pixels
	}
	stroke := func(from f32.Point, draw func(p *clip.Path)) {
		var p clip.Path
		p.Begin(o)
		p.MoveTo(from.Add(half))
		draw(&p)
		out = append(out, clip.Stroke{Path: p.End(), Width: float32(w)}.Op())
	}
	if !c.back {
		p := c.cubic()
		n := 1 + int(max(abs32(p[3].X), abs32(p[3].Y))/160)
		slope := func(t float32) f32.Point {
			r := 1 - t
			return p[1].Sub(p[0]).Mul(3 * r * r).Add(p[2].Sub(p[1]).Mul(6 * r * t)).Add(p[3].Sub(p[2]).Mul(3 * t * t))
		}
		for i := range n {
			t0, t1 := float32(i)/float32(n), float32(i+1)/float32(n)
			a, b, d := cubicAt(p, t0), cubicAt(p, t1), (t1-t0)/3
			stroke(a, func(q *clip.Path) {
				q.CubeTo(a.Add(slope(t0).Mul(d)).Add(half), b.Sub(slope(t1).Mul(d)).Add(half), b.Add(half))
			})
		}
		return out
	}
	pts, r := c.bends(), float32(c.unit)*0.14
	from := pts[0]
	for i := 1; i < len(pts); i++ {
		to, turn := pts[i], pts[i]
		if i+1 < len(pts) {
			in, on := to.Sub(pts[i-1]), pts[i+1].Sub(to)
			li, lo := abs32(in.X)+abs32(in.Y), abs32(on.X)+abs32(on.Y)
			if c := min(r, li/2, lo/2); c > 0 {
				turn, to = to.Add(on.Mul(c/lo)), to.Sub(in.Mul(c/li))
			}
		}
		stroke(from, func(q *clip.Path) { q.LineTo(to.Add(half)) })
		if turn != to {
			stroke(to, func(q *clip.Path) { q.QuadTo(pts[i].Add(half), turn.Add(half)) })
		}
		from = turn
	}
	return out
}

// draw draws a wire. One that moves this frame is stroked for it alone;
// the others' shapes are kept while they're drawn.
func (f *flowForm) draw(gtx C, at image.Point, c flowCurve, w int, col color.NRGBA, moves bool) {
	defer op.Offset(at).Push(gtx.Ops).Pop()
	var parts []clip.Op
	if moves {
		parts = c.parts(gtx.Ops, w)
	} else {
		k := flowWireKey{c, w}
		wr := f.wires[k]
		if wr == nil {
			wr = &flowWire{}
			wr.parts = c.parts(&wr.ops, w)
			f.wires[k] = wr
		}
		wr.seen, parts = f.frame, wr.parts
	}
	for _, s := range parts {
		paint.FillShape(gtx.Ops, col, s)
	}
}

// What's under the pointer.

type flowHitKind uint8

const (
	hitNothing flowHitKind = iota
	hitBlock
	hitDot  // a path's dot
	hitPlus // a free path's +
	hitWire
	hitCut // the selected wire's ✕
)

type flowHit struct {
	kind flowHitKind
	id   int // the block
	port int
	link flowLink
}

// hit finds what a point of the view is on, but for the block skipped.
func (f *flowForm) hit(p f32.Point, skip int) flowHit {
	near := func(q image.Point, r float32) bool {
		d := p.Sub(layout.FPt(q))
		return d.X*d.X+d.Y*d.Y <= r*r
	}
	if at, c, ok := f.curve(f.wire); ok && near(at.Add(c.middle().Round()), 13*f.dp) {
		return flowHit{kind: hitCut, link: f.wire}
	}
	// A dot is as easy to hit at a small zoom.
	r := max(10*f.k, 8*f.dp)
	for _, b := range slices.Backward(f.blocks) {
		if b.id == skip {
			continue
		}
		at := f.at(b)
		for i := range b.ways() {
			o := f.px(at.Add(layout.FPt(b.out(i))))
			if near(o, r) {
				return flowHit{kind: hitDot, id: b.id, port: i}
			}
			if _, used := f.link(b.id, i); !used && near(o.Add(image.Pt(int((flowStub+flowPlus)*f.k), 0)), max(12*f.k, 8*f.dp)) {
				return flowHit{kind: hitPlus, id: b.id, port: i}
			}
		}
		if p.Round().In(image.Rectangle{Min: f.px(at), Max: f.px(at.Add(layout.FPt(b.size())))}) {
			return flowHit{kind: hitBlock, id: b.id}
		}
	}
	if l, ok := f.wireNear(p, 8*f.dp); ok {
		return flowHit{kind: hitWire, link: l}
	}
	return flowHit{}
}

// wireNear is the wire closest to a point of the view, at most d px away.
func (f *flowForm) wireNear(p f32.Point, d float32) (flowLink, bool) {
	var best flowLink
	for _, l := range f.links {
		at, c, ok := f.curve(l)
		if !ok || !p.Round().In(c.box().Add(at).Inset(-int(d)-1)) {
			continue
		}
		if e := c.distance(p.Sub(layout.FPt(at))); e <= d {
			best, d = l, e
		}
	}
	return best, best.from != 0
}

// flowAim is where a block that's dragged goes when it's let go: into a
// wire, or after a block, on its port-th path. The zero value is neither.
type flowAim struct {
	wire     flowLink
	id, port int
}

// aim is where the block being dragged would go: after the block under the
// pointer, or into the wire there, or else into one whose middle it covers.
func (f *flowForm) aim() flowAim {
	d := &f.drag
	if !d.moved || !d.at.Round().In(image.Rectangle{Max: f.view.Size()}) {
		return flowAim{}
	}
	var at f32.Point
	var b *flowBlock
	switch d.kind {
	case flowAdding:
		b = newFlowBlock(d.add)
		at = f.place(d.at).Sub(flowGrab)
	case flowMoving:
		// One with wires has its place in the flow.
		if b = f.block(d.block); b == nil || !f.loose(b) {
			return flowAim{}
		}
		at = f.at(b)
	default:
		return flowAim{}
	}
	if b.starts() {
		return flowAim{}
	}
	if h := f.hit(d.at, b.id); h.id != 0 {
		if h.kind == hitBlock {
			h.port = -1
		}
		return flowAim{id: h.id, port: h.port}
	}
	if l, ok := f.wireNear(d.at, 14*f.dp); ok {
		return flowAim{wire: l}
	}
	r := image.Rectangle{Min: f.px(at), Max: f.px(at.Add(layout.FPt(b.size())))}
	for _, l := range slices.Backward(f.links) {
		if s, c, ok := f.curve(l); ok && s.Add(c.middle().Round()).In(r) {
			return flowAim{wire: l}
		}
	}
	return flowAim{}
}

// join connects b where aim said it goes.
func (f *flowForm) join(b *flowBlock, to flowAim) {
	if s := f.block(to.id); s != nil {
		f.follow(b, s, to.port)
		return
	}
	a := f.block(to.wire.from)
	if a == nil {
		return
	}
	if b.at.X < a.at.X+flowW+flowGap && b.at.X+flowW > a.at.X {
		b.at = f.after(a, to.wire.port) // there's no room where it was let go
	}
	f.insert(to.wire, b)
}

// flowGrab is where the pointer holds a block dragged from the list.
var flowGrab = f32.Pt(flowW/2, flowHead/2)

// What's done on the canvas.

// flowInput reads the canvas's events.
func (u *UI) flowInput(gtx C, f *flowForm) {
	any := pointer.ScrollRange{Min: -1e6, Max: 1e6}
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: &f.input},
			key.Filter{Focus: &f.input, Name: key.NameDeleteForward},
			key.Filter{Focus: &f.input, Name: key.NameDeleteBackward},
			key.Filter{Focus: &f.input, Name: key.NameReturn},
			key.Filter{Focus: &f.input, Name: key.NameLeftArrow},
			key.Filter{Focus: &f.input, Name: key.NameRightArrow},
			key.Filter{Focus: &f.input, Name: key.NameUpArrow},
			key.Filter{Focus: &f.input, Name: key.NameDownArrow},
			pointer.Filter{Target: &f.input, ScrollX: any, ScrollY: any,
				Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll | pointer.Enter | pointer.Leave},
		)
		if !ok {
			break
		}
		switch e := ev.(type) {
		case key.Event:
			if e.State == key.Press {
				u.flowKey(f, e.Name)
				gtx.Execute(op.InvalidateCmd{}) // the form was drawn already
			}
		case pointer.Event:
			u.flowPointer(gtx, f, e)
		}
	}
	f.over = flowHit{}
	if f.inside && f.drag.kind == flowStill && !u.ctx.isOpen() {
		f.over = f.hit(layout.FPt(u.mouse.Sub(f.view.Min)), 0)
	}
}

func (u *UI) flowKey(f *flowForm, name key.Name) {
	b := f.block(f.sel)
	switch name {
	case key.NameDeleteForward, key.NameDeleteBackward:
		switch {
		case b != nil:
			f.push()
			f.remove(b.id)
		case f.wire.from != 0:
			f.push()
			f.cut(f.wire)
		}
	case key.NameReturn:
		u.flowEdit(f)
	default:
		var d image.Point
		switch name {
		case key.NameLeftArrow:
			d.X = -flowGrid
		case key.NameRightArrow:
			d.X = flowGrid
		case key.NameUpArrow:
			d.Y = -flowGrid
		case key.NameDownArrow:
			d.Y = flowGrid
		}
		if b == nil {
			f.pan = f.pan.Add(layout.FPt(d).Mul(2))
			return
		}
		f.step(&f.input)
		f.slide(b.id, f.at(b))
		b.at = b.at.Add(d)
	}
}

// flowEdit puts the caret in the selected block's first field.
func (u *UI) flowEdit(f *flowForm) {
	b := f.block(f.sel)
	if b == nil {
		return
	}
	f.trying, f.hideForm = false, false
	f.fields.load(b)
	switch b.kind {
	case flowInteractive:
		if b.msg != nil {
			u.flowWrite(f, b, b.msg.Draft.Type)
		}
	case flowMessage, flowIf, flowChoose:
		if len(f.fields.lines) > 0 {
			u.requestFocus(f.fields.lines[0])
		}
	case flowClock, flowHours:
		u.requestFocus(&f.fields.clock)
	case flowWait, flowRepeat:
		u.requestFocus(&f.fields.count)
	case flowSet:
		u.requestFocus(&f.fields.save)
	case flowForward:
		u.requestFocus(&f.fields.chats)
	case flowSend, flowButtons, flowAsk, flowWeb, flowCode, flowPoll:
		u.requestFocus(&f.fields.text)
	}
}

func (u *UI) flowPointer(gtx C, f *flowForm, e pointer.Event) {
	d := &f.drag
	switch e.Kind {
	case pointer.Enter:
		f.inside = true
	case pointer.Leave:
		f.inside = false
	case pointer.Scroll:
		u.flowScroll(gtx, f, e)
	case pointer.Press:
		if d.kind != flowStill {
			return // another button, mid-drag
		}
		gtx.Execute(key.FocusCmd{Tag: &f.input})
		f.wheelX, f.wheelY = wheelScroll{}, wheelScroll{}
		h := f.hit(e.Position, 0)
		if e.Buttons.Contain(pointer.ButtonSecondary) {
			if h.kind == hitBlock {
				f.choose(h.id)
			} else if h.kind == hitNothing {
				at := f.place(e.Position)
				u.flowOffer(f, flowPick{at: image.Pt(flowSnap(at.X), flowSnap(at.Y))}, e.Position)
			}
			return
		}
		*d = flowDrag{kind: flowPanning, from: e.Position, at: e.Position, grab: f.pan, block: h.id, port: h.port}
		if !e.Buttons.Contain(pointer.ButtonPrimary) {
			return // the wheel's button drags the canvas from anywhere
		}
		switch h.kind {
		case hitCut:
			d.kind = flowStill
			f.push()
			f.cut(h.link)
		case hitDot, hitPlus:
			d.kind = flowPulling
		case hitWire:
			d.kind = flowStill
			f.deselect()
			f.wire = h.link
		case hitBlock:
			b := f.block(h.id)
			d.kind, d.grab = flowMoving, f.place(e.Position).Sub(f.at(b))
			double := f.pressed == h.id && e.Time-f.press < 400*time.Millisecond
			f.press, f.pressed = e.Time, h.id
			f.choose(h.id)
			if double {
				u.flowEdit(f)
			}
		}
	case pointer.Drag:
		if d.kind == flowStill || d.kind == flowAdding {
			return
		}
		d.at = e.Position
		if m := d.at.Sub(d.from); !d.moved && abs32(m.X)+abs32(m.Y) < 4*f.dp {
			return
		}
		d.moved = true
		if d.kind == flowPanning {
			f.pan = d.grab.Sub(d.at.Sub(d.from).Div(f.k))
		}
	case pointer.Release:
		if d.kind != flowStill && d.kind != flowAdding {
			u.flowLetGo(f)
		}
	case pointer.Cancel:
		f.cancelDrag()
	}
}

// cancelDrag leaves everything as it was before the drag.
func (f *flowForm) cancelDrag() {
	if d := f.drag; d.kind == flowMoving && d.moved {
		if b := f.block(d.block); b != nil {
			f.slide(b.id, f.at(b))
		}
	}
	f.drag = flowDrag{}
}

// flowLetGo ends a drag that began on the canvas.
func (u *UI) flowLetGo(f *flowForm) {
	d := f.drag
	switch d.kind {
	case flowPanning:
		if !d.moved && d.block == 0 {
			f.deselect() // a click on nothing
		}
	case flowMoving:
		b := f.block(d.block)
		if b == nil || !d.moved {
			break
		}
		p, aim := f.at(b), f.aim()
		to := f.settle(b, p)
		if aim != (flowAim{}) || to != b.at {
			f.push()
		}
		f.drag = flowDrag{}
		b.at = to
		f.join(b, aim)
		f.slide(b.id, p)
	case flowPulling:
		b := f.block(d.block)
		if b == nil || d.port >= b.ways() {
			break
		}
		h := f.hit(d.at, 0)
		l, used := f.link(d.block, d.port)
		switch {
		case !d.at.Round().In(image.Rectangle{Max: f.view.Size()}):
			// Let go beside the canvas, for nothing.
		case !d.moved && used:
			f.deselect() // a click on the dot of a wire
			f.wire = l
		case !d.moved || h.id == 0:
			pick := flowPick{from: d.block, port: d.port, at: f.after(b, d.port)}
			if d.moved {
				p := f.place(d.at)
				pick.at = image.Pt(flowSnap(p.X), int(p.Y)-flowHead/2)
			}
			u.flowOffer(f, pick, d.at)
		case h.id == d.block:
		case f.block(h.id) != nil && f.block(h.id).starts():
			u.toast("A flow starts at " + flowSpecs[f.block(h.id).kind].name + ", so nothing leads to it.")
		case l.to != h.id:
			f.push()
			f.connect(d.block, d.port, h.id)
		}
	}
	f.drag = flowDrag{}
}

// flowDrop puts a block dragged from the list where it's let go. Beside the
// canvas it's let go of for nothing.
func (u *UI) flowDrop(f *flowForm) {
	d, aim := f.drag, f.aim()
	f.drag = flowDrag{}
	if d.kind != flowAdding || !d.moved || !d.at.Round().In(image.Rectangle{Max: f.view.Size()}) {
		return
	}
	p := f.place(d.at).Sub(flowGrab)
	f.push()
	b := f.add(d.add, image.Pt(flowSnap(p.X), flowSnap(p.Y)))
	f.join(b, aim)
	f.slide(b.id, p)
	f.choose(b.id)
	u.flowFill(f)
}

// flowFill puts the caret in a new block's field, when it has one to fill
// in. Otherwise the canvas has the keys.
func (u *UI) flowFill(f *flowForm) {
	f.menu = false
	u.requestFocus(&f.input)
	if b := f.block(f.sel); b != nil && b.missing() != "" && !f.hideForm {
		u.flowEdit(f)
	}
}

func (u *UI) flowScroll(gtx C, f *flowForm, e pointer.Event) {
	if e.Modifiers.Contain(key.ModCtrl) || e.Modifiers.Contain(key.ModShortcut) {
		// A notch is a step. A touchpad scrolls a little at a time.
		y, step := e.Scroll.Y, 0
		if y == 0 {
			return
		}
		if f.pinch += y; wheelNotch(y) {
			step = max(1, int(abs32(y)/120))
		} else if abs32(f.pinch) >= 40*f.dp {
			step = 1
		}
		if step > 0 {
			if f.pinch > 0 {
				step = -step
			}
			f.zoomTo(f.zoom+step, e.Position)
			f.pinch = 0
		}
		return
	}
	for _, a := range [...]struct {
		w *wheelScroll
		d float32
	}{{&f.wheelX, e.Scroll.X}, {&f.wheelY, e.Scroll.Y}} {
		switch {
		case a.d == 0:
		case !wheelNotch(a.d):
			a.w.frac += a.d
		case perf.smoothScroll && !gtx.Now.IsZero():
			start := gtx.Now
			if a.w.dur == 0 {
				start = start.Add(-wheelLead)
			}
			a.w.retarget(start, notchPx(a.d, f.dp), f.dp)
		default:
			a.w.frac += notchPx(a.d, f.dp)
		}
	}
}

// flowGlide moves what's moving by itself: the canvas after the wheel, or
// while something is held at its edge, and blocks on the way to their
// places.
func (u *UI) flowGlide(gtx C, f *flowForm, size image.Point) {
	for _, a := range [...]struct {
		w *wheelScroll
		v *float32
	}{{&f.wheelX, &f.pan.X}, {&f.wheelY, &f.pan.Y}} {
		if a.w.dur == 0 && a.w.frac == 0 {
			continue
		}
		a.w.advance(gtx.Now)
		*a.v += a.w.frac / f.k
		if a.w.frac = 0; a.w.done(gtx.Now) {
			*a.w = wheelScroll{}
		} else {
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	if d := &f.drag; d.moved && (d.kind == flowMoving || d.kind == flowPulling) && !gtx.Now.IsZero() {
		push := func(at float32, end int) float32 {
			near := 32 * f.dp
			if at < near {
				return max((at-near)/near, -1)
			}
			return min(max((at-float32(end)+near)/near, 0), 1)
		}
		if v := f32.Pt(push(d.at.X, size.X), push(d.at.Y, size.Y)); v != (f32.Point{}) {
			// Slowly at first: a wire is often let go near the edge.
			v.X, v.Y = v.X*abs32(v.X), v.Y*abs32(v.Y)
			dt := min(gtx.Now.Sub(f.edgeAt), 40*time.Millisecond)
			f.pan = f.pan.Add(v.Mul(480 * f.dp / f.k * float32(max(dt, 0).Seconds())))
			gtx.Execute(op.InvalidateCmd{})
		}
		f.edgeAt = gtx.Now
	}
	for id, s := range f.slides {
		if s.t.step(gtx, true, durSwitch) == 1 {
			delete(f.slides, id)
		}
	}
}

// flowOffer opens the menu of blocks at a point of the view.
func (u *UI) flowOffer(f *flowForm, pick flowPick, at f32.Point) {
	f.pick = pick
	u.ctx = ctxMenu{kind: ctxFlow, at: at.Round().Add(f.view.Min)}
}

// flowMenuKeys lets the arrows into the menu, though the mouse opened it,
// and gives the canvas the keys back when it closes with nothing picked.
func (u *UI) flowMenuKeys(gtx C, f *flowForm) {
	was := f.menu
	f.menu = u.ctx.isOpen() && u.ctx.kind == ctxFlow
	switch {
	case was && !f.menu:
		u.requestFocus(&f.input)
	case f.menu && gtx.Source.Focus().Tag == nil:
		if e, ok := keyPressed(gtx, key.Filter{Name: key.NameDownArrow}, key.Filter{Name: key.NameUpArrow}); ok {
			dir := key.FocusForward
			if e.Name == key.NameUpArrow {
				dir = key.FocusBackward
			}
			gtx.Execute(key.MoveFocusCmd{Dir: dir})
		}
	}
}

// flowPicking reports whether the menu is open for the end of a wire.
func (u *UI) flowPicking(f *flowForm) bool {
	return u.ctx.isOpen() && u.ctx.kind == ctxFlow && f.pick.from != 0
}

// flowMenuItems are the blocks to pick from. Nothing leads to a start, so
// they're only offered on their own.
func (u *UI) flowMenuItems() []menuItem {
	f := u.dialog.flow
	if f == nil {
		return nil
	}
	item := func(k flowKind) menuItem {
		sp := &flowSpecs[k]
		return menuItem{key: "flow:" + itoa(int(k)), ic: sp.ic, col: sp.group.hue(u.pal), label: sp.name, run: func() {
			f.push()
			b := f.add(k, f.pick.at)
			b.at = f.spot(b, b.at)
			if f.pick.from != 0 {
				f.connect(f.pick.from, f.pick.port, b.id)
			}
			f.choose(b.id)
			f.reveal(b)
			u.flowFill(f)
		}}
	}
	var items []menuItem
	for g := range flowGroups {
		group := flowGroup(g)
		if f.pick.from != 0 && group == flowStarts {
			continue
		}
		// The rest of a group is under its last row, so the menu fits.
		var rare []menuItem
		n := len(items)
		for i := range flowSpecs {
			switch sp := &flowSpecs[i]; {
			case sp.group != group:
			case sp.rare:
				rare = append(rare, item(flowKind(i)))
			default:
				items = append(items, item(flowKind(i)))
			}
		}
		if len(rare) > 0 {
			items = append(items, menuItem{key: "flowmore:" + itoa(g), glyph: func(C, color.NRGBA) D { return D{} }, label: flowGroups[g].more,
				arrow: true, more: func() []menuItem { return rare }})
		}
		if group != flowValues && group != flowChats && len(items) > n {
			items = append(items, menuItem{divider: true})
		}
	}
	return items
}

// Drawing.

// flowDots is the canvas's grid of dots: a picture that repeats, with the
// background in it (see wallpaper.layout).
type flowDots struct {
	cell   float32 // px from one dot to the next
	bg, fg color.NRGBA
	tile   paint.ImageOp
	n      int // dots along a side
}

func (d *flowDots) layout(gtx C, f *flowForm, size image.Point, bg, fg color.NRGBA) {
	cell := flowGrid * f.k
	if cell < 13*f.dp {
		cell *= 2 // small, they'd be a pattern of their own
	}
	if d.cell != cell || d.bg != bg || d.fg != fg {
		n := int(math.Ceil(float64(256 / cell)))
		side := int(math.Ceil(float64(float32(n) * cell)))
		z := vector.NewRasterizer(side, side)
		for i := range n * n {
			circle(z, (float32(i%n)+0.5)*cell, (float32(i/n)+0.5)*cell, 0.9*f.dp, false)
		}
		img := image.NewRGBA(image.Rect(0, 0, side, side))
		z.Draw(img, img.Bounds(), image.NewUniform(fg), image.Point{})
		flatten(img, bg)
		*d = flowDots{cell, bg, fg, paint.NewImageOp(img), n}
	}
	step := float64(float32(d.n) * cell)
	first := func(pan float32) float64 { return -math.Mod(float64(pan*f.k)+float64(cell)/2, step) - step }
	side := d.tile.Size()
	for y := first(f.pan.Y); y < float64(size.Y); y += step {
		for x := first(f.pan.X); x < float64(size.X); x += step {
			at := image.Pt(nearest(x), nearest(y))
			if at.X+side.X <= 0 || at.Y+side.Y <= 0 {
				continue
			}
			t := op.Offset(at).Push(gtx.Ops)
			c := clip.Rect{Max: side}.Push(gtx.Ops)
			d.tile.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			c.Pop()
			t.Pop()
		}
	}
}

// flowBg is the canvas's color, a shade deeper than the panels beside it.
func (u *UI) flowBg() color.NRGBA {
	if u.dark {
		return u.pal.Panel
	}
	return u.pal.Frame
}

func (f *flowForm) cursor() pointer.Cursor {
	switch f.drag.kind {
	case flowPanning, flowMoving, flowAdding:
		return pointer.CursorGrabbing
	case flowPulling:
		return pointer.CursorCrosshair
	}
	switch f.over.kind {
	case hitNothing:
		return pointer.CursorGrab
	case hitDot:
		return pointer.CursorCrosshair
	}
	return pointer.CursorPointer
}

// flowCanvas draws the canvas and reads what's done on it.
func (u *UI) flowCanvas(gtx C, f *flowForm) D {
	p := u.pal
	size := gtx.Constraints.Max
	f.dp = gtx.Metric.PxPerDp
	f.rescale()
	f.frame++
	u.flowMeasure(gtx, f)
	if f.whole && size.X > 0 && size.Y > 0 {
		f.whole = false
		f.showAll(size)
	}
	u.flowInput(gtx, f)
	u.flowGlide(gtx, f, size)

	// Its input area ends before the tools are drawn: inside it, it would
	// have their clicks too.
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &f.input)
	f.cursor().Add(gtx.Ops)
	area.Pop()
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	bg := u.flowBg()
	f.dots.layout(gtx, f, size, bg, mix(bg, p.Text, 0.16))

	zg := gtx
	zg.Metric.PxPerDp *= float32(flowZooms[f.zoom]) / 100
	zg.Metric.PxPerSp *= float32(flowZooms[f.zoom]) / 100
	view := image.Rectangle{Max: size}
	d := &f.drag
	aim := f.aim()

	// The wires, under the blocks.
	w := max(1, zg.Dp(2))
	grey := mix(bg, p.Text, 0.36)
	moves := func(id int) bool {
		return f.slides[id] != nil || d.kind == flowMoving && d.moved && d.block == id
	}
	for _, l := range f.links {
		at, c, ok := f.curve(l)
		if !ok || !c.box().Add(at).Inset(-2*w).Overlaps(view) {
			continue
		}
		col, wide := grey, w
		switch {
		case d.kind == flowPulling && d.moved && d.block == l.from && d.port == l.port:
			col = mix(bg, p.Text, 0.14) // the one pulled takes its place
		case l == f.wire || l == aim.wire || f.try.path[l]:
			col, wide = p.Green, w+max(1, zg.Dp(1))
		case f.over.kind == hitWire && f.over.link == l:
			col = mix(bg, p.Text, 0.62)
		}
		f.draw(gtx, at, c, wide, col, moves(l.from) || moves(l.to))
	}

	aimAt := aim.id // or the block the wire being pulled would lead to
	if d.kind == flowPulling && d.moved && d.at.Round().In(view) {
		if h := f.hit(d.at, 0); h.id != 0 && h.id != d.block {
			if b := f.block(h.id); b != nil && !b.starts() {
				aimAt = h.id
			}
		}
	}
	shown := func(b *flowBlock) {
		at := f.at(b)
		r := image.Rectangle{Min: f.px(at), Max: f.px(at.Add(layout.FPt(b.size())))}
		grown := r.Inset(-zg.Dp(12))
		grown.Max.X += zg.Dp(flowStub + 2*flowPlus)
		if !grown.Overlaps(view) {
			return
		}
		u.flowEnds(zg, f, b, grey, false)
		t := op.Offset(r.Min).Push(gtx.Ops)
		u.flowCard(zg, b, flowLook{on: b.id == f.sel || b.id == aimAt, lit: f.try.at == b.id, mark: f.problem(b) != "",
			lift: d.kind == flowMoving && d.moved && d.block == b.id, over: f.over.kind == hitBlock && f.over.id == b.id})
		t.Pop()
		u.flowEnds(zg, f, b, grey, true)
	}
	for _, b := range f.blocks {
		shown(b)
	}

	if d.kind == flowPulling && d.moved || u.flowPicking(f) {
		// The wire being pulled, or held for the block being picked.
		from, port, to := d.block, d.port, d.at.Round()
		if d.kind != flowPulling {
			from, port, to = f.pick.from, f.pick.port, u.ctx.at.Sub(f.view.Min)
		}
		if b := f.block(from); b != nil && port < b.ways() {
			at := f.px(f.at(b).Add(layout.FPt(b.out(port))))
			if o := f.block(aimAt); o != nil {
				to = f.px(f.at(o).Add(layout.FPt(o.in())))
			}
			f.draw(gtx, at, flowCurve{to: to.Sub(at), unit: int(100*f.k + 0.5)}, w+max(1, zg.Dp(1)), p.Green, true)
			fillCircle(gtx, at, zg.Dp(flowDot+1), p.Green)
			fillCircle(gtx, to, zg.Dp(flowDot), p.Green)
		}
	}
	if at, c, ok := f.curve(f.wire); ok {
		// The selected wire's ✕.
		m, r := at.Add(c.middle().Round()), gtx.Dp(10)
		fillCircle(gtx, m, r+max(1, gtx.Dp(1)), mix(p.Menu, p.Text, 0.2))
		col := p.Menu
		if f.over.kind == hitCut {
			col = mix(p.Menu, p.Danger, 0.22)
		}
		fillCircle(gtx, m, r, col)
		t := op.Offset(m.Sub(image.Pt(r, r))).Push(gtx.Ops)
		centerIn(gtx, 2*r, iconW(icClose, 14, p.Danger))
		t.Pop()
	}
	u.flowTools(gtx, f, size)
	if len(f.blocks) == 0 && d.kind != flowAdding {
		u.flowEmpty(gtx, f, size)
	}
	for k, wr := range f.wires {
		if wr.seen != f.frame {
			delete(f.wires, k)
		}
	}
	return D{Size: size}
}

// flowEnds draws a block's dots, over it, or under it the way from a free
// path to its +.
func (u *UI) flowEnds(gtx C, f *flowForm, b *flowBlock, grey color.NRGBA, over bool) {
	p, at := u.pal, f.at(b)
	ring, r := gtx.Dp(flowDot+2), gtx.Dp(flowDot)
	d := &f.drag
	if over && !b.starts() {
		in := f.px(at.Add(layout.FPt(b.in())))
		fillCircle(gtx, in, ring, p.Menu)
		fillCircle(gtx, in, r, grey)
	}
	for i := range b.ways() {
		o := f.px(at.Add(layout.FPt(b.out(i))))
		_, used := f.link(b.id, i)
		hot := f.over.id == b.id && f.over.port == i && (f.over.kind == hitDot || f.over.kind == hitPlus)
		if over {
			col := grey
			if hot {
				col = p.Green
			}
			fillCircle(gtx, o, ring, p.Menu)
			fillCircle(gtx, o, r, col)
			continue
		}
		pulled := d.kind == flowPulling && d.moved && d.block == b.id && d.port == i ||
			u.flowPicking(f) && f.pick.from == b.id && f.pick.port == i
		if used || pulled {
			continue
		}
		w, pr := max(1, gtx.Dp(2)), gtx.Dp(flowPlus)
		c := o.Add(image.Pt(gtx.Dp(flowStub)+pr, 0))
		fillRect(gtx, image.Rect(o.X, o.Y-w/2, c.X-pr, o.Y-w/2+w), grey)
		bg, fg := p.Menu, p.TextSecondary
		if hot {
			bg, fg = p.Green, p.OnGreen
		}
		fillCircle(gtx, c, pr+max(1, gtx.Dp(1)), grey)
		fillCircle(gtx, c, pr, bg)
		t := op.Offset(c.Sub(image.Pt(pr, pr))).Push(gtx.Ops)
		centerIn(gtx, 2*pr, iconW(icAdd, 15, fg))
		t.Pop()
	}
}

// flowGhost is the block being dragged from the list, at the pointer.
func (u *UI) flowGhost(gtx C, f *flowForm) {
	d := &f.drag
	if d.kind != flowAdding || !d.moved {
		return
	}
	k := float32(flowZooms[f.zoom]) / 100
	gtx.Metric.PxPerDp *= k
	gtx.Metric.PxPerSp *= k
	b := newFlowBlock(d.add)
	defer op.Offset(d.at.Sub(flowGrab.Mul(f.k)).Round().Add(f.view.Min)).Push(gtx.Ops).Pop()
	u.flowCard(gtx, b, flowLook{lift: true, on: f.aim() != flowAim{}})
}

// flowTools are the buttons at the bottom of the canvas.
func (u *UI) flowTools(gtx C, f *flowForm, size image.Point) {
	p := u.pal
	mid := f32.Pt(float32(size.X)/2, float32(size.Y)/2)
	for _, t := range [...]struct {
		key string
		do  func()
	}{
		{"zoom-", func() { f.zoomTo(f.zoom-1, mid) }},
		{"zoom+", func() { f.zoomTo(f.zoom+1, mid) }},
		{"zoom0", func() { f.zoomTo(flowNormal, mid) }},
		{"fit", func() { f.whole = true }},
		{"tidy", func() { f.tidy(); f.whole = true }},
		{"undo", func() { f.back(false) }},
		{"redo", func() { f.back(true) }},
	} {
		if u.btn("flow:" + t.key).Clicked(gtx) {
			t.do()
			gtx.Execute(op.InvalidateCmd{}) // the canvas was drawn already
			if !gtx.Source.Focus().Keyboard {
				u.requestFocus(&f.input) // Delete goes on working
			}
		}
	}
	gtx.Constraints.Min = image.Point{}
	h := gtx.Dp(32)
	tool := func(key string, w int, off bool, draw func(gtx C, col color.NRGBA) D) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			c, col := u.btn(key), p.Text
			if off {
				gtx, col = gtx.Disabled(), p.EmptyIcon
			}
			return clickable(gtx, c, func(gtx C) D {
				in := record(gtx, func(gtx C) D { return draw(gtx, col) })
				sz := image.Pt(max(in.size.X, w), h)
				if v := u.hover(gtx, c); v > 0 && !off {
					fillRRect(gtx, image.Rectangle{Max: sz}, gtx.Dp(8), faded(p.MenuHover, v))
				}
				in.at(gtx, (sz.X-in.size.X)/2, (h-in.size.Y)/2)
				return D{Size: sz}
			})
		})
	}
	word := func(s string) func(gtx C, col color.NRGBA) D {
		return func(gtx C, col color.NRGBA) D {
			return layout.Inset{Left: 10, Right: 10}.Layout(gtx, u.label(13, s, col, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		}
	}
	pic := func(ic *icon.Icon, flip bool) func(gtx C, col color.NRGBA) D {
		return func(gtx C, col color.NRGBA) D {
			if s := gtx.Dp(19); flip {
				defer op.Affine(f32.Affine2D{}.Scale(f32.Pt(float32(s)/2, 0), f32.Pt(-1, 1))).Push(gtx.Ops).Pop()
			}
			return drawIcon(gtx, ic, 19, col)
		}
	}
	minus := func(gtx C, col color.NRGBA) D {
		sz := image.Pt(gtx.Dp(12), max(1, gtx.Dp(2)))
		fillRect(gtx, image.Rectangle{Max: sz}, col)
		return D{Size: sz}
	}
	line := layout.Rigid(func(gtx C) D {
		w := max(1, gtx.Dp(1))
		return layout.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx C) D {
			fillRect(gtx, image.Rect(0, gtx.Dp(6), w, h-gtx.Dp(6)), p.Divider)
			return D{Size: image.Pt(w, h)}
		})
	})
	bar := record(gtx, func(gtx C) D {
		return layout.UniformInset(6).Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				tool("flow:zoom-", h, f.zoom == 0, minus),
				tool("flow:zoom0", gtx.Dp(54), false, word(itoa(flowZooms[f.zoom])+"%")),
				tool("flow:zoom+", h, f.zoom == len(flowZooms)-1, pic(icAdd, false)),
				line,
				tool("flow:fit", h, len(f.blocks) == 0, word("Fit")),
				tool("flow:tidy", h, len(f.blocks) == 0, word("Tidy up")),
				line,
				tool("flow:undo", h, len(f.undo) == 0, pic(icon.Undo, false)),
				tool("flow:redo", h, len(f.redo) == 0, pic(icon.Undo, true)),
			)
		})
	})
	defer op.Offset(image.Pt((size.X-bar.size.X)/2, size.Y-bar.size.Y-gtx.Dp(16))).Push(gtx.Ops).Pop()
	r := image.Rectangle{Max: bar.size}
	fillRRect(gtx, r.Add(image.Pt(0, gtx.Dp(2))).Inset(-gtx.Dp(2)), gtx.Dp(14), faded(p.Shadow, 0.5))
	borderRRect(gtx, r, gtx.Dp(12), p.Menu, mix(p.Menu, p.Text, 0.14))
	// Between its buttons, clicks stay on it.
	bg := gtx
	bg.Constraints = layout.Exact(bar.size)
	noFocus(u.btn("flow:tools")).Layout(bg, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	bar.at(gtx, 0, 0)
}

// flowEmpty is what an empty canvas says.
func (u *UI) flowEmpty(gtx C, f *flowForm, size image.Point) {
	p := u.pal
	if u.btn("flow:example").Clicked(gtx) {
		f.push()
		f.example()
		f.whole = true
		gtx.Execute(op.InvalidateCmd{})
	}
	gtx.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(320), size.X-gtx.Dp(24)), size.Y)}
	m := record(gtx, func(gtx C) D {
		mid := func(l labelStyle) layout.Widget {
			return func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				l.Alignment = text.Middle
				return l.Layout(gtx)
			}
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(mid(u.label(18, "Drag a block here", p.Text, labelOpts{weight: font.Medium, maxLines: 1}))),
			layout.Rigid(layout.Spacer{Height: 6}.Layout),
			layout.Rigid(mid(u.label(13.5, "Begin with one from START, such as Message. Then pull a wire from its dot to what comes next.", p.TextSecondary, labelOpts{maxLines: 4}))),
			layout.Rigid(layout.Spacer{Height: 18}.Layout),
			layout.Rigid(func(gtx C) D {
				return u.dialogButton(gtx, "flow:example", dialogButton{label: "Use the example"})
			}))
	})
	m.at(gtx, (size.X-m.size.X)/2, max(0, (size.Y-m.size.Y)/2-gtx.Dp(30)))
}
