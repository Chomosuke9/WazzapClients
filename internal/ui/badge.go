package ui

import (
	"fmt"
	"image"
	"image/color"
	"strconv"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"github.com/chomosuke9/wazzapclients/internal/desktop"
)

// setBadge puts the badge on the window's taskbar button; tests replace it.
var setBadge = desktop.SetBadge

// showBadge shows how many chats are unread on the window's taskbar
// button, the count the tray icon's tooltip has.
func (h *host) showBadge() {
	if h.unread == 0 {
		setBadge(h.hwnd, "", nil)
		return
	}
	text := fmt.Sprintf("%d unread chats", h.unread)
	if h.unread == 1 {
		text = "1 unread chat"
	}
	n := h.unread
	setBadge(h.hwnd, text, func(px int) *image.RGBA { return badgeIcon(px, n) })
}

// badgeRed is the badge's color, whatever the theme: the taskbar isn't
// the app's, and the app's icon under it is green.
var badgeRed = color.NRGBA{R: 0xd9, G: 0x2c, B: 0x3a, A: 0xff}

// badgeIcon draws count in a disc, px pixels square; past 99 it's "99+".
func badgeIcon(px, count int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, px, px))
	r := float32(px) / 2
	k := 0.5523 * r
	z := vector.NewRasterizer(px, px)
	z.MoveTo(2*r, r)
	z.CubeTo(2*r, r+k, r+k, 2*r, r, 2*r)
	z.CubeTo(r-k, 2*r, 0, r+k, 0, r)
	z.CubeTo(0, r-k, r-k, 0, r, 0)
	z.CubeTo(r+k, 0, 2*r, r-k, 2*r, r)
	z.ClosePath()
	z.Draw(img, img.Bounds(), image.NewUniform(badgeRed), image.Point{})

	text, size := strconv.Itoa(count), 0.78
	switch {
	case count > 99:
		text, size = "99+", 0.52
	case count > 9:
		size = 0.68
	}
	f, err := opentype.Parse(robotoBold)
	if err != nil {
		return img
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size * float64(px), DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return img
	}
	defer face.Close()
	// Centered by its ink, not its advance and line height.
	b, _ := font.BoundString(face, text)
	mid := fixed.I(px) / 2
	d := font.Drawer{Dst: img, Src: image.White, Face: face,
		Dot: fixed.Point26_6{X: mid - (b.Min.X+b.Max.X)/2, Y: mid - (b.Min.Y+b.Max.Y)/2}}
	d.DrawString(text)
	return img
}
