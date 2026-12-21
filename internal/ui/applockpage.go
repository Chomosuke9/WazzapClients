package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

// WhatsApp Web's App lock page (Settings > Privacy > App lock): a picture,
// "Lock with a password", and the Enable app lock switch, which opens the
// password dialog (applock.go). Once on, the page also offers the
// auto-lock time and a new password.

// appLockHelp is the page's Learn more.
const appLockHelp = "https://faq.whatsapp.com/1135969477384133"

// appLockSettings is the App lock page.
func (u *UI) appLockSettings() []settingsSection {
	on := u.lockSet()
	head := settingsSection{rows: []settingRow{{key: "applock:head", kind: setCustom, w: u.appLockHead}}}
	toggle := settingsSection{rows: []settingRow{{key: "applock:enable", kind: setToggle, on: on,
		title: "Enable app lock", run: func() {
			if u.lockSet() {
				u.openAppLock()
				u.lockPage(lockOff)
				return
			}
			u.openAppLock()
		}}},
		note: "When app lock is enabled you can lock " + appName + " from the Chats menu.\n\n" +
			"You won't get notifications when " + appName + " is locked. App lock will reset if you log out."}
	if !on {
		return []settingsSection{head, toggle}
	}
	after := u.lockAfter()
	label := "Never"
	for _, ch := range lockAfterChoices {
		if ch.min == int(after.Minutes()) {
			label = ch.label
		}
	}
	more := settingsSection{rows: []settingRow{
		{key: "applock:after", title: "Lock automatically", sub: label, trailing: icChevronRight, run: u.openAppLock},
		{key: "applock:change", title: "Change password", trailing: icChevronRight, run: func() {
			u.openAppLock()
			u.lockPage(lockChange)
		}},
	}}
	return []settingsSection{head, toggle, more}
}

// appLockHead is the page's picture, title, text and Learn more.
func (u *UI) appLockHead(gtx C) D {
	p := u.pal
	if u.btn("applock:learn").Clicked(gtx) {
		u.openLink(appLockHelp)
	}
	return layout.Inset{Left: 24, Right: 24, Top: 8, Bottom: 4}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				w := gtx.Constraints.Max.X
				h := gtx.Dp(104)
				aw := gtx.Dp(160)
				t := op.Offset(image.Pt((w-aw)/2, gtx.Dp(12))).Push(gtx.Ops)
				u.appLockArt(gtx, aw, gtx.Dp(84))
				t.Pop()
				return D{Size: image.Pt(w, h)}
			}),
			layout.Rigid(layout.Spacer{Height: 16}.Layout),
			layout.Rigid(u.label(23, "Lock with a password", p.Text, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				f := font.Font{Typeface: typeface}
				link := f
				link.Weight = font.Medium
				spans := []styledtext.SpanStyle{
					{Font: f, Size: 14.5, Color: p.TextSecondary, Content: "You can lock " + appName +
						" instead of logging out. This makes it easier to access again later.\n"},
					{Font: link, Size: 14.5, Color: p.Green, Content: "Learn more"},
				}
				return u.layoutSpansAligned(gtx, spans, nil, 22, text.Start, func(gtx C, idx int, d D) {
					if idx == 1 {
						clickable(gtx, u.btn("applock:learn"), func(gtx C) D { return D{Size: d.Size} })
					}
				}, nil)
			}),
			layout.Rigid(layout.Spacer{Height: 12}.Layout),
		)
	})
}

// appLockArt is a green chat circle with a padlock beside it, w wide and
// h tall: a picture of its own in the spirit of WhatsApp's.
func (u *UI) appLockArt(gtx C, w, h int) {
	p := u.pal
	r := h * 36 / 100
	c := image.Pt(w/2-r*55/100, h/2+h/20)
	fillCircle(gtx, c, r, p.Green)
	ic := r * 120 / 100
	t := op.Offset(image.Pt(c.X-ic/2, c.Y-ic/2)).Push(gtx.Ops)
	iconW(icChats, gtx.Metric.PxToDp(ic), p.OnGreen)(gtx)
	t.Pop()
	// The padlock: its shackle, then its body over the shackle's legs.
	bw, bh := h*42/100, h*36/100
	body := image.Rect(c.X+r*45/100, h-bh-h/20, c.X+r*45/100+bw, h-h/20)
	sw := bw * 62 / 100
	sh := image.Rect(body.Min.X+(bw-sw)/2, body.Min.Y-bh*85/100, body.Min.X+(bw+sw)/2, body.Min.Y+bh/3)
	strokeRRect(gtx, sh, sw/2, float32(gtx.Dp(4)), p.Text)
	fillRRect(gtx, body, gtx.Dp(6), faded(p.Green, 0.35))
	fillRRect(gtx, body.Inset(gtx.Dp(2)), gtx.Dp(5), p.Text)
	k := gtx.Dp(3)
	kc := image.Pt((body.Min.X+body.Max.X)/2, (body.Min.Y+body.Max.Y)/2)
	fillCircle(gtx, kc, k+gtx.Dp(1), p.Panel)
	fillCircle(gtx, kc, k-gtx.Dp(1), p.Text)
}
