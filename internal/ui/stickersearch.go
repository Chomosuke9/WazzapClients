package ui

import (
	"context"
	"errors"
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/klipy"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/sticker"
)

// stickerFinder is the sticker tab's search box, as WhatsApp Web has one
// over its stickers: what is typed searches KLIPY's stickers (with GIF
// search's key and switch), and a result clicked is made into a sticker
// here and sent.
type stickerFinder struct {
	search  widget.Editor
	list    widget.List
	typed   string
	since   int64 // gtx.Now, as UnixNano, when typed last changed
	q       string
	results []klipy.GIF
	loading bool
	err     error
	gen     int
	cancel  context.CancelFunc
	pages   chan stickerPage
	sent    chan stickerSent
}

type stickerPage struct {
	gen int
	q   string
	res klipy.Page
	err error
}

type stickerSent struct {
	chatID string
	reply  *model.Message
	webp   []byte
	err    error
}

// updateStickerFinder takes in the searches' answers and the stickers made.
func (u *UI) updateStickerFinder() {
	f := &u.stickerFind
	for drained := false; !drained; {
		select {
		case r := <-f.pages:
			if r.gen != f.gen || r.q != f.q {
				continue
			}
			f.loading, f.cancel, f.err = false, nil, r.err
			if r.err == nil {
				f.results = r.res.GIFs
				f.list.Position = layout.Position{}
			}
		case s := <-f.sent:
			switch {
			case errors.Is(s.err, sticker.ErrNoFFmpeg):
				u.toast("Animated stickers need ffmpeg")
			case s.err != nil:
				u.toast("Couldn't get that sticker")
			default:
				if m := u.backend.SendNewSticker(s.chatID, s.webp, nil, s.reply); m != nil && u.selected != nil && u.selected.ID == s.chatID {
					u.upsertMessage(m)
					u.scrollMessages(layout.Position{})
				}
			}
		default:
			drained = true
		}
	}
}

// findStickers asks KLIPY for q's stickers.
func (u *UI) findStickers(q string) {
	f := &u.stickerFind
	if f.cancel != nil {
		f.cancel()
	}
	if f.pages == nil {
		f.pages = make(chan stickerPage, 4)
	}
	f.gen++
	f.q, f.loading, f.err = q, true, nil
	ctx, cancel := context.WithTimeout(context.Background(), gifTimeout)
	f.cancel = cancel
	c, gen, pages, notify := u.klipyClient(), f.gen, f.pages, u.images.invalidate
	go func() {
		defer cancel()
		res, err := c.SearchStickers(ctx, q, 1)
		if ctx.Err() == context.Canceled {
			return
		}
		select {
		case pages <- stickerPage{gen: gen, q: q, res: res, err: err}:
		default:
		}
		if notify != nil {
			notify()
		}
	}()
}

// sendFoundSticker downloads a result, makes a sticker of it and sends it
// to the open chat.
func (u *UI) sendFoundSticker(s klipy.GIF) {
	f := &u.stickerFind
	if u.selected == nil {
		return
	}
	if f.sent == nil {
		f.sent = make(chan stickerSent, 8)
	}
	out := stickerSent{chatID: u.selected.ID, reply: u.conv.reply}
	u.conv.reply = nil
	c, q, sent, notify := u.klipyClient(), f.q, f.sent, u.images.invalidate
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), gifTimeout)
		defer cancel()
		data, err := c.Fetch(ctx, s.Video.URL)
		if err == nil {
			out.webp, err = sticker.Make("", data, sticker.Text{})
		}
		out.err = err
		if err == nil {
			_ = c.ShareSticker(ctx, s.Slug, q)
		}
		sent <- out
		if notify != nil {
			notify()
		}
	}()
}

// stickerSearchOn reports whether the sticker tab can search: GIF search
// is on, with a key.
func (u *UI) stickerSearchOn() bool {
	return u.gifs.on && u.gifs.key() != "" && u.picker.mode == pickComposer
}

// layoutStickerSearch is the search box over the stickers.
func (u *UI) layoutStickerSearch(gtx C) D {
	return layout.Inset{Left: 15, Right: 15, Top: 8, Bottom: 2}.Layout(gtx, func(gtx C) D {
		return u.pickerSearch(gtx, &u.stickerFind.search, "Search stickers via KLIPY")
	})
}

// stickerSearching reports whether the tab shows search results, and
// starts the search once typing pauses.
func (u *UI) stickerSearching(gtx C) bool {
	f := &u.stickerFind
	if !u.stickerSearchOn() {
		return false
	}
	t := trimSpace(f.search.Text())
	if t != f.typed {
		f.typed, f.since = t, gtx.Now.UnixNano()
	}
	if t == "" {
		return false
	}
	if t != f.q {
		wait := f.since + int64(gifSearchDelay)
		if gtx.Now.UnixNano() < wait {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(gifSearchDelay)})
		} else {
			u.findStickers(t)
		}
	}
	return true
}

// layoutFoundStickers is the search's results, a grid like the stickers'.
func (u *UI) layoutFoundStickers(gtx C) D {
	f := &u.stickerFind
	p := u.pal
	for _, s := range f.results {
		if u.btn("kstk:" + s.Slug).Clicked(gtx) {
			u.sendFoundSticker(s)
			if !perf.keepPicker {
				u.closePicker()
				return D{}
			}
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			if len(f.results) == 0 || f.q != f.typed {
				gtx.Constraints.Max.Y -= gtx.Dp(56)
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				msg := "No stickers found"
				switch {
				case errors.Is(f.err, klipy.ErrKey):
					msg = "KLIPY refused the API key. Check it in Settings > Extra features > Media."
				case f.err != nil:
					msg = "Couldn't load stickers. Check your connection and try again."
				case f.loading || f.q != f.typed:
					msg = "Loading stickers…"
				}
				return u.pickerMessage(gtx, msg)
			}
			cell := gtx.Dp(110)
			cols := max(2, (gtx.Constraints.Max.X-gtx.Dp(24))/cell)
			n := (len(f.results) + cols - 1) / cols
			return u.scrollList(gtx, &f.list, n+1, func(gtx C, row int) D {
				if row == n {
					return D{Size: image.Pt(0, gtx.Dp(56))}
				}
				var children []layout.FlexChild
				for i := row * cols; i < min((row+1)*cols, len(f.results)); i++ {
					s := f.results[i]
					children = append(children, layout.Rigid(func(gtx C) D {
						cl := u.btn("kstk:" + s.Slug)
						return clickable(gtx, cl, func(gtx C) D {
							if h := u.hover(gtx, cl); h > 0 {
								fillRRect(gtx, image.Rect(0, 0, cell, cell), gtx.Dp(10), faded(p.PopupHover, h))
							}
							pad := gtx.Dp(8)
							r := image.Rect(pad, pad, cell-pad, cell-pad)
							load := func() []byte {
								ctx, cancel := context.WithTimeout(context.Background(), gifTimeout)
								defer cancel()
								data, _ := (&klipy.Client{UserAgent: klipyAgent}).Fetch(ctx, s.Preview.URL)
								return data
							}
							if img := u.images.get("klipy:"+s.Preview.URL, cell*2, load); img != nil && img.state == imgReady {
								sc := min(float32(r.Dx())/float32(img.size.X), float32(r.Dy())/float32(img.size.Y))
								iw, ih := int(float32(img.size.X)*sc), int(float32(img.size.Y)*sc)
								at := image.Pt((cell-iw)/2, (cell-ih)/2)
								paintCover(gtx, img.op, img.size, image.Rectangle{Min: at, Max: at.Add(image.Pt(iw, ih))})
							}
							return D{Size: image.Pt(cell, cell)}
						})
					}))
				}
				return layout.Inset{Left: 12}.Layout(gtx, func(gtx C) D { return layout.Flex{}.Layout(gtx, children...) })
			})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Right: 20, Top: 2, Bottom: 60}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.label(12, "Powered by KLIPY", p.TextSecondary, labelOpts{maxLines: 1, align: text.End}).Layout(gtx)
			})
		}),
	)
}

// createTile is the first cell of the recent stickers, as WhatsApp Web
// has it: Create makes a sticker of a picture (/sticker).
func (u *UI) createTile(gtx C, cell int) D {
	p := u.pal
	cl := u.btn("stcreate")
	if cl.Clicked(gtx) && u.selected != nil {
		c := u.selected
		u.closePicker()
		u.makeSticker(c)
	}
	return clickable(gtx, cl, func(gtx C) D {
		pad := gtx.Dp(8)
		r := image.Rect(pad, pad, cell-pad, cell-pad)
		fillRRect(gtx, r, gtx.Dp(12), mix(p.Hover, p.PopupHover, u.hover(gtx, cl)))
		gtx.Constraints = layout.Exact(r.Size())
		t := op.Offset(r.Min).Push(gtx.Ops)
		layout.Center.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(icAdd, 30, p.IconStrong)),
				layout.Rigid(layout.Spacer{Height: 4}.Layout),
				layout.Rigid(u.label(13.5, "Create", p.Text, labelOpts{maxLines: 1}).Layout),
			)
		})
		t.Pop()
		return D{Size: image.Pt(cell, cell)}
	})
}
