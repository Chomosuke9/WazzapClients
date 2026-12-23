package main

import (
	"fmt"
	"image"
	"image/draw"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	xdraw "golang.org/x/image/draw"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/ui"
)

// film renders an animation as a grid of frames, step apart: the top row
// opens the overlay, the bottom row closes it again with Esc. Besides the
// -overlay names, "info" opens the info panel, "message" receives a message
// and "reorder" moves a chat up the list (these two have no closing row),
// "hover" moves the pointer onto the -at point and then away, and "typing"
// shows someone typing, then their message replacing the bubble.
// "typists" shows a second person typing in a group (-ochat work), then
// the first stopping.
// "privacy" turns privacy mode on and off, and "privacyhover" points at
// the -at point with privacy mode on, then away.
// "flowdrag" drags a block onto a wire of the flow editor, then pulls a
// wire to where nothing is (at the default -w and -h).
// "scroll" turns the mouse wheel up at the -at point, over the open chat,
// then a message comes while it's scrolled up.
// "viewer-click" clicks the thumbnail at -at to include its real origin.
func film(name, chat string, x, y, w, h int, scale float32, step time.Duration) (*image.RGBA, error) {
	const frames = 6
	b := mock.New()
	u := ui.New(b)
	u.Start(func() {})
	u.SetDark(!light)
	u.SelectID(chat)

	win, err := headless.NewWindow(w, h)
	if err != nil {
		return nil, err
	}
	defer win.Release()
	now := time.Now()
	var ops op.Ops
	var router input.Router
	frame := func(capture bool) (*image.RGBA, error) {
		ops.Reset()
		u.Layout(layout.Context{
			Ops:         &ops,
			Now:         now,
			Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
			Constraints: layout.Exact(image.Pt(w, h)),
			Source:      router.Source(),
		})
		router.Frame(&ops)
		if !capture {
			return nil, nil
		}
		if err := win.Frame(&ops); err != nil {
			return nil, err
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		return img, win.Screenshot(img)
	}
	settle := func() {
		for range 4 {
			now = now.Add(time.Second)
			frame(false)
		}
	}
	var each func(i int) // queues input for a row's i-th frame
	row := func() ([]*image.RGBA, error) {
		var out []*image.RGBA
		for i := range frames {
			if each != nil {
				each(i)
			}
			img, err := frame(true)
			if err != nil {
				return nil, err
			}
			out = append(out, img)
			now = now.Add(step)
		}
		return out, nil
	}

	point := func(x, y int) {
		router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y)), Time: time.Duration(now.UnixNano())})
	}
	// drag moves something held from one place to another (in dp) over the
	// next row's frames, and lets it go before the last two.
	drag := func(from, to f32.Point) {
		at := func(kind pointer.Kind, b pointer.Buttons, p f32.Point) {
			router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Buttons: b, Position: p.Mul(scale), Time: time.Duration(now.UnixNano())})
		}
		at(pointer.Move, 0, from)
		at(pointer.Press, pointer.ButtonPrimary, from)
		frame(false)
		each = func(i int) {
			switch n := frames - 2; {
			case i < n:
				at(pointer.Move, pointer.ButtonPrimary, from.Add(to.Sub(from).Mul(float32(i+1)/float32(n))))
			case i == n:
				at(pointer.Release, 0, to)
			}
		}
	}
	// vote votes in the chat's first poll.
	vote := func(option int) {
		for _, m := range b.Messages(chat, 100) {
			if m.Poll != nil {
				b.VotePoll(m, []int{option})
				return
			}
		}
	}
	settle()
	switch name {
	case "viewer-click":
		point(x, y)
		pos := f32.Pt(float32(x), float32(y))
		router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: pos, Buttons: pointer.ButtonPrimary},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos})
	case "vote":
		vote(1)
	case "hover":
		point(x, y)
	case "scroll":
		point(x, y)
		router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y)), Scroll: f32.Pt(0, -600*scale)})
	case "privacy":
		u.SetPrivacy(true)
	case "privacyhover":
		// Privacy mode on, then the pointer onto the -at point.
		u.SetPrivacy(true)
		settle()
		point(x, y)
	case "info":
		u.ShowInfo(0, 0)
	case "message":
		if ms := b.Messages(chat, 1); len(ms) > 0 {
			b.Forward(ms, []string{chat})
		}
	case "reorder":
		// A chat far down the list gets a message and moves up.
		if ms := b.Messages(chat, 1); len(ms) > 0 {
			b.Forward(ms, []string{"gym"})
		}
	case "typing":
		b.SetTyping(chat, "Clara", true)
	case "typists":
		// In a group, Bima starts typing too.
		b.SetTyping(chat, "Clara", true)
		settle()
		b.SetTyping(chat, "Bima", true)
	case "ghost":
		u.SetGhost(true)
	case "flowdrag":
		// In the flow editor, Wait goes from the list onto a wire.
		u.ShowOverlay("flow", 0, 0)
		settle()
		drag(f32.Pt(80, 593), f32.Pt(449, 335))
	default:
		u.ShowOverlay(name, x, y)
	}
	open, err := row()
	if err != nil {
		return nil, err
	}
	rows := [][]*image.RGBA{open}
	if name != "message" && name != "reorder" {
		settle()
		switch name {
		case "vote":
			vote(0) // the vote moves to another option
		case "hover", "privacyhover":
			point(w-2, h-2)
		case "privacy":
			u.SetPrivacy(false)
		case "scroll":
			b.Receive(chat, "Clara", "Anyone there?")
		case "typing":
			// They stop typing and their message comes right after,
			// taking the bubble's place.
			b.SetTyping(chat, "", false)
			b.Receive(chat, "Clara", "Sure, sending it now")
		case "typists":
			// Clara stops, and Bima's avatar slides over into her place.
			b.SetTyping(chat, "Clara", false)
		case "ghost":
			u.SetGhost(false)
		case "flowdrag":
			// Undone, then a wire is pulled from Send message to nothing,
			// which offers the blocks to put there.
			router.Queue(key.Event{Name: "Z", Modifiers: key.ModCtrl, State: key.Press})
			settle()
			drag(f32.Pt(890, 479), f32.Pt(930, 600))
		default:
			u.Escape()
		}
		shut, err := row()
		if err != nil {
			return nil, err
		}
		rows = append(rows, shut)
	}

	// Frames at half size, in a grid.
	fw, fh := w/2, h/2
	grid := image.NewRGBA(image.Rect(0, 0, fw*frames, fh*len(rows)))
	for r, imgs := range rows {
		for i, img := range imgs {
			dst := image.Rect(i*fw, r*fh, (i+1)*fw, (r+1)*fh)
			xdraw.ApproxBiLinear.Scale(grid, dst, img, img.Bounds(), draw.Src, nil)
		}
	}
	fmt.Printf("film: %d frames per row, %v apart\n", frames, step)
	return grid, nil
}
