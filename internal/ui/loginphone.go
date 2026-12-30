package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Linking with a phone number on the login screen, instead of the QR code:
// the number goes in, and the phone takes the code that shows
// (model.PhonePairer).

var loginPhoneSteps = []string{
	loginSteps[0],
	loginSteps[1],
	"Tap Linked devices, Link a device, then Link with phone number instead",
	"Enter the code shown here on your phone",
}

// loginPhone is the login screen's linking with a phone number.
type loginPhone struct {
	on     bool // shown instead of the QR code
	number widget.Editor
	busy   bool   // a code is on its way
	asked  int    // counts the requests: an answer to an earlier one is dropped
	code   string // "ABCD-EFGH"
	sentTo string // the number it's for, its digits
	err    string
	tried  string // what err is about: it goes once something else is typed
}

// phonePairer is the open account's backend when it can link with a phone
// number, or nil.
func (u *UI) phonePairer() model.PhonePairer {
	b := u.backend
	if hb, ok := b.(hostBackend); ok {
		b = hb.Backend
	}
	p, _ := b.(model.PhonePairer)
	return p
}

// setLoginPhone shows linking with a phone number, or the QR code again.
func (u *UI) setLoginPhone(on bool) {
	s := &u.login.phone
	s.on = on
	s.drop()
	if on {
		s.number.SingleLine, s.number.Submit = true, true
		s.number.InputHint = key.HintTelephone
		u.requestFocus(&s.number)
	}
}

// loginDone forgets the number and its code once the account is linked: a
// logout brings the login screen back, where that code would look new.
func (u *UI) loginDone() {
	if s := &u.login.phone; s.on {
		u.setLoginPhone(false)
		s.number.SetText("")
	}
}

// drop forgets the code, and the one on its way.
func (s *loginPhone) drop() {
	s.asked++
	s.busy, s.code, s.err = false, "", ""
}

// loginNumber reads a phone number typed with its country code: its digits,
// or what's wrong with it.
func loginNumber(s string) (digits, wrong string) {
	digits = strings.TrimPrefix(digitsOf(s), "00") // as some dial abroad
	switch {
	case strings.HasPrefix(digits, "0"):
		return "", "Start with the country code instead of 0, like +62 812 3456 7890."
	case len(digits) < 7 || len(digits) > 15:
		return "", "Enter your whole phone number with its country code, like +62 812 3456 7890."
	}
	return digits, ""
}

// askLoginCode asks for the code that links the number typed in.
func (u *UI) askLoginCode() {
	s := &u.login.phone
	p := u.phonePairer()
	if s.busy || p == nil {
		return
	}
	number, wrong := loginNumber(s.number.Text())
	s.drop()
	s.tried = s.number.Text()
	if wrong != "" {
		s.err = wrong
		return
	}
	s.busy = true
	n := s.asked
	u.slashDo(func() func() {
		code, err := p.PairPhone(number)
		return func() {
			s := &u.login.phone
			if s.asked != n {
				return
			}
			s.busy = false
			if err != nil {
				s.err = "Couldn't get a code: " + err.Error() + "."
				return
			}
			s.code, s.sentTo = code, number
		}
	})
}

func (u *UI) updateLoginPhone(gtx C) {
	s := &u.login.phone
	if u.btn("login:byphone").Clicked(gtx) {
		u.setLoginPhone(true)
	}
	if u.btn("login:byqr").Clicked(gtx) {
		u.setLoginPhone(false)
	}
	if !s.on {
		return
	}
	submit := false
	for {
		ev, ok := s.number.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.SubmitEvent:
			submit = true
		case widget.ChangeEvent:
			if s.number.Text() != s.tried {
				s.err = ""
			}
		}
	}
	if u.btn("login:code").Clicked(gtx) || submit {
		u.askLoginCode()
	}
	if u.btn("login:number").Clicked(gtx) {
		s.drop()
		u.requestFocus(&s.number)
	}
}

// layoutLoginWay is the login card's right side: the QR code, or linking
// with a phone number, and the button to the other one under it.
func (u *UI) layoutLoginWay(gtx C) D {
	if u.phonePairer() == nil {
		return u.layoutQR(gtx)
	}
	way, name, label := u.layoutQR, "login:byphone", "Link with phone number"
	if u.login.phone.on {
		way, name, label = u.layoutLoginPhone, "login:byqr", "Link with QR code"
	}
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(way),
		layout.Rigid(layout.Spacer{Height: 16}.Layout),
		layout.Rigid(func(gtx C) D { return u.loginLink(gtx, name, label) }),
	)
}

// loginLink is a button that is only its green text until it's pointed at.
func (u *UI) loginLink(gtx C, name, label string) D {
	p := u.pal
	c := u.btn(name)
	gtx.Constraints.Min = image.Point{}
	return clickable(gtx, c, func(gtx C) D {
		return background(gtx, mix(p.Panel, p.MenuHover, u.hover(gtx, c)), 18, func(gtx C) D {
			return vcenter(gtx, gtx.Dp(36), func(gtx C) D {
				return layout.Inset{Left: 16, Right: 16}.Layout(gtx,
					u.label(14, label, p.Green, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
			})
		})
	})
}

// layoutLoginPhone asks for the phone number, then shows its code. It's as
// big as the QR code it takes the place of.
func (u *UI) layoutLoginPhone(gtx C) D {
	size := image.Pt(gtx.Dp(264), gtx.Dp(264))
	gtx.Constraints = layout.Exact(size)
	body := u.loginNumberForm
	if u.login.phone.code != "" {
		body = u.loginCode
	}
	layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = size.X
		return body(gtx)
	})
	return D{Size: size}
}

// loginNote is a centered text of as many lines as it takes.
func (u *UI) loginNote(txt string, col color.NRGBA) layout.Widget {
	return func(gtx C) D {
		l := u.label(14, txt, col)
		l.MaxLines, l.Alignment = 0, text.Middle
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return l.Layout(gtx)
	}
}

func (u *UI) loginNumberForm(gtx C) D {
	s := &u.login.phone
	p := u.pal
	children := []layout.FlexChild{
		layout.Rigid(u.loginNote("Include your country code", p.TextSecondary)),
		layout.Rigid(layout.Spacer{Height: 14}.Layout),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = 0
			return u.floatingField(gtx, &s.number, "Phone number", "+62 812 3456 7890")
		}),
	}
	if s.err != "" {
		children = append(children, layout.Rigid(layout.Spacer{Height: 10}.Layout), layout.Rigid(u.loginNote(s.err, p.Danger)))
	}
	children = append(children,
		layout.Rigid(layout.Spacer{Height: 18}.Layout),
		layout.Rigid(func(gtx C) D {
			if !s.busy {
				return u.dialogButton(gtx, "login:code", dialogButton{label: "Get code", primary: true, disabled: s.number.Len() == 0})
			}
			sz := image.Pt(gtx.Dp(28), gtx.Dp(28))
			return vcenter(gtx, gtx.Dp(40), func(gtx C) D {
				gtx.Constraints = layout.Exact(sz)
				l := material.Loader(u.th)
				l.Color = p.Green
				return l.Layout(gtx)
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
}

// loginCode shows the code to enter on the phone, until it runs out.
func (u *UI) loginCode(gtx C) D {
	s := &u.login.phone
	p := u.pal
	gone := u.conn.State == model.StateQRExpired || u.conn.State == model.StateError
	note := "The code for +" + s.sentTo
	if gone {
		note = "This code no longer works"
	}
	children := []layout.FlexChild{
		layout.Rigid(u.loginNote(note, p.TextSecondary)),
		layout.Rigid(layout.Spacer{Height: 18}.Layout),
		layout.Rigid(func(gtx C) D { return u.loginCodeBoxes(gtx, s.code, gone) }),
		layout.Rigid(layout.Spacer{Height: 14}.Layout),
	}
	if gone {
		children = append(children, layout.Rigid(func(gtx C) D {
			return u.dialogButton(gtx, "login:code", dialogButton{label: "Get a new code", primary: true})
		}), layout.Rigid(layout.Spacer{Height: 6}.Layout))
	}
	children = append(children, layout.Rigid(func(gtx C) D { return u.loginLink(gtx, "login:number", "Change number") }))
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
}

// loginCodeBoxes draws code a character to a box, with a gap for its dash.
func (u *UI) loginCodeBoxes(gtx C, code string, gone bool) D {
	p := u.pal
	w, h, gap, dash := gtx.Dp(27), gtx.Dp(40), gtx.Dp(4), gtx.Dp(12)
	fg := p.Text
	if gone {
		fg = mix(p.Panel, p.TextSecondary, 0.6)
	}
	x := 0
	for _, r := range code {
		if r == '-' {
			x += dash
			continue
		}
		box := image.Rect(x, 0, x+w, h)
		borderRRect(gtx, box, gtx.Dp(6), p.Panel, mix(p.Panel, p.TextSecondary, 0.5))
		c := record(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return u.label(20, string(r), fg, labelOpts{weight: font.Medium, maxLines: 1}).Layout(gtx)
		})
		t := op.Offset(box.Min).Push(gtx.Ops)
		c.at(gtx, (w-c.size.X)/2, (h-c.size.Y)/2)
		t.Pop()
		x += w + gap
	}
	return D{Size: image.Pt(max(0, x-gap), h)}
}
