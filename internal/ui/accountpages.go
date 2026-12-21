package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"

	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

// WhatsApp Web's Account pages: Security notifications, Request account
// info, and How to delete my account (which opens WhatsApp's help).

const (
	securityHelp      = "https://faq.whatsapp.com/820124435853543"
	accountReportHelp = "https://faq.whatsapp.com/526463418847093"
	channelReportHelp = "https://faq.whatsapp.com/1153138562626127"
	deleteAccountHelp = "https://faq.whatsapp.com/2138577903196467"
)

// securitySettings is the Security notifications page.
func (u *UI) securitySettings() []settingsSection {
	b := u.backend
	secure := b.Pref(prefSecurityMsg) != "off"
	feature := func(key string, glyph func(gtx C) D, label string) settingRow {
		return settingRow{key: "sec:" + key, kind: setCustom, w: func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 9, Bottom: 9}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Min = image.Pt(gtx.Dp(26), gtx.Dp(26))
						return layout.Center.Layout(gtx, glyph)
					}),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Flexed(1, u.label(15.5, label, u.pal.Text, labelOpts{maxLines: 1}).Layout),
				)
			})
		}}
	}
	ic := func(i *icon.Icon) func(gtx C) D { return iconW(i, 24, u.pal.Text) }
	head := settingsSection{rows: []settingRow{
		{key: "sec:head", kind: setCustom, w: u.securityHead},
		feature("text", ic(icBubble), "Text and voice messages"),
		feature("calls", ic(icCall), "Audio and video calls"),
		feature("media", ic(icMedia), "Photos, videos and documents"),
		feature("location", ic(icLocation), "Location sharing"),
		feature("status", func(gtx C) D { return statusIcon(gtx, 24, u.pal.Text, false) }, "Statuses"),
		{key: "sec:learn", kind: setCustom, w: func(gtx C) D {
			return layout.Inset{Left: 24, Top: 10, Bottom: 14}.Layout(gtx, func(gtx C) D {
				return u.linkLabel(gtx, "sec:learnmore", "Learn more", securityHelp)
			})
		}},
	}}
	toggle := settingsSection{rows: []settingRow{{key: "security", kind: setToggle, on: secure,
		title: "Show security notifications on this computer",
		sub:   "Get notified when your security code changes for a contact's phone in an end-to-end encrypted chat. If you have multiple devices, this setting must be enabled on each device where you want to get notifications.",
		run: func() {
			v := "on"
			if secure {
				v = "off"
			}
			b.SetPref(prefSecurityMsg, v)
		}}}}
	return []settingsSection{head, toggle}
}

// linkLabel is a green Learn more that opens url.
func (u *UI) linkLabel(gtx C, key, label, url string) D {
	c := u.btn(key)
	if c.Clicked(gtx) {
		u.openLink(url)
	}
	return clickable(gtx, c, u.label(15, label, u.pal.Green, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
}

// securityHead is the Security page's picture, title and text.
func (u *UI) securityHead(gtx C) D {
	p := u.pal
	return layout.Inset{Left: 24, Right: 24, Top: 8, Bottom: 6}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				w, h := gtx.Constraints.Max.X, gtx.Dp(150)
				aw, ah := gtx.Dp(132), gtx.Dp(72)
				t := op.Offset(image.Pt((w-aw)/2, gtx.Dp(36))).Push(gtx.Ops)
				u.securityArt(gtx, aw, ah)
				t.Pop()
				return D{Size: image.Pt(w, h)}
			}),
			layout.Rigid(u.label(23, "Your chats and calls are private", p.Text, labelOpts{maxLines: 2}).Layout),
			layout.Rigid(layout.Spacer{Height: 10}.Layout),
			layout.Rigid(func(gtx C) D {
				lb := u.label(15, "End-to-end encryption keeps your personal messages and calls between you and the people you choose. "+
					"No one outside of the chat, not even WhatsApp, can read, listen to, or share them. This includes your:", p.TextSecondary)
				lb.MaxLines = 0
				return lb.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
		)
	})
}

// securityArt is a pale message with a green padlock beside it, w by h:
// a picture of its own in the spirit of WhatsApp's.
func (u *UI) securityArt(gtx C, w, h int) {
	p := u.pal
	pale := rgb(0xd9fdd3)
	msg := image.Rect(w/20, h/12, w*72/100, h*96/100)
	fillRRect(gtx, msg, gtx.Dp(6), pale)
	line := gtx.Dp(2)
	for i, y := range []int{h * 40 / 100, h * 60 / 100} {
		x1 := msg.Max.X - w*16/100
		if i == 1 {
			x1 -= w / 14
		}
		fillRect(gtx, image.Rect(msg.Min.X+w/9, y, x1, y+line), rgb(0x1d1f1f))
	}
	bw, bh := w*36/100, h*58/100
	body := image.Rect(w-bw, h-bh, w, h)
	sw := bw * 58 / 100
	sh := image.Rect(body.Min.X+(bw-sw)/2, body.Min.Y-bh*70/100, body.Min.X+(bw+sw)/2, body.Min.Y+bh/3)
	strokeRRect(gtx, sh, sw/2, float32(gtx.Dp(5)), p.Green)
	fillRRect(gtx, body, gtx.Dp(7), p.Green)
	kc := image.Pt((body.Min.X+body.Max.X)/2, (body.Min.Y+body.Max.Y)/2)
	fillCircle(gtx, kc, gtx.Dp(5), p.Panel)
	fillCircle(gtx, kc, gtx.Dp(3), p.Green)
}

// accountInfoSettings is the Request account info page. WhatsApp makes
// the reports on the phone; this computer can't ask for them.
func (u *UI) accountInfoSettings() []settingsSection {
	report := func(key, title, help string) settingRow {
		return settingRow{key: key, ic: icDocumentFill, title: title, run: func() {
			u.toast("Request it on your phone: Settings > Account > Request account info")
			u.openLink(help)
		}}
	}
	note := func(text, key, help string) settingRow {
		return settingRow{key: key + ":note", kind: setCustom, w: func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 4, Bottom: 10}.Layout(gtx, func(gtx C) D {
				return u.textWithLink(gtx, key+":learn", text, help)
			})
		}}
	}
	return []settingsSection{
		{title: "Account information", rows: []settingRow{
			report("report", "Request report", accountReportHelp),
			note("Create a report of your WhatsApp account information and settings, which you can access or port to another app. This report doesn't include your messages. ", "report", accountReportHelp),
		}},
		{title: "Channels activity", rows: []settingRow{
			report("chanreport", "Request Channels report", channelReportHelp),
			note("Create a report of updates and information from channels you interact with or manage, which you can access or port to another app. ", "chanreport", channelReportHelp),
		}},
	}
}

// textWithLink is grey text ending in a green Learn more that opens url.
func (u *UI) textWithLink(gtx C, key, txt, url string) D {
	return u.textWithLinkAligned(gtx, key, txt, url, text.Start)
}

// textWithLinkAligned is textWithLink aligned as align says.
func (u *UI) textWithLinkAligned(gtx C, key, txt, url string, align text.Alignment) D {
	p := u.pal
	c := u.btn(key)
	if c.Clicked(gtx) {
		u.openLink(url)
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	f := font.Font{Typeface: typeface}
	link := f
	link.Weight = font.Medium
	spans := []styledtext.SpanStyle{
		{Font: f, Size: 14.5, Color: p.TextSecondary, Content: txt},
		{Font: link, Size: 14.5, Color: p.Green, Content: "Learn more"},
	}
	return u.layoutSpansAligned(gtx, spans, nil, 22, align, func(gtx C, idx int, d D) {
		if idx == 1 {
			clickable(gtx, c, func(gtx C) D { return D{Size: d.Size} })
		}
	}, nil)
}

const usernameHelp = "https://faq.whatsapp.com/1209596220337375"

// usernameSettings is the Username page. Your username and its key are
// set on your phone; this computer shows them.
func (u *UI) usernameSettings() []settingsSection {
	a := u.settings.account
	p := u.pal
	head := settingRow{key: "username:head", kind: setCustom, w: func(gtx C) D {
		return layout.Inset{Left: 20, Right: 20, Top: 6, Bottom: 10}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					// The tip, in a rounded box.
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					m := op.Record(gtx.Ops)
					d := layout.UniformInset(18).Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(iconW(icInfo, 26, p.TextSecondary)),
							layout.Rigid(layout.Spacer{Width: 16}.Layout),
							layout.Flexed(1, u.label(15, "You can edit your username and key on your primary phone.", p.Text,
								labelOpts{weight: font.Medium, maxLines: 3}).Layout),
						)
					})
					c := m.Stop()
					strokeRRect(gtx, image.Rectangle{Max: d.Size}, gtx.Dp(16), float32(gtx.Dp(1)), p.Divider)
					c.Add(gtx.Ops)
					return d
				}),
				layout.Rigid(layout.Spacer{Height: 28}.Layout),
				layout.Rigid(u.label(76, "@", p.Green, labelOpts{weight: font.Medium, maxLines: 1, align: text.Middle}).Layout),
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(u.label(17, a.Username, p.Text, labelOpts{maxLines: 1, align: text.Middle}).Layout),
				layout.Rigid(layout.Spacer{Height: 18}.Layout),
				layout.Rigid(func(gtx C) D {
					return u.textWithLinkAligned(gtx, "username:learn",
						"Usernames are coming soon. We'll let you know when yours is ready to use. ", usernameHelp, text.Middle)
				}),
			)
		})
	}}
	key := settingRow{key: "username:key", title: "Username key", sub: "Who can contact me by username",
		run: func() { u.toast("Set your username key on your phone") }}
	return []settingsSection{{rows: []settingRow{head}}, {rows: []settingRow{key}}}
}
