package ui

import (
	"context"
	"image"
	"image/color"
	"net/url"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/chomosuke9/wazzapclients/internal/linkpreview"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// hasLinkCard reports whether a message's bubble shows a link preview.
func hasLinkCard(m *model.Message) bool {
	return m.Kind == model.KindText && m.Media == model.MediaNone && m.Link.Shown(m.Text)
}

// wideLink reports whether a message's link preview has a big picture,
// which its card shows above the title.
func wideLink(m *model.Message) bool {
	return m.Link != nil && m.Link.W > 0 && m.Link.H > 0
}

// wideLinkW is how wide a bubble gets for a wide card.
const wideLinkW = 360

// linkDomain returns the host a link goes to, without "www.".
func linkDomain(link string) string {
	if !strings.Contains(link, "://") {
		link = "http://" + link
	}
	h := link
	if p, err := url.Parse(link); err == nil && p.Host != "" {
		h = p.Hostname()
	}
	return strings.TrimPrefix(strings.ToLower(h), "www.")
}

// linkHostFull returns the host a link goes to, as it is written.
func linkHostFull(link string) string {
	if !strings.Contains(link, "://") {
		link = "http://" + link
	}
	if p, err := url.Parse(link); err == nil && p.Host != "" {
		return strings.ToLower(p.Hostname())
	}
	return ""
}

// layoutLinkCard draws a message's link preview, width wide: its picture
// on the left, then the page's title, description and domain. A big
// picture (wideLink) goes above them instead, the card's width. Clicking
// it opens the link.
func (u *UI) layoutLinkCard(gtx C, m *model.Message, width int, radius unit.Dp, bg, textCol, secondary color.NRGBA) D {
	return u.linkCard(gtx, m, width, radius, bg, textCol, secondary, false, false, "link:"+m.ID)
}

// linkCard is layoutLinkCard; big is the composer's, WhatsApp's: a picture
// about 3:2 and bigger text, kept to a readable width.
//
// compact is the info panel's: smaller text and the page's host as it is.
// key is its button's key, which must differ between two places that show
// the same message at once (the chat and the info panel); "" makes it no
// button.
func (u *UI) linkCard(gtx C, m *model.Message, width int, radius unit.Dp, bg, textCol, secondary color.NRGBA, big, compact bool, key string) D {
	l := m.Link
	wide := wideLink(m) && !big
	hasPic := len(m.Thumb) > 0 || m.ImageA != 0 || m.ImageB != 0
	side, sideH, picH := 0, 0, 0
	switch {
	case wide:
		// As tall as the picture is for the width, cropped to a square.
		picH = min(width, max(width/4, width*l.H/l.W))
	case hasPic && big:
		side, sideH = gtx.Dp(214), gtx.Dp(144)
	case hasPic:
		side, sideH = gtx.Dp(88), gtx.Dp(88)
	}
	titleSz, descSz := unit.Sp(14), unit.Sp(13)
	if compact {
		titleSz, descSz = 13, 12
	}
	padX, padY := gtx.Dp(10), gtx.Dp(8)
	textW := max(0, width-side-2*padX)
	if big {
		titleSz, descSz = 16, 15
		padX = gtx.Dp(12)
		textW = min(max(0, width-side-2*padX), gtx.Dp(470))
	}
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: image.Pt(textW, 1<<20)}
	var rows []layout.FlexChild
	gap := func() {
		if len(rows) > 0 {
			rows = append(rows, layout.Rigid(layout.Spacer{Height: 2}.Layout))
		}
	}
	if l.Title != "" {
		rows = append(rows, layout.Rigid(u.label(titleSz, l.Title, textCol, labelOpts{weight: font.SemiBold, maxLines: 2}).Layout))
	}
	if l.Description != "" {
		gap()
		rows = append(rows, layout.Rigid(u.label(descSz, l.Description, secondary, labelOpts{maxLines: 2}).Layout))
	}
	d := linkDomain(l.URL)
	if compact {
		d = linkHostFull(l.URL)
	}
	if l.URL != "" && d != "" {
		gap()
		rows = append(rows, layout.Rigid(u.label(descSz, d, secondary, labelOpts{maxLines: 1}).Layout))
	}
	txt := record(tgtx, func(gtx C) D { return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...) })
	h := max(sideH, txt.size.Y+2*padY) + picH

	r := gtx.Dp(radius)
	fillRRect(gtx, image.Rect(0, 0, width, h), r, bg)
	if wide {
		pr := image.Rect(0, 0, width, picH)
		func() {
			defer clip.RRect{Rect: pr, NW: r, NE: r}.Push(gtx.Ops).Pop()
			if img := u.messageImage(m, width); img != nil && img.state == imgReady {
				paintCover(gtx, img.op, img.size, pr)
			} else if m.ImageA != 0 || m.ImageB != 0 {
				u.gradientImage(gtx, pr, m.ImageA, m.ImageB)
			} else {
				fillRect(gtx, pr, u.pal.Hover)
			}
		}()
	} else if hasPic {
		pr := image.Rect(0, 0, side, h)
		func() {
			defer clip.RRect{Rect: pr, NW: r, SW: r}.Push(gtx.Ops).Pop()
			if img := u.messageImage(m, side*2); img != nil && img.state == imgReady {
				paintCover(gtx, img.op, img.size, pr)
			} else if m.ImageA != 0 || m.ImageB != 0 {
				u.gradientImage(gtx, pr, m.ImageA, m.ImageB)
			} else {
				fillRect(gtx, pr, u.pal.Hover)
			}
		}()
	}
	txt.at(gtx, side+padX, picH+(h-picH-txt.size.Y)/2)

	sz := image.Pt(width, h)
	if key != "" && !u.conv.selecting {
		btn := u.btn(key)
		if btn.Clicked(gtx) {
			u.openLink(l.URL)
		}
		cg := gtx
		cg.Constraints = layout.Exact(sz)
		clickable(cg, btn, func(gtx C) D { return D{Size: sz} })
	}
	return D{Size: sz}
}

// linkFetchDelay is how long the first link in the composer has to stay
// the same before its page is fetched, so typing one doesn't fetch every
// prefix of it.
const linkFetchDelay = 600 * time.Millisecond

// composerCardRadius rounds a link preview over the composer: 8dp in from
// the box, it follows the box's corner.
const composerCardRadius = 12

// composerLink is the preview of the first link in the composer, sent
// with the message.
type composerLink struct {
	url       string    // the first link in the composer, or ""
	since     time.Time // when url became the first link
	fetching  string    // the link being fetched
	cancel    context.CancelFunc
	failed    string // a link whose page has no preview
	dismissed string // a link whose preview was closed
	got       *linkResult
	loading   linkResult // the card shown while url's page is fetched (no prev)
	results   chan linkResult
	anim      tween
	ghost     *linkResult // drawn while the card shrinks away
}

type linkResult struct {
	url  string
	prev *linkpreview.Preview
	err  error
}

// reset forgets the composer's link, for a chat switch or a sent message.
func (l *composerLink) reset() {
	if l.cancel != nil {
		l.cancel()
	}
	l.url, l.fetching, l.cancel, l.failed, l.dismissed, l.got = "", "", nil, "", "", nil
	l.anim.snap(false)
	l.ghost = nil
}

// updateComposerLink follows the first link in the composer: it fetches
// the link's preview once the link stops changing, and takes the result.
func (u *UI) updateComposerLink(gtx C) {
	l := &u.conv.link
	for drained := false; !drained; {
		select {
		case r := <-l.results:
			if r.url != l.fetching {
				continue // the composer moved on
			}
			l.fetching, l.cancel = "", nil
			if r.err != nil {
				l.failed = r.url
			} else if r.url == l.url {
				l.got = &r
			}
		default:
			drained = true
		}
	}
	url := ""
	if u.selected != nil && u.conv.edit.msg == nil && !u.conv.editorElsewhere && !u.postingStatus() &&
		prefOn(u.backend, prefLinkPreviews) {
		url = firstLink(u.conv.composer.Text())
	}
	if url != l.url {
		l.url, l.since, l.got = url, gtx.Now, nil
		if l.cancel != nil {
			l.cancel()
			l.fetching, l.cancel = "", nil
		}
	}
	if url == "" || l.got != nil || l.fetching != "" || url == l.failed || url == l.dismissed {
		return
	}
	if wait := l.since.Add(linkFetchDelay); gtx.Now.Before(wait) {
		gtx.Execute(op.InvalidateCmd{At: wait})
		return
	}
	if l.results == nil {
		l.results = make(chan linkResult, 8)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	l.fetching, l.cancel = url, cancel
	results, notify, fetch := l.results, u.images.invalidate, u.fetchLink
	go func() {
		defer cancel()
		p, err := fetch(ctx, url)
		select {
		case results <- linkResult{url: url, prev: p, err: err}:
		default:
		}
		if notify != nil {
			notify()
		}
	}()
}

// composerPreview returns the link preview to send with text, or nil.
func (u *UI) composerPreview(text string) *linkResult {
	l := &u.conv.link
	if g := l.got; g != nil && g.url == l.url && g.url != l.dismissed && strings.Contains(text, g.url) {
		return g
	}
	return nil
}

// composerCard returns the card to show over the composer for text: the
// link's preview, or a loading card while its page is fetched, or nil.
func (u *UI) composerCard(text string) *linkResult {
	if r := u.composerPreview(text); r != nil {
		return r
	}
	l := &u.conv.link
	if l.fetching != "" && l.fetching == l.url && l.url != l.dismissed && strings.Contains(text, l.url) {
		l.loading = linkResult{url: l.url}
		return &l.loading
	}
	return nil
}

// layoutComposerLink is a link's preview above the composer's input, or
// a card saying it loads, with a button that closes it.
func (u *UI) layoutComposerLink(gtx C, r *linkResult) D {
	p := u.pal
	l := &u.conv.link
	if u.btn("composerlink:close").Clicked(gtx) {
		l.dismissed = r.url
		if l.fetching == r.url && l.cancel != nil {
			l.cancel()
			l.fetching, l.cancel = "", nil
		}
	}
	return layout.Inset{Left: 8, Right: 8, Top: 8}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				if r.prev == nil {
					return u.layoutLinkLoading(gtx, r.url)
				}
				// The bigger picture when there is one: the card's is large.
				pic := r.prev.Thumb
				if len(r.prev.Image) > 0 {
					pic = r.prev.Image
				}
				m := &model.Message{ID: "composer:" + r.url, Link: &model.LinkPreview{URL: r.url, Title: r.prev.Title,
					Description: r.prev.Description}, Thumb: pic}
				return u.linkCard(gtx, m, gtx.Constraints.Max.X, composerCardRadius, p.QuoteIn, p.Text, p.TextSecondary, true, false, "link:"+m.ID)
			}),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(func(gtx C) D {
				return u.iconButton(gtx, u.btn("composerlink:close"), icClose, 40, 24, p.Icon)
			}),
		)
	})
}

// layoutLinkLoading is the card over the composer while a link's page is
// fetched: a spinner, "Loading preview…" and the link's domain.
func (u *UI) layoutLinkLoading(gtx C, link string) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	sz := gtx.Dp(22)
	padX, padY := gtx.Dp(14), gtx.Dp(10)
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: image.Pt(max(0, w-sz-3*padX), 1<<20)}
	txt := record(tgtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.label(14, "Loading preview…", p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(u.label(13, linkDomain(link), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
		)
	})
	h := max(sz, txt.size.Y) + 2*padY
	fillRRect(gtx, image.Rect(0, 0, w, h), gtx.Dp(composerCardRadius), p.QuoteIn)
	t := op.Offset(image.Pt(padX, (h-sz)/2)).Push(gtx.Ops)
	lg := gtx
	lg.Constraints = layout.Exact(image.Pt(sz, sz))
	ld := material.Loader(u.th)
	ld.Color = p.Green
	ld.Layout(lg)
	t.Pop()
	txt.at(gtx, sz+2*padX, (h-txt.size.Y)/2)
	return D{Size: image.Pt(w, h)}
}
