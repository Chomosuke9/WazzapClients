package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// This file holds New chat's other pages: Phone number (a keypad) and
// New community (an intro, then a form), like WhatsApp Web's.

// dialKeys are the keypad's keys, row by row, with the letters under
// each digit.
var dialKeys = [4][3][2]string{
	{{"1", ""}, {"2", "ABC"}, {"3", "DEF"}},
	{{"4", "GHI"}, {"5", "JKL"}, {"6", "MNO"}},
	{{"7", "PQRS"}, {"8", "TUV"}, {"9", "WXYZ"}},
	{{"+", ""}, {"0", ""}, {"del", ""}},
}

// updateNewChatMore handles New chat's rows and the pages in this file.
func (u *UI) updateNewChatMore(gtx C) {
	nc := &u.newChat
	if u.btn("nc:contact").Clicked(gtx) && nc.step == ncChat {
		u.openManageContacts()
	}
	if u.btn("nc:dial").Clicked(gtx) && nc.step == ncChat {
		nc.step = ncPhone
		nc.phone.Filter = "0123456789+ "
		nc.phone.SetText("")
		u.requestFocus(&nc.phone)
	}
	if u.btn("nc:community").Clicked(gtx) && nc.step == ncChat {
		nc.step = ncCommIntro
	}
	if u.btn("nc:commstart").Clicked(gtx) && nc.step == ncCommIntro {
		nc.step = ncCommForm
		nc.commName.SetText("")
		nc.commDesc.SetText(communityAbout)
		nc.photo = nil
		u.requestFocus(&nc.commName)
	}
	if nc.step == ncPhone {
		for _, row := range dialKeys {
			for _, k := range row {
				if u.btn("nc:key:" + k[0]).Clicked(gtx) {
					t := nc.phone.Text()
					if k[0] == "del" {
						if r := []rune(t); len(r) > 0 {
							t = string(r[:len(r)-1])
						}
					} else {
						t += k[0]
					}
					nc.phone.SetText(t)
					n := len([]rune(t))
					nc.phone.SetCaret(n, n)
					u.requestFocus(&nc.phone)
				}
			}
		}
		for {
			ev, ok := nc.phone.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				if d := phoneDigits(nc.phone.Text()); d != "" {
					u.lookupPhone(d)
				}
			}
		}
		if u.btn("nc:phonego").Clicked(gtx) {
			if d := phoneDigits(nc.phone.Text()); d != "" {
				u.lookupPhone(d)
			}
		}
	}
	if nc.step == ncCommForm {
		for {
			ev, ok := nc.commName.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				u.requestFocus(&nc.commDesc)
			}
		}
		if u.btn("nc:commcreate").Clicked(gtx) {
			u.createCommunity()
		}
		if u.btn("nc:commphoto").Clicked(gtx) {
			if nc.photo == nil {
				u.pickGroupPhoto()
			} else {
				u.ctx = ctxMenu{kind: ctxGroupPhoto, at: u.mouse}
			}
		}
	}
}

// typedPhone is the number the page that's open asks about.
func (nc *newChatState) typedPhone() string {
	if nc.step == ncPhone {
		return phoneDigits(nc.phone.Text())
	}
	return phoneDigits(nc.search.Text())
}

// createCommunity asks the backend for the community; groupCreated
// opens Communities.
func (u *UI) createCommunity() {
	nc := &u.newChat
	name := trimSpace(nc.commName.Text())
	if name == "" || nc.creating {
		return
	}
	nc.creating = true
	u.backend.CreateGroup(model.NewGroup{Name: name, Photo: nc.photo, Community: true,
		About: strings.TrimSpace(nc.commDesc.Text())})
}

// dialpadGlyph is the header's keypad button: a grid of dots.
func dialpadGlyph(gtx C, px int, col color.NRGBA) {
	r := max(1, px/14)
	step := px / 4
	x0 := (px - 2*step) / 2
	for row := 0; row < 3; row++ {
		for c := 0; c < 3; c++ {
			fillCircle(gtx, image.Pt(x0+c*step, px/8+row*step), r, col)
		}
	}
	fillCircle(gtx, image.Pt(px/2, px/8+3*step), r, col)
}

// layoutPhonePage is Phone number: a field, a note and a keypad.
func (u *UI) layoutPhonePage(gtx C) D {
	nc := &u.newChat
	p := u.pal
	digits := phoneDigits(nc.phone.Text())
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeader(gtx, "Phone number") }),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 23, Right: 23}.Layout(gtx, func(gtx C) D {
				return u.boxField(gtx, &nc.phone, "Phone number")
			})
		}),
		layout.Rigid(func(gtx C) D {
			if digits != "" && len(digits) >= 6 {
				sub := "Message this number"
				if nc.lookup == digits {
					sub = "Checking…"
				}
				return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
					return u.ncRow(gtx, u.btn("nc:phonego"), func(gtx C) D { return u.avatar(gtx, "", "", false, 49) }, "+"+digits, sub)
				})
			}
			return layout.Inset{Top: 22, Bottom: 22}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.label(14.5, "Enter a phone number to start a chat", p.TextSecondary, labelOpts{align: text.Middle, maxLines: 1}).Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D { return layout.Inset{Top: 24, Left: 30, Right: 30}.Layout(gtx, u.dialPad) }),
	)
}

// dialPad is the 4 by 3 keypad.
func (u *UI) dialPad(gtx C) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	kw, kh := w/3, gtx.Dp(100)
	for r, row := range dialKeys {
		for c, k := range row {
			b := u.btn("nc:key:" + k[0])
			kgtx := gtx
			kgtx.Constraints = layout.Exact(image.Pt(kw, kh))
			t := op.Offset(image.Pt(c*kw, r*kh)).Push(gtx.Ops)
			clickable(kgtx, b, func(gtx C) D {
				sz := image.Pt(kw, kh)
				d := min(kw, kh) - gtx.Dp(12)
				if h := u.hover(gtx, b); h > 0 {
					fillCircle(gtx, image.Pt(kw/2, kh/2), d/2, faded(p.Hover, h))
				}
				gtx.Constraints.Min = image.Point{}
				if k[0] == "del" {
					ic := record(gtx, iconW(icBackspace, 24, p.Text))
					ic.at(gtx, (kw-ic.size.X)/2, (kh-ic.size.Y)/2)
					return D{Size: sz}
				}
				num := record(gtx, u.label(24, k[0], p.Text, labelOpts{maxLines: 1}).Layout)
				if r == 3 {
					num.at(gtx, (kw-num.size.X)/2, (kh-num.size.Y)/2)
					return D{Size: sz}
				}
				let := record(gtx, u.label(14, k[1]+" ", p.TextSecondary, labelOpts{maxLines: 1}).Layout)
				top := (kh - num.size.Y - let.size.Y - gtx.Dp(4)) / 2
				if k[1] == "" {
					num.at(gtx, (kw-num.size.X)/2, top)
					return D{Size: sz}
				}
				num.at(gtx, (kw-num.size.X)/2, top)
				let.at(gtx, (kw-let.size.X)/2, top+num.size.Y+gtx.Dp(4))
				return D{Size: sz}
			})
			t.Pop()
		}
	}
	return D{Size: image.Pt(w, 4*kh)}
}

// boxField is a field in a rounded box that turns green while
// focused (Phone number's).
func (u *UI) boxField(gtx C, ed *widget.Editor, hint string) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	w, h := gtx.Constraints.Max.X, gtx.Dp(48)
	line, col := max(1, gtx.Dp(1)), p.Divider
	if gtx.Focused(ed) {
		line, col = gtx.Dp(2), p.Green
	}
	r := image.Rect(0, 0, w, h)
	fillRRect(gtx, r, gtx.Dp(10), col)
	fillRRect(gtx, r.Inset(line), gtx.Dp(10)-line, p.Panel)
	t := op.Offset(image.Pt(gtx.Dp(14), 0)).Push(gtx.Ops)
	egtx := gtx
	egtx.Constraints = layout.Exact(image.Pt(w-gtx.Dp(28), h))
	vcenter(egtx, h, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		e := u.editor(ed, hint)
		e.TextSize = 16
		e.Color = p.Text
		e.HintColor = p.TextSecondary
		return e.Layout(gtx)
	})
	t.Pop()
	return D{Size: r.Size()}
}

// communityArt is New community's picture, drawn here: a pale circle
// with a card and a green badge of people.
func (u *UI) communityArt(gtx C) D {
	p := u.pal
	sz := gtx.Dp(128)
	fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(p.Green, rgb(0xffffff), 0.85))
	card := image.Rect(gtx.Dp(26), gtx.Dp(18), gtx.Dp(110), gtx.Dp(104))
	fillRRect(gtx, card, gtx.Dp(14), rgb(0x1d1f1f))
	fillRRect(gtx, card.Inset(gtx.Dp(3)), gtx.Dp(12), rgb(0xfcf5eb))
	fillRRect(gtx, image.Rect(gtx.Dp(44), gtx.Dp(44), gtx.Dp(62), gtx.Dp(62)), gtx.Dp(2), p.Green)
	fillRRect(gtx, image.Rect(gtx.Dp(70), gtx.Dp(44), gtx.Dp(104), gtx.Dp(62)), gtx.Dp(2), p.Green)
	fillRRect(gtx, image.Rect(gtx.Dp(44), gtx.Dp(70), gtx.Dp(80), gtx.Dp(86)), gtx.Dp(2), mix(p.Green, rgb(0xffffff), 0.45))
	b := gtx.Dp(50)
	c := image.Pt(gtx.Dp(104), gtx.Dp(104))
	fillCircle(gtx, c, b/2+gtx.Dp(3), rgb(0x1d1f1f))
	fillCircle(gtx, c, b/2, p.Green)
	ic := record(gtx, iconW(icGroups, 28, rgb(0x1d1f1f)))
	ic.at(gtx, c.X-ic.size.X/2, c.Y-ic.size.Y/2)
	return D{Size: image.Pt(gtx.Dp(130), gtx.Dp(130))}
}

// layoutCommunityIntro is New community's first page.
func (u *UI) layoutCommunityIntro(gtx C) D {
	p := u.pal
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeader(gtx, "New community") }),
		layout.Flexed(1, func(gtx C) D {
			return layout.Center.Layout(gtx, func(gtx C) D {
				return layout.Inset{Left: 40, Right: 40}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(u.communityArt),
						layout.Rigid(layout.Spacer{Height: 56}.Layout),
						layout.Rigid(u.label(24, "Create a new community", p.Text, labelOpts{align: text.Middle}).Layout),
						layout.Rigid(layout.Spacer{Height: 18}.Layout),
						layout.Rigid(func(gtx C) D {
							l := u.label(15, "Bring together a neighborhood, school or more. Create topic-based groups for members and easily send them admin announcements.",
								p.TextSecondary, labelOpts{align: text.Middle})
							l.MaxLines = 0
							l.LineHeight, l.LineHeightScale = unit.Sp(15*1.55), 1
							return l.Layout(gtx)
						}),
					)
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Bottom: 38}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.N.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Max.X = gtx.Dp(144)
					return u.wideButton(gtx, "nc:commstart", "Get started", false)
				})
			})
		}),
	)
}

// layoutCommunityForm is New community's form: icon, name, description
// and Create.
func (u *UI) layoutCommunityForm(gtx C) D {
	nc := &u.newChat
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeader(gtx, "New community") }),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 44, Bottom: 52}.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.N.Layout(gtx, u.communityIconButton)
					})
				}),
				layout.Rigid(func(gtx C) D { return u.emojiField(gtx, "nc:commemoji", &nc.commName, "Community name") }),
				layout.Rigid(layout.Spacer{Height: 46}.Layout),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
						return u.descBox(gtx, "nc:descemoji", &nc.commDesc, "Community description")
					})
				}),
			)
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 16, Bottom: 38}.Layout(gtx, func(gtx C) D {
				return u.wideButton(gtx, "nc:commcreate", "Create", trimSpace(nc.commName.Text()) == "" || nc.creating)
			})
		}),
	)
}

// descBox is a shaded multi-line field with a small label over the text
// and an emoji button.
func (u *UI) descBox(gtx C, key string, ed *widget.Editor, label string, hint ...string) D {
	p := u.pal
	b := u.btn(key)
	if b.Clicked(gtx) {
		u.openPicker(pickField, nil)
		u.picker.field = ed
	}
	w := gtx.Constraints.Max.X
	h := gtx.Dp(216)
	r := image.Rect(0, 0, w, h)
	fillRect(gtx, r, p.Search)
	if gtx.Focused(ed) {
		fillRect(gtx, image.Rect(0, h-gtx.Dp(2), w, h), p.Green)
	}
	cl := clip.Rect(r).Push(gtx.Ops)
	defer cl.Pop()
	inner := gtx
	inner.Constraints = layout.Constraints{Max: image.Pt(w-gtx.Dp(20), h)}
	return layout.Inset{Left: 10, Top: 12}.Layout(inner, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.label(12.5, label, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Height: 6}.Layout),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						h := ""
						if len(hint) > 0 {
							h = hint[0] // shown until something is typed
						}
						e := u.editor(ed, h)
						e.TextSize = 17
						e.Color = p.Text
						e.HintColor = p.TextSecondary
						return e.Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, b, icEmoji, 30, 24, p.TextSecondary) }),
				)
			}),
		)
	})
}

// communityIconButton is the new community's picture, or a rounded square
// asking for one.
func (u *UI) communityIconButton(gtx C) D {
	nc := &u.newChat
	p := u.pal
	c := u.btn("nc:commphoto")
	px := gtx.Dp(148)
	rad := gtx.Dp(32)
	return clickable(gtx, c, func(gtx C) D {
		r := image.Rect(0, 0, px, px)
		if nc.photo != nil {
			data := nc.photo
			if e := u.images.get("ngp:"+itoa(nc.photoN), avatarPx*2, func() []byte { return data }); e.state == imgReady {
				cl := clip.UniformRRect(r, rad).Push(gtx.Ops)
				paintCover(gtx, e.op, e.size, r)
				fillRect(gtx, r, faded(rgb(0x000000), 0.3*u.hover(gtx, c)))
				cl.Pop()
				return D{Size: r.Size()}
			}
		}
		fillRRect(gtx, r, rad, p.Divider)
		fillRRect(gtx, r.Inset(gtx.Dp(2)), rad-gtx.Dp(2), mix(p.Panel, p.Text, 0.03+0.05*u.hover(gtx, c)))
		inner := record(gtx, func(gtx C) D {
			gtx.Constraints = layout.Constraints{Max: image.Pt(px-gtx.Dp(24), px)}
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(iconW(icAddPhoto, 28, p.Text)),
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Rigid(func(gtx C) D {
					l := u.label(14.5, "Add community icon", p.Text, labelOpts{weight: font.Normal, align: text.Middle})
					l.MaxLines = 3
					return l.Layout(gtx)
				}),
			)
		})
		inner.at(gtx, (px-inner.size.X)/2, (px-inner.size.Y)/2)
		return D{Size: r.Size()}
	})
}
