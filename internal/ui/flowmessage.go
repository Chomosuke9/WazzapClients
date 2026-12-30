package ui

import (
	"image"
	"reflect"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The interactive messages a flow sends are written in the Interactive
// message builder (interactivenew.go), which opens over the flow editor. A
// block's paths are the answers its message can get.

// flowMessageAbout says on the canvas what a message says.
func flowMessageAbout(d *model.InteractiveDraft) string {
	if t := strings.Join(strings.Fields(d.Body), " "); t != "" {
		return t
	}
	return d.Type.Label()
}

// flowMessageRows are the form of an Interactive message: what it says so
// far, and the way to the builder.
func (u *UI) flowMessageRows(gtx C, f *flowForm, b *flowBlock, add func(top, bottom unit.Dp, w layout.Widget), title, note func(string)) {
	p := u.pal
	if b.msg == nil {
		title("What to send")
		for i, t := range model.IxTypes {
			key := "flow:msgtype:" + itoa(i)
			if u.btn(key).Clicked(gtx) {
				u.flowWrite(f, b, t)
			}
			add(0, 0, func(gtx C) D { return u.ixLink(gtx, key, t.Label()) })
		}
		note("It opens the Interactive message builder. Each button and each row of a list gets a way on of its own, and a form's answers are kept for the blocks after it.")
		return
	}
	title("Message")
	if u.btn("flow:msg").Clicked(gtx) {
		u.flowWrite(f, b, b.msg.Draft.Type)
	}
	add(8, 0, func(gtx C) D { return u.flowMessageShown(gtx, b) })
	add(6, 0, func(gtx C) D {
		c := u.btn("flow:msg")
		return clickable(gtx, c, func(gtx C) D {
			return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(iconW(icEdit, 18, p.Green)),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(u.label(14, "Edit the message", mix(p.Green, p.Text, 0.2*u.hover(gtx, c)), labelOpts{maxLines: 1}).Layout))
			})
		})
	})
	switch t := b.msg.Draft.Type; {
	case t == model.IxTypePayment:
		note("The flow goes on at once: WhatsApp doesn't say whether anyone paid.")
	case !b.forks():
		note("Nothing in it can be answered, so the flow goes on at once. Quick replies, lists and forms can.")
	case t == model.IxTypeForm:
		var names []string
		for _, k := range b.keeps() {
			names = append(names, "{"+k+"}")
		}
		note("It waits for the form. The blocks after it have the answers as " + strings.Join(names, ", ") + ", and all of them as {text}.")
		note("In a group, answers from phones come to you in private, and those from WhatsApp Web go to the group. The flow takes both, and goes on in the group: to answer someone alone, send to “Them, in private”.")
	}
	if !b.msg.Draft.Type.Offered() {
		return
	}
	r, g := b.msg.Draft.Reach(false), b.msg.Draft.Reach(true)
	ic, col, s := icTick, p.Green, "Shows in every WhatsApp app"
	if !r.Full() || !g.Full() {
		ic, col, s = icInfo, p.AdminBadge, "Some WhatsApp apps don't show it. The builder says which."
	}
	add(10, 0, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(iconW(ic, 18, col)),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Flexed(1, u.label(13, s, p.Text, labelOpts{maxLines: 3}).Layout))
	})
}

// flowMessageShown is a block's message as the chat draws it.
func (u *UI) flowMessageShown(gtx C, b *flowBlock) D {
	d := &b.msg.Draft
	id := "flowmsg" + itoa(b.id) + ":" + itoa(b.msgPic)
	m, n := d.Preview(id, u.now()), 0
	if d.Type == model.IxTypeCarousel {
		var cards []*model.Message
		m, cards = d.CarouselPreview(id)
		n = len(cards)
	}
	m.Time, m.Receipt, m.ChatID = u.now(), model.Read, "flowmsg"
	c := &model.Chat{ID: "flowmsg"}
	w, pad := gtx.Constraints.Max.X, gtx.Dp(10)
	bg := gtx.Disabled()
	bg.Constraints = layout.Constraints{Max: image.Pt(w-2*pad, gtx.Dp(2000))}
	bub := record(bg, func(gtx C) D { return u.layoutBubble(gtx, c, m, true, w-2*pad) })
	h := bub.size.Y + 2*pad
	var more part
	if n > 0 {
		more = record(narrow(gtx, w-2*pad), func(gtx C) D {
			return u.ixNote(gtx, icImage, u.pal.TextSecondary, itoa(n)+" cards under it")
		})
		h += more.size.Y + pad/2
	}
	fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(10), u.flowBg())
	bub.at(gtx, w-pad-bub.size.X, pad)
	if n > 0 {
		more.at(gtx, pad, pad*3/2+bub.size.Y)
	}
	return D{Size: image.Pt(w, h)}
}

// flowWrite opens the builder over the editor, for a block's message. A new
// one is of type t.
func (u *UI) flowWrite(f *flowForm, b *flowBlock, t model.IxType) {
	d := &u.dialog
	d.ix = ixState{}
	ix := &d.ix
	u.ixInit(ix)
	f.writing = b.id
	if b.msg != nil {
		d := b.msg.Draft.Clone()
		d.Answers() // each answer keeps its ID, whatever becomes of the others
		ix.load(d)
	} else {
		ix.setType(t)
	}
	u.requestFocus(&ix.body)
	if !ix.typ.Offered() {
		u.requestFocus(nil)
	}
	// The pictures' previews aren't kept.
	kinds := map[string]bool{}
	want := func(k model.IxHeaderKind, file string, thumb []byte) {
		if k == model.IxHeaderImage && file != "" && thumb == nil {
			kinds[file] = true
		}
	}
	want(ix.header, ix.file, ix.thumb)
	for _, c := range ix.cards {
		want(c.header, c.file, c.thumb)
	}
	for file := range kinds {
		bots := u.bots
		u.slashDo(func() func() {
			at := file
			if bots != nil {
				at = bots.Here(file)
			}
			thumb := smallJPEG(at, 480)
			return func() {
				if f.writing != b.id || thumb == nil {
					return
				}
				u.ixPics++
				if ix.file == file && ix.thumb == nil {
					ix.thumb, ix.pic = thumb, u.ixPics
				}
				for _, c := range ix.cards {
					if c.file == file && c.thumb == nil {
						u.ixPics++
						c.thumb, c.pic = thumb, u.ixPics
					}
				}
			}
		})
	}
}

// flowWritten closes the builder and gives the block what it holds. The
// wires stay with the answers they left from.
func (u *UI) flowWritten(f *flowForm) {
	b := f.block(f.writing)
	f.writing = 0
	u.closePicker()
	d := u.dialog.ix.draft()
	u.dialog.ix = ixState{}
	u.requestFocus(&f.input)
	if b == nil {
		return
	}
	// Only what its type sends is kept.
	switch d.Type {
	case model.IxTypeList, model.IxTypeForm, model.IxTypePayment:
		d.Buttons = nil
	}
	if d.Type != model.IxTypeList {
		d.List = model.IxButton{}
	}
	if d.Type != model.IxTypeOffer {
		d.Offer = model.IxOffer{}
	}
	var was *model.InteractiveDraft
	last := 0
	if b.msg != nil {
		was = b.msg.Draft.Clone()
		for _, a := range was.Answers() {
			last = max(last, model.IxMadeID(a.ID))
		}
	}
	d.AnswersAfter(last)
	n := bot.NewInteractive(d)
	if was != nil && sameDraft(was, d) || b.msg == nil && d.Type == model.IxTypeButtons && strings.TrimSpace(d.Body) == "" {
		if b.msg != nil {
			b.msg = n // with its pictures, perhaps
		}
		return
	}
	f.push()
	u.ixPics++
	b.msgPic = u.ixPics
	f.rewire(b, n)
}

// sameDraft reports whether two messages are the same but for their
// previews.
func sameDraft(a, b *model.InteractiveDraft) bool {
	x, err1 := bot.NewInteractive(a).MarshalJSON()
	y, err2 := bot.NewInteractive(b).MarshalJSON()
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// rewire gives b another message, and leads each wire from where its answer
// is now.
func (f *flowForm) rewire(b *flowBlock, msg *bot.Interactive) {
	was, now := b.msg.Answers(), msg.Answers()
	b.msg = msg
	to := make(map[int]int, len(was)+1)
	used := map[int]bool{}
	match := func(same func(a, n model.IxAnswer) bool) {
		for i, a := range was {
			if _, ok := to[i]; ok {
				continue
			}
			for j, n := range now {
				if !used[j] && same(a, n) {
					to[i], used[j] = j, true
					break
				}
			}
		}
	}
	match(func(a, n model.IxAnswer) bool { return reflect.DeepEqual(a, n) })
	match(func(a, n model.IxAnswer) bool { // renamed
		return a.ID == n.ID && a.Row == n.Row && a.Place == n.Place && (a.Form == nil) == (n.Form == nil)
	})
	match(func(a, n model.IxAnswer) bool { return a.Label == n.Label }) // of another type now
	switch {
	case len(was) > 0 && len(now) > 0:
		to[len(was)] = len(now) // No answer
	case len(was) == 0:
		to[0] = 0
	}
	var links []flowLink
	for _, l := range f.links {
		if l.from == b.id {
			port, ok := to[l.port]
			if !ok {
				continue
			}
			l.port = port
		}
		links = append(links, l)
	}
	f.links, f.wire = links, flowLink{}
	f.trim(b)
}

// trim takes out the wires from paths b has no longer.
func (f *flowForm) trim(b *flowBlock) {
	n := b.ways()
	f.links = slices.DeleteFunc(f.links, func(l flowLink) bool { return l.from == b.id && l.port >= n })
	if f.wire.from == b.id && f.wire.port >= n {
		f.wire = flowLink{}
	}
}

// addLine gives b one more word, button or way. Otherwise stays last.
func (f *flowForm) addLine(b *flowBlock) {
	f.push()
	if b.kind == flowChoose {
		for i, l := range f.links {
			if l.from == b.id && l.port == len(b.lines) {
				f.links[i].port++
			}
		}
		f.wire = flowLink{}
	}
	b.lines = append(b.lines, "")
	f.fields.load(b)
}

// layoutFlowWriter draws the builder over the editor.
func (u *UI) layoutFlowWriter(gtx C, f *flowForm) {
	p := u.pal
	size := gtx.Constraints.Max
	focusTrap(gtx)
	c := noFocus(u.btn("flow:scrim"))
	if c.Clicked(gtx) {
		u.flowWritten(f)
		return
	}
	all := gtx
	all.Constraints = layout.Exact(size)
	c.Layout(all, func(gtx C) D {
		fillRect(gtx, image.Rectangle{Max: size}, p.Scrim)
		return D{Size: size}
	})
	gtx.Constraints.Min = image.Point{}
	m := record(gtx, u.interactivePanel)
	if f.writing == 0 {
		return
	}
	at := size.Sub(m.size).Div(2)
	defer op.Offset(at).Push(gtx.Ops).Pop()
	bg := gtx
	bg.Constraints = layout.Exact(m.size)
	noFocus(u.btn("flow:writer")).Layout(bg, func(gtx C) D {
		fillRRect(gtx, image.Rectangle{Max: m.size}, gtx.Dp(16), p.Dialog)
		return D{Size: m.size}
	})
	m.at(gtx, 0, 0)
}
