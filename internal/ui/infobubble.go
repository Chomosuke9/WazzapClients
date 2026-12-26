package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A chat's docs and links in its info panel, as WhatsApp Web shows them:
// each one is its message's bubble (with the sender's name and tag in a
// group), a divider between them. A link's carries a "Sender ▸ chat" line
// with its time over the bubble. Clicking the message goes to it in the
// chat; the file's card opens the file and the link's card the link, and
// a picture opens in the viewer (infomedia.go's tiles).
//
// Measured on WhatsApp Web's panel at 1.5616 px/dp.

const (
	infoBubbleX     = 72  // dp from the panel's edge to a bubble (its tail hangs left of it)
	infoBubbleDocW  = 323 // a document's bubble
	infoBubbleLinkW = 339 // the widest a link's bubble gets
	infoBubbleWideW = 275 // a link with a big picture
)

// infoGalleryClick goes to message m in the chat, or picks it in select mode.
func (u *UI) infoGalleryClick(g *galleryState, m *model.Message) {
	if g.selecting {
		u.galleryClick(g, m)
		if len(g.picked) == 0 {
			g.selecting = false
		}
		return
	}
	u.jumpTo(m.ID)
}

// infoGalleryPick is the checkbox beside a message: it starts select mode.
func (u *UI) infoGalleryPick(g *galleryState, m *model.Message) {
	g.selecting = true
	u.galleryClick(g, m)
	if len(g.picked) == 0 {
		g.selecting = false
	}
}

// infoBubbleRow draws m as a row of the panel. The row itself goes to the
// message; the card inside it, drawn after (on top), opens its file or link.
func (u *UI) infoBubbleRow(gtx C, g *galleryState, m *model.Message) D {
	p := u.pal
	key := g.keys + "gal:m:" + galleryKey(m)
	row, chk := u.btn(key), u.btn(key+":chk")
	if row.Clicked(gtx) {
		u.infoGalleryClick(g, m)
	}
	if chk.Clicked(gtx) {
		u.infoGalleryPick(g, m)
	}
	gtx.Constraints.Min = image.Point{}
	mid := 0
	body := record(gtx, func(gtx C) D { return u.infoRowBody(gtx, g, m, &mid) })
	sz := image.Pt(gtx.Constraints.Max.X, body.size.Y)

	// The whole row lights up under the pointer, over its cards too.
	hovered := u.hoverArea(gtx, key, sz)
	if h := u.hoverOn(gtx, row, hovered); h > 0 {
		fillRect(gtx, image.Rectangle{Max: sz}, faded(p.RowHover, h))
	}
	picked := g.selecting && g.pickedAt(m) >= 0
	if picked {
		fillRect(gtx, image.Rectangle{Max: sz}, withAlpha(p.Green, 0x24))
	}
	// The divider under each, from 40 dp in.
	fillRect(gtx, image.Rect(gtx.Dp(40), sz.Y-max(1, gtx.Dp(1)), sz.X, sz.Y), p.Divider)
	rg := gtx
	rg.Constraints = layout.Exact(sz)
	clickable(rg, row, func(gtx C) D { return D{Size: sz} })
	body.at(gtx, 0, 0)

	// The checkbox that shows under the pointer, and stays in select mode.
	if hovered || g.selecting || chk.Hovered() {
		box := gtx.Dp(36)
		ic, col := icCheckBoxEmpty, p.TextSecondary
		if picked {
			ic, col = icCheckBox, p.Green
		}
		t := op.Offset(image.Pt(gtx.Dp(7), mid-box/2)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Exact(image.Pt(box, box))
		clickable(cg, chk, func(gtx C) D { return centerIn(gtx, box, iconW(ic, 24, col)) })
		t.Pop()
	}
	return D{Size: sz}
}

// infoRowBody lays out a row's header and bubble, and says where the
// bubble's middle is.
func (u *UI) infoRowBody(gtx C, g *galleryState, m *model.Message, mid *int) D {
	w := gtx.Constraints.Max.X
	c := u.chatByID(g.chatID)
	if c == nil {
		c = u.selected
	}
	if c == nil {
		return D{Size: image.Pt(w, 0)}
	}
	y := gtx.Dp(9)
	if g.tab == model.GalleryLinks {
		y = gtx.Dp(8)
		h := record(gtx, func(gtx C) D { return u.infoLinkHeader(gtx, m) })
		h.at(gtx, 0, y)
		y += h.size.Y + gtx.Dp(8)
	}
	avail := w - gtx.Dp(infoBubbleX) - gtx.Dp(16)
	bub := record(gtx, func(gtx C) D { return u.infoBubble(gtx, g, c, m, avail) })
	bub.at(gtx, gtx.Dp(infoBubbleX), y)
	*mid = y + bub.size.Y/2
	return D{Size: image.Pt(w, y+bub.size.Y+gtx.Dp(22))}
}

// infoBubble draws m's bubble, at most maxW wide.
func (u *UI) infoBubble(gtx C, g *galleryState, c *model.Chat, m *model.Message, maxW int) D {
	p := u.pal
	out := m.FromMe
	bg, quoteBg, textCol, secondary := p.BubbleIn, p.QuoteIn, p.Text, p.TextSecondary
	meta := p.MetaIn
	if out {
		bg, quoteBg, textCol, secondary = p.BubbleOut, p.QuoteOut, p.TextOut, p.SecondaryOut
		meta = p.MetaOut
	}
	docs := g.tab == model.GalleryDocs
	card := !docs && hasLinkCard(m)
	wide := card && wideLink(m)
	padL, padR, padT := gtx.Dp(9), gtx.Dp(8), gtx.Dp(8)

	// The bubble's width: a document's is fixed, a link with a preview is
	// as wide as it gets (its card fills it), and a bare link is as wide as
	// its text.
	boxW := min(maxW, gtx.Dp(infoBubbleLinkW))
	cardInset := gtx.Dp(3)
	switch {
	case docs:
		boxW = min(maxW, gtx.Dp(infoBubbleDocW))
	case wide:
		boxW = min(maxW, gtx.Dp(infoBubbleWideW))
		cardInset = gtx.Dp(6)
	}
	inner := boxW - padL - padR
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Max: image.Pt(inner, 1<<20)}
	fixed := docs || card
	contentW := 0
	if fixed {
		contentW = inner
	}

	// The parts, measured first.
	metaP := record(cgtx, func(gtx C) D { return u.infoBubbleMeta(gtx, g.tab, m, meta) })
	var sender part
	if c.IsGroup && !out {
		sender = record(cgtx, func(gtx C) D { return u.infoSender(gtx, m, secondary) })
		contentW = max(contentW, sender.size.X)
	}
	var fwd part
	if m.Forwarded && m.Kind != model.KindDeleted {
		fwd = record(cgtx, func(gtx C) D { return u.forwardedLabel(gtx, m, textCol, secondary) })
		contentW = max(contentW, fwd.size.X)
	}
	cardW := boxW - 2*cardInset
	var cd part
	switch {
	case docs:
		cd = record(cgtx, func(gtx C) D { return u.infoDocCard(gtx, g, m, cardW, quoteBg, textCol, secondary) })
	case card:
		cd = record(cgtx, func(gtx C) D {
			key := g.keys + "link:" + galleryKey(m)
			if g.selecting {
				key = ""
			}
			return u.linkCard(gtx, m, cardW, 6, quoteBg, textCol, secondary, false, true, key)
		})
	}
	text := ""
	if docs {
		text = attachmentCaption(m)
	} else {
		text = m.Text
	}
	text = u.shownText(m, text)
	if cut, more := readMore(text, 0); more {
		text = cut + "…"
	}
	const textSize = unit.Sp(13.5)
	var body part
	if strings.TrimSpace(text) != "" {
		o := richOpts{links: g.keys + "gal:" + m.ID, mentions: m}
		if !out {
			o.pills = pillMe
		}
		o.suffix = u.metaSpacer(gtx, textSize, metaP.size.X)
		body = record(cgtx, func(gtx C) D { return u.layoutRich(gtx, text, textSize, textCol, secondary, o) })
		contentW = max(contentW, body.size.X)
	} else {
		contentW = max(contentW, metaP.size.X)
	}

	// Place everything, then paint the bubble behind it.
	macro := op.Record(gtx.Ops)
	y := 0
	if sender.size.Y == 0 && fwd.size.Y == 0 && cd.size.Y > 0 {
		y = cardInset - padT // a card starts 3 dp from the top
	}
	if sender.size.Y > 0 {
		sender.at(gtx, 0, y)
		y += sender.size.Y
	}
	if fwd.size.Y > 0 {
		fwd.at(gtx, 0, y)
		y += fwd.size.Y + gtx.Dp(2)
	}
	if cd.size.Y > 0 {
		if sender.size.Y > 0 || fwd.size.Y > 0 {
			y += gtx.Dp(3)
		}
		cd.at(gtx, cardInset-padL, y)
		y += cd.size.Y
	}
	padB := gtx.Dp(8)
	switch {
	case body.size.Y > 0:
		if cd.size.Y > 0 {
			y += gtx.Dp(5)
		}
		body.at(gtx, 0, y)
		y += body.size.Y
		metaP.at(gtx, contentW-metaP.size.X, y-metaP.size.Y+gtx.Dp(4))
	default:
		y += gtx.Dp(3)
		metaP.at(gtx, contentW-metaP.size.X, y)
		y += metaP.size.Y
		padB = gtx.Dp(6)
	}
	content := macro.Stop()

	w := contentW + padL + padR
	if wide {
		w = boxW
	}
	h := y + padT + padB
	u.paintBubble(gtx, w, h, bg, out, true)
	t := op.Offset(image.Pt(padL, padT)).Push(gtx.Ops)
	content.Add(gtx.Ops)
	t.Pop()
	return D{Size: image.Pt(w, h)}
}

// infoSender is a group member's name in their color, with the tag they gave
// themselves under it, as a line of text. Someone with no name shows their
// number in the quiet color.
func (u *UI) infoSender(gtx C, m *model.Message, secondary color.NRGBA) D {
	var rows []layout.FlexChild
	switch {
	case m.Sender != "":
		col := u.senderColor(m.ChatID, m.SenderID, m.Sender)
		rows = append(rows, layout.Rigid(u.label(12.5, m.Sender, col, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout))
	case m.SenderPhone != "":
		rows = append(rows, layout.Rigid(u.label(12, m.SenderPhone, secondary, labelOpts{maxLines: 1}).Layout))
	}
	if m.SenderLabel != "" {
		rows = append(rows, layout.Rigid(u.label(12, m.SenderLabel, secondary, labelOpts{maxLines: 1}).Layout))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

// infoDocCard is a document's card, w wide: the first page's picture when
// the message has one, then the file's icon, name and what it is. A click
// on it opens the file (downloading it first, as in the chat).
func (u *UI) infoDocCard(gtx C, g *galleryState, m *model.Message, w int, cardBg, textCol, secondary color.NRGBA) D {
	open := u.btn(g.keys + "doc:" + galleryKey(m))
	if open.Clicked(gtx) && !g.selecting {
		u.openDocument(m)
	}
	r := gtx.Dp(6)
	thumbH := 0
	if len(m.Thumb) > 0 {
		thumbH = gtx.Dp(96)
	}

	// The file's row: icon, name (two lines) and info, 12 dp around.
	pad := gtx.Dp(12)
	iw, ih := gtx.Dp(24), gtx.Dp(28)
	nameX := pad + gtx.Dp(7) + iw + gtx.Dp(10)
	tg := gtx
	tg.Constraints = layout.Constraints{Max: image.Pt(max(0, w-pad-nameX), 1<<20)}
	name := first(m.FileName, plainText(m.Text), "Document")
	nm := record(tg, u.label(13.5, name, textCol, labelOpts{maxLines: 2}).Layout)
	info := record(tg, u.label(12, docInfo(m), secondary, labelOpts{maxLines: 1}).Layout)
	textH := nm.size.Y + gtx.Dp(3) + info.size.Y
	rowH := max(textH, ih) + 2*pad
	h := thumbH + rowH
	sz := image.Pt(w, h)

	fillRRect(gtx, image.Rectangle{Max: sz}, r, cardBg)
	if thumbH > 0 {
		pr := image.Rect(0, 0, w, thumbH)
		func() {
			defer clip.RRect{Rect: pr, NW: r, NE: r}.Push(gtx.Ops).Pop()
			if img := u.messageImage(m, w); img != nil && img.state == imgReady {
				paintCover(gtx, img.op, img.size, pr)
			} else {
				fillRect(gtx, pr, u.pal.Hover)
			}
		}()
	}
	cg := gtx
	cg.Constraints = layout.Exact(sz)
	clickable(cg, open, func(gtx C) D {
		if a := u.hover(gtx, open); a > 0 {
			fillRRect(gtx, image.Rectangle{Max: sz}, r, faded(mix(cardBg, textCol, 0.08), a))
		}
		return D{Size: sz}
	})

	// A page with a folded corner, in the color of the file's type.
	ext := fileExt(m)
	col := fileColor(ext)
	if ext == "PDF" {
		col = rgb(0xbf1033) // WhatsApp Web's deeper red
	}
	ix, iy := pad+gtx.Dp(7), thumbH+(rowH-ih)/2
	fillRRect(gtx, image.Rect(ix, iy, ix+iw, iy+ih), gtx.Dp(3), col)
	fold := gtx.Dp(7)
	fillRect(gtx, image.Rect(ix+iw-fold, iy, ix+iw, iy+fold), cardBg)
	fillRRect(gtx, image.Rect(ix+iw-fold, iy, ix+iw, iy+fold), gtx.Dp(2), mix(col, rgb(0xffffff), 0.45))
	if ext != "" {
		lg := gtx
		lg.Constraints = layout.Constraints{Max: image.Pt(iw, ih)}
		lbl := record(lg, u.label(7.5, ext, rgb(0xffffff), labelOpts{weight: font.Bold, maxLines: 1}).Layout)
		lbl.at(gtx, ix+(iw-lbl.size.X)/2, iy+ih-lbl.size.Y-gtx.Dp(3))
	}
	ty := thumbH + (rowH-textH)/2
	nm.at(gtx, nameX, ty)
	info.at(gtx, nameX, ty+nm.size.Y+gtx.Dp(3))
	return D{Size: sz}
}

// infoBubbleMeta is a document's date, or a link's time, and the ticks.
func (u *UI) infoBubbleMeta(gtx C, tab model.GalleryKind, m *model.Message, meta color.NRGBA) D {
	p := u.pal
	gtx.Constraints.Min = image.Point{}
	when := daytime.Format(m.Time.In(u.now().Location()))
	if tab == model.GalleryDocs {
		when = shortDate(m.Time.In(u.now().Location()))
	}
	ch := []layout.FlexChild{layout.Rigid(u.label(11.5, when, meta, labelOpts{maxLines: 1}).Layout)}
	if m.FromMe && m.Kind != model.KindDeleted {
		ic, tc := receiptIcon(m.Receipt, p, true)
		if m.Receipt != model.Read && m.Receipt != model.Failed {
			tc = meta
		}
		ch = append(ch, layout.Rigid(layout.Spacer{Width: 3}.Layout), layout.Rigid(iconW(ic, 17, tc)))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, ch...)
}

// infoLinkHeader is the line over a link's bubble: the sender's picture,
// "sender ▸ chat", the time and a chevron.
func (u *UI) infoLinkHeader(gtx C, m *model.Message) D {
	p := u.pal
	who := u.galleryWho(m)
	chat := ""
	if ch := u.chatByID(m.ChatID); ch != nil {
		chat = plainText(ch.Name)
	}
	id, name := m.SenderID, who
	switch {
	case m.FromMe:
		id, name = u.meID, u.me
	case id == "":
		id = m.ChatID
	}
	return layout.Inset{Left: 13, Right: 8}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.drawAvatar(gtx, id, name, avatarPerson, 25) }),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(u.label(14, who, p.Text, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(func(gtx C) D { return u.infoTriangle(gtx, p.TextSecondary) }),
			layout.Flexed(1, u.label(14, chat, p.Text, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(u.label(12, listTime(m.Time, u.now()), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(iconW(icChevronRight, 20, p.TextSecondary)),
		)
	})
}

// infoTriangle is the small right-pointing triangle between a sender and
// the chat's name.
func (u *UI) infoTriangle(gtx C, col color.NRGBA) D {
	w, h := gtx.Dp(10), gtx.Dp(8)
	tw, th := float32(gtx.Dp(3.5)), float32(gtx.Dp(6))
	x, y := float32(w)/2-tw/2, (float32(h)-th)/2
	var path clip.Path
	path.Begin(gtx.Ops)
	path.MoveTo(f32.Pt(x, y))
	path.LineTo(f32.Pt(x+tw, y+th/2))
	path.LineTo(f32.Pt(x, y+th))
	path.Close()
	paint.FillShape(gtx.Ops, col, clip.Outline{Path: path.End()}.Op())
	return D{Size: image.Pt(w, h)}
}

// docBadge is a document's coloured square with its type.
func (u *UI) docBadge(gtx C, m *model.Message, dp int) D {
	ext := fileExt(m)
	sz := gtx.Dp(unit.Dp(dp))
	fillRRect(gtx, image.Rect(0, 0, sz, sz), gtx.Dp(6), fileColor(ext))
	if ext == "" {
		return centerIn(gtx, sz, iconW(icDocumentFill, unit.Dp(float32(dp)*0.55), rgb(0xffffff)))
	}
	return centerIn(gtx, sz, u.label(10.5, ext, rgb(0xffffff), labelOpts{weight: font.Bold, maxLines: 1}).Layout)
}
