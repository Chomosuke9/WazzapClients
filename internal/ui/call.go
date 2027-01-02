package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/callio"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// Voice and video calls (model.CallBackend), like WhatsApp's calling
// window (measured on its web calling pictures, 1 px a dp).
//
// The header's call button opens a card with the chat's picture and two
// green buttons, Voice and Video (layoutCallPicker). The call itself takes
// the whole window, dark in either theme (callPal): rounded tiles on top,
// one for each person, with their video or else their picture and name,
// and a bar of buttons below, camera and microphone on the left and the
// red hang up on the right (Decline and Accept while it rings). With one
// other person their tile fills the window and your camera is a small
// tile in its corner; a group call lays everyone out in a grid, you last.
//
// There is one call at a time and the backend holds it: this only shows
// the last CallEvent, so a window opened during a call (the host hands it
// that event) shows the call too.

// callEndedFor is how long an ended call's screen stays, saying so.
const callEndedFor = 1500 * time.Millisecond

type callView struct {
	on   bool // there is a call to show
	c    model.LiveCall
	over bool      // it ended: the screen says so a moment
	gone time.Time // the frame time it was first drawn ended
	anim tween
	// pics are the videos' pictures, by person ("" is your camera).
	pics map[string]*callPicture
	// names are a group's members' names, read once from its info.
	names map[string]string
	// cams are the cameras the camera menu offers, listed as it opens.
	cams []string
}

// callPicture is a video's newest frame as an image op, made again only
// when the frame changes: every image op is a texture of its own.
type callPicture struct {
	op     paint.ImageOp
	size   image.Point
	serial uint64
}

// picture returns who's video ("" is your camera), or nil without one.
func (u *UI) callPicture(who string) *callPicture {
	v := &u.call
	img, serial := u.backend.CallFrame(who)
	if img == nil {
		delete(v.pics, who)
		return nil
	}
	p := v.pics[who]
	if p == nil {
		if v.pics == nil {
			v.pics = make(map[string]*callPicture)
		}
		p = &callPicture{}
		v.pics[who] = p
	}
	if serial != p.serial || p.size == (image.Point{}) {
		p.op, p.size, p.serial = paint.NewImageOp(img), img.Rect.Size(), serial
	}
	return p
}

// callEvent takes the call's new state.
func (u *UI) callEvent(c model.LiveCall) {
	v := &u.call
	if c.State == model.CallEnded {
		// Only the end of the call on screen (one being placed has no
		// ID yet).
		if !v.on || v.over || (v.c.ID != "" && c.ID != "" && v.c.ID != c.ID) {
			return
		}
		v.c, v.over = c, true
		return
	}
	if !v.on || v.over {
		u.requestFocus(nil)
		u.callPicker.open = false
		v.names = nil
		if c.Group && c.ChatID != "" {
			if info := u.backend.Info(c.ChatID); info != nil && info.IsGroup {
				v.names = make(map[string]string, len(info.Members))
				for _, m := range info.Members {
					v.names[m.ID] = m.Name
				}
			}
		}
	}
	v.on, v.c, v.over, v.gone = true, c, false, time.Time{}
}

// callName names someone in the call.
func (u *UI) callName(id string) string {
	if c := u.chatByID(id); c != nil && c.Name != "" {
		return c.Name
	}
	if n := u.call.names[id]; n != "" {
		return n
	}
	return u.contactName(id)
}

// startCall calls a chat: its person, or a group's members.
func (u *UI) startCall(c *model.Chat, video bool) {
	switch {
	case c == nil:
	case u.call.on:
		u.toast("You're already in a call.")
	case isChannelID(c.ID) || u.announcementsOf(c) != nil:
		u.toast("This chat can't be called.")
	default:
		u.backend.StartCall(c.ID, video)
	}
}

// callStatus words how the call is going.
func (u *UI) callStatus(c model.LiveCall) string {
	kind := "voice call"
	if c.Video {
		kind = "video call"
	}
	if c.Group {
		kind = "group " + kind
	}
	switch c.State {
	case model.CallRinging:
		return "Incoming " + kind
	case model.CallCalling:
		return "Calling…"
	case model.CallConnecting:
		return "Connecting…"
	case model.CallEnded:
		if c.Err != "" {
			return c.Err
		}
		return "Call ended"
	}
	d := max(0, u.now().Sub(c.Since)).Truncate(time.Second)
	if d >= time.Hour {
		return fmt.Sprintf("%d:%02d:%02d", int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

// callTile is one person's place in the call's window.
type callTile struct {
	id, name string
	me       bool
	ringing  bool
	muted    bool
	pic      *callPicture
}

// layoutCall draws the call over everything.
func (u *UI) layoutCall(gtx C) {
	v := &u.call
	if !v.on && v.anim.v == 0 {
		return
	}
	if v.on && v.over {
		if v.gone.IsZero() {
			v.gone = gtx.Now
		}
		if left := callEndedFor - gtx.Now.Sub(v.gone); left <= 0 {
			v.on = false
		} else {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
		}
	}
	c := v.c
	live := v.on && !v.over
	if live {
		b := u.backend
		switch {
		case u.btn("call:answer").Clicked(gtx):
			b.AnswerCall()
		case u.btn("call:end").Clicked(gtx):
			b.EndCall()
		case u.btn("call:mute").Clicked(gtx):
			b.SetCallMuted(!c.Muted)
		case u.btn("call:cams").Clicked(gtx):
			u.openCameraMenu()
		case u.btn("call:cam").Clicked(gtx):
			b.SetCallCamera(!c.Camera)
		}
	}
	a := v.anim.step(gtx, v.on, durSlide)
	if a == 0 && !v.on {
		*v = callView{}
		return
	}
	if !v.on {
		var done func()
		gtx, done = fadeOut(gtx)
		defer done()
	}
	cp := callPal
	sz := gtx.Constraints.Max
	e := easeOut(a)
	fillRect(gtx, image.Rectangle{Max: sz}, faded(cp.Bg, e))
	if v.on {
		// Nothing underneath takes clicks or the keyboard meanwhile.
		focusTrap(gtx)
		noFocus(u.btn("call:bg")).Layout(gtx, func(gtx C) D { return D{Size: sz} })
	}
	defer pushFx(gtx, e, moveBy(0, float32(gtx.Dp(12))*(1-e))).Pop()
	if c.State == model.CallActive {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)}) // the clock
	}

	// The tiles: the others, then you in a group call.
	var tiles []callTile
	for _, p := range c.People {
		t := callTile{id: p.ID, name: u.callName(p.ID), ringing: p.Ringing && c.State != model.CallCalling, muted: p.Muted}
		if live && p.Video {
			t.pic = u.callPicture(p.ID)
		}
		tiles = append(tiles, t)
	}
	if len(tiles) == 0 {
		// A group being called, before WhatsApp says who's in it.
		tiles = append(tiles, callTile{id: c.ChatID, name: u.callName(c.ChatID)})
	}
	var own *callPicture
	if live && c.Camera {
		own = u.callPicture("")
	}
	grid := len(tiles) > 1
	if grid {
		tiles = append(tiles, callTile{id: u.meID, name: "You", me: true, muted: c.Muted, pic: own})
	}

	barH, m, gap := gtx.Dp(91), gtx.Dp(9), gtx.Dp(5)
	stage := image.Rect(m, m, sz.X-m, sz.Y-barH)
	cols, rows := callGrid(len(tiles), stage.Size())
	tw := (stage.Dx() - (cols-1)*gap) / cols
	th := (stage.Dy() - (rows-1)*gap) / rows
	for i, t := range tiles {
		col, row := i%cols, i/cols
		// A last row that isn't full is centered.
		x := stage.Min.X + col*(tw+gap)
		if n := len(tiles) - row*cols; row == rows-1 && n < cols {
			x += (cols - n) * (tw + gap) / 2
		}
		r := image.Rect(x, stage.Min.Y+row*(th+gap), x+tw, stage.Min.Y+row*(th+gap)+th)
		u.layoutCallTile(gtx, t, r, !grid)
	}
	if !grid && own != nil {
		// Your camera, a small tile in the corner of theirs.
		w := min(gtx.Dp(220), stage.Dx()/3)
		h := w * own.size.Y / max(1, own.size.X)
		in := gtx.Dp(12)
		r := image.Rect(stage.Max.X-in-w, stage.Max.Y-in-h, stage.Max.X-in, stage.Max.Y-in)
		st := clip.UniformRRect(r, gtx.Dp(12)).Push(gtx.Ops)
		paintCover(gtx, own.op, own.size, r)
		st.Pop()
	}

	u.layoutCallBar(gtx, c, live, image.Rect(0, sz.Y-barH, sz.X, sz.Y))
}

// callGrid is how many columns and rows n tiles take in a stage of size
// sz: the split whose tiles come closest to 4:3.
func callGrid(n int, sz image.Point) (cols, rows int) {
	cols, rows = 1, n
	best := math.Inf(1)
	for c := 1; c <= n; c++ {
		r := (n + c - 1) / c
		ratio := (float64(sz.X) / float64(c)) / max(1, float64(sz.Y)/float64(r))
		if d := math.Abs(math.Log(ratio / (4.0 / 3))); d < best {
			best, cols, rows = d, c, r
		}
	}
	return cols, rows
}

// layoutCallTile draws someone's tile in r: their video, or their
// picture over their name. alone is the tile of a call with one person,
// whose video shows whole instead of filling the tile.
func (u *UI) layoutCallTile(gtx C, t callTile, r image.Rectangle, alone bool) {
	cp := callPal
	radius := gtx.Dp(12)
	fillRRect(gtx, r, radius, cp.Tile)
	if t.pic != nil {
		st := clip.UniformRRect(r, radius).Push(gtx.Ops)
		if alone {
			paintContain(gtx, t.pic.op, t.pic.size, r)
		} else {
			paintCover(gtx, t.pic.op, t.pic.size, r)
		}
		st.Pop()
		if !alone {
			// Whose video it is, in the corner.
			func() {
				in := gtx.Dp(10)
				lg := gtx
				lg.Constraints = layout.Constraints{Max: image.Pt(r.Dx()-2*in-gtx.Dp(16), gtx.Dp(26))}
				rec := record(lg, func(gtx C) D {
					return layout.Inset{Left: 8, Right: 8, Top: 3, Bottom: 3}.Layout(gtx,
						u.label(13, t.name, cp.Text, labelOpts{maxLines: 1}).Layout)
				})
				at := image.Pt(r.Min.X+in, r.Max.Y-in-rec.size.Y)
				fillRRect(gtx, image.Rectangle{Min: at, Max: at.Add(rec.size)}, rec.size.Y/2, faded(cp.Badge, 0.7))
				rec.at(gtx, at.X, at.Y)
			}()
		}
	} else {
		func() {
			defer op.Offset(r.Min).Push(gtx.Ops).Pop()
			tg := gtx
			tg.Constraints = layout.Exact(r.Size())
			layout.Center.Layout(tg, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				side := unit.Dp(float32(min(r.Dy()*3/10, r.Dx()*3/10, gtx.Dp(150))) / gtx.Metric.PxPerDp)
				side = max(side, 40)
				// The name takes the person's color, as in a chat.
				col := cp.Text
				if s := u.pal.Senders; len(s) > 0 && !t.me {
					col = s[personTint(t.id, t.name)%len(s)]
				}
				children := []layout.FlexChild{
					layout.Rigid(func(gtx C) D { return u.avatar(gtx, t.id, t.name, false, side) }),
					layout.Rigid(layout.Spacer{Height: 22}.Layout),
					layout.Rigid(u.label(21, t.name, col, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
				}
				if t.ringing {
					children = append(children,
						layout.Rigid(layout.Spacer{Height: 6}.Layout),
						layout.Rigid(u.label(14, "Ringing…", cp.Sub, labelOpts{maxLines: 1}).Layout))
				}
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
			})
		}()
	}
	if t.muted {
		// A black disc in the corner, the microphone struck through.
		d, in := gtx.Dp(44), gtx.Dp(11)
		defer op.Offset(r.Min.Add(image.Pt(in, in))).Push(gtx.Ops).Pop()
		fillCircle(gtx, image.Pt(d/2, d/2), d/2, cp.Badge)
		centerIn(gtx, d, iconW(icMicOff, 24, cp.Text))
	}
}

// layoutCallBar draws the bar under the tiles: camera and microphone on
// the left, who and how long in the middle, hang up on the right.
func (u *UI) layoutCallBar(gtx C, c model.LiveCall, live bool, r image.Rectangle) {
	cp := callPal
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	w, h := r.Dx(), r.Dy()
	// pill draws a button; with more, the key of a second button, its
	// right end is an arrow that opens a menu, as WhatsApp's camera and
	// microphone buttons have.
	pill := func(key string, x, pw, ph int, ic *icon.Icon, bg, fg color.NRGBA, more string) {
		defer op.Offset(image.Pt(x, (h-ph)/2)).Push(gtx.Ops).Pop()
		arrow := 0
		if more != "" {
			arrow = gtx.Dp(30)
		}
		cl := u.btn(key)
		clickable(gtx, cl, func(gtx C) D {
			box := image.Rect(0, 0, pw, ph)
			fillRRect(gtx, box, ph/2, bg)
			if a := u.hover(gtx, cl); a > 0 {
				fillRRect(gtx, box, ph/2, faded(cp.Text, 0.12*a))
			}
			gtx.Constraints = layout.Exact(image.Pt(pw-arrow+arrow/4, ph))
			layout.Center.Layout(gtx, iconW(ic, 26, fg))
			return D{Size: box.Size()}
		})
		if more != "" {
			// After the button, on top of it, or the button would hide it.
			defer op.Offset(image.Pt(pw-arrow-gtx.Dp(4), 0)).Push(gtx.Ops).Pop()
			clickable(gtx, u.btn(more), func(gtx C) D {
				gtx.Constraints = layout.Exact(image.Pt(arrow+gtx.Dp(4), ph))
				return layout.W.Layout(gtx, iconW(icDropDown, 22, fg))
			})
		}
	}
	edge, gap := gtx.Dp(10), gtx.Dp(9)
	pw, ph := gtx.Dp(77), gtx.Dp(45)
	ew, eh := gtx.Dp(78), gtx.Dp(40)
	left, right := edge, w-edge
	switch {
	case !live:
	case c.State == model.CallRinging:
		answer := icCallFill
		if c.Video {
			answer = icVideoFill
		}
		pill("call:answer", right-ew, ew, eh, answer, u.pal.Green, u.pal.OnGreen, "")
		pill("call:end", right-2*ew-gap, ew, eh, icCallEnd, cp.End, cp.Text, "")
		right -= 2*ew + gap
	default:
		// The camera's icon is struck through while it's off; a muted
		// microphone's button turns white besides.
		cam := icVideoOff
		if c.Camera {
			cam = icVideoFill
		}
		mic, micBg, micFg := icMicFill, cp.Pill, cp.Text
		if c.Muted {
			mic, micBg, micFg = icMicOff, cp.Text, cp.Bg
		}
		if c.State == model.CallActive {
			pill("call:cam", left, pw, ph, cam, cp.Pill, cp.Text, "call:cams")
			left += pw + gap
		}
		pill("call:mute", left, pw, ph, mic, micBg, micFg, "")
		left += pw + gap
		pill("call:end", right-ew, ew, eh, icCallEnd, cp.End, cp.Text, "")
		right -= ew
	}

	// Who the call is with and how it's going, in the middle.
	title := u.callName(c.ChatID)
	side := max(left, w-right) + gtx.Dp(16)
	if w-2*side < gtx.Dp(80) {
		return
	}
	defer op.Offset(image.Pt(side, 0)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(w-2*side, h))
	layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.label(15, title, cp.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(u.label(13, u.callStatus(c), cp.Sub, labelOpts{maxLines: 1}).Layout),
		)
	})
}

// openCameraMenu opens the camera button's menu: the system's cameras,
// virtual ones (OBS's) among them, the one calls use ticked.
func (u *UI) openCameraMenu() {
	u.call.cams = callio.Cameras() // listed once: on Windows it asks ffmpeg
	u.ctx = ctxMenu{kind: ctxCallCamera, at: u.mouse}
}

func (u *UI) callCameraItems() []menuItem {
	cams := u.call.cams
	if len(cams) == 0 {
		return []menuItem{{key: "cam:none", note: true, label: "No camera was found."}}
	}
	cur := u.backend.Pref(prefCamera)
	if !slices.Contains(cams, cur) {
		cur = cams[0] // the default, or one that is gone
	}
	var items []menuItem
	for i, name := range cams {
		items = append(items, menuItem{key: fmt.Sprint("cam:", i), ic: icVideoLine, label: name, tick: name == cur,
			run: func() {
				u.backend.SetCallCameraSource(name)
				if name == callio.StreamSource {
					u.toast("In OBS: Settings > Stream > Service \"Custom\", server " + callio.StreamURL + ", then Start Streaming. It can stay on between calls.")
				}
			}})
	}
	return items
}

// paintContain paints img scaled to fit inside r whole (like CSS
// object-fit: contain), centered.
func paintContain(gtx C, img paint.ImageOp, size image.Point, r image.Rectangle) {
	if size.X <= 0 || size.Y <= 0 || r.Empty() {
		return
	}
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	s := min(float32(r.Dx())/float32(size.X), float32(r.Dy())/float32(size.Y))
	off := f32.Pt(
		float32(r.Min.X)+(float32(r.Dx())-float32(size.X)*s)/2,
		float32(r.Min.Y)+(float32(r.Dy())-float32(size.Y)*s)/2,
	)
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(s, s)).Offset(off)).Push(gtx.Ops).Pop()
	img.Filter = paint.FilterLinear
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// The call card: what the header's call button opens, as in WhatsApp. The
// chat's picture and name over two green buttons, Voice and Video.

type callPicker struct {
	open   bool
	chatID string
	at     image.Point // the pointer when it opened, in content coordinates
	anim   tween
}

// openCallPicker opens the card under the header's call button.
func (u *UI) openCallPicker() {
	if u.selected == nil {
		return
	}
	u.callPicker.open, u.callPicker.chatID, u.callPicker.at = true, u.selected.ID, u.mouse
	u.requestFocus(nil)
}

func (u *UI) layoutCallPicker(gtx C) {
	cc := &u.callPicker
	if !cc.open && cc.anim.v == 0 {
		return
	}
	c := u.chatByID(cc.chatID)
	if c == nil {
		cc.open = false
	}
	for _, video := range []bool{false, true} {
		key := "callpicker:voice"
		if video {
			key = "callpicker:video"
		}
		if cc.open && u.btn(key).Clicked(gtx) {
			cc.open = false
			u.startCall(c, video)
		}
	}
	if noFocus(u.btn("callpicker:bg")).Clicked(gtx) {
		cc.open = false
	}
	a := cc.anim.step(gtx, cc.open, durPopIn)
	if a == 0 && !cc.open || c == nil {
		return
	}
	if !cc.open {
		var done func()
		gtx, done = fadeOut(gtx)
		defer done()
	}
	p := u.pal
	sz := gtx.Constraints.Max
	if cc.open {
		// A click anywhere else closes it.
		focusTrap(gtx)
		noFocus(u.btn("callpicker:bg")).Layout(gtx, func(gtx C) D { return D{Size: sz} })
	}
	w := min(gtx.Dp(424), sz.X-gtx.Dp(16))
	pad := gtx.Dp(20)
	sub := c.Presence
	if c.IsGroup {
		sub = "Call everyone in this group"
	}
	body := func(gtx C) D {
		gtx.Constraints = layout.Exact(image.Pt(w-2*pad, 0))
		gtx.Constraints.Max.Y = sz.Y
		button := func(key string, ic *icon.Icon, label string) layout.Widget {
			return func(gtx C) D {
				cl := u.btn(key)
				return clickable(gtx, cl, func(gtx C) D {
					bw, bh := gtx.Constraints.Max.X, gtx.Dp(46)
					box := image.Rect(0, 0, bw, bh)
					fillRRect(gtx, box, bh/2, p.Green)
					if h := u.hover(gtx, cl); h > 0 {
						fillRRect(gtx, box, bh/2, faded(p.OnGreen, 0.1*h))
					}
					gtx.Constraints = layout.Exact(box.Size())
					return layout.Center.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min = image.Point{}
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(iconW(ic, 22, p.OnGreen)),
							layout.Rigid(layout.Spacer{Width: 10}.Layout),
							layout.Rigid(u.label(15.5, label, p.OnGreen, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
						)
					})
				})
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.avatar(gtx, c.ID, c.Name, c.IsGroup, 48) }),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Flexed(1, func(gtx C) D {
						rows := []layout.FlexChild{
							layout.Rigid(u.label(17, c.Name, p.Text, labelOpts{maxLines: 1}).Layout),
						}
						if sub != "" {
							rows = append(rows, layout.Rigid(u.label(14, sub, p.TextSecondary, labelOpts{maxLines: 1}).Layout))
						}
						d := layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
						d.Size.X = gtx.Constraints.Max.X
						return d
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: 18}.Layout),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, button("callpicker:voice", icCallFill, "Voice")),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Flexed(1, button("callpicker:video", icVideoFill, "Video")),
				)
			}),
		)
	}
	rec := record(gtx, body)
	h := rec.size.Y + 2*pad
	// Under the button, its right edge a little past the pointer.
	x := max(gtx.Dp(8), min(cc.at.X+gtx.Dp(60), sz.X-gtx.Dp(8))-w)
	y := min(cc.at.Y+gtx.Dp(30), sz.Y-h-gtx.Dp(8))
	e := easeOut(a)
	defer pushFx(gtx, e, moveBy(0, -float32(gtx.Dp(8))*(1-e))).Pop()
	box := image.Rect(x, y, x+w, y+h)
	fillRRect(gtx, box.Inset(-1), gtx.Dp(17), p.PopupBorder)
	fillRRect(gtx, box, gtx.Dp(16), p.Dialog)
	// Clicks on the card itself stay in it.
	st := op.Offset(box.Min).Push(gtx.Ops)
	noFocus(u.btn("callpicker:card")).Layout(gtx, func(gtx C) D { return D{Size: box.Size()} })
	st.Pop()
	rec.at(gtx, x+pad, y+pad)
}
