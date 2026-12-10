package ui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/lottie"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/webpanim"
)

// A channel's post shared to status is a picture of the post's card, as
// phones make it (wa/statusforward.go): 1080x1920, on a backdrop of the
// post's color, the card 8/9 of the width across the middle, headed in
// white by the channel's picture, name, follower count and mark, over the
// post on the light doodle wallpaper: a bubble as wide as the card holding,
// as the post has them, "Forwarded" and the channel it came from, the post
// it replies to, its photo or video and its text; or its sticker bare.
// Measured on a phone's (3 px a dp). The picture's annotation says where
// the card is; the viewer opens the channel from there (layoutCardLink).

const (
	shareW, shareH = 1080, 1920
	sharePx        = 3 // px a dp, as phones draw it
	cardPicRadius  = 7 // dp, the corners of a post's picture or video
)

// Card colors, WhatsApp's light ones in either theme, as phones draw it.
var (
	cardHead      = rgb(0xffffff)
	cardName      = rgb(0x111b21)
	cardSecondary = rgb(0x667781)
	cardLine      = rgb(0xe9edef)
	cardMark      = rgb(0x8696a0)
	cardQuoteBg   = rgb(0xf2f3f4)
	cardFrom      = rgb(0x027eb5) // the channel a post was forwarded from
	// A quote of the channel's own post: its name and bar in WhatsApp's
	// greens, as a quote of your own message is.
	cardQuoteName = rgb(0x15603e)
	cardQuoteBar  = rgb(0x1daa61)
)

// cardPic is a decoded picture drawn on a card.
type cardPic struct {
	op   paint.ImageOp
	size image.Point
	avg  color.NRGBA // its average color
}

func decodeCardPic(data []byte) *cardPic {
	if len(data) == 0 {
		return nil
	}
	// Animated stickers (WebP or Lottie) draw their first frame, as
	// chats show them at rest.
	release := acquireDecode(data)
	img, _ := decodeScaled(data, shareW)
	release()
	if img == nil {
		return nil
	}
	b := img.Bounds()
	if b.Empty() {
		return nil
	}
	var r, g, bl, n uint64
	step := max(1, max(b.Dx(), b.Dy())/48)
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 0x80 {
				continue // a sticker's transparent margin
			}
			r, g, bl, n = r+uint64(c.R), g+uint64(c.G), bl+uint64(c.B), n+1
		}
	}
	avg := rgb(0xa8a8a8)
	if n > 0 {
		avg = color.NRGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(bl / n), A: 0xff}
	}
	return &cardPic{op: paint.NewImageOp(img), size: b.Size(), avg: avg}
}

// renderShareCard draws m's card, as phones share a channel's post to
// status, into a temporary JPEG, and says where on it the card and the
// post's video are.
func (u *UI) renderShareCard(m *model.Message) (string, model.StatusShare, error) {
	sh := model.StatusShare{Post: m}
	o := m.FromChannel
	if isChannelID(m.ChatID) {
		o = &model.ChannelOrigin{ID: m.ChatID, Name: u.channelName(m.ChatID)}
	}
	if o == nil {
		return "", sh, errors.New("not a channel's post")
	}
	var data []byte
	if m.Media == model.MediaImage || m.Media == model.MediaSticker {
		data = u.backend.MediaData(m.ChatID, m.ID)
	}
	pic := decodeCardPic(data)
	if pic == nil && m.Media != model.MediaNone {
		pic = decodeCardPic(m.Thumb)
	}
	avatar := decodeCardPic(u.backend.Avatar(o.ID))
	// An animated sticker plays over the card drawn without it
	// (wa/stickercard.go); the picture with its first frame is the
	// fallback.
	animated := m.Media == model.MediaSticker && (lottie.IsWAS(data) || webpanim.IsAnimated(data))

	var card, media image.Rectangle
	path, err := u.shootCard(func(gtx C) { card, media = u.drawShareCard(gtx, m, o, pic, avatar, false) })
	if err != nil {
		return "", sh, err
	}
	if animated {
		if sh.Base, err = u.shootCard(func(gtx C) { u.drawShareCard(gtx, m, o, pic, avatar, true) }); err != nil {
			_ = os.Remove(path)
			return "", sh, err
		}
	}
	frac := func(r image.Rectangle) [4]float64 {
		return [4]float64{float64(r.Min.X) / shareW, float64(r.Min.Y) / shareH, float64(r.Max.X) / shareW, float64(r.Max.Y) / shareH}
	}
	sh.Card = frac(card)
	if m.Media == model.MediaVideo || m.Media == model.MediaGIF || animated {
		sh.Media = frac(media)
		if !animated {
			sh.Radius = float64(cardPicRadius*sharePx) / shareW
		}
	}
	return path, sh, nil
}

// shootCard draws a card offscreen into a temporary JPEG.
func (u *UI) shootCard(draw func(gtx C)) (string, error) {
	win, err := headless.NewWindow(shareW, shareH)
	if err != nil {
		return "", err
	}
	defer win.Release()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Now:         time.Now(),
		Metric:      unit.Metric{PxPerDp: sharePx, PxPerSp: sharePx},
		Constraints: layout.Exact(image.Pt(shareW, shareH)),
	}
	secret := u.secret
	u.secret = 0 // privacy mode hides what's on screen, not what's sent
	draw(gtx)
	u.secret = secret
	if err := win.Frame(&ops); err != nil {
		return "", err
	}
	img := image.NewRGBA(image.Rect(0, 0, shareW, shareH))
	if err := win.Screenshot(img); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		return "", err
	}
	return writeTemp("card.jpg", buf.Bytes())
}

// drawShareCard draws m's card filling gtx, and returns where the card
// and the post's picture are. bare leaves a sticker out, for its
// animation to play there.
func (u *UI) drawShareCard(gtx C, m *model.Message, o *model.ChannelOrigin, pic, avatar *cardPic, bare bool) (card, media image.Rectangle) {
	sz := gtx.Constraints.Max
	// The backdrop: the post's color, darker down.
	base := rgb(0xa8a8a8)
	if pic != nil {
		base = pic.avg
	}
	dark := func(c color.NRGBA, f float32) color.NRGBA {
		return color.NRGBA{R: uint8(float32(c.R) * f), G: uint8(float32(c.G) * f), B: uint8(float32(c.B) * f), A: 0xff}
	}
	paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: base, Stop2: f32.Pt(0, float32(sz.Y)), Color2: dark(base, 0.6)}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	cw := sz.X * 8 / 9
	headH := gtx.Dp(53)
	bubbleW := cw - gtx.Dp(24)

	// The body's content, recorded first: the card's height follows it.
	var body part
	var picAt image.Rectangle // the picture, in the body
	pad := gtx.Dp(13)
	if m.Media == model.MediaSticker {
		pad = gtx.Dp(17)
		box := gtx.Dp(120)
		ps := image.Pt(box, box)
		if pic != nil {
			ps = fitIn(pic.size, ps)
		}
		picAt = image.Rectangle{Min: image.Pt((box-ps.X)/2, (box-ps.Y)/2)}
		picAt.Max = picAt.Min.Add(ps)
		body = record(gtx, func(gtx C) D {
			if pic != nil && !bare {
				paintCover(gtx, pic.op, pic.size, picAt)
			}
			return D{Size: image.Pt(box, box)}
		})
	} else {
		body, picAt = u.cardBubble(gtx, m, o, pic, bubbleW, sz.Y)
	}
	bodyH := body.size.Y + 2*pad
	card = image.Rectangle{Min: image.Pt((sz.X-cw)/2, (sz.Y-headH-bodyH)/2)}
	card.Max = card.Min.Add(image.Pt(cw, headH+bodyH))

	cc := clip.UniformRRect(card, gtx.Dp(16)).Push(gtx.Ops)
	head := image.Rectangle{Min: card.Min, Max: image.Pt(card.Max.X, card.Min.Y+headH)}
	fillRect(gtx, head, cardHead)
	u.cardHead(gtx, o, avatar, head)
	bodyR := image.Rectangle{Min: image.Pt(card.Min.X, head.Max.Y), Max: card.Max}
	var wall wallpaper
	wt := op.Offset(bodyR.Min).Push(gtx.Ops)
	wg := gtx
	wg.Constraints = layout.Exact(bodyR.Size())
	// Fainter doodles than a chat's.
	wall.layout(wg, lightPalette.ChatBg, mix(lightPalette.ChatBg, lightPalette.Doodle, 0.45), true)
	wt.Pop()
	fillRect(gtx, image.Rect(bodyR.Min.X, bodyR.Min.Y, bodyR.Max.X, bodyR.Min.Y+max(1, gtx.Dp(1))), cardLine)
	at := image.Pt(card.Min.X+(cw-body.size.X)/2, bodyR.Min.Y+pad)
	body.at(gtx, at.X, at.Y)
	cc.Pop()
	return card, picAt.Add(at)
}

// cardBubble is the bubble of a post that isn't a sticker, bubbleW wide
// (or a tall picture's width): from the top, "Forwarded" and the channel
// it came from, the post it replies to, its picture or video and its text,
// whichever it has. picAt is where its picture is in it.
func (u *UI) cardBubble(gtx C, m *model.Message, o *model.ChannelOrigin, pic *cardPic, bubbleW, maxH int) (body part, picAt image.Rectangle) {
	in, padX := gtx.Dp(3), gtx.Dp(10)
	type piece struct {
		p    part
		x, y int
	}
	var pieces []piece
	y, prev := 0, "" // what the last piece was
	// gaps[prev] is the room above a piece after prev ("" at the top).
	add := func(kind string, p part, x int, gaps map[string]unit.Dp) {
		y += gtx.Dp(gaps[prev])
		pieces = append(pieces, piece{p, x, y})
		y += p.size.Y
		prev = kind
	}
	tg := gtx
	tg.Constraints = layout.Constraints{Max: image.Pt(bubbleW-2*padX, maxH/2)}
	// Only a channel's own post says it was forwarded: forwarded into a
	// chat, it's the post the card is of.
	if m.Forwarded && isChannelID(m.ChatID) {
		add("fwd", record(tg, func(gtx C) D { return u.cardForwarded(gtx, m) }), padX, map[string]unit.Dp{"": 6})
	}
	// A quote is drawn only on a channel's own post, where it's the
	// channel's: a chat's message that came from a channel may quote the
	// chat, which isn't the channel's to show on a status.
	if q := m.Quote; q != nil && isChannelID(m.ChatID) {
		qg := gtx
		qg.Constraints = layout.Exact(image.Pt(bubbleW-2*in, 0))
		qg.Constraints.Max.Y = maxH / 4
		add("quote", record(qg, func(gtx C) D { return u.cardQuote(gtx, q, cardChannelName(u, o)) }), in, map[string]unit.Dp{"": 3, "fwd": 4})
	}
	var txt part
	if m.Text != "" {
		lines := 14
		if m.Media != model.MediaNone {
			lines = 8 // under a picture
		}
		if m.Quote != nil && isChannelID(m.ChatID) {
			lines -= 3
		}
		txt = record(tg, u.label(16, m.Text, cardName, labelOpts{weight: font.Medium, maxLines: lines}).Layout)
	}
	wide := prev != "" || m.Text != ""
	bw := bubbleW
	if m.Media != model.MediaNone {
		inner := bubbleW - 2*in
		ps := image.Pt(inner, inner*9/16)
		switch {
		case pic == nil:
		case wide:
			// Under a quote or over a caption the picture is as wide as
			// the bubble, cut to leave them room, as phones draw it.
			maxPic := max(maxH/4, min(maxH*9/20, maxH*13/20-y-txt.size.Y))
			ps = image.Pt(inner, min(max(1, inner*pic.size.Y/max(1, pic.size.X)), maxPic))
		default:
			ps = fitIn(pic.size, image.Pt(inner, maxH*9/20))
			bw = ps.X + 2*in // a tall picture's bubble is as narrow
		}
		pr := image.Rectangle{Max: ps}
		add("pic", record(gtx, func(gtx C) D {
			// The play button stays in the picture's clip: on a very wide
			// video it would cover the quote above.
			cl := clip.UniformRRect(pr, gtx.Dp(cardPicRadius)).Push(gtx.Ops)
			if pic != nil {
				paintCover(gtx, pic.op, pic.size, pr)
			} else {
				fillRect(gtx, pr, rgb(0xd1d7db))
			}
			if m.Media == model.MediaVideo || m.Media == model.MediaGIF {
				c := pr.Size().Div(2)
				fillCircle(gtx, c, gtx.Dp(24), argb(0x000000, 0x90))
				t := op.Offset(c.Sub(image.Pt(gtx.Dp(15), gtx.Dp(15)))).Push(gtx.Ops)
				drawIcon(gtx, icPlayFill, 30, rgb(0xffffff))
				t.Pop()
			}
			cl.Pop()
			return D{Size: ps}
		}), (bw-ps.X)/2, map[string]unit.Dp{"": 3, "fwd": 4, "quote": 3})
		picAt = image.Rectangle{Min: image.Pt(pieces[len(pieces)-1].x, pieces[len(pieces)-1].y)}
		picAt.Max = picAt.Min.Add(ps)
	}
	if m.Text != "" {
		add("text", txt, padX, map[string]unit.Dp{"": 8, "fwd": 2, "quote": 5, "pic": 6})
	}
	y += gtx.Dp(map[string]unit.Dp{"text": 8, "fwd": 6}[prev])
	if prev == "pic" || prev == "quote" {
		y += in
	}
	if prev == "text" && len(pieces) > 1 {
		y -= gtx.Dp(2) // phones leave less under a caption
	}
	s := image.Pt(bw, y)
	r := gtx.Dp(10)
	if len(pieces) == 1 && prev == "text" {
		r = min(gtx.Dp(14), s.Y/2) // a text post alone
	}
	body = record(gtx, func(gtx C) D {
		fillRRect(gtx, image.Rectangle{Max: s}, r, cardHead)
		for _, p := range pieces {
			p.p.at(gtx, p.x, p.y)
		}
		return D{Size: s}
	})
	return body, picAt
}

// cardForwarded is "Forwarded" over a channel's post that was, and the
// name of the channel it came from.
func (u *UI) cardForwarded(gtx C, m *model.Message) D {
	ic, txt := icForwardOne, "Forwarded"
	if m.ForwardedMany {
		ic, txt = icForward, "Forwarded many times"
	}
	row := func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(iconW(ic, 18, cardSecondary)),
			layout.Rigid(layout.Spacer{Width: 4}.Layout),
			layout.Rigid(u.label(15, txt, cardSecondary, labelOpts{italic: true, maxLines: 1}).Layout),
		)
	}
	name := ""
	if f := m.FromChannel; f != nil {
		name = first(f.Name, u.channelName(f.ID))
	}
	if name == "" {
		return row(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(row),
		layout.Rigid(u.label(16, name, cardFrom, labelOpts{maxLines: 1}).Layout),
	)
}

// cardQuote is the post a channel's post replies to, as wide as gtx
// allows: always the channel's own, so headed by its name in green.
func (u *UI) cardQuote(gtx C, q *model.Quote, name string) D {
	_, txt := u.quoteTexts(q)
	w := gtx.Constraints.Max.X
	c := record(gtx, func(gtx C) D {
		return layout.Inset{Left: 12, Right: 10, Top: 5, Bottom: 6}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label(15.5, name, cardQuoteName, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
				layout.Rigid(func(gtx C) D {
					var children []layout.FlexChild
					if ic := mediaIcon(q.Media); ic != nil {
						children = append(children, layout.Rigid(func(gtx C) D {
							return layout.Inset{Right: 4}.Layout(gtx, iconW(ic, 18, cardSecondary))
						}))
					}
					children = append(children, layout.Flexed(1, u.label(15.5, plainText(txt), cardSecondary, labelOpts{maxLines: 3}).Layout))
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
				}),
			)
		})
	})
	s := image.Pt(w, c.size.Y)
	cl := clip.UniformRRect(image.Rectangle{Max: s}, gtx.Dp(7)).Push(gtx.Ops)
	fillRect(gtx, image.Rectangle{Max: s}, cardQuoteBg)
	fillRect(gtx, image.Rect(0, 0, gtx.Dp(3), s.Y), cardQuoteBar)
	cl.Pop()
	c.at(gtx, 0, 0)
	return D{Size: s}
}

// cardChannelName is the name the card's head gives the channel.
func cardChannelName(u *UI, o *model.ChannelOrigin) string {
	name := o.Name
	if ch := u.channelByID(o.ID); ch != nil {
		name = first(name, ch.Name)
	}
	return first(name, "Channel")
}

// cardHead is the card's head: the channel's picture, name and follower
// count, and the channels mark on the right.
func (u *UI) cardHead(gtx C, o *model.ChannelOrigin, avatar *cardPic, r image.Rectangle) {
	name, sub := cardChannelName(u, o), "Channel"
	if ch := u.channelByID(o.ID); ch != nil && ch.Followers > 0 {
		sub = followers(ch.Followers)
	}
	hg := gtx
	hg.Constraints = layout.Exact(r.Size())
	t := op.Offset(r.Min).Push(gtx.Ops)
	vcenter(hg, r.Dy(), func(gtx C) D {
		return layout.Inset{Left: 11, Right: 12}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					s := gtx.Dp(34)
					ar := image.Rectangle{Max: image.Pt(s, s)}
					if avatar == nil {
						fillCircle(gtx, image.Pt(s/2, s/2), s/2, rgb(0xdfe5e7))
						it := op.Offset(image.Pt((s-gtx.Dp(18))/2, (s-gtx.Dp(18))/2)).Push(gtx.Ops)
						channelsIcon(gtx, 18, rgb(0xffffff), rgb(0xdfe5e7), true)
						it.Pop()
					} else {
						c := clip.UniformRRect(ar, s/2).Push(gtx.Ops)
						paintCover(gtx, avatar.op, avatar.size, ar)
						c.Pop()
					}
					return D{Size: ar.Max}
				}),
				layout.Rigid(layout.Spacer{Width: 11}.Layout),
				layout.Flexed(1, func(gtx C) D {
					// Flex passes the head's height down as a minimum.
					gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(u.label(16, name, cardName, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
						layout.Rigid(u.label(13.5, sub, cardSecondary, labelOpts{maxLines: 1}).Layout),
					)
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx C) D { return channelsIcon(gtx, 20, cardMark, cardHead, false) }),
			)
		})
	})
	t.Pop()
}

// fitIn is size scaled to fit in box, its shape kept.
func fitIn(size, box image.Point) image.Point {
	if size.X <= 0 || size.Y <= 0 {
		return box
	}
	if size.X*box.Y > size.Y*box.X {
		return image.Pt(box.X, max(1, box.X*size.Y/size.X))
	}
	return image.Pt(max(1, box.Y*size.X/size.Y), box.Y)
}

// layoutCardLink makes the card on the picture of a shared channel post,
// drawn at pic, a button that opens the channel.
func (u *UI) layoutCardLink(gtx C, up *model.StatusUpdate, pic image.Rectangle) {
	v := &u.status.viewer
	a := up.CardArea
	if up.Channel == nil || a[2] <= a[0] || a[3] <= a[1] || pic.Empty() || !v.isOpen() {
		return
	}
	r := image.Rect(
		pic.Min.X+int(a[0]*float64(pic.Dx())), pic.Min.Y+int(a[1]*float64(pic.Dy())),
		pic.Min.X+int(a[2]*float64(pic.Dx())), pic.Min.Y+int(a[3]*float64(pic.Dy())))
	if v.card.Clicked(gtx) {
		v.close()
		u.viewChannel(up.Channel.ID)
		return
	}
	t := op.Offset(r.Min).Push(gtx.Ops)
	cg := gtx
	cg.Constraints = layout.Exact(r.Size())
	v.card.Layout(cg, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	t.Pop()
}
