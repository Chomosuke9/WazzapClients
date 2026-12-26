package ui

import (
	"image"
	"image/color"
	"runtime"
	"strings"

	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Privacy mode is for using the app where others can see the screen. It
// hides who you talk with and what was said: names and messages become
// bars, profile pictures and photos are blurred. Pointing at a chat row,
// a message or the chat's header shows it. Times, ticks and unread
// counts stay.
//
// Hiding happens where text and pictures are drawn: hiding sets u.secret
// for what is drawn next, which u.label, layoutSpans, drawAvatar and
// messageImage read. What it hides is of one of the parts below, each with
// a switch of its own, and what's of another part inside it says so with
// as or labelOf.

// secretParts are kinds of things privacy mode hides, as a set.
type secretParts uint8

const (
	secretAvatars  secretParts = 1 << iota // people's and groups' pictures
	secretNames                            // and their names, wherever they show
	secretPreviews                         // the chat list's last messages
	secretMessages                         // what's in a chat: texts, pictures, files
)

// Preferences (Backend.Pref keys) of privacy mode, on when "on". The
// toggle and screen recording blocking are extra features (extras.go),
// off until turned on.
const (
	prefPrivacy       = "privacy_mode"
	prefPrivacyToggle = "privacy_toggle" // the title bar's eye and Ctrl+Shift+P
	prefNoCapture     = "hide_capture"   // keep the window out of screen recordings
)

// privacyParts are the switches of what privacy mode hides, each on unless
// its preference is "off".
var privacyParts = []struct {
	pref       string
	part       secretParts
	title, sub string
}{
	{"privacy_avatars", secretAvatars, "Profile pictures", "Of people and groups"},
	{"privacy_names", secretNames, "Names", "Of people and groups, in the chat list and inside chats"},
	{"privacy_previews", secretPreviews, "Message previews", "Last messages in the chat list"},
	{"privacy_messages", secretMessages, "Messages", "Texts, photos and files inside chats"},
}

// privacyPartPrefs are the parts' preferences.
func privacyPartPrefs() []string {
	var out []string
	for _, p := range privacyParts {
		out = append(out, p.pref)
	}
	return out
}

type privacyState struct {
	on        bool
	toggle    bool // the extra feature that offers privacy mode
	noCapture bool
	parts     secretParts      // what the mode hides
	fx        tween            // the mode turning on and off
	v         float32          // fx this frame, eased
	btn       widget.Clickable // in the title bar
}

// loadPrivacy reads privacy mode's preferences.
func (u *UI) loadPrivacy() {
	ps := &u.privacy
	ps.toggle = extraOn(u.backend, prefPrivacyToggle)
	ps.on = ps.toggle && extraOn(u.backend, prefPrivacy)
	ps.noCapture = extraOn(u.backend, prefNoCapture)
	ps.parts = 0
	for _, p := range privacyParts {
		if u.backend == nil || prefOn(u.backend, p.pref) {
			ps.parts |= p.part
		}
	}
	ps.fx.snap(ps.on)
	ps.v = 0
	if ps.on {
		ps.v = 1
	}
}

// SetPrivacy turns privacy mode on or off, and its toggle on (used for
// screenshots).
func (u *UI) SetPrivacy(on bool) {
	u.privacy.toggle = true
	setExtra(u.backend, prefPrivacyToggle, true)
	u.setPrivacyMode(on)
}

// setPrivacyMode turns privacy mode on or off.
func (u *UI) setPrivacyMode(on bool) {
	u.privacy.on = on
	setExtra(u.backend, prefPrivacy, on)
	if on {
		u.toast("Privacy mode is on. Point at something to see it.")
	} else {
		u.toast("Privacy mode is off")
	}
}

// updatePrivacy toggles privacy mode with Ctrl+Shift+P and steps the
// mode's fade. The title bar's button is layoutPrivacyButton.
func (u *UI) updatePrivacy(gtx C) {
	ps := &u.privacy
	for {
		ev, ok := gtx.Event(key.Filter{Name: "P", Required: key.ModShortcut | key.ModShift})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press && ps.toggle {
			u.setPrivacyMode(!ps.on)
		}
	}
	ps.v = smooth(ps.fx.step(gtx, ps.on, durHoverOut))
}

// hiding hides what is drawn until the returned function runs, which is of
// parts unless as says otherwise. It shows while revealed is set (the
// pointer is on it). Each key fades on its own.
//
//	defer u.hiding(gtx, secretPreviews, "row:"+id, hovered)()
func (u *UI) hiding(gtx C, parts secretParts, key string, revealed bool) (restore func()) {
	secret, veil := u.secret, u.veiled
	u.veiled = 0
	if u.privacy.v > 0 {
		r := smooth(u.anims.fade(gtx, animKey{id: key, tag: tagReveal}, revealed, durHoverIn, durHoverOut))
		u.veiled = u.privacy.v * (1 - r)
	}
	u.secret = u.secretOf(parts)
	return func() { u.secret, u.veiled = secret, veil }
}

// secretOf is how much something of parts is hidden here: all that hiding
// hides if privacy mode hides any of them, or nothing.
func (u *UI) secretOf(parts secretParts) float32 {
	if u.privacy.parts&parts == 0 {
		return 0
	}
	return u.veiled
}

// as says that what is drawn until the returned function runs is of
// parts, inside something hidden: a name in a message. A label takes what
// hides it as it's made, not as it's laid out: see labelOf.
func (u *UI) as(parts secretParts) (restore func()) {
	prev := u.secret
	u.secret = u.secretOf(parts)
	return func() { u.secret = prev }
}

// labelOf is a label (u.label) of parts.
func (u *UI) labelOf(parts secretParts, size unit.Sp, txt string, col color.NRGBA, o ...labelOpts) labelStyle {
	defer u.as(parts)()
	return u.label(size, txt, col, o...)
}

// withMentions adds names to the parts of txt, a line drawn whole, if it
// mentions someone by name.
func (p secretParts) withMentions(txt string) secretParts {
	for {
		_, rest, ok := strings.Cut(txt, string(mentionStart))
		if !ok {
			return p
		}
		var name string
		if name, txt, _ = strings.Cut(rest, string(mentionEnd)); mentionNames(name) {
			return p | secretNames
		}
	}
}

// unhidden shows what is drawn until the returned function runs, inside
// something hidden: times, ticks and counts.
func (u *UI) unhidden() (restore func()) {
	secret, veil := u.secret, u.veiled
	u.secret, u.veiled = 0, 0
	return func() { u.secret, u.veiled = secret, veil }
}

// blurred reports whether pictures drawn now are blurred. They don't fade:
// they switch halfway.
func (u *UI) blurred() bool { return u.secret >= 0.5 }

// labelStyle is a label that privacy mode can hide: hide is how much, from
// 0 (shown) to 1 (bars where its lines are).
type labelStyle struct {
	material.LabelStyle
	hide   float32
	bitmap bitmapHook // draws its color emojis (u.labelEmoji)
}

func (l labelStyle) Layout(gtx C) D {
	if l.hide <= 0 {
		return layoutLabel(gtx, l.LabelStyle, l.bitmap)
	}
	// The text's own size, not the minimum it was given: bars only go
	// where text is.
	mg := gtx
	mg.Constraints.Min = image.Point{}
	m := op.Record(gtx.Ops)
	var lines []labelLine
	td := layoutLabelLines(mg, l.LabelStyle, l.bitmap, &lines)
	m.Stop()
	d := D{Size: gtx.Constraints.Constrain(td.Size), Baseline: td.Baseline + gtx.Constraints.Constrain(td.Size).Y - td.Size.Y}
	x := 0
	switch l.Alignment {
	case text.Middle:
		x = (d.Size.X - td.Size.X) / 2
	case text.End:
		x = d.Size.X - td.Size.X
	}
	if l.hide < 1 {
		t := l.LabelStyle
		t.Color = faded(t.Color, 1-l.hide)
		layoutLabel(gtx, t, l.bitmap)
	}
	for _, ln := range lines {
		t := op.Offset(image.Pt(x+ln.min, 0)).Push(gtx.Ops)
		redactBar(gtx, ln.max-ln.min, ln.baseline, gtx.Sp(l.TextSize), l.Color, l.hide)
		t.Pop()
	}
	return d
}

// redactBar draws the bar that stands for w px of text on a line whose
// baseline is at y, in text of em px, colored like the text.
func redactBar(gtx C, w, y, em int, col color.NRGBA, hide float32) {
	if w <= 0 {
		return
	}
	h := max(2, em*3/5)
	mid := y - em*7/20
	r := image.Rect(0, mid-h/2, w, mid-h/2+h)
	fillRRect(gtx, r, h/2, faded(col, 0.28*hide))
}

// privacyNotice is what a notification says in privacy mode: nothing of
// who wrote or what.
func privacyNotice(b model.Backend) bool {
	return extraOn(b, prefPrivacyToggle) && extraOn(b, prefPrivacy)
}

// layoutPrivacyButton is the title bar's privacy mode button, w×h px: an
// eye, crossed out and green while the mode is on.
func (u *UI) layoutPrivacyButton(gtx C, w, h int) {
	ps := &u.privacy
	// Before the button is laid out: Clickable.Layout drops clicks no one
	// has read.
	if ps.btn.Clicked(gtx) {
		u.setPrivacyMode(!ps.on)
	}
	u.captionButton(gtx, &ps.btn, w, h, false, func(gtx C, col color.NRGBA) {
		if ps.on {
			col = u.pal.Green
		}
		g := gtx.Dp(10)
		// captionButton centers a 10dp glyph; the eye is bigger.
		t := op.Offset(image.Pt(g/2-gtx.Dp(9), g/2-gtx.Dp(9))).Push(gtx.Ops)
		drawIcon(gtx, icVisibilityOff, 18, col)
		t.Pop()
	})
}

// privacyExtras is the extra features' Screen privacy page.
func (u *UI) privacyExtras() []settingsSection {
	ps := &u.privacy
	secs := []settingsSection{{rows: []settingRow{u.extraToggle(prefPrivacyToggle, "Privacy mode toggle",
		"Add an eye to the title bar that hides names, messages and pictures until you point at them",
		&ps.toggle, func() {
			if !ps.toggle && ps.on {
				u.setPrivacyMode(false) // no way left to turn it off
			}
		})}, note: shortcutMod() + "+Shift+P turns privacy mode on and off too."}}
	if ps.toggle {
		sec := settingsSection{title: "What privacy mode hides", details: true,
			note: "Notifications hide who wrote and what they said whenever privacy mode is on."}
		for _, p := range privacyParts {
			on := ps.parts&p.part != 0
			sec.rows = append(sec.rows, settingRow{key: p.pref, kind: setToggle, title: p.title, sub: p.sub, on: on, run: func() {
				if setExtra(u.backend, p.pref, !on) {
					ps.parts ^= p.part
					u.rowGen++ // rows drawn before hide something else
				}
			}})
		}
		secs = append(secs, sec)
	}
	if runtime.GOOS == "windows" {
		secs = append(secs, settingsSection{rows: []settingRow{u.extraToggle(prefNoCapture, "Block screen recording",
			"The window shows up black in recordings, screen sharing and screenshots, but not on your own screen",
			&ps.noCapture, nil)}})
	}
	return secs
}
