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
// post on the light doodle wallpaper: its text in a bubble as wide as the
// card, its photo or video in a bubble as wide, or its sticker bare.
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
	switch {
	case m.Media == model.MediaNone:
		bg := gtx
		bg.Constraints = layout.Constraints{Min: image.Pt(bubbleW, 0), Max: image.Pt(bubbleW, sz.Y/2)}
		body = record(bg, func(gtx C) D {
			txt := record(gtx, func(gtx C) D {
				return layout.Inset{Left: 10, Right: 10, Top: 8, Bottom: 8}.Layout(gtx,
					u.label(16, m.Text, cardName, labelOpts{weight: font.Medium, maxLines: 14}).Layout)
			})
			s := image.Pt(bubbleW, txt.size.Y)
			fillRRect(gtx, image.Rectangle{Max: s}, min(gtx.Dp(14), s.Y/2), cardHead)
			txt.at(gtx, 0, 0)
			return D{Size: s}
		})
	case m.Media == model.MediaSticker:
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
	default:
		in := gtx.Dp(3)
		inner := bubbleW - 2*in
		ps := image.Pt(inner, inner*9/16)
		if pic != nil {
			ps = fitIn(pic.size, image.Pt(inner, sz.Y*9/20))
		}
		picAt = image.Rectangle{Min: image.Pt(in, in)}
		picAt.Max = picAt.Min.Add(ps)
		body = record(gtx, func(gtx C) D {
			s := image.Pt(ps.X+2*in, ps.Y+2*in)
			fillRRect(gtx, image.Rectangle{Max: s}, gtx.Dp(10), cardHead)
			if pic != nil {
				c := clip.UniformRRect(picAt, gtx.Dp(cardPicRadius)).Push(gtx.Ops)
				paintCover(gtx, pic.op, pic.size, picAt)
				c.Pop()
			} else {
				fillRRect(gtx, picAt, gtx.Dp(cardPicRadius), rgb(0xd1d7db))
			}
			if m.Media == model.MediaVideo || m.Media == model.MediaGIF {
				c := picAt.Min.Add(picAt.Size().Div(2))
				fillCircle(gtx, c, gtx.Dp(24), argb(0x000000, 0x90))
				t := op.Offset(c.Sub(image.Pt(gtx.Dp(15), gtx.Dp(15)))).Push(gtx.Ops)
				drawIcon(gtx, icPlayFill, 30, rgb(0xffffff))
				t.Pop()
			}
			return D{Size: s}
		})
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

// cardHead is the card's head: the channel's picture, name and follower
// count, and the channels mark on the right.
func (u *UI) cardHead(gtx C, o *model.ChannelOrigin, avatar *cardPic, r image.Rectangle) {
	name, sub := o.Name, "Channel"
	if ch := u.channelByID(o.ID); ch != nil {
		name = first(name, ch.Name)
		if ch.Followers > 0 {
			sub = followers(ch.Followers)
		}
	}
	name = first(name, "Channel")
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
