package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A chat's docs and links in its info panel, as WhatsApp Web shows them:
// each one in its own message bubble, oldest first, with a divider between
// them (G10, G11).

// infoBubbleRow draws m as a bubble on the panel: a document's card, or a
// link's message with its preview. Links carry a "You · chat  07:17 >"
// header over the bubble.
func (u *UI) infoBubbleRow(gtx C, g *galleryState, m *model.Message) D {
	p := u.pal
	c := u.btn(g.keys + "gal:m:" + galleryKey(m))
	if c.Clicked(gtx) {
		u.galleryClick(g, m)
	}
	bub, inner := p.BubbleIn, p.QuoteIn
	if m.FromMe {
		bub, inner = p.BubbleOut, p.QuoteOut
	}
	padX := unit.Dp(infoPadX)
	return clickable(gtx, c, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		if a := u.hover(gtx, c); a > 0 {
			fillRect(gtx, image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)}, faded(p.Hover, a*0.4))
		}
		d := layout.Inset{Left: padX, Right: padX, Top: 12, Bottom: 14}.Layout(gtx, func(gtx C) D {
			children := []layout.FlexChild{}
			if g.tab == model.GalleryLinks {
				children = append(children,
					layout.Rigid(func(gtx C) D { return u.infoLinkHeader(gtx, m) }),
					layout.Rigid(layout.Spacer{Height: 8}.Layout))
			}
			children = append(children, layout.Rigid(func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(400))
				l := record(gtx, func(gtx C) D {
					return layout.Inset{Left: 4, Right: 4, Top: 4, Bottom: 5}.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return u.infoBubbleBody(gtx, g.tab, m, inner)
					})
				})
				fillRRect(gtx, image.Rectangle{Max: l.size}, gtx.Dp(8), bub)
				l.at(gtx, 0, 0)
				return D{Size: l.size}
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
		// The divider under each, inset like WhatsApp's.
		y := d.Size.Y
		fillRect(gtx, image.Rect(gtx.Dp(padX), y-max(1, gtx.Dp(1)), d.Size.X, y), p.Divider)
		return d
	})
}

// infoBubbleBody is what's in the bubble: the forwarded label, the card,
// the text and, bottom right, the date or time with ticks.
func (u *UI) infoBubbleBody(gtx C, tab model.GalleryKind, m *model.Message, inner color.NRGBA) D {
	p := u.pal
	var children []layout.FlexChild
	if m.Forwarded {
		children = append(children, layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 6, Top: 2, Bottom: 4}.Layout(gtx, func(gtx C) D {
				return u.forwardedLabel(gtx, m, p.Text, p.TextSecondary)
			})
		}))
	}
	card := func(gtx C, w layout.Widget) D {
		l := record(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.UniformInset(12).Layout(gtx, w)
		})
		fillRRect(gtx, image.Rectangle{Max: l.size}, gtx.Dp(6), inner)
		l.at(gtx, 0, 0)
		return D{Size: l.size}
	}
	if tab == model.GalleryDocs {
		children = append(children, layout.Rigid(func(gtx C) D {
			return card(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.docBadge(gtx, m, 36) }),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Flexed(1, func(gtx C) D {
						name := first(m.FileName, plainText(m.Text), "Document")
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(u.label(15, name, p.Text, labelOpts{maxLines: 2}).Layout),
							layout.Rigid(layout.Spacer{Height: 3}.Layout),
							layout.Rigid(u.label(13, docInfo(m), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
						)
					}),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Rigid(iconW(icDownload, 28, faded(p.TextSecondary, 0.7))),
				)
			})
		}))
	} else {
		if lp := m.Link; lp.Shown(m.Text) {
			children = append(children, layout.Rigid(func(gtx C) D {
				return card(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(u.label(14.5, plainText(lp.Title), p.Text, labelOpts{weight: font.Medium, maxLines: 2}).Layout),
						layout.Rigid(layout.Spacer{Height: 3}.Layout),
						layout.Rigid(u.label(13, plainText(lp.Description), p.TextSecondary, labelOpts{maxLines: 2}).Layout),
					)
				})
			}))
		}
		txt := strings.TrimSpace(plainText(m.Text))
		link := firstLink(m.Text)
		rest := strings.TrimSpace(strings.Replace(txt, link, "", 1))
		children = append(children, layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 6, Right: 6, Top: 6}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						if rest == "" {
							return D{}
						}
						return u.label(14.5, rest, p.Text, labelOpts{maxLines: 4}).Layout(gtx)
					}),
					layout.Rigid(u.label(14.5, link, p.Link, labelOpts{maxLines: 2}).Layout),
				)
			})
		}))
	}
	children = append(children, layout.Rigid(func(gtx C) D {
		return layout.Inset{Right: 6, Top: 4}.Layout(gtx, func(gtx C) D {
			return layout.E.Layout(gtx, func(gtx C) D { return u.infoBubbleMeta(gtx, tab, m) })
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// infoBubbleMeta is a document's date, or a link's time, and the ticks.
func (u *UI) infoBubbleMeta(gtx C, tab model.GalleryKind, m *model.Message) D {
	p := u.pal
	meta := p.MetaIn
	if m.FromMe {
		meta = p.MetaOut
	}
	when := m.Time.In(u.now().Location()).Format("15:04")
	if tab == model.GalleryDocs {
		when = shortDate(m.Time.In(u.now().Location()))
	}
	ch := []layout.FlexChild{layout.Rigid(u.label(12.5, when, meta, labelOpts{maxLines: 1}).Layout)}
	if m.FromMe && m.Kind != model.KindDeleted {
		ic, tc := receiptIcon(m.Receipt, p, true)
		if m.Receipt != model.Read && m.Receipt != model.Failed {
			tc = meta
		}
		ch = append(ch, layout.Rigid(layout.Spacer{Width: 3}.Layout), layout.Rigid(iconW(ic, 17, tc)))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, ch...)
}

// infoLinkHeader is the line over a link's bubble: "You · chat", the time
// and a chevron to the message.
func (u *UI) infoLinkHeader(gtx C, m *model.Message) D {
	p := u.pal
	who := u.galleryWho(m)
	if ch := u.chatByID(m.ChatID); ch != nil && plainText(ch.Name) != who {
		who += " · " + plainText(ch.Name)
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, u.label(14.5, who, p.Text, labelOpts{maxLines: 1}).Layout),
		layout.Rigid(u.label(13, listTime(m.Time, u.now()), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
		layout.Rigid(layout.Spacer{Width: 8}.Layout),
		layout.Rigid(iconW(icChevronRight, 18, p.TextSecondary)),
	)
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
