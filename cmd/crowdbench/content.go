package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/sticker"
)

// media is what the crowd sends besides words, uploaded once and sent by
// everyone: a download is then as real, and the uploads aren't measured.
type media struct {
	photos   []*waE2E.ImageMessage
	stickers []*waE2E.StickerMessage
}

const (
	photoCount   = 24
	stickerCount = 16
	movingCount  = 6 // of the stickers, when ffmpeg is there to make them
)

// upload draws the pictures and has p upload them.
func upload(ctx context.Context, p *person, dir string) (*media, error) {
	m := &media{}
	r := rand.New(rand.NewPCG(2, 2))
	for range photoCount {
		// A phone's photo as WhatsApp sends it in standard quality.
		w, h := 1600, 1200
		if r.IntN(2) == 0 {
			w, h = h, w
		}
		img := scene(r, w, h)
		var full, thumb bytes.Buffer
		if err := jpeg.Encode(&full, img, &jpeg.Options{Quality: 75}); err != nil {
			return nil, err
		}
		if err := jpeg.Encode(&thumb, smaller(img, 72), &jpeg.Options{Quality: 50}); err != nil {
			return nil, err
		}
		up, err := p.cli.Upload(ctx, full.Bytes(), whatsmeow.MediaImage)
		if err != nil {
			return nil, fmt.Errorf("uploading a photo: %w", err)
		}
		m.photos = append(m.photos, &waE2E.ImageMessage{
			URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256,
			FileLength: &up.FileLength, Mimetype: proto.String("image/jpeg"), Width: proto.Uint32(uint32(w)), Height: proto.Uint32(uint32(h)),
			JPEGThumbnail: thumb.Bytes(),
		})
	}
	moving := movingCount
	if sticker.FFmpeg() == "" {
		log.Print("no ffmpeg: no sticker moves")
		moving = 0
	}
	for i := range stickerCount {
		var data []byte
		var err error
		if i < moving {
			data, err = movingSticker(r, dir)
		} else {
			var b bytes.Buffer
			if err = png.Encode(&b, blob(r.Float64(), 512, 0)); err == nil {
				data, err = sticker.FromImage(b.Bytes(), sticker.Text{})
			}
		}
		if err != nil {
			return nil, fmt.Errorf("making a sticker: %w", err)
		}
		up, err := p.cli.Upload(ctx, data, whatsmeow.MediaImage)
		if err != nil {
			return nil, fmt.Errorf("uploading a sticker: %w", err)
		}
		m.stickers = append(m.stickers, &waE2E.StickerMessage{
			URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256,
			FileLength: &up.FileLength, Mimetype: proto.String("image/webp"), Width: proto.Uint32(512), Height: proto.Uint32(512),
			IsAnimated: proto.Bool(i < moving),
		})
	}
	return m, nil
}

// write makes up someone's next message, and the words in it. One in four
// in the group is an extended text, an answer to what someone else said.
func (m *media) write(r *rand.Rand, toGroup bool) (*waE2E.Message, string) {
	if !toGroup {
		text := privateText(r)
		return m.message(r, text), text
	}
	if r.IntN(4) == 0 {
		text := pick(r, answers)
		return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String(text)}}, text
	}
	text := groupText(r)
	return m.message(r, text), text
}

// message is what someone says: words mostly, and then a photo, a sticker
// or an interactive message.
func (m *media) message(r *rand.Rand, text string) *waE2E.Message {
	switch n := r.IntN(100); {
	case n < 12:
		img := proto.Clone(m.photos[r.IntN(len(m.photos))]).(*waE2E.ImageMessage)
		if r.IntN(2) == 0 {
			img.Caption = proto.String(text)
		}
		return &waE2E.Message{ImageMessage: img}
	case n < 26:
		return &waE2E.Message{StickerMessage: m.stickers[r.IntN(len(m.stickers))]}
	case n < 34:
		return &waE2E.Message{InteractiveMessage: m.interactive(r, text)}
	}
	return &waE2E.Message{Conversation: proto.String(text)}
}

type button = waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton

func newButton(name string, params any) *button {
	b, err := json.Marshal(params)
	if err != nil {
		panic(err)
	}
	return &button{Name: proto.String(name), ButtonParamsJSON: proto.String(string(b))}
}

// interactive is a message with quick replies, a list, a link and a code,
// or cards with pictures, as shops and bots send them.
func (m *media) interactive(r *rand.Rand, text string) *waE2E.InteractiveMessage {
	type p = map[string]any
	card := func(title, body string, buttons ...*button) *waE2E.InteractiveMessage {
		return &waE2E.InteractiveMessage{
			Header: &waE2E.InteractiveMessage_Header{Title: proto.String(title), HasMediaAttachment: proto.Bool(false)},
			Body:   &waE2E.InteractiveMessage_Body{Text: proto.String(body)},
			Footer: &waE2E.InteractiveMessage_Footer{Text: proto.String("Warung Ramai")},
			InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{
				Buttons: buttons, MessageVersion: proto.Int32(1)}},
		}
	}
	reply := func(s string) *button { return newButton("quick_reply", p{"display_text": s, "id": s}) }
	switch r.IntN(4) {
	case 0:
		return card("Coming along?", text, reply("Yes"), reply("Maybe"), reply("No"))
	case 1:
		return card("Menu", text, newButton("single_select", p{"title": "See the menu", "sections": []p{{"title": "Food", "rows": []p{
			{"title": "Nasi goreng", "description": "Rp 18.000", "id": "1"}, {"title": "Mie ayam", "description": "Rp 15.000", "id": "2"}}}}}))
	case 2:
		return card("10% off", text, newButton("cta_url", p{"display_text": "Open the shop", "url": "https://example.com"}),
			newButton("cta_copy", p{"display_text": "Copy the code", "copy_code": "RAMAI10"}))
	}
	var cards []*waE2E.InteractiveMessage
	for i := range 4 {
		c := card("", fmt.Sprintf("Dish %d, Rp %d.000", i+1, 10+5*i), reply(fmt.Sprintf("Dish %d", i+1)))
		c.Header = &waE2E.InteractiveMessage_Header{HasMediaAttachment: proto.Bool(true),
			Media: &waE2E.InteractiveMessage_Header_ImageMessage{ImageMessage: m.photos[r.IntN(len(m.photos))]}}
		cards = append(cards, c)
	}
	return &waE2E.InteractiveMessage{
		Body: &waE2E.InteractiveMessage_Body{Text: proto.String(text)},
		InteractiveMessage: &waE2E.InteractiveMessage_CarouselMessage_{CarouselMessage: &waE2E.InteractiveMessage_CarouselMessage{
			Cards: cards, MessageVersion: proto.Int32(1)}},
	}
}

// scene is a made-up photo: hills, a sky and the grain of a camera, which
// gives the file a photo's size.
func scene(r *rand.Rand, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	hue, a, b := r.Float64(), 2+4*r.Float64(), 6+9*r.Float64()
	for x := range w {
		t := float64(x) / float64(w)
		hill := int(float64(h) * (0.6 + 0.12*math.Sin(a*t*math.Pi) + 0.05*math.Sin(b*t*math.Pi)))
		for y := range h {
			c := hsv(hue, 0.5, 1-0.5*float64(y)/float64(h))
			if y > hill {
				c = hsv(hue+0.35, 0.6, 0.75-0.5*float64(y-hill)/float64(h))
			}
			n := r.IntN(17) - 8
			c.R, c.G, c.B = grain(c.R, n), grain(c.G, n), grain(c.B, n)
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func grain(v uint8, n int) uint8 { return uint8(min(max(int(v)+n, 0), 255)) }

// blob is a sticker's picture: a face on nothing, leaning by turn.
func blob(hue float64, size int, turn float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s, dx := float64(size), 0.06*math.Sin(turn*2*math.Pi)
	in := func(x, y, cx, cy, r float64) bool { return (x-cx)*(x-cx)+(y-cy)*(y-cy) < r*r }
	for py := range size {
		for px := range size {
			x, y := float64(px)/s, float64(py)/s
			c := color.NRGBA{}
			switch {
			case in(x, y, 0.37+dx, 0.42, 0.05), in(x, y, 0.63+dx, 0.42, 0.05),
				in(x, y, 0.5+dx, 0.58, 0.16) && y > 0.6:
				c = color.NRGBA{40, 30, 30, 255}
			case in(x, y, 0.5+dx, 0.5, 0.4):
				f := hsv(hue, 0.6, 1-0.4*y)
				c = color.NRGBA{f.R, f.G, f.B, 255}
			case in(x, y, 0.5+dx, 0.5, 0.44):
				c = color.NRGBA{255, 255, 255, 255}
			}
			img.SetNRGBA(px, py, c)
		}
	}
	return img
}

func movingSticker(r *rand.Rand, dir string) ([]byte, error) {
	hue := r.Float64()
	pal := color.Palette{color.NRGBA{}, color.NRGBA{40, 30, 30, 255}, color.White}
	for i := range 32 {
		pal = append(pal, hsv(hue, 0.6, 0.6+0.4*float64(i)/31))
	}
	g := &gif.GIF{}
	for f := range 20 {
		src := blob(hue, 256, float64(f)/20)
		p := image.NewPaletted(src.Rect, pal)
		for y := range 256 {
			for x := range 256 {
				p.Set(x, y, src.NRGBAAt(x, y))
			}
		}
		g.Image, g.Delay, g.Disposal = append(g.Image, p), append(g.Delay, 5), append(g.Disposal, gif.DisposalBackground)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "moving.gif")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		return nil, err
	}
	return sticker.Make(path, b.Bytes(), sticker.Text{})
}

func smaller(src *image.RGBA, long int) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	k := float64(max(w, h)) / float64(long)
	dst := image.NewRGBA(image.Rect(0, 0, int(float64(w)/k), int(float64(h)/k)))
	for y := range dst.Rect.Dy() {
		for x := range dst.Rect.Dx() {
			dst.SetRGBA(x, y, src.RGBAAt(int(float64(x)*k), int(float64(y)*k)))
		}
	}
	return dst
}

func hsv(h, s, v float64) color.RGBA {
	f := func(n float64) uint8 {
		k := math.Mod(n+h*6, 6)
		return uint8(255 * (v - v*s*max(0, min(k, 4-k, 1))))
	}
	return color.RGBA{f(5), f(3), f(1), 255}
}
