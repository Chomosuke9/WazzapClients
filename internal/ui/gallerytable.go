package ui

import (
	"image"
	"net/url"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The Media panel's Docs and Links tabs as WhatsApp Web lays them out: a
// table of the item (Doc or Link), its message (Caption or Message) and
// who sent it, with buttons at each row's end (P03, P04).

// galleryCols are the table's column edges, as fractions of its width:
// the item, the message, who sent it, then the buttons.
var galleryCols = [3]float32{0.44, 0.73, 0.92}

// galleryTableHead is the row of column names over the table.
func (u *UI) galleryTableHead(gtx C, tab model.GalleryKind) D {
	p := u.pal
	names := [3]string{"Doc", "Caption", "Sent by"}
	if tab == model.GalleryLinks {
		names = [3]string{"Link", "Message", "Sent by"}
	}
	w, h := gtx.Constraints.Max.X, gtx.Dp(40)
	padX := gtx.Dp(30)
	x := [3]int{padX, int(float32(w) * galleryCols[0]), int(float32(w) * galleryCols[1])}
	for i, n := range names {
		l := record(gtx, u.label(14, n, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		l.at(gtx, x[i], (h-l.size.Y)/2)
	}
	fillRect(gtx, image.Rect(0, h-max(1, gtx.Dp(1)), w, h), p.Divider)
	return D{Size: image.Pt(w, h)}
}

// galleryTableRow is a document or link in the table.
func (u *UI) galleryTableRow(gtx C, g *galleryState, m *model.Message) D {
	p := u.pal
	c := u.btn(g.keys + "gal:m:" + galleryKey(m))
	if c.Clicked(gtx) {
		u.galleryClick(g, m)
	}
	act := u.btn(g.keys + "gal:act:" + galleryKey(m))
	if act.Clicked(gtx) {
		if g.tab == model.GalleryLinks {
			if l := firstLink(m.Text); l != "" {
				u.openLink(l)
			}
		} else {
			u.backend.SaveMedia(m)
			u.toast("Downloading…")
		}
	}
	more := u.btn(g.keys + "gal:more:" + galleryKey(m))
	if more.Clicked(gtx) {
		u.ctx = ctxMenu{kind: ctxGalleryItem, chatID: galleryKey(m), at: u.mouse}
	}
	w := gtx.Constraints.Max.X
	h := gtx.Dp(72)
	padX := gtx.Dp(30)
	x1, x2, x3 := int(float32(w)*galleryCols[0]), int(float32(w)*galleryCols[1]), int(float32(w)*galleryCols[2])
	x3 = min(x3, w-gtx.Dp(80)) // room for both buttons in a narrow panel
	gap := gtx.Dp(16)
	rg := gtx
	rg.Constraints = layout.Exact(image.Pt(w, h))
	clickable(rg, c, func(gtx C) D {
		bg := mix(p.Panel, p.Hover, u.hover(gtx, c))
		if g.selecting && g.pickedAt(m) >= 0 {
			bg = mix(p.Panel, p.Green, 0.18)
		}
		fillRect(gtx, image.Rect(0, 0, w, h), bg)
		cell := func(x0, x1 int, wd layout.Widget) {
			cg := gtx
			cg.Constraints = layout.Constraints{Max: image.Pt(max(0, x1-x0-gap), h)}
			l := record(cg, wd)
			l.at(gtx, x0, (h-l.size.Y)/2)
		}
		x0 := padX
		if g.selecting {
			box, col := icCheckBoxEmpty, p.TextSecondary
			if g.pickedAt(m) >= 0 {
				box, col = icCheckBox, p.Green
			}
			cell(x0, x0+gtx.Dp(40), iconW(box, 24, col))
			x0 += gtx.Dp(40)
		}
		cell(x0, x1, func(gtx C) D { return u.galleryItemCell(gtx, g.tab, m) })
		cell(x1, x2, func(gtx C) D { return u.galleryMsgCell(gtx, g.tab, m) })
		cell(x2, x3, func(gtx C) D { return u.gallerySenderCell(gtx, m) })
		return D{Size: image.Pt(w, h)}
	})
	// The row's buttons, over it: download (or open) and ⌄.
	if !g.selecting {
		ic := icDownload
		if g.tab == model.GalleryLinks {
			ic = icOpenInNew
		}
		bx := x3
		t := op.Offset(image.Pt(bx, (h-gtx.Dp(36))/2)).Push(gtx.Ops)
		u.iconButton(gtx, act, ic, 36, 20, p.TextSecondary)
		t.Pop()
		t = op.Offset(image.Pt(bx+gtx.Dp(38), (h-gtx.Dp(36))/2)).Push(gtx.Ops)
		u.iconButton(gtx, more, icChevron, 36, 22, p.TextSecondary)
		t.Pop()
	}
	return D{Size: image.Pt(w, h)}
}

// galleryItemCell is a document's badge, name and type and size, or a
// link's picture, page title and site.
func (u *UI) galleryItemCell(gtx C, tab model.GalleryKind, m *model.Message) D {
	p := u.pal
	title, sub := first(m.FileName, plainText(m.Text)), docInfo(m)
	pic := func(gtx C) D { return u.docBadge(gtx, m, 40) }
	if tab == model.GalleryLinks {
		link := firstLink(m.Text)
		title, sub = link, linkHost(link)
		if lp := m.Link; lp.Shown(m.Text) && lp.Title != "" {
			title = plainText(lp.Title)
		}
		pic = func(gtx C) D {
			sz := gtx.Dp(40)
			if len(m.Thumb) > 0 {
				th := m.Thumb
				if e := u.images.get("lt:"+galleryKey(m), sz*2, func() []byte { return th }); e.state == imgReady {
					r := image.Rect(0, 0, sz, sz)
					paintCover(gtx, e.op, e.size, r)
					return D{Size: r.Size()}
				}
			}
			fillRRect(gtx, image.Rect(0, 0, sz, sz), gtx.Dp(6), p.Hover)
			return centerIn(gtx, sz, iconW(icLink, 22, p.TextSecondary))
		}
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(pic),
		layout.Rigid(layout.Spacer{Width: 14}.Layout),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label(15, title, p.Text, labelOpts{maxLines: 1}).Layout),
				layout.Rigid(layout.Spacer{Height: 2}.Layout),
				layout.Rigid(u.label(13, sub, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
			)
		}),
	)
}

// galleryMsgCell is a document's caption ("No caption" without one), or
// the text of a link's message.
func (u *UI) galleryMsgCell(gtx C, tab model.GalleryKind, m *model.Message) D {
	p := u.pal
	txt := strings.Join(strings.Fields(plainText(m.Text)), " ")
	if tab == model.GalleryDocs && m.Media == model.MediaDocument {
		// A document's text is its caption.
		if txt == "" || txt == m.FileName {
			return u.label(14, "No caption", p.TextSecondary, labelOpts{maxLines: 1}).Layout(gtx)
		}
	}
	return u.label(14, txt, p.TextSecondary, labelOpts{maxLines: 2}).Layout(gtx)
}

// gallerySenderCell is who sent it: their picture, "name · chat" and when.
func (u *UI) gallerySenderCell(gtx C, m *model.Message) D {
	p := u.pal
	who := u.galleryWho(m)
	if ch := u.chatByID(m.ChatID); ch != nil && ch.Name != who {
		who += " · " + plainText(ch.Name)
	}
	id := m.SenderID
	if m.FromMe {
		id = u.meID
	} else if id == "" {
		id = m.ChatID
	}
	when := shortDate(m.Time.In(u.now().Location())) + " " + daytime.Format(m.Time.In(u.now().Location()))
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.avatar(gtx, id, who, false, 28) }),
		layout.Rigid(layout.Spacer{Width: 10}.Layout),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label(14, who, p.Text, labelOpts{maxLines: 1}).Layout),
				layout.Rigid(layout.Spacer{Height: 2}.Layout),
				layout.Rigid(u.label(12.5, when, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
			)
		}),
	)
}

// linkHost is a link's site, without "www.".
func linkHost(link string) string {
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	pu, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(pu.Hostname(), "www.")
}

// galleryItemMenu is a row's ⌄: go to its message, forward it, and copy
// a link or download a document.
func (u *UI) galleryItemMenu(key string) []menuItem {
	var m *model.Message
	for _, x := range u.gallery.list.msgs {
		if galleryKey(x) == key {
			m = x
		}
	}
	if m == nil {
		return nil
	}
	items := []menuItem{{key: "gi-goto", ic: icChevronRight, label: "Go to message", run: func() { u.showMessage(m) }}}
	if l := firstLink(m.Text); l != "" && u.gallery.tab == model.GalleryLinks {
		items = append(items, menuItem{key: "gi-copy", ic: icCopy, label: "Copy link", run: func() { u.copyText(l) }})
	}
	items = append(items, menuItem{key: "gi-forward", ic: icForward, label: "Forward", run: func() { u.openForward([]*model.Message{m}) }})
	if u.gallery.tab == model.GalleryDocs {
		items = append(items, menuItem{key: "gi-save", ic: icDownload, label: "Download", run: func() { u.backend.SaveMedia(m) }})
	}
	return items
}
