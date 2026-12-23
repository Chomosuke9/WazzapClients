package ui

import (
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// flowTest drives the flow editor with a mouse and a keyboard. Its window
// is content from (0, 0) below the title bar, whose height top is.
type flowTest struct {
	*slashTest
	f    *flowForm
	size image.Point
	px   float32
	at   time.Duration // the pointer's clock
}

func newFlowTest(t *testing.T) *flowTest {
	t.Helper()
	ft := &flowTest{slashTest: newSlashTest(t, "rina"), size: image.Pt(1280, 800), px: 1}
	ft.u.ShowPage("bots")
	ft.frame()
	settingRowByKey(t, ft.u, "bot:new:flow").run()
	if ft.u.dialog.kind != dialogFlow {
		t.Fatal("New flow didn't open the editor")
	}
	ft.f = ft.u.dialog.flow
	ft.rest()
	return ft
}

func (ft *flowTest) frame() {
	ft.ops.Reset()
	ft.u.Layout(layout.Context{Ops: &ft.ops, Now: ft.now, Source: ft.r.Source(),
		Metric: unit.Metric{PxPerDp: ft.px, PxPerSp: ft.px}, Constraints: layout.Exact(ft.size)})
	ft.r.Frame(&ft.ops)
	ft.now = ft.now.Add(10 * time.Millisecond)
}

// rest draws until every glide has ended.
func (ft *flowTest) rest() {
	for range 45 {
		ft.frame()
	}
}

// top is where the content starts in the window, below the title bar.
func (ft *flowTest) top() image.Point {
	return ft.size.Sub(image.Pt(ft.size.X, ft.f.view.Max.Y))
}

// win is a point of the canvas's view in the window.
func (ft *flowTest) win(p image.Point) f32.Point {
	return layout.FPt(p.Add(ft.f.view.Min).Add(ft.top()))
}

func (ft *flowTest) mouse(kind pointer.Kind, b pointer.Buttons, p f32.Point) {
	ft.at += 20 * time.Millisecond
	ft.r.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Buttons: b, Position: p, Time: ft.at})
	ft.frame()
}

func (ft *flowTest) click(p f32.Point) {
	ft.at += time.Second // no double click
	ft.mouse(pointer.Move, 0, p)
	ft.mouse(pointer.Press, pointer.ButtonPrimary, p)
	ft.mouse(pointer.Release, 0, p)
	ft.frame()
	ft.frame()
}

// drag presses at from, moves there in steps and lets go at to.
func (ft *flowTest) drag(from, to f32.Point) {
	ft.hold(from, to)
	ft.mouse(pointer.Release, 0, to)
	ft.frame()
	ft.frame()
}

func (ft *flowTest) hold(from, to f32.Point) {
	ft.at += time.Second
	ft.mouse(pointer.Move, 0, from)
	ft.mouse(pointer.Press, pointer.ButtonPrimary, from)
	for i := 1; i <= 5; i++ {
		ft.mouse(pointer.Move, pointer.ButtonPrimary, from.Add(to.Sub(from).Mul(float32(i)/5)))
	}
}

func (ft *flowTest) key(name key.Name, mods key.Modifiers) {
	ft.r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
	ft.frame()
	ft.r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Release})
	ft.frame()
	ft.frame()
}

// enter presses Enter on what has the focus.
func (ft *flowTest) enter() {
	ft.r.Queue(key.Event{Name: key.NameReturn, State: key.Press}, key.Event{Name: key.NameReturn, State: key.Release})
	ft.frame()
	ft.frame()
}

// named is on the button that says something, where the mouse clicks it: a
// label's area begins at its text, but goes on past it.
func (ft *flowTest) named(label string) f32.Point {
	ft.t.Helper()
	for _, n := range slices.Backward(ft.r.AppendSemantics(nil)) {
		if n.Desc.Label == label {
			return layout.FPt(n.Desc.Bounds.Min.Add(image.Pt(5, 7)))
		}
	}
	ft.t.Fatalf("nothing says %q", label)
	return f32.Point{}
}

// btn clicks a button by its key.
func (ft *flowTest) btn(key string) {
	ft.t.Helper()
	if !ft.has(key) {
		ft.t.Fatalf("no button %q", key)
	}
	ft.u.btn(key).Click()
	ft.frame()
	ft.frame()
	ft.frame()
}

// has reports whether the last frame had a button.
func (ft *flowTest) has(key string) bool {
	c, ok := ft.u.clicks.m[key]
	return ok && ft.u.clicks.frame-c.seen <= 1
}

// body, dot and plus are places of a block in the window: its title, the
// i-th path's dot and that path's +.
func (ft *flowTest) body(b *flowBlock) f32.Point {
	return ft.win(ft.f.px(layout.FPt(b.at.Add(image.Pt(120, 14)))))
}

func (ft *flowTest) dot(b *flowBlock, i int) f32.Point {
	return ft.win(ft.f.px(layout.FPt(b.at.Add(b.out(i)))))
}

func (ft *flowTest) plus(b *flowBlock, i int) f32.Point {
	return ft.dot(b, i).Add(f32.Pt(float32(int((flowStub+flowPlus)*ft.f.k)), 0))
}

// row is a block's row in the list, in the window.
func (ft *flowTest) row(k flowKind) f32.Point {
	y, group, n := 54+12, flowGroup(255), 0 // the search box, then the rows
	for i := range flowSpecs {
		if g := flowSpecs[i].group; g != group {
			group = g
			y += 31
			n++
		}
		if flowKind(i) == k {
			break
		}
		y += flowListH
		n++
	}
	if ft.f.search.Text() == "" { // scrolled to it, when it's further down
		ft.f.list.Position = layout.Position{}
		if y > 640 {
			ft.f.list.Position.First, ft.f.list.Position.BeforeEnd = n-8, true
		}
		ft.frame()
		if y > 640 {
			for _, r := range slices.Backward(ft.r.AppendSemantics(nil)) {
				if r.Desc.Label == flowSpecs[k].name && r.Desc.Bounds.Min.X < 100 {
					return layout.FPt(r.Desc.Bounds.Min.Add(image.Pt(5, 7)))
				}
			}
			ft.t.Fatalf("no row for %s", flowSpecs[k].name)
		}
	}
	return layout.FPt(ft.top().Add(image.Pt(100, flowHeadH+1+y)))
}

func (ft *flowTest) kinds() []flowKind {
	var out []flowKind
	for _, b := range ft.f.blocks {
		out = append(out, b.kind)
	}
	slices.Sort(out)
	return out
}

func (ft *flowTest) one(k flowKind) *flowBlock {
	ft.t.Helper()
	for _, b := range ft.f.blocks {
		if b.kind == k {
			return b
		}
	}
	ft.t.Fatalf("no %s block", flowSpecs[k].name)
	return nil
}

// check fails when the flow broke one of its rules.
func (ft *flowTest) check() {
	ft.t.Helper()
	seen := map[[2]int]bool{}
	for _, l := range ft.f.links {
		a, b := ft.f.block(l.from), ft.f.block(l.to)
		switch {
		case a == nil || b == nil:
			ft.t.Fatalf("wire %+v joins a block that's gone", l)
		case b.starts() || a == b:
			ft.t.Fatalf("wire %+v leads to a start or to itself", l)
		case l.port >= a.ways():
			ft.t.Fatalf("wire %+v leaves from a path %s doesn't have", l, flowSpecs[a.kind].name)
		case seen[[2]int{l.from, l.port}]:
			ft.t.Fatalf("two wires leave from one path: %+v", ft.f.links)
		}
		seen[[2]int{l.from, l.port}] = true
	}
}

func (ft *flowTest) wired(a *flowBlock, port int, b *flowBlock) bool {
	l, ok := ft.f.link(a.id, port)
	return ok && l.to == b.id
}

func TestFlowDragFromList(t *testing.T) {
	ft := newFlowTest(t)
	n := len(ft.f.blocks)
	// Let go over the list, nothing's added.
	ft.drag(ft.row(flowWait), ft.row(flowWait).Add(f32.Pt(0, 60)))
	if len(ft.f.blocks) != n || len(ft.f.undo) != 0 {
		t.Fatalf("a drag inside the list added a block: %v", ft.kinds())
	}
	// Onto an empty place: a block there, on the grid, with no wire.
	to := image.Pt(300, 80)
	ft.hold(ft.row(flowReact), ft.win(to))
	if d := ft.f.drag; d.kind != flowAdding || !d.moved || d.at != layout.FPt(to) {
		t.Fatalf("drag %+v, want React at %v", d, to)
	}
	ft.mouse(pointer.Release, 0, ft.win(to))
	ft.rest()
	b := ft.one(flowReact)
	if len(ft.f.blocks) != n+1 || !ft.f.loose(b) || ft.f.sel != b.id {
		t.Fatalf("%d blocks, loose %v, selected %d", len(ft.f.blocks), ft.f.loose(b), ft.f.sel)
	}
	if b.at.X%flowGrid != 0 || b.at.Y%flowGrid != 0 {
		t.Errorf("block at %v, off the grid", b.at)
	}
	got := ft.f.px(layout.FPt(b.at).Add(flowGrab))
	if d := got.Sub(to); abs(d.X) > flowGrid/2+1 || abs(d.Y) > flowGrid/2+1 {
		t.Errorf("held at %v, came to rest with that point at %v", to, got)
	}
	ft.check()
}

func TestFlowClickInList(t *testing.T) {
	ft := newFlowTest(t)
	// After Send message, which leads nowhere yet: connected to it.
	msg := ft.one(flowSend)
	ft.click(ft.body(msg))
	if ft.f.sel != msg.id {
		t.Fatalf("clicked Send message, %d is selected", ft.f.sel)
	}
	ft.click(ft.row(flowReact))
	ft.rest()
	b := ft.one(flowReact)
	if !ft.wired(msg, 0, b) || b.at.Y != msg.at.Y || b.at.X != msg.at.X+flowW+flowGap {
		t.Fatalf("React isn't after Send message: %+v at %v, links %+v", msg.at, b.at, ft.f.links)
	}
	// One more goes after the new one, and what needs filling in gets the
	// caret.
	ft.click(ft.row(flowWeb))
	ft.rest()
	web := ft.one(flowWeb)
	if !ft.wired(b, 0, web) {
		t.Fatalf("links %+v, want Get from the web after React", ft.f.links)
	}
	ft.r.Queue(key.EditEvent{Text: "https://example.com/a"})
	ft.frame()
	ft.frame()
	if web.text != "https://example.com/a" {
		t.Errorf("typed an address, the block has %q", web.text)
	}
	// It's in view.
	if r := (image.Rectangle{Min: ft.f.px(layout.FPt(web.at)), Max: ft.f.px(layout.FPt(web.at.Add(web.size())))}); !r.In(image.Rectangle{Max: ft.f.view.Size()}) {
		t.Errorf("the new block is at %v, outside %v", r, ft.f.view.Size())
	}
	// A block with one way on, which leads somewhere: in between.
	menu := ft.one(flowMessage)
	order := ft.one(flowButtons)
	ft.f.choose(menu.id)
	ft.click(ft.row(flowWait))
	ft.rest()
	wait := ft.one(flowWait)
	if !ft.wired(menu, 0, wait) || !ft.wired(wait, 0, order) {
		t.Fatalf("links %+v, want Wait between Message and Send buttons", ft.f.links)
	}
	if order.at.X < wait.at.X+flowW+flowGap {
		t.Errorf("Send buttons at %v is in the way of Wait at %v", order.at, wait.at)
	}
	ft.check()
}

func TestFlowPullWire(t *testing.T) {
	ft := newFlowTest(t)
	ask, price := ft.one(flowAsk), ft.one(flowSend)
	// To another block, anywhere on it.
	ft.drag(ft.dot(ask, 0), ft.body(price).Add(f32.Pt(0, 30)))
	if !ft.wired(ask, 0, price) {
		t.Fatalf("links %+v, want Answered to Send message", ft.f.links)
	}
	// The same path to another: it moves.
	order := ft.one(flowButtons)
	ft.drag(ft.dot(ask, 0), ft.body(order))
	if !ft.wired(ask, 0, order) || len(ft.f.links) != 4 {
		t.Fatalf("links %+v, want Answered back to Send buttons", ft.f.links)
	}
	// Not to a start, nor to itself.
	was := slices.Clone(ft.f.links)
	ft.drag(ft.dot(ask, 1), ft.body(ft.one(flowMessage)))
	ft.drag(ft.dot(ask, 1), ft.body(ask))
	if !slices.Equal(was, ft.f.links) {
		t.Fatalf("links %+v, want %+v", ft.f.links, was)
	}
	// Nor beside the canvas, over the list or the form.
	for _, to := range []f32.Point{ft.row(flowReact), {X: float32(ft.f.view.Max.X + 60), Y: 300}} {
		ft.drag(ft.dot(ask, 1), to)
		if ft.u.ctx.isOpen() || !slices.Equal(was, ft.f.links) {
			t.Fatalf("let go at %v: menu %v, links %+v", to, ft.u.ctx.isOpen(), ft.f.links)
		}
		ft.rest()
	}
	// To nothing: a menu of blocks, and the one picked is connected.
	undo := len(ft.f.undo)
	to := image.Pt(600, 90)
	place := ft.f.place(layout.FPt(to))
	ft.drag(ft.dot(ask, 1), ft.win(to))
	if ft.u.ctx.kind != ctxFlow || !ft.u.ctx.isOpen() || len(ft.f.undo) != undo {
		t.Fatalf("no menu of blocks: %+v", ft.u.ctx)
	}
	for _, it := range ft.u.flowMenuItems() {
		if it.label == "Message" {
			t.Error("the menu offers a start after a block")
		}
	}
	ft.rest()
	ft.btn("menu:flow:" + itoa(int(flowReact)))
	ft.rest()
	b := ft.one(flowReact)
	if !ft.wired(ask, 1, b) || ft.u.ctx.isOpen() {
		t.Fatalf("links %+v, want No answer to React", ft.f.links)
	}
	if d := layout.FPt(b.at.Add(b.in())).Sub(place); abs32(d.X) > flowGrid || abs32(d.Y) > flowGrid {
		t.Errorf("React's dot is %v from where the wire was let go", d)
	}
	// All of it shows, its + too.
	if p := ft.plus(b, 0); p.X > float32(ft.f.view.Max.X-flowPlus) {
		t.Errorf("React's + is at %v, the canvas ends at %d", p, ft.f.view.Max.X)
	}
	ft.check()
	// Esc in the menu leaves everything as it was.
	was = slices.Clone(ft.f.links)
	ft.click(ft.plus(b, 0))
	if !ft.u.ctx.isOpen() {
		t.Fatal("no menu after a click on +")
	}
	ft.key(key.NameEscape, 0)
	ft.rest()
	if ft.u.ctx.isOpen() || !slices.Equal(was, ft.f.links) || ft.u.dialog.kind != dialogFlow {
		t.Fatalf("Esc in the menu: open %v, links %+v, dialog %v", ft.u.ctx.isOpen(), ft.f.links, ft.u.dialog.kind)
	}
	if ft.focus().Tag != event.Tag(&ft.f.input) {
		t.Errorf("after Esc in the menu %T has the keys", ft.focus().Tag)
	}
	// The arrows go into it, and Enter picks.
	ft.click(ft.plus(b, 0))
	ft.rest()
	ft.key(key.NameDownArrow, 0) // Send message
	ft.key(key.NameDownArrow, 0) // Send buttons
	ft.enter()
	ft.rest()
	if n := ft.f.block(ft.f.sel); n == nil || n.kind != flowButtons || !ft.wired(b, 0, n) || ft.u.ctx.isOpen() {
		t.Fatalf("two arrows and Enter: %+v, links %+v", n, ft.f.links)
	}
	if ft.focus().Tag != event.Tag(&ft.f.fields.text) {
		t.Errorf("after picking %T has the keys, want the new block's text", ft.focus().Tag)
	}
	ft.key("Z", key.ModCtrl)
	ft.rest()
	if b = ft.one(flowReact); len(ft.f.links) != len(was) {
		t.Fatalf("links %+v after undoing, want %+v", ft.f.links, was)
	}
	// And the + connects what's picked, beside the block.
	ft.click(ft.plus(b, 0))
	ft.rest()
	ft.btn("menu:flow:" + itoa(int(flowWait)))
	ft.rest()
	if w := ft.one(flowWait); !ft.wired(b, 0, w) || w.at.Y != b.at.Y {
		t.Fatalf("Wait at %v after React at %v, links %+v", w.at, b.at, ft.f.links)
	}
	ft.check()
}

func TestFlowInsertOnWire(t *testing.T) {
	ft := newFlowTest(t)
	menu, order, ask := ft.one(flowMessage), ft.one(flowButtons), ft.one(flowAsk)
	l, _ := ft.f.link(menu.id, 0)
	at, c, _ := ft.f.curve(l)
	mid := ft.win(at.Add(c.middle().Round()))
	ft.hold(ft.row(flowWait), mid)
	if a := ft.f.aim(); a != (flowAim{wire: l}) {
		t.Fatalf("over the wire, aims at %+v", a)
	}
	ft.mouse(pointer.Release, 0, mid)
	ft.rest()
	wait := ft.one(flowWait)
	if !ft.wired(menu, 0, wait) || !ft.wired(wait, 0, order) || len(ft.f.links) != 4 {
		t.Fatalf("links %+v, want Message, Wait, Send buttons", ft.f.links)
	}
	// What follows made room, and stayed together.
	if wait.at.X < menu.at.X+flowW+flowGap || order.at.X < wait.at.X+flowW+flowGap || ask.at.X-order.at.X != flowW+flowGap {
		t.Errorf("Message %v, Wait %v, Send buttons %v, Ask and wait %v", menu.at, wait.at, order.at, ask.at)
	}
	if wait.at.Y != menu.at.Y {
		t.Errorf("Wait at %v isn't level with Message at %v", wait.at, menu.at)
	}
	// It's one step to undo.
	ft.key("Z", key.ModCtrl)
	if len(ft.f.blocks) != 4 || !ft.wired(ft.one(flowMessage), 0, ft.one(flowButtons)) || ft.one(flowButtons).at != image.Pt(260, 0) {
		t.Fatalf("after undo: %v, %+v", ft.kinds(), ft.f.links)
	}
	ft.check()

	// A block without wires goes in too when it's moved onto one. A start
	// doesn't.
	ft.btn("flow:fit")
	ft.rest()
	ft.drag(ft.row(flowReact), ft.win(image.Pt(300, 60)))
	ft.drag(ft.row(flowJoins), ft.win(image.Pt(80, 60)))
	ft.rest()
	react, joins := ft.one(flowReact), ft.one(flowJoins)
	order, price := ft.one(flowButtons), ft.one(flowSend)
	l, _ = ft.f.link(order.id, 1)
	at, c, _ = ft.f.curve(l)
	mid = ft.win(at.Add(c.middle().Round()))
	ft.drag(ft.body(joins), mid)
	ft.rest()
	if !ft.f.loose(joins) || !ft.wired(order, 1, price) {
		t.Fatalf("a start went into a wire: %+v", ft.f.links)
	}
	ft.key("Z", key.ModCtrl)
	react = ft.one(flowReact)
	ft.drag(ft.body(react), mid)
	ft.rest()
	order, price = ft.one(flowButtons), ft.one(flowSend)
	if !ft.wired(order, 1, react) || !ft.wired(react, 0, price) {
		t.Fatalf("links %+v, want React in the Price list wire", ft.f.links)
	}
	ft.check()
}

// TestFlowDropOnBlock drops blocks on others: they go after those.
func TestFlowDropOnBlock(t *testing.T) {
	ft := newFlowTest(t)
	menu, order, ask, price := ft.one(flowMessage), ft.one(flowButtons), ft.one(flowAsk), ft.one(flowSend)
	// On a block: on its first path that leads nowhere.
	ft.hold(ft.row(flowReact), ft.body(ask))
	if a := ft.f.aim(); a != (flowAim{id: ask.id, port: -1}) {
		t.Fatalf("over Ask and wait, aims at %+v", a)
	}
	ft.mouse(pointer.Release, 0, ft.body(ask))
	ft.rest()
	react := ft.one(flowReact)
	if !ft.wired(ask, 0, react) || react.at.X != ask.at.X+flowW+flowGap {
		t.Fatalf("React at %v, links %+v", react.at, ft.f.links)
	}
	// On a path's +: on that one.
	ft.key("Z", key.ModCtrl)
	ask = ft.one(flowAsk)
	ft.drag(ft.row(flowReact), ft.plus(ask, 1))
	ft.rest()
	react = ft.one(flowReact)
	if !ft.wired(ask, 1, react) {
		t.Fatalf("links %+v, want No answer to React", ft.f.links)
	}
	// On one whose only path leads on: in between.
	menu, order = ft.one(flowMessage), ft.one(flowButtons)
	ft.btn("flow:fit")
	ft.rest()
	ft.drag(ft.row(flowWait), ft.body(menu))
	ft.rest()
	wait := ft.one(flowWait)
	if !ft.wired(menu, 0, wait) || !ft.wired(wait, 0, order) {
		t.Fatalf("links %+v, want Wait after Message", ft.f.links)
	}
	// One without wires that's already there goes the same way, and one
	// that has some is only moved.
	price = ft.one(flowSend)
	code := ft.f.add(flowCode, image.Pt(0, 300))
	ft.btn("flow:fit")
	ft.rest()
	ft.drag(ft.body(code), ft.body(price))
	ft.rest()
	if !ft.wired(price, 0, code) {
		t.Fatalf("links %+v, want Run JavaScript after Send message", ft.f.links)
	}
	was := slices.Clone(ft.f.links)
	ft.btn("flow:fit")
	ft.rest()
	ft.drag(ft.body(code), ft.body(wait))
	ft.rest()
	if !slices.Equal(was, ft.f.links) {
		t.Fatalf("moving a block changed the wires to %+v", ft.f.links)
	}
	ft.check()
}

func TestFlowMoveBlock(t *testing.T) {
	ft := newFlowTest(t)
	menu := ft.one(flowMessage)
	was := menu.at
	// A click with a shaky hand doesn't move it.
	ft.drag(ft.body(menu), ft.body(menu).Add(f32.Pt(1, 1)))
	if menu.at != was || len(ft.f.undo) != 0 {
		t.Fatalf("a click moved it to %v", menu.at)
	}
	from := ft.body(menu)
	ft.hold(from, from.Add(f32.Pt(20, 100)))
	if got := ft.f.px(ft.f.at(menu)); got != ft.f.px(layout.FPt(was)).Add(image.Pt(20, 100)) {
		t.Errorf("while dragged by (20, 100) it's at %v", got)
	}
	ft.mouse(pointer.Release, 0, from.Add(f32.Pt(20, 100)))
	ft.rest()
	if menu.at.X%flowGrid != 0 || menu.at.Y%flowGrid != 0 || menu.at == was || len(ft.f.slides) != 0 {
		t.Fatalf("it came to rest at %v", menu.at)
	}
	// Nearly level with what it leads to: exactly level.
	at := ft.f.settle(menu, f32.Pt(3, 8))
	if at.Y != ft.one(flowButtons).at.Y {
		t.Errorf("settles at %v, want it level with Send buttons", at)
	}
	// Esc while it's dragged puts it back.
	was = menu.at
	ft.hold(ft.body(menu), ft.body(menu).Add(f32.Pt(0, -90)))
	ft.key(key.NameEscape, 0)
	ft.mouse(pointer.Release, 0, ft.body(menu))
	ft.rest()
	if menu.at != was || ft.u.dialog.kind != dialogFlow {
		t.Fatalf("Esc left it at %v, want %v", menu.at, was)
	}
	// The arrows move the selected one: one step to undo, however many.
	ft.click(ft.body(menu))
	n := len(ft.f.undo)
	for range 3 {
		ft.key(key.NameDownArrow, 0)
		ft.key(key.NameRightArrow, 0)
	}
	if menu.at != was.Add(image.Pt(3*flowGrid, 3*flowGrid)) || len(ft.f.undo) != n+1 {
		t.Errorf("after the arrows it's at %v, was at %v, with %d steps to undo", menu.at, was, len(ft.f.undo)-n)
	}
	ft.key("Z", key.ModCtrl)
	if at := ft.one(flowMessage).at; at != was {
		t.Errorf("Ctrl+Z after the arrows left it at %v, want %v", at, was)
	}
}

func TestFlowDelete(t *testing.T) {
	ft := newFlowTest(t)
	menu, order, ask, price := ft.one(flowMessage), ft.one(flowButtons), ft.one(flowAsk), ft.one(flowSend)
	// A wire: click it, press Delete.
	l, _ := ft.f.link(order.id, 0)
	at, c, _ := ft.f.curve(l)
	onWire := ft.win(at.Add(c.middle().Round()))
	ft.click(onWire)
	if ft.f.wire != l || ft.f.sel != 0 {
		t.Fatalf("clicked a wire: selected %+v, block %d", ft.f.wire, ft.f.sel)
	}
	ft.key(key.NameDeleteForward, 0)
	if _, ok := ft.f.link(order.id, 0); ok || len(ft.f.links) != 2 {
		t.Fatalf("links %+v after Delete", ft.f.links)
	}
	ft.key("Z", key.ModCtrl)
	if !ft.wired(ft.one(flowButtons), 0, ft.one(flowAsk)) {
		t.Fatal("undo didn't bring the wire back")
	}
	// Or its ✕.
	ft.click(onWire)
	ft.click(onWire)
	if _, ok := ft.f.link(order.id, 0); ok {
		t.Fatal("the wire's ✕ left it there")
	}
	ft.key("Z", key.ModCtrl)

	// A block in the middle of others: they stay connected.
	ft.f.choose(menu.id)
	ft.click(ft.row(flowWait))
	ft.rest()
	wait := ft.one(flowWait)
	ft.click(ft.body(wait))
	ft.key(key.NameDeleteBackward, 0)
	if slices.Contains(ft.kinds(), flowWait) || !ft.wired(ft.one(flowMessage), 0, ft.one(flowButtons)) {
		t.Fatalf("%v, links %+v", ft.kinds(), ft.f.links)
	}
	// One that forks takes its wires with it.
	ft.click(ft.body(ft.one(flowButtons)))
	ft.key(key.NameDeleteForward, 0)
	if len(ft.f.links) != 0 || len(ft.f.blocks) != 3 {
		t.Fatalf("%v, links %+v", ft.kinds(), ft.f.links)
	}
	ft.key("Z", key.ModCtrl)
	if len(ft.f.links) != 3 || len(ft.f.blocks) != 4 {
		t.Fatalf("after undo: %v, links %+v", ft.kinds(), ft.f.links)
	}
	// Delete in a text field is the field's.
	order = ft.one(flowButtons)
	ft.click(ft.body(order))
	ft.key(key.NameReturn, 0) // to its first field
	ft.key(key.NameDeleteBackward, 0)
	if len(ft.f.blocks) != 4 || order.text != "Want to order" {
		t.Fatalf("%d blocks, text %q", len(ft.f.blocks), order.text)
	}
	_, _ = ask, price
	ft.check()
}

// TestFlowDeleteMidDrag deletes a block while it, or a wire from it, is
// being dragged.
func TestFlowDeleteMidDrag(t *testing.T) {
	for _, pull := range []bool{false, true} {
		ft := newFlowTest(t)
		ask := ft.one(flowAsk)
		ft.click(ft.body(ask))
		from := ft.body(ask)
		if pull {
			from = ft.dot(ask, 0)
		}
		to := ft.win(image.Pt(400, 60))
		ft.hold(from, to)
		ft.key(key.NameDeleteForward, 0)
		if ft.f.block(ask.id) != nil || ft.f.drag.kind != flowStill {
			t.Fatalf("pulling %v: after Delete the drag is %+v", pull, ft.f.drag)
		}
		ft.mouse(pointer.Release, 0, to)
		ft.rest()
		if ft.u.ctx.isOpen() || len(ft.f.blocks) != 3 {
			t.Errorf("pulling %v: menu %v, %d blocks", pull, ft.u.ctx.isOpen(), len(ft.f.blocks))
		}
		ft.check()
	}
}

func TestFlowUndo(t *testing.T) {
	ft := newFlowTest(t)
	order := ft.one(flowButtons)
	ft.click(ft.body(order))
	ft.key(key.NameReturn, 0)
	typed := func(s string) {
		for _, r := range s {
			ft.r.Queue(key.EditEvent{Range: key.Range{Start: 1000, End: 1000}, Text: string(r)})
			ft.frame()
		}
		ft.frame()
	}
	typed(" Now?")
	if order.text != "Want to order? Now?" {
		t.Fatalf("text %q", order.text)
	}
	if got := ft.f.block(order.id).about(ft.u); got != order.text {
		t.Errorf("the canvas says %q", got)
	}
	// What was typed in one go is one step; after a pause it's another.
	ft.now = ft.now.Add(2 * time.Second)
	typed(" Yes?")
	if len(ft.f.undo) != 2 {
		t.Fatalf("%d steps to undo, want 2", len(ft.f.undo))
	}
	text := func() string { return ft.f.block(order.id).text }
	ft.key("Z", key.ModCtrl)
	if text() != "Want to order? Now?" || ft.f.fields.text.Text() != text() {
		t.Fatalf("after one undo: %q, the field has %q", text(), ft.f.fields.text.Text())
	}
	ft.key("Z", key.ModCtrl)
	if text() != "Want to order?" {
		t.Fatalf("after two: %q", text())
	}
	ft.key("Z", key.ModCtrl|key.ModShift)
	ft.key("Y", key.ModCtrl)
	if text() != "Want to order? Now? Yes?" || len(ft.f.redo) != 0 {
		t.Fatalf("after redoing both: %q", text())
	}
	ft.key("Z", key.ModCtrl)
	// Something new: there's nothing to redo anymore.
	ft.btn("flow:line+")
	if len(ft.f.redo) != 0 || len(ft.f.block(order.id).lines) != 3 {
		t.Fatalf("%d to redo, buttons %q", len(ft.f.redo), ft.f.block(order.id).lines)
	}
	// The flow's name isn't a step: the keys are its field's there.
	n := len(ft.f.undo)
	ft.u.requestFocus(&ft.f.name)
	ft.frame()
	ft.frame()
	ft.key("Z", key.ModCtrl)
	if len(ft.f.undo) != n {
		t.Error("Ctrl+Z in the name undid a step of the flow")
	}
	// As far back as it goes.
	ft.btn("flow:zoom0")
	for range maxFlowUndo + 20 {
		ft.f.push()
	}
	if len(ft.f.undo) != maxFlowUndo {
		t.Errorf("%d steps kept", len(ft.f.undo))
	}
}

func TestFlowButtonsKeepTheirWires(t *testing.T) {
	ft := newFlowTest(t)
	order, ask, price := ft.one(flowButtons), ft.one(flowAsk), ft.one(flowSend)
	ft.click(ft.body(order))
	ft.btn("flow:line:0") // Order's ✕
	if !slices.Equal(order.lines, []string{"Price list"}) || !ft.wired(order, 0, price) || len(ft.f.links) != 2 {
		t.Fatalf("buttons %q, links %+v", order.lines, ft.f.links)
	}
	if ft.f.problem(ask) != "Nothing leads to it yet" {
		t.Errorf("Ask and wait: %q", ft.f.problem(ask))
	}
	ft.check()
	ft.key("Z", key.ModCtrl)
	order = ft.one(flowButtons)
	if !slices.Equal(order.lines, []string{"Order", "Price list"}) || len(ft.f.links) != 3 {
		t.Fatalf("after undo: buttons %q, links %+v", order.lines, ft.f.links)
	}
	// Three at most.
	ft.btn("flow:line+")
	ft.r.Queue(key.EditEvent{Text: "Help"})
	ft.frame()
	ft.frame()
	if !slices.Equal(order.lines, []string{"Order", "Price list", "Help"}) || order.ways() != 3 {
		t.Fatalf("buttons %q", order.lines)
	}
	ft.u.btn("flow:line+").Click()
	ft.frame()
	ft.frame()
	if len(order.lines) != maxFlowButtons {
		t.Errorf("%d buttons", len(order.lines))
	}
	if !flowButtonsReach(order) {
		t.Error("three buttons don't show in every app")
	}
	ft.check()
}

// TestFlowTiles: the dots' tiles, one after another, leave no line between
// them, on either side of 0.
func TestFlowTiles(t *testing.T) {
	for _, step := range []float64{256, 259.2, 264.5} {
		for x := -600.0; x < 600; x += 0.125 {
			if d := nearest(x+step) - nearest(x); d > int(math.Ceil(step)) {
				t.Fatalf("%v px apart at %v, a tile has %v", d, x, math.Ceil(step))
			}
		}
	}
}

func TestFlowZoom(t *testing.T) {
	ft := newFlowTest(t)
	at := image.Pt(500, 260)
	before := ft.f.place(layout.FPt(at))
	wheel := func(d float32, mods key.Modifiers) {
		ft.mouse(pointer.Move, 0, ft.win(at))
		ft.r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: ft.win(at), Scroll: f32.Pt(0, d), Modifiers: mods})
		ft.frame()
	}
	was := ft.f.zoom
	for range 3 {
		wheel(-120, key.ModCtrl)
	}
	if ft.f.zoom != was+3 {
		t.Fatalf("zoom %d after three notches, was %d", ft.f.zoom, was)
	}
	for range 20 {
		wheel(120, key.ModCtrl)
	}
	if ft.f.zoom != 0 {
		t.Fatalf("zoom %d, want the smallest", ft.f.zoom)
	}
	for range 4 {
		wheel(-120, key.ModCtrl)
	}
	after := ft.f.place(layout.FPt(at))
	if d := after.Sub(before); math.Hypot(float64(d.X), float64(d.Y)) > 0.1 {
		t.Errorf("the place under the pointer moved from %v to %v", before, after)
	}
	// The wheel alone moves the canvas, and the blocks with it.
	b := ft.one(flowMessage)
	from := ft.f.px(ft.f.at(b))
	wheel(120, 0)
	ft.rest()
	if d := ft.f.px(ft.f.at(b)).Sub(from); d.X != 0 || d.Y > -100 {
		t.Errorf("a notch moved the canvas by %v", d)
	}
	// The buttons go a step at a time, and Fit shows everything.
	z := ft.f.zoom
	ft.btn("flow:zoom+")
	if ft.f.zoom != z+1 {
		t.Errorf("+ went from %d to %d", z, ft.f.zoom)
	}
	ft.f.pan = f32.Pt(5000, 5000)
	ft.btn("flow:fit")
	ft.rest()
	for _, b := range ft.f.blocks {
		r := image.Rectangle{Min: ft.f.px(layout.FPt(b.at)), Max: ft.f.px(layout.FPt(b.at.Add(b.size())))}
		if !r.In(image.Rectangle{Max: ft.f.view.Size()}) {
			t.Errorf("after Fit, %s is at %v of %v", flowSpecs[b.kind].name, r, ft.f.view.Size())
		}
	}
	// A click on a tool isn't one on the canvas under it.
	ft.click(ft.body(ft.one(flowMessage)))
	sel := ft.f.sel
	for _, s := range []string{"Fit", "Tidy up"} {
		ft.f.pan = f32.Pt(900, 900)
		ft.frame()
		ft.click(ft.named(s))
		ft.rest()
		if ft.f.sel != sel || ft.f.drag.kind != flowStill || ft.f.pan.X > 0 {
			t.Fatalf("a click on %q selected %d, want %d; the canvas is at %v", s, ft.f.sel, sel, ft.f.pan)
		}
	}
	ft.click(ft.named(itoa(flowZooms[ft.f.zoom]) + "%"))
	if ft.f.zoom != flowNormal || ft.f.sel != sel {
		t.Errorf("a click on the zoom left it at %d", ft.f.zoom)
	}
	ft.click(ft.win(image.Pt(30, 30)))
	if ft.f.sel != 0 {
		t.Error("a click on the empty canvas left the block selected")
	}
	// The empty canvas is dragged, with either button.
	for _, btn := range []pointer.Buttons{pointer.ButtonPrimary, pointer.ButtonTertiary} {
		pan := ft.f.pan
		from := ft.win(image.Pt(300, 60))
		ft.mouse(pointer.Move, 0, from)
		ft.mouse(pointer.Press, btn, from)
		ft.mouse(pointer.Move, btn, from.Add(f32.Pt(30, 40)))
		ft.mouse(pointer.Release, 0, from.Add(f32.Pt(30, 40)))
		if d := pan.Sub(ft.f.pan).Mul(ft.f.k); abs32(d.X-30) > 0.1 || abs32(d.Y-40) > 0.1 {
			t.Errorf("dragged by (30, 40), the canvas moved by %v", d)
		}
	}
}

func TestFlowTidy(t *testing.T) {
	ft := newFlowTest(t)
	f := ft.f
	apart := func(what string) {
		t.Helper()
		for i, a := range f.blocks {
			for _, b := range f.blocks[i+1:] {
				ra, rb := image.Rectangle{Min: a.at, Max: a.at.Add(a.size())}, image.Rectangle{Min: b.at, Max: b.at.Add(b.size())}
				if ra.Overlaps(rb) {
					t.Fatalf("%s: %s at %v lies over %s at %v", what, flowSpecs[a.kind].name, ra, flowSpecs[b.kind].name, rb)
				}
			}
		}
		for _, l := range f.links {
			if a, b := f.block(l.from), f.block(l.to); b.at.X <= a.at.X && !strings.Contains(what, "loop") {
				t.Fatalf("%s: a wire leads back from %v to %v", what, a.at, b.at)
			}
		}
	}
	for i, b := range f.blocks {
		b.at = image.Pt(40*i, 20*i) // a heap
	}
	ft.btn("flow:tidy")
	ft.rest()
	apart("the example")
	if a, b := ft.one(flowMessage), ft.one(flowButtons); a.at.Y != b.at.Y {
		t.Errorf("Message at %v and Send buttons at %v aren't level", a.at, b.at)
	}
	n := len(f.undo)
	ft.btn("flow:tidy")
	if len(f.undo) != n {
		t.Error("tidying up what's tidy is a step to undo")
	}
	// Loops, and blocks on their own.
	ask, order := ft.one(flowAsk), ft.one(flowButtons)
	f.connect(ask.id, 0, order.id)
	f.connect(ask.id, 1, ft.one(flowSend).id)
	a, b := f.add(flowWait, image.Pt(0, 0)), f.add(flowWait, image.Pt(0, 0))
	f.connect(a.id, 0, b.id)
	f.connect(b.id, 0, a.id)
	f.add(flowReact, image.Point{})
	ft.btn("flow:tidy")
	ft.rest()
	apart("with a loop")
	// A big one.
	f.many(100)
	ft.rest()
	apart("a hundred blocks")
	ft.check()
}

func TestFlowForm(t *testing.T) {
	ft := newFlowTest(t)
	menu := ft.one(flowMessage)
	ft.click(ft.body(menu))
	for i, m := range botMatches {
		ft.btn("flow:match:" + itoa(i))
		if menu.match != m.m {
			t.Fatalf("clicked %q, got %q", m.label, menu.match)
		}
	}
	ft.btn("flow:where:2")
	ft.btn("flow:from:2")
	if menu.where != bot.Groups || menu.from != bot.Everyone {
		t.Errorf("where %q, from %q", menu.where, menu.from)
	}
	// Every kind's form lays out, with nothing in it and with everything.
	for k := range flowSpecs {
		b := ft.f.add(flowKind(k), image.Pt(0, 400))
		ft.f.choose(b.id)
		ft.frame()
		ft.frame()
		b.about(ft.u)
		ft.f.remove(b.id)
	}
	// If looks at what's been asked; a chat is searched for.
	b := ft.f.add(flowIf, image.Pt(0, 400))
	ft.f.choose(b.id)
	ft.frame()
	ft.btn("flow:what:2")
	if b.what != "answer" {
		t.Errorf("If looks at %q, want the answer", b.what)
	}
	b.lines = []string{"two"}
	ft.f.fields.load(b)
	if got := b.about(ft.u); got != "{answer} contains “two”" {
		t.Errorf("it says %q", got)
	}
	// What a block keeps is offered after it, and before it once the flow
	// comes round again.
	order, ask, price := ft.one(flowButtons), ft.one(flowAsk), ft.one(flowSend)
	keeps := func(b *flowBlock, want bool) {
		t.Helper()
		if got := slices.Contains(ft.f.kept(b, "text"), "answer"); got != want {
			t.Errorf("%s offers {answer}: %v, want %v", flowSpecs[b.kind].name, got, want)
		}
	}
	keeps(order, false)
	keeps(ask, false)
	keeps(price, false)
	keeps(b, true) // nothing leads to it yet
	ft.f.connect(price.id, 0, b.id)
	keeps(b, false)
	ft.f.connect(ask.id, 0, b.id)
	keeps(b, true)
	ft.f.connect(ask.id, 1, order.id)
	keeps(order, true)
	keeps(ask, true)
	clock := ft.f.add(flowClock, image.Pt(0, 600))
	ft.f.choose(clock.id)
	ft.frame()
	if clock.missing() != "Choose a chat" {
		t.Errorf("At a time needs %q", clock.missing())
	}
	ft.f.fields.chats.SetText("rina")
	ft.frame()
	ft.btn("flow:chat:rina")
	if clock.chat != "rina" || !strings.Contains(clock.about(ft.u), "Rina") {
		t.Errorf("chat %q, says %q", clock.chat, clock.about(ft.u))
	}
	for _, s := range []string{"", "9", "25:00", "09:60", "ab:cd", "9:5"} {
		if clockOK(s) {
			t.Errorf("%q is a time", s)
		}
	}
	if !clockOK("9:05") || !clockOK(" 23:59 ") {
		t.Error("9:05 or 23:59 isn't a time")
	}
	ft.check()
}

func TestFlowFile(t *testing.T) {
	ft := newFlowTest(t)
	pick := openFiles
	defer func() { openFiles = pick }()
	openFiles = func(string, bool, ...filepick.Filter) ([]string, error) { return []string{"/tmp/menu.pdf"}, nil }
	b := ft.f.add(flowFile, image.Pt(0, 400))
	ft.f.choose(b.id)
	ft.frame()
	ft.btn("flow:file")
	for range 200 {
		ft.frame()
		if b.path != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if b.path != "/tmp/menu.pdf" || b.about(ft.u) != "menu.pdf" {
		t.Fatalf("path %q, says %q", b.path, b.about(ft.u))
	}
}

// tried is what the chat to try a flow in shows.
func (ft *flowTest) tried() []string {
	var out []string
	for _, it := range ft.f.try.items {
		switch {
		case it.msg == nil:
			out = append(out, "# "+it.text)
		case it.msg.FromMe:
			out = append(out, "bot: "+it.msg.Text)
		default:
			out = append(out, it.msg.Text)
		}
	}
	return out
}

func (ft *flowTest) say(s string) {
	ft.t.Helper()
	ft.f.try.say.SetText(s)
	ft.btn("flow:say")
	for range 100 {
		ft.frame()
	}
}

func (ft *flowTest) expect(want ...string) {
	ft.t.Helper()
	if got := ft.tried(); !slices.Equal(got, want) {
		ft.t.Fatalf("the chat has\n%q, want\n%q", got, want)
	}
}

func TestFlowTry(t *testing.T) {
	ft := newFlowTest(t)
	sent := 0
	for _, c := range ft.u.chats {
		sent += len(ft.b.Messages(c.ID, 1000))
	}
	ask := ft.one(flowAsk)
	ft.btn("flow:tab:1")
	if !ft.f.trying {
		t.Fatal("Try it didn't open")
	}
	ft.say("hello")
	ft.expect("hello", "# Nothing happens: no Message block fits this.")
	ft.btn("flow:again")
	ft.expect()

	// Enter in the empty field writes what the flow waits for.
	ft.u.requestFocus(&ft.f.try.say)
	ft.frame()
	ft.frame()
	ft.key(key.NameReturn, 0)
	for range 100 {
		ft.frame()
	}
	ft.expect("menu", "bot: Want to order?")
	if order := ft.one(flowButtons); ft.f.try.at != order.id || !ft.f.try.next.IsZero() {
		t.Fatalf("waits at %d", ft.f.try.at)
	}
	// A click on a real button of the bubble.
	m := ft.f.try.items[1].msg
	if len(m.Buttons) != 2 || m.Buttons[0].Kind != model.ButtonReply {
		t.Fatalf("buttons %+v", m.Buttons)
	}
	ft.btn("mbtn:" + m.ID + ":0")
	for range 100 {
		ft.frame()
	}
	ft.expect("menu", "bot: Want to order?", "Order", "bot: How many?")
	if ft.f.try.at != ask.id || !ft.f.try.path[flowLink{ft.one(flowButtons).id, 0, ask.id}] {
		t.Fatalf("at %d, took %v", ft.f.try.at, ft.f.try.path)
	}
	// The answer is kept for what comes next.
	next := ft.f.add(flowSend, image.Pt(800, 0))
	next.text = "{answer} coming, {first}!"
	ft.f.connect(ask.id, 0, next.id)
	ft.say("Two")
	ft.expect("menu", "bot: Want to order?", "Order", "bot: How many?", "Two", "bot: Two coming, Rina!", "# The flow ends here.")
	if ft.f.try.at != 0 {
		t.Error("a block is still lit at the end")
	}

	// Typing a button's label presses it, and no answer has a way of its own.
	ft.btn("flow:again")
	ft.say("Menu please")
	ft.say("order")
	ft.btn("flow:do:0")
	for range 100 {
		ft.frame()
	}
	ft.expect("Menu please", "bot: Want to order?", "order", "bot: How many?",
		"# No answer after 10 minutes", "# Nothing is connected to “No answer” yet, so it ends here.")

	// Nothing of it was sent.
	ft.u.applyEvents()
	for _, c := range ft.u.chats {
		sent -= len(ft.b.Messages(c.ID, 1000))
	}
	if sent != 0 {
		t.Errorf("%d messages were sent for real", -sent)
	}
}

func TestFlowTryBlocks(t *testing.T) {
	ft := newFlowTest(t)
	f := ft.f
	f.flowState = flowState{}
	f.sel = 0
	chain := func(kinds ...flowKind) []*flowBlock {
		var out []*flowBlock
		for i, k := range kinds {
			b := f.add(k, image.Pt(260*i, 300*len(f.blocks)))
			if i > 0 {
				f.connect(out[i-1].id, 0, b.id)
			}
			out = append(out, b)
		}
		return out
	}
	c := chain(flowMessage, flowReact, flowFile, flowWait, flowWeb, flowCode, flowIf, flowSend)
	c[0].match, c[0].lines = bot.Command, []string{"/go"}
	c[2].path, c[2].text = "/tmp/list.pdf", "Hi {first}"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("page")) }))
	defer srv.Close()
	c[4].text = srv.URL + "/x"
	c[5].text = "await ctx.reply('page is ' + ctx.vars.result)"
	c[6].lines = []string{"fast"}
	c[7].text, c[7].quote = "Going {args}", true
	c[6].what = "args"
	f.trying = true
	ft.frame()
	ft.say("/go fast")
	ft.until("the end", func() bool { ft.frame(); return f.try.at == 0 })
	ft.expect("/go fast", "# Reacts with 👍", "# Sends list.pdf, with “Hi Rina”", "# Waits 2 seconds",
		"# Reads "+strings.TrimPrefix(srv.URL, "http://")+"/x", "# Runs your JavaScript", "bot: page is page",
		"# {args} contains “fast”? Yes", "bot: Going fast", "# The flow ends here.")
	if q := f.try.items[8].msg.Quote; q == nil || q.Text != "/go fast" {
		t.Errorf("quote %+v", q)
	}

	// A flow that leads back to itself stops; one that isn't ready says so.
	f.flowState = flowState{}
	f.try.reset()
	c = chain(flowMessage, flowReact, flowReact)
	c[0].match = bot.Any
	f.connect(c[2].id, 0, c[1].id)
	ft.say("hi")
	for range 60 * maxFlowTry {
		ft.frame()
	}
	got := ft.tried()
	if len(got) != maxFlowTry+2 || !strings.HasPrefix(got[len(got)-1], "# It leads back to itself") || f.try.at != 0 {
		t.Fatalf("%d lines, the last %q", len(got), got[len(got)-1])
	}
	f.flowState = flowState{}
	f.try.reset()
	c = chain(flowJoins, flowSend, flowButtons)
	ft.frame()
	ft.btn("flow:do:0")
	for range 200 {
		ft.frame()
	}
	ft.expect("# Rina Kartika joins your group", "# Send message isn't ready: write the message.",
		"# Send buttons isn't ready: write the text over the buttons.")
	// A block that's deleted while it's lit.
	f.try.at = c[2].id
	f.remove(c[2].id)
	ft.frame()
	if f.try.at != 0 {
		t.Error("a deleted block runs on")
	}
}

func TestFlowWindow(t *testing.T) {
	ft := newFlowTest(t)
	// Esc lets go of the selected block first, then closes, and the flow is
	// still there when the editor opens again, in another window too.
	if ft.f.sel == 0 {
		t.Fatal("the example has nothing selected")
	}
	ft.key(key.NameEscape, 0)
	if ft.f.sel != 0 || ft.u.dialog.kind != dialogFlow {
		t.Fatalf("after Esc: %d selected, dialog %v", ft.f.sel, ft.u.dialog.kind)
	}
	ft.f.push()
	ft.f.add(flowWait, image.Pt(0, 400))
	ft.key(key.NameEscape, 0)
	if ft.u.dialog.kind != dialogNone {
		t.Fatal("Esc didn't close the editor")
	}
	ft.rest()
	ft.u.openFlow()
	ft.frame()
	if ft.u.dialog.flow != ft.f || len(ft.f.blocks) != 5 {
		t.Fatalf("it opens with %d blocks", len(ft.u.dialog.flow.blocks))
	}
	// Starting from empty can be undone, and the example comes back.
	ft.btn("flow:new")
	if len(ft.f.blocks) != 0 || ft.f.name.Text() != "" {
		t.Fatalf("%d blocks, named %q", len(ft.f.blocks), ft.f.name.Text())
	}
	ft.btn("flow:undo")
	if len(ft.f.blocks) != 5 {
		t.Fatalf("%d blocks after undo", len(ft.f.blocks))
	}
	ft.btn("flow:new")
	ft.btn("flow:example")
	if len(ft.f.blocks) != 4 || ft.f.name.Text() != flowExample {
		t.Fatalf("%d blocks, named %q", len(ft.f.blocks), ft.f.name.Text())
	}
	// The panels go and come, and the blocks stay where they are.
	ft.rest()
	at := ft.body(ft.one(flowMessage))
	ft.btn("flow:list")
	if list, form := ft.f.panels(layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}, ft.size.X); list != 0 || form != flowFormW {
		t.Fatalf("panels %d and %d", list, form)
	}
	if now := ft.body(ft.one(flowMessage)); abs32(now.X-at.X) > 1.5 || now.Y != at.Y {
		t.Errorf("hiding the list moved the blocks from %v to %v", at, now)
	}
	ft.btn("flow:list")
	ft.btn("flow:form")
	if ft.f.view.Max.X != ft.size.X {
		t.Errorf("the canvas ends at %d of %d", ft.f.view.Max.X, ft.size.X)
	}
	ft.btn("flow:form")

	// The smallest window has room for one panel, and keeps a canvas.
	ft.size = image.Pt(760, 500)
	ft.rest()
	if ft.f.view.Dx() < flowLeastW || ft.f.view.Min.X != 0 {
		t.Fatalf("in the smallest window the canvas is %v", ft.f.view)
	}
	ft.btn("flow:list")
	if ft.f.view.Min.X != flowListW+1 || ft.f.view.Max.X != ft.size.X {
		t.Errorf("with the list open the canvas is %v", ft.f.view)
	}
	ft.btn("flow:form")
	if ft.f.view.Min.X != 0 || ft.f.view.Max.X != ft.size.X-flowFormW-1 {
		t.Errorf("with the form open the canvas is %v", ft.f.view)
	}
	ft.check()
}

// TestFlowFocusRing: the canvas is outlined when Tab leads to it, not when
// a key is pressed after the mouse.
func TestFlowFocusRing(t *testing.T) {
	ft := newFlowTest(t)
	canvas := event.Tag(&ft.f.input)
	ft.click(ft.body(ft.one(flowSend)))
	ft.key(key.NameDeleteForward, 0)
	if fi := ft.focus(); fi.Tag != canvas || !fi.Keyboard || ft.u.kb.ringed {
		t.Fatalf("after Delete the focus is %+v, ringed %v", fi, ft.u.kb.ringed)
	}
	// Esc in a field gives the canvas the keys back.
	ft.click(ft.body(ft.one(flowAsk)))
	ft.key(key.NameReturn, 0)
	if !isEditor(ft.focus().Tag) {
		t.Fatalf("Enter on a block focused %T", ft.focus().Tag)
	}
	ft.key(key.NameEscape, 0)
	if ft.focus().Tag != canvas || ft.u.kb.ringed {
		t.Fatalf("after Esc the focus is %T, ringed %v", ft.focus().Tag, ft.u.kb.ringed)
	}
	// Away from it with Tab, and back.
	ft.tab(false)
	if ft.focus().Tag == canvas || !ft.u.kb.ringed {
		t.Fatalf("Tab led to %T, ringed %v", ft.focus().Tag, ft.u.kb.ringed)
	}
	ft.tab(true)
	if ft.focus().Tag != canvas || !ft.u.kb.ringed {
		t.Fatalf("Shift+Tab led to %T, ringed %v", ft.focus().Tag, ft.u.kb.ringed)
	}
}

// TestFlowSearch narrows the list of blocks.
func TestFlowSearch(t *testing.T) {
	ft := newFlowTest(t)
	ft.f.search.SetText("web")
	ft.frame()
	n := len(ft.f.blocks)
	// The one left is the first row, under its heading.
	ft.click(ft.row(flowMessage))
	if len(ft.f.blocks) != n+1 {
		t.Fatalf("%v", ft.kinds())
	}
	ft.one(flowWeb)
	ft.check()
}

// TestFlowAtRest checks that the editor asks for no frames when nothing
// moves, whatever is open or selected in it.
func TestFlowAtRest(t *testing.T) {
	ft := newFlowTest(t)
	rest := func(what string) {
		t.Helper()
		ft.rest()
		ft.r.WakeupTime() // reading clears it
		ft.frame()
		// A field's caret blinks later on; what moves asks for the next
		// frame at once.
		if at, ok := ft.r.WakeupTime(); ok && at.IsZero() {
			t.Errorf("%s: still redrawing at rest", what)
		}
	}
	rest("opened")
	ft.click(ft.body(ft.one(flowMessage)))
	rest("a block selected")
	ft.mouse(pointer.Move, 0, ft.dot(ft.one(flowButtons), 0))
	rest("a dot hovered")
	ft.hold(ft.dot(ft.one(flowButtons), 0), ft.win(image.Pt(400, 300)))
	rest("a wire held")
	ft.mouse(pointer.Release, 0, ft.win(image.Pt(400, 300)))
	rest("the menu of blocks")
	ft.key(key.NameEscape, 0)
	ft.btn("flow:tidy")
	rest("tidied up")
	ft.btn("flow:tab:1")
	ft.say("menu")
	rest("the chat waits for a button")
	ft.f.many(100)
	rest("a hundred blocks")
	if n := len(ft.f.wires); n > 120 {
		t.Errorf("%d wires' shapes are kept", n)
	}
}

func clockOK(s string) bool { _, _, ok := bot.ClockTime(s); return ok }
