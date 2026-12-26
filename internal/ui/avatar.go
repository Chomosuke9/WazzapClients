package ui

import (
	"image"
	"image/color"
	"strings"
	"unicode"

	"gioui.org/font"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// avatarPx is the resolution profile pictures are decoded at; WhatsApp's
// preview pictures are about this size anyway.
const avatarPx = 160

type avatarKind int

const (
	avatarPerson avatarKind = iota
	avatarGroup
	avatarChannel
	avatarCommunity // rounded square
	avatarTinted    // a person, drawn as WhatsApp's tinted silhouette while there is no photo
)

// avatar draws a round profile picture for id (a chat or user JID), or
// while there is none, like WhatsApp: a person's initial on a color of
// their own, or the group placeholder.
func (u *UI) avatar(gtx C, id, name string, group bool, size unit.Dp) D {
	kind := avatarPerson
	if group {
		kind = avatarGroup
	}
	return u.drawAvatar(gtx, id, name, kind, size)
}

// avatarImage returns id's decoded profile picture, or nil while there is none.
func (u *UI) avatarImage(id string) *imgEntry {
	b := u.backend
	if e := u.images.get("a:"+id, avatarPx, func() []byte { return b.Avatar(id) }); e.state == imgReady {
		return e
	}
	return nil
}

// avatarOf draws the picture of id in the shape and with the placeholder
// that suit its kind.
func (u *UI) avatarOf(gtx C, id string, kind avatarKind, size unit.Dp) D {
	return u.drawAvatar(gtx, id, "", kind, size)
}

func (u *UI) drawAvatar(gtx C, id, name string, kind avatarKind, size unit.Dp) D {
	p := u.pal
	px := gtx.Dp(size)
	r := image.Rect(0, 0, px, px)
	dims := D{Size: r.Size()}
	radius := px / 2
	if kind == avatarCommunity {
		radius = px * 10 / 52
	}
	defer u.as(secretAvatars)()
	if id != "" {
		b := u.backend
		load := func() []byte { return b.Avatar(id) }
		var e *imgEntry
		if u.blurred() {
			e = u.images.getBlurred("a:"+id, load) // privacy mode
		} else {
			e = u.images.get("a:"+id, avatarPx, load)
		}
		if e.state == imgReady {
			defer roundShape(px, px, radius).Push(gtx.Ops).Pop()
			paintCover(gtx, e.op, e.size, r)
			return dims
		}
	}
	// Placeholders show no more than a color in privacy mode: the initial
	// fades out instead of becoming a bar.
	hide := u.secret
	defer u.unhidden()()
	mid := image.Pt(px/2, px/2)
	switch kind {
	case avatarChannel:
		fillCircle(gtx, mid, px/2, p.ChannelAvatar)
		centerIn(gtx, px, func(gtx C) D {
			return channelsIcon(gtx, size*0.5, p.ChannelAvatarIcon, p.ChannelAvatar, true)
		})
		return dims
	case avatarCommunity:
		fillRRect(gtx, r, radius, p.GroupAvatar)
		centerIn(gtx, px, iconW(icGroupsFill, size*0.55, p.GroupAvatarIcon))
		return dims
	case avatarGroup:
		if c := u.chatByID(id); c != nil && c.General {
			// A community's General chat: a speech bubble.
			fillCircle(gtx, mid, px/2, p.GeneralAvatar)
			centerIn(gtx, px, u.label(unit.Sp(float32(size)*0.42), "💬", p.Text).Layout)
			return dims
		}
		// Each group its own tint, from the people's colors.
		bg, fg := p.GroupAvatar, p.GroupAvatarIcon
		if id != "" {
			i := personTint(id, name)
			bg, fg = p.AvatarBgs[i], p.Senders[i]
		}
		fillCircle(gtx, mid, px/2, bg)
		centerIn(gtx, px, iconW(icGroup, size*0.5, fg))
		return dims
	}
	if kind == avatarTinted {
		// WhatsApp's newer placeholder (Viewed by): the person glyph in
		// their own color on a darker shade of it.
		i := personTint(id, name)
		fillCircle(gtx, mid, px/2, p.AvatarBgs[i])
		if hide < 1 {
			// The bust sits low, its shoulders cut by the circle.
			defer roundShape(px, px, radius).Push(gtx.Ops).Pop()
			defer op.Offset(image.Pt(0, px*20/100)).Push(gtx.Ops).Pop()
			centerIn(gtx, px, iconW(icPerson, size*0.95, faded(p.Senders[i], 1-hide)))
		}
		return dims
	}
	if initial := avatarInitial(name); initial != "" {
		i := personTint(id, name)
		fillCircle(gtx, mid, px/2, p.AvatarBgs[i])
		if hide < 1 {
			centerIn(gtx, px, u.label(unit.Sp(float32(size)*0.48), initial, faded(p.Senders[i], 1-hide), labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		}
		return dims
	}
	fillCircle(gtx, mid, px/2, p.UserAvatar)
	centerIn(gtx, px, iconW(icPerson, size*0.62, p.UserAvatarIcon))
	return dims
}

// timerBadge marks the avatar of a chat whose messages disappear, like
// WhatsApp: the timer glyph at the bottom right of the circle of radius r
// around mid (in px), on a disc of bg that cuts into the picture.
func (u *UI) timerBadge(gtx C, c *model.Chat, mid image.Point, r int, bg color.NRGBA) {
	if c == nil || c.Disappearing == 0 {
		return
	}
	at := mid.Add(image.Pt(r*707/1000, r*707/1000))
	d := gtx.Dp(16)
	fillCircle(gtx, at, d/2+gtx.Dp(1.5), bg)
	defer op.Offset(at.Sub(image.Pt(d/2, d/2))).Push(gtx.Ops).Pop()
	disappearingGlyph(gtx, 16, u.pal.TextSecondary)
}

// avatarInitial is the letter a person without a picture shows: the first
// of their name, or "" when it doesn't start with a letter (a phone
// number, an emoji).
func avatarInitial(name string) string {
	name = strings.TrimLeft(stripIsolates(plainText(name)), "~ ⁨⁩")
	for _, r := range name {
		if unicode.IsLetter(r) {
			return string(unicode.ToUpper(r))
		}
		break
	}
	return ""
}
