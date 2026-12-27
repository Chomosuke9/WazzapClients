package ui

import (
	"cmp"
	"image"
	"image/color"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The flow editor's window (see flowblocks.go), which Settings > Extra
// features > Bot builder > New flow, or a flow there, opens over
// everything: the blocks to add on the left, the canvas, and on the right
// the selected block's form or a chat to try the flow in.

// flowKept is what's being made and isn't saved. It's the host's, so it
// outlasts the window, but not the app.
type flowKept struct {
	form  *flowForm            // a new flow
	saved map[string]*flowForm // those open, and those changed and not saved, by flowForm.key
}

// openFlow opens the editor with the new flow left in it, or the example.
func (u *UI) openFlow() {
	f := u.flows.form
	if f == nil {
		f = newFlowForm()
		f.example()
		f.whole = true
		u.flows.form = f
	}
	u.showFlow(f)
}

// openBotFlow opens the editor with a bot: one of the user's, with what was
// changed and not saved, or an example to start from.
func (u *UI) openBotFlow(x bot.Bot) {
	key := cmp.Or(x.ID, "example:"+x.Name)
	f := u.flows.saved[key]
	if f == nil {
		f = newFlowForm()
		f.load(x.Flow)
		f.name.SetText(x.Name)
		f.id, f.key, f.on, f.was, f.whole = x.ID, key, x.On, x.Name, true
		if x.ID == "" || f.stacked() {
			f.on = f.on && x.ID != ""
			f.tidy()
			f.undo, f.dirty = nil, false
			clear(f.slides)
		}
	}
	if u.flows.saved == nil {
		u.flows.saved = map[string]*flowForm{}
	}
	u.flows.saved[key] = f // from now on: the window can close any time
	u.showFlow(f)
}

func (u *UI) showFlow(f *flowForm) {
	f.drag, f.inside, f.menu, f.writing = flowDrag{}, false, false, 0
	u.dialog = dialogState{kind: dialogFlow, flow: f}
	u.requestFocus(&f.input)
}

// stacked reports whether the blocks all lie in one place, as in a file
// someone wrote without saying where they go.
func (f *flowForm) stacked() bool {
	return len(f.blocks) > 1 && !slices.ContainsFunc(f.blocks, func(b *flowBlock) bool { return b.at != f.blocks[0].at })
}

// load fills the canvas with a bot's flow. A block this version doesn't know
// is left out.
func (f *flowForm) load(w *bot.Flow) {
	f.flowState = flowState{}
	for i := range w.Blocks {
		if b, ok := flowBlockOf(&w.Blocks[i]); ok && f.block(b.id) == nil {
			f.blocks = append(f.blocks, b)
			f.last = max(f.last, b.id)
		}
	}
	for _, l := range w.Links {
		f.connect(l.From, l.Port, l.To)
	}
}

// flow is what the canvas has, as package bot runs it. The blocks are in the
// order they were made, which is the order the starts are tried in.
func (f *flowForm) flow() *bot.Flow {
	w := &bot.Flow{}
	for _, b := range f.blocks {
		w.Blocks = append(w.Blocks, *b.clone().data())
	}
	slices.SortFunc(w.Blocks, func(a, b bot.Block) int { return a.ID - b.ID })
	for _, l := range f.links {
		w.Links = append(w.Links, bot.Link{From: l.from, Port: l.port, To: l.to})
	}
	return w
}

// changed reports whether there's something to save.
func (f *flowForm) changed() bool { return f.dirty || trimSpace(f.name.Text()) != f.was }

// saveFlow keeps the flow as a bot. One that can't run yet is kept too, but
// off.
func (u *UI) saveFlow(f *flowForm, on bool) {
	if u.bots == nil {
		u.toast("There are no bots here.")
		return
	}
	x := bot.Bot{ID: f.id, Name: trimSpace(f.name.Text()), On: on, Flow: f.flow()}
	if x.Name == "" {
		x.Name = "Flow"
		f.name.SetText(x.Name)
	}
	why := ""
	if on {
		if err := x.Check(); err != nil {
			x.On, why = false, err.Error()
		}
	}
	id, err := u.saveBot(x)
	if err != nil {
		u.toast(err.Error())
		return
	}
	if why != "" {
		u.toast("Saved, but it's off. " + why)
	}
	delete(u.flows.saved, f.key)
	f.id, f.key, f.on, f.was, f.dirty, f.doing = id, id, x.On, x.Name, false, nil
	if u.flows.form == f {
		u.flows.form = nil
	}
	if u.flows.saved == nil {
		u.flows.saved = map[string]*flowForm{}
	}
	u.flows.saved[id] = f
}

// keepFlowDraft keeps what's changed in a flow the editor is closed on.
func (u *UI) keepFlowDraft(f *flowForm) {
	f.try.end()
	switch {
	case !f.changed(), f.id != "" && (u.bots == nil || u.bots.Find(f.id) == nil):
		delete(u.flows.saved, f.key)
		return
	case f.key == "" && !f.dirty:
		return // the example as it was
	case f.key == "":
		u.flows.form = f
	}
	u.toast("Not saved. Your changes are there until the app closes.")
	u.settings.stale = true
}

// flowDelete asks before it deletes the bot.
func (u *UI) flowDelete(f *flowForm) {
	id := f.id
	u.confirm("Delete "+cmp.Or(f.was, "this bot")+"?", "The flow goes, and all it remembers. This can't be undone.",
		dialogButton{label: "Delete", danger: true, run: func() {
			u.bots.Remove(id)
			delete(u.flows.saved, id)
			u.settings.stale = true
		}})
	u.dialog.buttons[1].run = func() { u.showFlow(f) } // Cancel goes back
}

// flowShop is which of bot.Examples has an interactive message.
const flowShop = 0

// flowExample is the example's name.
const flowExample = "Order bot"

// example is the flow the editor begins with, with paths left to go on
// from.
func (f *flowForm) example() {
	if trimSpace(f.name.Text()) == "" {
		f.name.SetText(flowExample)
	}
	f.flowState = flowState{}
	at := func(col, y int) image.Point { return image.Pt(col*(flowW+flowGap), y) }
	menu := f.add(flowMessage, at(0, 0))
	menu.lines = []string{"menu"}
	order := f.add(flowButtons, at(1, 0))
	order.text, order.lines = "Want to order?", []string{"Order", "Price list"}
	many := f.add(flowAsk, at(2, 0))
	many.text = "How many?"
	price := f.add(flowSend, at(2, 160))
	price.text = "Our prices:\n1. Small, $5\n2. Large, $8"
	f.links = []flowLink{{menu.id, 0, order.id}, {order.id, 0, many.id}, {order.id, 1, price.id}}
	f.sel, f.wire, f.trying = order.id, flowLink{}, false
}

// Widths of the panels beside the canvas, in dp, and the least it keeps.
const (
	flowListW  = 196
	flowFormW  = 304
	flowLeastW = 280
	flowHeadH  = 56
	flowListH  = 36 // a row of the list: all of them show in 800 dp
)

// flowEscape is Esc in the editor: it lets go of what's dragged, then of
// what's selected, and closes the editor last.
func (u *UI) flowEscape(f *flowForm) {
	switch {
	case f.writing != 0:
		u.flowWritten(f)
	case f.drag.kind != flowStill:
		f.cancelDrag()
	case f.sel != 0 || f.wire.from != 0:
		f.deselect()
		u.requestFocus(&f.input)
	default:
		u.closeDialog()
	}
}

// panels are how wide the panels are in a window w px wide. A narrow one
// has room for one of them, the form first.
func (f *flowForm) panels(gtx C, w int) (list, form int) {
	if fw := gtx.Dp(flowFormW); !f.hideForm && w-fw >= gtx.Dp(flowLeastW) {
		form = fw
	}
	if lw := gtx.Dp(flowListW); !f.hideList && w-form-lw >= gtx.Dp(flowLeastW) {
		list = lw
	}
	return list, form
}

// layoutFlow draws the editor over the window.
func (u *UI) layoutFlow(gtx C) {
	f := u.dialog.flow
	if u.dialog.closing {
		f.cancelDrag()
		// The flow stays, but not what's only for drawing it.
		f.dots = flowDots{}
		clear(f.wires)
		u.dialog = dialogState{}
		u.keepFlowDraft(f)
		return
	}
	u.drainSlashDone() // Try it's code and pages; the composer isn't always there to
	p := u.pal
	size := gtx.Constraints.Max
	f.now = gtx.Now
	u.updateMouse(gtx) // drags follow the pointer in the frame it moves
	over := gtx
	if f.writing != 0 && f.block(f.writing) == nil {
		f.writing = 0
	}
	if f.writing != 0 {
		gtx = gtx.Disabled() // under the message being written
		defer u.layoutFlowWriter(over, f)
	} else {
		focusTrap(gtx)
	}
	u.flowMenuKeys(gtx, f)
	u.flowUndoKeys(gtx, f)
	u.flowTick(gtx, f)
	all := gtx
	all.Constraints = layout.Exact(size)
	noFocus(u.btn("flow:window")).Layout(all, func(gtx C) D { return D{Size: size} })

	list, form := f.panels(gtx, size.X)
	if u.btn("flow:list").Clicked(gtx) {
		if f.hideList = list > 0; !f.hideList {
			if list, _ = f.panels(gtx, size.X); list == 0 {
				f.hideForm = true
			}
		}
		list, form = f.panels(gtx, size.X)
	}
	if u.btn("flow:form").Clicked(gtx) {
		f.hideForm = form > 0
		list, form = f.panels(gtx, size.X)
	}
	head, line := gtx.Dp(flowHeadH), max(1, gtx.Dp(1))
	top := head + line
	part := func(r image.Rectangle, bg bool, w layout.Widget) {
		if r.Dx() <= 0 || r.Dy() <= 0 {
			return
		}
		pg := gtx
		pg.Constraints = layout.Exact(r.Size())
		defer clip.Rect(r).Push(gtx.Ops).Pop()
		defer op.Offset(r.Min).Push(gtx.Ops).Pop()
		if bg {
			fillRect(gtx, image.Rectangle{Max: r.Size()}, p.Dialog)
		}
		w(pg)
	}
	part(image.Rect(0, 0, size.X, head), true, func(gtx C) D { return u.flowHeader(gtx, f, list > 0, form > 0) })
	fillRect(gtx, image.Rect(0, head, size.X, top), p.Divider)
	view := image.Rect(0, top, size.X, size.Y)
	if list > 0 {
		view.Min.X = list + line
		fillRect(gtx, image.Rect(list, top, list+line, size.Y), p.Divider)
	}
	if form > 0 {
		view.Max.X = size.X - form - line
		fillRect(gtx, image.Rect(view.Max.X, top, view.Max.X+line, size.Y), p.Divider)
	}
	if !f.view.Empty() && f.k > 0 {
		// What's on the canvas stays put when the list goes or comes.
		f.pan.X += float32(view.Min.X-f.view.Min.X) / f.k
	}
	f.view = view
	part(image.Rect(0, top, list, size.Y), true, func(gtx C) D { return u.flowList(gtx, f) })
	// The form before the canvas, which shows what's typed in it at once.
	part(image.Rect(size.X-form, top, size.X, size.Y), true, func(gtx C) D { return u.flowSide(gtx, f) })
	part(view, false, func(gtx C) D { return u.flowCanvas(gtx, f) })
	u.flowGhost(gtx, f)
	u.veil(gtx, image.Rectangle{Max: size}, u.flowBg(), easeOut(u.dialog.anim.step(gtx, true, durDialog)))
}

// flowUndoKeys reads Ctrl+Z, and Ctrl+Shift+Z or Ctrl+Y, before a block's
// field does: what's typed there is undone as the rest is. The other fields
// keep the keys.
func (u *UI) flowUndoKeys(gtx C, f *flowForm) {
	if tag := gtx.Source.Focus().Tag; isEditor(tag) && !f.fields.has(tag) {
		return
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
			key.Filter{Name: "Y", Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			f.back(e.Name == "Y" || e.Modifiers.Contain(key.ModShift))
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}

// has reports whether tag is one of the block's fields.
func (e *flowFields) has(tag event.Tag) bool {
	for _, ed := range append([]*widget.Editor{&e.text, &e.save, &e.part, &e.clock, &e.count}, e.lines...) {
		if tag == event.Tag(ed) {
			return true
		}
	}
	return false
}

// flowHeader has the flow's name, and what's done with all of it.
func (u *UI) flowHeader(gtx C, f *flowForm, list, form bool) D {
	p := u.pal
	if u.btn("flow:close").Clicked(gtx) {
		u.closeDialog()
	}
	if u.btn("flow:save").Clicked(gtx) {
		u.saveFlow(f, f.on)
	}
	if u.btn("flow:on").Clicked(gtx) {
		if f.on && f.id != "" && u.bots != nil {
			_ = u.bots.SetOn(f.id, false) // what's changed waits for Save
			u.settings.stale = true
		} else {
			u.saveFlow(f, !f.on)
		}
	}
	if f.id != "" && u.bots != nil {
		if b := u.bots.Find(f.id); b == nil {
			delete(u.flows.saved, f.key)
			f.id, f.key, f.on, f.dirty = "", "", false, true // deleted meanwhile
			u.flows.form = f
		} else {
			f.on = b.On
		}
	}
	status, scol := "Not saved", p.AdminBadge
	if f.id != "" && !f.changed() && u.bots != nil {
		status, scol = u.botStatus(u.bots.Find(f.id))
	}
	wide := gtx.Constraints.Max.X >= gtx.Dp(980)
	if u.btn("flow:new").Clicked(gtx) && len(f.blocks) > 0 {
		f.push()
		f.flowState = flowState{}
		f.deselect()
		f.try.reset()
		if f.name.Text() == flowExample {
			f.name.SetText("")
		}
	}
	if u.btn("flow:export").Clicked(gtx) && len(f.blocks) > 0 {
		name, w := cmp.Or(trimSpace(f.name.Text()), "Flow"), f.flow()
		d, err := bot.WriteFlow(name, "", w)
		u.export(bot.FlowFile(name), d, err, w.Strays())
	}
	panel := func(key string, ic *icon.Icon, on bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			col := p.TextSecondary
			if on {
				col = p.Text
				s := gtx.Dp(38)
				fillCircle(gtx, image.Pt(s/2, s/2), s/2, mix(p.Dialog, p.Text, 0.08))
			}
			return u.iconButton(gtx, u.btn(key), ic, 38, 21, col)
		})
	}
	link := func(gtx C, key, text string) D { // for a flow with something in it
		c, col := u.btn(key), p.Green
		if len(f.blocks) == 0 {
			gtx, col = gtx.Disabled(), p.EmptyIcon
		}
		return clickable(gtx, c, func(gtx C) D {
			return layout.UniformInset(8).Layout(gtx, u.label(14, text, mix(col, p.Text, 0.2*u.hover(gtx, c)), labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		})
	}
	return vcenter(gtx, gtx.Constraints.Max.Y, func(gtx C) D {
		return layout.Inset{Left: 10, Right: 14}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("flow:close"), icClose, 38, 23, p.IconStrong) }),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Flexed(1, func(gtx C) D {
					e := u.editor(&f.name, "Name this bot")
					e.TextSize, e.Color, e.HintColor, e.Font.Weight = 17, p.Text, p.TextSecondary, font.Medium
					d := e.Layout(gtx)
					d.Size.X = gtx.Constraints.Max.X
					return d
				}),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Rigid(func(gtx C) D { return u.flowPill(gtx, status, scol) }),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Rigid(func(gtx C) D {
					if !wide {
						return D{}
					}
					return link(gtx, "flow:new", "Start from empty")
				}),
				layout.Rigid(func(gtx C) D { return link(gtx, "flow:export", "Export") }),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx C) D {
					return clickable(gtx, u.btn("flow:on"), func(gtx C) D {
						return layout.UniformInset(8).Layout(gtx, func(gtx C) D { return u.themeSwitch(gtx, "flow:on", f.on) })
					})
				}),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(func(gtx C) D {
					return u.dialogButton(gtx, "flow:save", dialogButton{label: "Save", primary: true, disabled: f.id != "" && !f.changed()})
				}),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				panel("flow:list", icList, list),
				layout.Rigid(layout.Spacer{Width: 4}.Layout),
				panel("flow:form", icTune, form),
			)
		})
	})
}

func (u *UI) flowPill(gtx C, s string, col color.NRGBA) D {
	l := record(gtx, u.label(12, s, col, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
	sz := image.Pt(l.size.X+gtx.Dp(18), gtx.Dp(24))
	fillRRect(gtx, image.Rectangle{Max: sz}, sz.Y/2, mix(u.pal.Dialog, col, 0.16))
	l.at(gtx, gtx.Dp(9), (sz.Y-l.size.Y)/2)
	return D{Size: sz}
}

// flowList is the list of blocks, to drag onto the canvas or click.
func (u *UI) flowList(gtx C, f *flowForm) D {
	p := u.pal
	q := strings.ToLower(trimSpace(f.search.Text()))
	var rows []layout.Widget
	group := flowGroup(255)
	for i := range flowSpecs {
		sp := &flowSpecs[i]
		if q != "" && !strings.Contains(strings.ToLower(sp.name+" "+sp.doc), q) {
			continue
		}
		if sp.group != group {
			group = sp.group
			rows = append(rows, func(gtx C) D {
				return layout.Inset{Left: 16, Top: 12, Bottom: 4}.Layout(gtx,
					u.label(11.5, flowGroups[sp.group].name, p.TextSecondary, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
			})
		}
		rows = append(rows, func(gtx C) D { return u.flowListRow(gtx, f, flowKind(i)) })
	}
	tip := "Drag a block onto the canvas, or click it to add it after the selected one."
	if len(rows) == 0 {
		tip = "No block fits “" + trimSpace(f.search.Text()) + "”."
	}
	rows = append(rows, func(gtx C) D {
		return layout.Inset{Left: 16, Right: 14, Top: 14, Bottom: 16}.Layout(gtx, u.label(12.5, tip, p.TextSecondary, labelOpts{maxLines: 5}).Layout)
	})
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 12, Right: 12, Top: 12, Bottom: 2}.Layout(gtx, func(gtx C) D { return u.searchField(gtx, &f.search, "Search blocks") })
		}),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &f.list, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
		}))
}

func (u *UI) flowListRow(gtx C, f *flowForm, k flowKind) D {
	p, d := u.pal, &f.drag
	c := u.btn("flow:add:" + itoa(int(k)))
	tag := u.btn("flow:drag:" + itoa(int(k))) // only its address, as an event tag
	mine, dragged := func() bool { return d.kind == flowAdding && d.add == k }, false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		switch {
		case !ok:
		case e.Kind == pointer.Press && e.Buttons.Contain(pointer.ButtonPrimary) && d.kind == flowStill:
			*d = flowDrag{kind: flowAdding, add: k, from: e.Position}
		case !mine():
		case e.Kind == pointer.Drag:
			d.at = layout.FPt(u.mouse.Sub(f.view.Min))
			m := e.Position.Sub(d.from)
			d.moved = d.moved || abs32(m.X)+abs32(m.Y) >= 4*gtx.Metric.PxPerDp
		case e.Kind == pointer.Release:
			dragged = d.moved
			if dragged {
				gtx.Execute(key.FocusCmd{Tag: &f.input})
			}
			u.flowDrop(f)
		case e.Kind == pointer.Cancel:
			*d = flowDrag{}
		}
	}
	if c.Clicked(gtx) && !dragged {
		b := f.addNext(k)
		f.reveal(b)
		u.flowFill(f)
	}
	row := clickable(gtx, c, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		h := u.hover(gtx, c)
		if mine() && d.moved {
			h = 1
		}
		if h > 0 {
			fillRRect(gtx, image.Rect(gtx.Dp(8), 0, gtx.Constraints.Max.X-gtx.Dp(8), gtx.Dp(flowListH)), gtx.Dp(8), faded(p.Hover, h))
		}
		return vcenter(gtx, gtx.Dp(flowListH), func(gtx C) D {
			return layout.Inset{Left: 16, Right: 12}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.flowTile(gtx, k, 26) }),
					layout.Rigid(layout.Spacer{Width: 11}.Layout),
					layout.Flexed(1, func(gtx C) D {
						d := u.label(14, flowSpecs[k].name, p.Text, labelOpts{maxLines: 1}).Layout(gtx)
						d.Size.X = gtx.Constraints.Max.X
						return d
					}))
			})
		})
	})
	defer clip.Rect{Max: row.Size}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	return row
}

// reveal moves the canvas until a block shows.
func (f *flowForm) reveal(b *flowBlock) {
	r := image.Rectangle{Min: f.px(layout.FPt(b.at)), Max: f.px(layout.FPt(b.at.Add(b.size())))}
	r.Max.X += int((flowStub + 2*flowPlus) * f.k)
	pad := int(24 * f.dp)
	room := image.Rect(pad, pad, f.view.Dx()-pad, f.view.Dy()-int(84*f.dp)) // over the tools
	by := func(lo, hi, from, to int) float32 {
		switch {
		case lo < from:
			return float32(lo - from)
		case hi > to:
			return float32(min(hi-to, lo-from))
		}
		return 0
	}
	for _, a := range [...]struct {
		w *wheelScroll
		d float32
	}{{&f.wheelX, by(r.Min.X, r.Max.X, room.Min.X, room.Max.X)}, {&f.wheelY, by(r.Min.Y, r.Max.Y, room.Min.Y, room.Max.Y)}} {
		switch {
		case a.d == 0:
		case f.now.IsZero() || !perf.animations:
			a.w.frac += a.d
		default:
			a.w.retarget(f.now, a.d, f.dp)
		}
	}
}

// flowSide is the panel on the right: the selected block's form, or the
// chat to try the flow in.
func (u *UI) flowSide(gtx C, f *flowForm) D {
	p := u.pal
	if u.btn("flow:tab:0").Clicked(gtx) {
		f.trying = false
	}
	if u.btn("flow:tab:1").Clicked(gtx) {
		f.trying = true
		u.requestFocus(&f.try.say)
	}
	tab := func(i int, s string, on bool) layout.FlexChild {
		return layout.Flexed(0.5, func(gtx C) D {
			c, col := u.btn("flow:tab:"+itoa(i)), p.TextSecondary
			if on {
				col = p.Green
			}
			return clickable(gtx, c, func(gtx C) D {
				sz := image.Pt(gtx.Constraints.Max.X, gtx.Dp(44))
				if h := u.hover(gtx, c); h > 0 {
					fillRect(gtx, image.Rectangle{Max: sz}, faded(p.Hover, h))
				}
				l := record(narrow(gtx, sz.X), u.label(14, s, col, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
				l.at(gtx, (sz.X-l.size.X)/2, (sz.Y-l.size.Y)/2)
				return D{Size: sz}
			})
		})
	}
	w := gtx.Constraints.Max.X
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			d := layout.Flex{}.Layout(gtx, tab(0, "Settings", !f.trying), tab(1, "Try it", f.trying))
			line := gtx.Dp(2)
			fillRect(gtx, image.Rect(0, d.Size.Y-max(1, gtx.Dp(1)), w, d.Size.Y), p.Divider)
			at := float32(0)
			if f.trying {
				at = 1
			}
			x := int(u.follows.step(gtx, "flow:tabs", at, durSlide) * float32(w/2))
			fillRect(gtx, image.Rect(x, d.Size.Y-line, x+w/2, d.Size.Y), p.Green)
			return d
		}),
		layout.Flexed(1, func(gtx C) D {
			if f.trying {
				return u.flowTry(gtx, f)
			}
			var rows []layout.Widget
			if b := f.block(f.sel); b != nil {
				rows = u.flowBlockForm(gtx, f, b)
			} else {
				rows = u.flowOverview(gtx, f)
			}
			d := u.scrollList(gtx, &f.form, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
			f.read(gtx.Source.Focus().Tag)
			return d
		}))
}

// flowOverview is what the panel says with no block selected: what the flow
// still needs.
func (u *UI) flowOverview(gtx C, f *flowForm) []layout.Widget {
	p := u.pal
	var rows []layout.Widget
	add := func(top unit.Dp, w layout.Widget) {
		rows = append(rows, func(gtx C) D { return layout.Inset{Left: 20, Right: 20, Top: top}.Layout(gtx, w) })
	}
	text := "Click a block to fill it in. Drag the canvas to move around it."
	switch {
	case f.wire.from != 0:
		text = "This wire says what comes next. Press Delete, or its ✕, to take it away."
	case len(f.blocks) == 0:
		text = "What a block says and does is filled in here, once there is one."
	}
	add(18, u.label(13.5, text, p.TextSecondary, labelOpts{maxLines: 5}).Layout)
	if len(f.blocks) == 0 {
		return rows
	}
	var left []*flowBlock
	for _, b := range f.blocks {
		if f.problem(b) != "" {
			left = append(left, b)
		}
	}
	if len(left) == 0 {
		add(18, func(gtx C) D { return u.flowNote(gtx, icTick, p.Green, "Every block is ready.") })
		return append(rows, u.flowLog(gtx, f)...)
	}
	add(20, u.label(13, "Still to do", p.TextSecondary, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
	for _, b := range left {
		c := u.btn("flow:todo:" + itoa(b.id))
		if c.Clicked(gtx) {
			f.choose(b.id)
			f.reveal(b)
			break
		}
		rows = append(rows, func(gtx C) D {
			return clickable(gtx, c, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return background(gtx, mix(p.Dialog, p.Hover, u.hover(gtx, c)), 0, func(gtx C) D {
					return layout.Inset{Left: 20, Right: 20, Top: 9, Bottom: 9}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return u.flowTile(gtx, b.kind, 26) }),
							layout.Rigid(layout.Spacer{Width: 11}.Layout),
							layout.Flexed(1, func(gtx C) D {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(u.label(14, flowSpecs[b.kind].name, p.Text, labelOpts{maxLines: 1}).Layout),
									layout.Rigid(u.label(12.5, f.problem(b), p.AdminBadge, labelOpts{maxLines: 2}).Layout))
							}))
					})
				})
			})
		})
	}
	return append(rows, u.flowLog(gtx, f)...)
}

// flowLog is what a saved flow did lately, and deleting it.
func (u *UI) flowLog(gtx C, f *flowForm) []layout.Widget {
	p := u.pal
	if f.id == "" || u.bots == nil {
		return []layout.Widget{layout.Spacer{Height: 20}.Layout}
	}
	var rows []layout.Widget
	add := func(top unit.Dp, w layout.Widget) {
		rows = append(rows, func(gtx C) D { return layout.Inset{Left: 20, Right: 20, Top: top}.Layout(gtx, w) })
	}
	log := u.bots.Log(f.id)
	add(22, u.label(13, "What it did", p.TextSecondary, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
	if len(log) == 0 {
		add(8, u.label(12.5, "Nothing yet since the app started.", p.TextSecondary, labelOpts{maxLines: 2}).Layout)
	}
	for i := len(log) - 1; i >= max(0, len(log)-30); i-- { // the latest first
		l, col := log[i], p.Text
		if l.Bad {
			col = p.Danger
		}
		add(8, u.label(12.5, daytime.Format(l.At)+"  "+l.Text, col, labelOpts{maxLines: 4}).Layout)
	}
	c := u.btn("flow:remove")
	if c.Clicked(gtx) {
		u.flowDelete(f)
		return rows
	}
	add(24, func(gtx C) D {
		return clickable(gtx, c, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(icDelete, 18, p.Danger)),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(u.label(13.5, "Delete this flow", mix(p.Danger, p.Text, 0.25*u.hover(gtx, c)), labelOpts{weight: font.Medium}).Layout))
		})
	})
	return append(rows, layout.Spacer{Height: 20}.Layout)
}

// Trying a flow: a chat where nothing is sent, which follows the wires a
// block at a time.

// flowTryID begins the IDs of the messages in that chat.
const flowTryID = "flowtry:"

const (
	flowTryWho = "Rina Kartika"
	// flowPace is how long a block stays lit before the next one, and
	// maxFlowTry how many run without waiting for an answer: a flow that
	// leads back to itself never ends.
	flowPace   = 550 * time.Millisecond
	maxFlowTry = 100
)

type flowTry struct {
	say   widget.Editor
	list  widget.List
	sheet widget.List // the form, when it's taller than there's room
	items []flowTryItem
	n     int       // the messages so far, for their IDs
	at    int       // the block running, or waiting for an answer; 0 for none
	next  time.Time // when the one running is done, zero while it waits
	runs  int       // blocks run since the last answer
	vars  map[string]string
	path  map[flowLink]bool // the wires taken
	turns map[int]int       // Repeats' counts
	kept  map[string]string // what's set to be remembered
	tries int               // wrong answers to the question waiting
	trial *bot.Trial        // runs the code and opens the pages
	busy  bool              // it's running them
	fill  *formFill         // a form being filled in
	chat  model.Chat
}

// flowTryItem is a message in the chat, or a line about what happened.
type flowTryItem struct {
	msg   *model.Message
	block int              // whose buttons msg has
	ways  []model.IxAnswer // the answers it can get
	form  *model.IxForm    // the one msg's button opens
	ic    *icon.Icon
	text  string
	warn  bool
}

func (t *flowTry) reset() {
	t.end()
	t.items, t.at, t.next, t.vars, t.path, t.kept, t.fill = nil, 0, time.Time{}, nil, nil, nil, nil
}

func (t *flowTry) note(ic *icon.Icon, text string) {
	t.items = append(t.items, flowTryItem{ic: ic, text: text})
}

func (t *flowTry) warn(text string) {
	t.items = append(t.items, flowTryItem{ic: icInfo, text: text, warn: true})
}

// message adds a message to the chat, theirs or the bot's.
func (t *flowTry) message(u *UI, mine bool, text string) *flowTryItem {
	t.n++
	t.items = append(t.items, flowTryItem{msg: &model.Message{ID: flowTryID + itoa(t.n), ChatID: t.chat.ID, FromMe: mine,
		Text: text, Time: u.now(), Receipt: model.Read}})
	return &t.items[len(t.items)-1]
}

// begin starts the flow at a block that starts one.
func (t *flowTry) begin(u *UI, f *flowForm, b *flowBlock, vars map[string]string) {
	t.stop()
	t.vars, t.path, t.turns, t.runs = vars, map[flowLink]bool{}, map[int]int{}, 0
	maps.Copy(t.vars, t.kept)
	t.at = b.id
	t.follow(f, b, 0)
}

// follow goes on along a path of the block that just ran.
func (t *flowTry) follow(f *flowForm, b *flowBlock, port int) {
	t.fill = nil // the form of the message it leaves
	l, ok := f.link(b.id, port)
	if !ok {
		t.at, t.next = 0, time.Time{}
		s := "The flow ends here."
		if b.forks() && port < b.ways() {
			s = "Nothing is connected to “" + b.paths()[port] + "” yet, so it ends here."
		}
		t.note(icInfo, s)
		return
	}
	if t.path == nil {
		t.path = map[flowLink]bool{}
	}
	t.path[l] = true
	t.at, t.next, t.tries = l.to, f.now.Add(flowPace), 0
	f.reveal(f.block(l.to))
	if t.runs++; t.runs > maxFlowTry {
		t.at, t.next = 0, time.Time{}
		t.warn("It leads back to itself without waiting for anyone, so Try it stops here. Turned on, it goes on until you turn it off.")
	}
}

// flowTick runs the block whose turn it is.
func (u *UI) flowTick(gtx C, f *flowForm) {
	t := &f.try
	if t.at != 0 && f.block(t.at) == nil {
		t.at, t.next = 0, time.Time{} // it was deleted
	}
	for t.at != 0 && !t.next.IsZero() {
		if !gtx.Now.IsZero() && gtx.Now.Before(t.next) {
			gtx.Execute(op.InvalidateCmd{At: t.next})
			return
		}
		u.flowRun(f, f.block(t.at))
	}
}

// flowRun does in the chat what a block would do.
func (u *UI) flowRun(f *flowForm, b *flowBlock) {
	t := &f.try
	t.next = time.Time{}
	if b == nil {
		t.at = 0
		return
	}
	if s := b.missing(); s != "" {
		t.warn(flowSpecs[b.kind].name + " isn't ready: " + strings.ToLower(s[:1]) + s[1:] + ".")
		if b.forks() {
			t.at = 0
			return
		}
		t.follow(f, b, 0)
		return
	}
	d := b.data()
	if none := f.flow().Blanks(d, t.vars); len(none) > 0 {
		t.warn(flowSpecs[b.kind].name + ": " + bot.NoValues(none))
	}
	text := trimSpace(model.ExpandSnippet(b.text, t.vars))
	if port, note, ok := d.Decide(t.vars, t.turns, u.now()); ok {
		switch b.kind {
		case flowIf, flowHours:
			note = b.about(u) + "? " + note
		case flowSet:
			if b.keep != bot.KeepNow {
				if t.kept == nil {
					t.kept = map[string]string{}
				}
				t.kept[d.Saves()] = t.vars[d.Saves()]
			}
		default:
			note = flowSpecs[b.kind].name + ": " + note
		}
		t.note(flowSpecs[b.kind].ic, note)
		t.follow(f, b, port)
		return
	}
	chat := func(id string) string {
		if c := u.chatByID(id); c != nil {
			return c.Name
		}
		return "another chat"
	}
	switch b.kind {
	case flowSend:
		switch b.to {
		case bot.ToSender:
			t.note(icReplyPrivate, "Writes to them in private:")
		case bot.ToChosen:
			t.note(icForwardOne, "Writes in "+chat(b.chat)+":")
		}
		m := t.message(u, true, text).msg
		if b.quote && b.to == bot.ToChat {
			m.Quote = &model.Quote{ID: flowTryID + "0", Sender: flowTryWho, Text: t.vars["text"]}
		}
	case flowButtons, flowInteractive:
		draft, ways := d.Draft(t.vars)
		if ps := draft.Problems(); b.kind == flowInteractive && len(ps) > 0 && ps[0].Blocking {
			// What its values made of it: the flow ends there for real too.
			t.warn(flowSpecs[b.kind].name + ": the message wasn't sent. " + ps[0].Text)
			t.at = 0
			return
		}
		show := func(m *model.Message) {
			it := t.message(u, true, "")
			m.ID, m.ChatID, m.FromMe, m.Time, m.Receipt = it.msg.ID, it.msg.ChatID, true, it.msg.Time, it.msg.Receipt
			it.msg, it.block, it.ways = m, b.id, ways
			if draft.Type == model.IxTypeForm {
				it.form = &draft.Form
			}
		}
		if draft.Type == model.IxTypeCarousel {
			top, cards := draft.CarouselPreview(flowTryID)
			show(top)
			for _, c := range cards {
				show(c)
			}
		} else {
			show(draft.Preview(flowTryID, u.now()))
		}
		if len(ways) > 0 {
			return // until one is pressed
		}
	case flowAsk:
		t.message(u, true, text)
		return // until it's answered
	case flowFile:
		s := "Sends " + filepath.Base(b.path)
		if text != "" {
			s += ", with “" + text + "”"
		}
		t.note(icDocument, s)
	case flowPoll:
		m := t.message(u, true, text).msg
		m.Media, m.Poll = model.MediaPoll, &model.PollState{Max: 1}
		if b.multi {
			m.Poll.Max = 0
		}
		for _, o := range b.lines {
			m.Poll.Options = append(m.Poll.Options, model.PollOption{Name: trimSpace(model.ExpandSnippet(o, t.vars))})
		}
	case flowSnippet:
		t.note(icExtension, "Sends the snippet "+b.about(u))
	case flowForward:
		t.note(icForward, "Forwards their message to "+chat(b.chat))
	case flowReact:
		t.note(icReact, "Reacts with "+text)
	case flowWait:
		t.note(icClock, "Waits "+b.about(u))
	case flowWeb:
		s := "Reads "
		if b.post {
			s = "Sends to "
		}
		t.note(icPublic, s+b.about(u))
		u.flowTrial(f, b)
		return // until it's read
	case flowCode:
		t.note(icTerminal, "Runs your JavaScript")
		u.flowTrial(f, b)
		return // until it's done
	case flowRead, flowDelete, flowManage:
		t.note(flowSpecs[b.kind].ic, b.about(u))
	}
	t.follow(f, b, 0)
}

// end stops the code for good, and drops what it remembered.
func (t *flowTry) end() {
	if t.busy {
		t.at = 0
	}
	t.stop()
	if t.trial != nil {
		t.trial.Close()
		t.trial = nil
	}
}

// stop drops the code or page that's running.
func (t *flowTry) stop() {
	if t.trial != nil {
		t.trial.Stop()
	}
	t.busy = false
}

// flowTrial runs a block's code, or opens its page, and then goes on. What
// the code sends shows here alone.
func (u *UI) flowTrial(f *flowForm, b *flowBlock) {
	t := &f.try
	if t.trial == nil {
		dir := ""
		if f.id != "" && u.bots != nil {
			dir, _ = u.bots.Folder(f.id)
		}
		t.trial = &bot.Trial{Chat: t.chat, Me: u.me, Dir: dir, Do: u.slashDo}
		t.trial.Chat.IsGroup = slices.ContainsFunc(f.blocks, func(b *flowBlock) bool { return b.kind == flowMessage && b.where == bot.Groups })
		t.trial.Note = func(s string, bad bool) {
			if bad {
				t.warn(s)
			} else {
				t.note(icTerminal, s)
			}
		}
		t.trial.Show = func(m *model.Message) {
			if m.ChatID != t.chat.ID {
				name := "another chat"
				if c := u.chatByID(m.ChatID); c != nil {
					name = c.Name
				}
				t.note(icForwardOne, "Writes in "+name+":")
			}
			it := t.message(u, true, "")
			m.ID = it.msg.ID
			it.msg = m
		}
	}
	in := &model.Message{ID: flowTryID + "0", ChatID: t.chat.ID, Sender: flowTryWho, SenderID: "1009@lid", Text: t.vars["text"], Time: u.now()}
	for _, it := range slices.Backward(t.items) {
		if it.msg != nil && !it.msg.FromMe {
			in.ID = it.msg.ID
			break
		}
	}
	name, id := flowSpecs[b.kind].name, b.id
	t.busy = true
	t.trial.Run(b.data(), t.vars, in, func(port int, err error) {
		t.busy = false
		b := f.block(id)
		switch {
		case err != nil:
			t.at = 0
			t.warn(name + ": " + err.Error())
			t.note(icInfo, "The flow stops here.")
		case b == nil || port >= b.ways():
			t.at = 0
		default:
			t.follow(f, b, port)
		}
	})
}

// answered goes on along the path of the i-th answer to a block's message.
// form has what was filled in, when that's a form's.
func (t *flowTry) answered(f *flowForm, b *flowBlock, ways []model.IxAnswer, i int, form map[string][]string) {
	a := ways[i]
	if a.Form == nil {
		t.vars["button"], t.vars["button_id"] = a.Label, a.ID
	}
	for _, q := range a.Form {
		t.vars[q.ID] = q.Says(form[q.ID])
	}
	if a.Place {
		t.vars["lat"], t.vars["lng"], t.vars["place"] = "-6.1754", "106.8272", "Monas"
		t.vars["map"] = (&model.Location{Lat: -6.1754, Lng: 106.8272}).MapURL()
	}
	t.runs = 0
	t.follow(f, b, i)
}

// waiting are the ways to answer the message the flow waits at.
func (t *flowTry) waiting() []model.IxAnswer {
	for _, it := range slices.Backward(t.items) {
		if it.msg != nil && it.block == t.at && len(it.ways) > 0 {
			return it.ways
		}
	}
	return nil
}

// openForm opens the form the flow waits at.
func (t *flowTry) openForm() {
	for _, it := range slices.Backward(t.items) {
		if it.form != nil && it.block == t.at {
			t.fill = &formFill{}
			t.fill.set(it.form)
			return
		}
	}
}

// flowFormSent is someone sending the form they filled in.
func (u *UI) flowFormSent(f *flowForm) {
	t := &f.try
	answers, b, ways := t.fill.answers(), f.block(t.at), t.waiting()
	t.fill = nil
	i := slices.IndexFunc(ways, func(a model.IxAnswer) bool { return a.Form != nil })
	if b == nil || i < 0 || !t.next.IsZero() || t.busy {
		return
	}
	text := model.FormText(ways[i].Form, answers)
	t.vars["text"] = text
	if text == "" {
		text = "Sent the form without any answers"
	}
	t.message(u, false, text)
	t.answered(f, b, ways, i, answers)
}

// flowSay is someone writing in the chat.
func (u *UI) flowSay(f *flowForm, text string) {
	t := &f.try
	if text = trimSpace(text); text == "" {
		return
	}
	t.message(u, false, text)
	b := f.block(t.at)
	if b != nil && t.next.IsZero() && !t.busy {
		t.vars["text"] = text
		if b.kind == flowAsk {
			d := b.data()
			if !d.Accepts(text) {
				if t.tries++; t.tries < bot.MaxTries {
					t.message(u, true, d.Wrong(t.vars))
					return
				}
				t.note(icInfo, "Asked "+itoa(bot.MaxTries)+" times, it goes on along No answer")
				t.runs = 0
				t.follow(f, b, 1)
				return
			}
			if s := b.saves(); s != "" {
				t.vars[s] = text
			}
			t.runs = 0
			t.follow(f, b, 0)
			return
		}
		ways := t.waiting()
		if i := bot.Pressed(ways, "", text, false); i >= 0 {
			t.answered(f, b, ways, i, nil)
			return
		}
	}
	for _, b := range f.blocks {
		if b.kind != flowMessage || b.missing() != "" {
			continue
		}
		if hit := b.rule().Matches(text); hit != nil {
			t.begin(u, f, b, hit.Values(bot.Sample{Text: text, Sender: flowTryWho, SenderUser: flowTryWho, Chat: flowTryWho, Me: u.me, Now: u.now()}))
			return
		}
	}
	t.note(icInfo, "Nothing happens: no Message block fits this.")
}

// flowPressed is a click on a button in the chat. It reports false for a
// message of any other chat, and for a button that isn't an answer.
func (u *UI) flowPressed(m *model.Message, i int) bool {
	f := u.dialog.flow
	if !strings.HasPrefix(m.ID, flowTryID) || f == nil {
		return false
	}
	t, bt := &f.try, m.Buttons[i]
	place := bt.Kind == model.ButtonPhone && bt.Value == model.IxSendLocation.NativeName()
	switch {
	case bt.Kind == model.ButtonPhone && bt.Value == "form_message":
		if slices.ContainsFunc(t.items, func(it flowTryItem) bool { return it.msg == m && it.block == t.at }) {
			t.openForm()
		}
		return true
	case bt.Kind == model.ButtonList:
		u.toast("Pick one of its rows below the chat.")
		return true
	case bt.Kind != model.ButtonReply && !place:
		return false
	}
	for _, it := range t.items {
		if it.msg != m {
			continue
		}
		b := f.block(it.block)
		w := bot.Pressed(it.ways, bt.Value, bt.Label, place)
		if b == nil || w < 0 || w >= b.ways() {
			return true
		}
		u.flowAnswer(f, b, it.ways, w)
		break
	}
	return true
}

// flowAnswer is someone picking the i-th answer.
func (u *UI) flowAnswer(f *flowForm, b *flowBlock, ways []model.IxAnswer, i int) {
	t := &f.try
	if ways[i].Place {
		t.note(icLocation, flowTryWho+" sends a location")
	} else {
		t.message(u, false, ways[i].Label)
	}
	t.answered(f, b, ways, i, nil)
}

// flowTry is the chat, over the line that writes in it.
func (u *UI) flowTry(gtx C, f *flowForm) D {
	p, t := u.pal, &f.try
	t.chat.ID, t.chat.Name = "flowtry", flowTryWho
	if u.btn("flow:again").Clicked(gtx) {
		t.reset()
		u.requestFocus(&t.say)
	}
	sample := ""
	var others []*flowBlock // the starts that aren't messages
	for _, b := range f.blocks {
		switch b.kind {
		case flowMessage:
			if s := trySample(b.rule()); sample == "" && b.missing() == "" {
				sample = s
				if b.match == bot.Contains {
					sample = b.words()[0]
				}
			}
		case flowJoins, flowLeaves, flowReacted, flowClock:
			others = append(others, b)
		}
	}
	waits := f.block(t.at)
	if waits != nil && !t.next.IsZero() {
		waits = nil // it's running
	}
	hint := "Type a message"
	switch {
	case waits != nil && waits.kind == flowAsk:
		hint = "Type an answer"
	case sample != "":
		hint = sample
	}
	send := u.btn("flow:say").Clicked(gtx)
	for {
		ev, ok := t.say.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			send = true
		}
	}
	if send {
		s := t.say.Text()
		if trimSpace(s) == "" && hint == sample {
			s = sample
		}
		t.say.SetText("")
		u.flowSay(f, s)
		u.requestFocus(&t.say)
	}
	pills := []string{}
	var runs []func()
	if waits != nil && (waits.kind == flowAsk || waits.kind == flowInteractive) {
		pills = append(pills, "Don't answer")
		runs = append(runs, func() {
			t.note(icClock, "No answer after "+flowPatience[waits.unit])
			t.runs = 0
			t.follow(f, waits, waits.ways()-1)
		})
	}
	if waits != nil {
		// What the bubble's own buttons can't answer here.
		ways := t.waiting()
		for i, a := range ways {
			if a.Form != nil {
				pills = append(pills, "Fill in the form")
				runs = append(runs, t.openForm)
			}
			if a.Row || a.Place {
				pills = append(pills, cmp.Or(a.Label, "Choice "+itoa(i+1)))
				runs = append(runs, func() { u.flowAnswer(f, waits, ways, i) })
			}
		}
	}
	for _, b := range others {
		s := "Someone joins"
		vars := map[string]string{}
		for k, v := range (&bot.Hit{}).Values(bot.Sample{Sender: flowTryWho, SenderUser: flowTryWho, Chat: "Your group", Me: u.me, Now: u.now()}) {
			vars[k] = v
		}
		did := flowTryWho + " joins your group"
		switch b.kind {
		case flowLeaves:
			s, did = "Someone leaves", flowTryWho+" leaves your group"
		case flowReacted:
			e := cmp.Or(trimSpace(b.text), "❤️")
			s, did = "Reacts "+e, flowTryWho+" reacts with "+e
			vars["emoji"], vars["text"], vars["chat"] = e, "Hello!", flowTryWho
		case flowClock:
			s = "It's " + trimSpace(b.clock)
			vars["name"], vars["first"], vars["chat"] = "", "", ""
			if c := u.chatByID(b.chat); c != nil {
				vars["chat"] = c.Name
			}
			did = s
		}
		pills = append(pills, s)
		runs = append(runs, func() {
			t.note(flowSpecs[b.kind].ic, did)
			t.begin(u, f, b, vars)
		})
	}
	for i, run := range runs {
		if u.btn("flow:do:" + itoa(i)).Clicked(gtx) {
			run()
			break
		}
	}

	size := gtx.Constraints.Max
	whole := size
	wgtx := gtx
	wgtx.Constraints = layout.Exact(size)
	u.layoutWallpaper(wgtx)
	gtx.Constraints.Min = image.Point{}
	bar := record(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, p.Dialog, 0, func(gtx C) D {
			return layout.Inset{Left: 16, Right: 10, Top: 10, Bottom: 12}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						if len(pills) == 0 {
							return D{}
						}
						return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx C) D { return u.ixPills(gtx, "flow:do:", pills, -1) })
					}),
					layout.Rigid(u.label(12.5, "Pretend someone writes", p.TextSecondary, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
					layout.Rigid(func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, &t.say, hint, false) }),
							layout.Rigid(layout.Spacer{Width: 6}.Layout),
							layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("flow:say"), icSend, 36, 21, p.Green) }))
					}))
			})
		})
	})
	bar.at(gtx, 0, size.Y-bar.size.Y)
	size.Y = max(0, size.Y-bar.size.Y)
	if waits == nil {
		t.fill = nil
	}
	if t.fill != nil {
		// The form, over the chat's bottom.
		sheet := record(gtx, func(gtx C) D { return u.flowFillForm(gtx, f, size.Y*3/4) })
		sheet.at(gtx, 0, size.Y-sheet.size.Y)
		size.Y -= sheet.size.Y
	}
	gtx.Constraints = layout.Exact(size)
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	if len(t.items) == 0 {
		return layout.Inset{Left: 14, Right: 14, Top: 14}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			s := "Write a message below, as someone would, and see what the bot does. Code and web addresses really run, but nothing is sent to WhatsApp."
			if sample != "" {
				s = "Press Enter to write “" + sample + "”, as someone would, and see what the bot does. Code and web addresses really run, but nothing is sent to WhatsApp."
			}
			return u.ixNote(gtx, icInfo, p.TextSecondary, s)
		})
	}
	d := u.scrollList(gtx, &t.list, len(t.items)+1, func(gtx C, i int) D {
		gtx.Constraints.Min = image.Point{}
		if i == len(t.items) {
			return u.flowTryEnd(gtx)
		}
		return u.flowTryRow(gtx, &t.chat, &t.items[i], i == 0)
	})
	d.Size = whole
	return d
}

// flowFillForm is the form of the message the flow waits at, at most h tall.
func (u *UI) flowFillForm(gtx C, f *flowForm, h int) D {
	t := &f.try
	t.sheet.Axis = layout.Vertical
	pad := gtx.Dp(10)
	in := gtx
	in.Constraints = layout.Constraints{Max: image.Pt(max(0, gtx.Constraints.Max.X-2*pad), max(0, h-pad))}
	var sent, closed bool
	var tall int
	d := record(in, func(gtx C) D {
		return u.scrollList(gtx, &t.sheet, 1, func(gtx C, _ int) D {
			d, s, c := u.formSheet(gtx, "flow:form:", t.fill)
			sent, closed, tall = s, c, d.Size.Y
			return d
		})
	})
	d.size.Y = min(tall, in.Constraints.Max.Y)
	d.at(gtx, pad, 0)
	switch {
	case sent:
		u.flowFormSent(f)
	case closed:
		t.fill = nil
	}
	return D{Size: image.Pt(gtx.Constraints.Max.X, d.size.Y+pad)}
}

// flowTryEnd is what's under the chat's last line: starting over.
func (u *UI) flowTryEnd(gtx C) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	c := u.btn("flow:again")
	d := record(gtx, func(gtx C) D {
		return clickable(gtx, c, func(gtx C) D {
			l := record(gtx, u.label(12.5, "Start over", p.DateChipText, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
			sz := image.Pt(l.size.X+gtx.Dp(24), gtx.Dp(28))
			fillRRect(gtx, image.Rectangle{Max: sz}, sz.Y/2, mix(p.DateChip, p.Text, 0.08*u.hover(gtx, c)))
			l.at(gtx, gtx.Dp(12), (sz.Y-l.size.Y)/2)
			return D{Size: sz}
		})
	})
	d.at(gtx, (w-d.size.X)/2, gtx.Dp(6))
	return D{Size: image.Pt(w, d.size.Y+gtx.Dp(20))}
}

func (u *UI) flowTryRow(gtx C, c *model.Chat, it *flowTryItem, first bool) D {
	p := u.pal
	w, pad := gtx.Constraints.Max.X, gtx.Dp(12)
	top := gtx.Dp(4)
	if first {
		top = gtx.Dp(12)
	}
	gtx.Constraints.Max.X = w - 2*pad
	if it.msg == nil {
		col := p.TextSecondary
		if it.warn {
			col = p.AdminBadge
		}
		n := record(gtx, func(gtx C) D { return u.ixNote(gtx, it.ic, col, it.text) })
		n.at(gtx, pad, top)
		return D{Size: image.Pt(w, top+n.size.Y)}
	}
	maxW := (w - 2*pad) * 9 / 10
	gtx.Constraints.Max = image.Pt(maxW, gtx.Dp(3000))
	b := record(gtx, func(gtx C) D { return u.layoutBubble(gtx, c, it.msg, true, maxW) })
	x := pad
	if it.msg.FromMe {
		x = w - pad - b.size.X
	}
	b.at(gtx, x, top)
	return D{Size: image.Pt(w, top+b.size.Y+gtx.Dp(4))}
}

// showFlowPreview opens the editor for cmd/screenshot: the example, an
// empty canvas, a chat half way through it, a flow with an interactive
// message, that message in the builder, or a flow of many blocks.
func (u *UI) showFlowPreview(name string) {
	u.ShowPage("bots")
	u.flows.form = nil
	u.openFlow()
	u.dialog.anim.snap(true)
	f := u.dialog.flow
	switch name {
	case "flowempty":
		f.flowState, f.sel = flowState{}, 0
	case "flowtodo":
		// Blocks that need something, and nothing selected.
		f.add(flowWeb, image.Pt(0, 260))
		f.add(flowIf, image.Pt(260, 260))
		f.connect(5, 0, 6)
		f.sel = 0
	case "flowmessage", "flowbuilder":
		f.load(bot.Examples[flowShop].Bot.Flow)
		f.name.SetText(bot.Examples[flowShop].Bot.Name)
		f.tidy()
		f.whole = true
		for _, b := range f.blocks {
			if b.kind == flowInteractive {
				f.choose(b.id)
				if name == "flowbuilder" {
					u.flowWrite(f, b, 0)
				}
			}
		}
	case "flowmenu":
		b := f.blocks[len(f.blocks)-1]
		u.flowOffer(f, flowPick{from: b.id, at: b.at.Add(image.Pt(240, 0))}, layout.FPt(image.Pt(620, 120)))
		u.ctx.sub.key = "flowmore:" + itoa(int(flowDecides))
	case "flowtry":
		f.trying = true
		f.now = u.now()
		u.flowSay(f, "menu")
		u.flowRun(f, f.block(f.try.at))
		u.flowPressed(f.try.items[1].msg, 0)
		u.flowRun(f, f.block(f.try.at))
		f.sel = 0
	case "flowform": // a form being filled in where the flow is tried
		f.flowState = flowState{}
		start, ask, thanks := f.add(flowMessage, image.Point{}), f.add(flowInteractive, image.Pt(260, 0)), f.add(flowSend, image.Pt(520, 0))
		start.lines = []string{"order"}
		ask.msg = bot.NewInteractive(&model.InteractiveDraft{Type: model.IxTypeForm, Body: "What can we get you, {first}?", Form: model.IxForm{Button: "Order", Steps: []model.IxStep{
			{Kind: model.IxStepPills, ID: "dish", Label: "What would you like?", Options: []model.IxOption{{Title: "Noodles", Default: true, Follow: []model.IxStep{
				{ID: "heat", Label: "How hot?", Options: []model.IxOption{{Title: "Mild"}, {Title: "Hot"}}}}}, {Title: "Rice"}, {Title: "Soup"}}},
			{Kind: model.IxStepText, Label: "Where to?", Fields: []model.IxField{{Label: "Address", Required: true}}}}}})
		thanks.text = "{dish} it is! We'll bring it to {address}."
		f.connect(start.id, 0, ask.id)
		f.connect(ask.id, 0, thanks.id)
		f.choose(ask.id)
		f.whole, f.trying, f.now = true, true, u.now()
		u.flowSay(f, "order")
		u.flowRun(f, f.block(f.try.at))
		f.try.openForm()
	case "flowimport": // what importing a zip asks
		u.offerFlows([]bot.Shared{{Name: "Rock paper scissors", Flow: f.flow()}, {Name: "Guess the number", Flow: &bot.Flow{Blocks: []bot.Block{{Kind: bot.DoCode},
			{Kind: bot.DoWeb, Text: "https://example.com/{text}"}, {Kind: bot.DoDelete}}}}, {Name: "Weather", Flow: &bot.Flow{}}})
		u.dialog.anim.snap(true)
	case "flowmany":
		f.many(100)
		f.sel = 0
	default: // "flow-choose": the form of a kind of block
		id, _ := strings.CutPrefix(name, "flow-")
		if k, ok := flowKindOf(bot.BlockKind(id)); ok {
			b := f.add(k, image.Pt(500, 260))
			f.connect(f.blocks[2].id, 0, b.id)
			f.choose(b.id)
			f.whole = true
		}
	}
}

// many fills the canvas with a tree of n blocks, for measuring.
func (f *flowForm) many(n int) {
	f.flowState = flowState{}
	kinds := []flowKind{flowButtons, flowSend, flowAsk, flowReact, flowIf, flowWait, flowWeb, flowSend, flowCode, flowFile}
	first := f.add(flowMessage, image.Point{})
	first.lines = []string{"menu"}
	for i, from := 1, 0; i < n; i++ {
		b := f.add(kinds[i%len(kinds)], image.Point{})
		if b.text == "" {
			b.text = "Block " + itoa(i) + " says something that takes two lines"
		}
		for f.free(f.blocks[from]) < 0 {
			from++
		}
		a := f.blocks[from]
		f.connect(a.id, f.free(a), b.id)
	}
	f.tidy()
	f.undo = nil
	clear(f.slides)
}
