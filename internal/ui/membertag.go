package ui

import (
	"image"
	"image/color"
	"strings"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

// Member tags are the labels group members give themselves ("Tech lead"),
// shown beside their name on their messages (memberlabel.go) and under it in
// the group's member list. Your own is set in the Add member tag dialog,
// opened from your row of the member list, as on WhatsApp Desktop. Admins
// also get an amber "Admin" pill beside their name in the chat, once they
// turned on the dialog's "Show admin tag in chat" (sent with the tag as
// MemberLabel's showAdminBadge, wa/labels.go).

// memberTagHelp is the Learn more link's page.
const memberTagHelp = "https://faq.whatsapp.com/"

// memberTagState is the Add member tag dialog's.
type memberTagState struct {
	chatID   string
	orig     string // the tag as last known (another device may change it)
	ed       widget.Editor
	show     bool        // Show admin tag in chat is on
	origShow bool        // the choice as last known (another device may change it)
	touched  bool        // the switch was flipped here
	stale    bool        // a LabelEvent came for the group: sync after the batch
	list     widget.List // the body, when the window is too short for it
}

// openMemberTag opens the Add member tag dialog for your tag in a group.
func (u *UI) openMemberTag(chatID, current string) {
	t := &u.memberTag
	t.chatID, t.orig = chatID, current
	t.show = false
	if info := u.chatMembers(chatID); info != nil {
		for _, m := range info.Members {
			if m.Me {
				t.show = m.ShowAdmin
			}
		}
	}
	t.origShow, t.touched = t.show, false
	t.ed.SingleLine, t.ed.Submit = true, true
	t.ed.MaxLen = model.MemberLabelMax
	t.ed.SetText(current)
	t.ed.SetCaret(t.ed.Len(), t.ed.Len())
	u.dialog = dialogState{kind: dialogMemberTag}
	u.requestFocus(&t.ed)
}

// memberTagSync takes your tag and Admin pill's choice as the group's
// member list now has them (another of your devices changed them): what
// the trash and a Save compare with follows, and so do the field and the
// switch unless they were changed here.
func (u *UI) memberTagSync(chatID string) {
	t := &u.memberTag
	if u.dialog.kind != dialogMemberTag || t.chatID != chatID {
		return
	}
	info := u.chatMembers(chatID)
	if info == nil {
		return
	}
	for _, m := range info.Members {
		if !m.Me {
			continue
		}
		if trimSpace(t.ed.Text()) == t.orig && m.Label != t.orig {
			t.ed.SetText(m.Label)
			t.ed.SetCaret(t.ed.Len(), t.ed.Len())
		}
		t.orig = m.Label
		t.origShow = m.ShowAdmin
		if !t.touched {
			t.show = m.ShowAdmin
		}
	}
}

// saveMemberTag sends label as your tag in the dialog's group.
func (u *UI) saveMemberTag(label string) {
	chatID := u.memberTag.chatID
	done := "Member tag updated"
	if label == "" {
		done = "Member tag removed"
	}
	req := model.GroupRequest{ChatID: chatID, Action: model.GroupMemberLabel, Text: label, ShowAdmin: u.memberTag.show}
	slashHost{u: u}.Group(req, func(ev model.GroupEvent) {
		if ev.Err != "" {
			u.toast(ev.Err)
			return
		}
		u.toast(done)
	})
	u.closeDialog()
}

// memberTagPanel is the Add member tag dialog: the tag in an outlined
// field, a preview of how it shows on your messages, and Save.
func (u *UI) memberTagPanel(gtx C) D {
	t := &u.memberTag
	p := u.pal
	open := u.dialog.isOpen()
	submit := false
	for {
		ev, ok := t.ed.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	tag := trimSpace(t.ed.Text())
	admin := u.amAdmin(t.chatID)
	if open && admin && u.btn("mtag:admin").Clicked(gtx) {
		t.show, t.touched = !t.show, true
	}
	changed := tag != t.orig || t.show != t.origShow
	if open && u.btn("mtag:close").Clicked(gtx) {
		u.closeDialog()
	}
	if open && t.orig != "" && u.btn("mtag:delete").Clicked(gtx) {
		t.show = t.origShow // the trash removes the tag alone
		u.saveMemberTag("")
	}
	if open && changed && (u.btn("mtag:save").Clicked(gtx) || submit) {
		u.saveMemberTag(tag)
	}
	if u.btn("mtag:learn").Clicked(gtx) {
		openURL(memberTagHelp)
	}

	group := ""
	if c := u.chatByID(t.chatID); c != nil {
		group = c.Name
	}

	w := min(gtx.Dp(520), gtx.Constraints.Max.X-gtx.Dp(32))
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	return layout.Inset{Left: 20, Right: 20, Top: 14, Bottom: 20}.Layout(gtx, func(gtx C) D {
		section := func(txt string) layout.Widget {
			return u.label(15, txt, p.TextSecondary, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// The title row: close, title, and the trash that removes it.
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("mtag:close"), icClose, 40, 24, p.IconStrong) }),
					layout.Rigid(layout.Spacer{Width: 14}.Layout),
					layout.Flexed(1, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return u.label(19, "Add member tag", p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D {
						col := p.IconStrong
						tg := gtx
						if t.orig == "" {
							col = p.TextSecondary
							tg = gtx.Disabled()
						}
						return u.iconButton(tg, u.btn("mtag:delete"), icDelete, 40, 24, col)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: 18}.Layout),
			// The body, then Save, which stays on screen: in a short
			// (or zoomed) window the body scrolls above it.
			layout.Rigid(func(gtx C) D {
				save := record(gtx, func(gtx C) D {
					return layout.Inset{Top: 46, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
						return layout.E.Layout(gtx, func(gtx C) D {
							return u.dialogButton(gtx, "mtag:save", dialogButton{label: "Save", primary: true, disabled: !changed})
						})
					})
				})
				body := func(gtx C) D {
					return layout.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(section(group)),
							layout.Rigid(layout.Spacer{Height: 12}.Layout),
							layout.Rigid(u.memberTagAbout),
							layout.Rigid(layout.Spacer{Height: 26}.Layout),
							layout.Rigid(func(gtx C) D {
								return u.floatingField(gtx, &t.ed, "Member tag", "e.g. Flávia's dad, manager")
							}),
							layout.Rigid(layout.Spacer{Height: 6}.Layout),
							layout.Rigid(func(gtx C) D {
								n := utf8.RuneCountInString(t.ed.Text())
								return layout.E.Layout(gtx, func(gtx C) D {
									return layout.Inset{Right: 16}.Layout(gtx,
										u.label(13, itoa(n)+"/"+itoa(model.MemberLabelMax), p.TextSecondary, labelOpts{maxLines: 1}).Layout)
								})
							}),
							layout.Rigid(func(gtx C) D {
								if !admin {
									return layout.Spacer{Height: 18}.Layout(gtx)
								}
								return layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D { return u.memberTagAdminRow(gtx, t.show) })
							}),
							layout.Rigid(section("Preview")),
							layout.Rigid(layout.Spacer{Height: 14}.Layout),
							layout.Rigid(func(gtx C) D { return u.memberTagPreview(gtx, tag, admin && t.show) }),
						)
					})
				}
				room := max(0, gtx.Constraints.Max.Y-save.size.Y)
				bg := gtx
				bg.Constraints.Max.Y = 1 << 24
				whole := record(bg, body)
				var h int
				if whole.size.Y <= room {
					whole.at(gtx, 0, 0)
					h = whole.size.Y
				} else {
					h = room
					t.list.Axis = layout.Vertical
					lg := gtx
					lg.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
					u.scrollList(lg, &t.list, 1, func(gtx C, _ int) D { return body(gtx) })
				}
				save.at(gtx, 0, h)
				return D{Size: image.Pt(gtx.Constraints.Max.X, h+save.size.Y)}
			}),
		)
	})
}

// memberTagAdminRow is the admins' "Show admin tag in chat" and its switch.
func (u *UI) memberTagAdminRow(gtx C, on bool) D {
	return clickable(gtx, u.btn("mtag:admin"), func(gtx C) D {
		return layout.Inset{Top: 10, Bottom: 10}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return u.label(17, "Show admin tag in chat", u.pal.Text, labelOpts{maxLines: 2}).Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D { return u.themeSwitch(gtx, "mtag:admin", on) }),
			)
		})
	})
}

// memberTagAbout is the dialog's text, with its Learn more link.
func (u *UI) memberTagAbout(gtx C) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	f := font.Font{Typeface: typeface}
	bold := f
	bold.Weight = font.SemiBold
	spans := []styledtext.SpanStyle{
		{Font: f, Size: 17, Color: p.Text, Content: "Share more about yourself or your role with this group. " +
			"All group members and anyone who joins can see your tag. "},
		{Font: bold, Size: 17, Color: p.Green, Content: "Learn more"},
	}
	return u.layoutSpansAligned(gtx, spans, nil, 24, 0, func(gtx C, idx int, d D) {
		if idx == 1 {
			clickable(gtx, u.btn("mtag:learn"), func(gtx C) D { return D{Size: d.Size} })
		}
	}, nil)
}

// memberTagPreview is a message of yours as others see it: your picture,
// then a bubble with your name, the tag under it and lines standing for
// its text, on the chat's wallpaper and in its colors.
func (u *UI) memberTagPreview(gtx C, tag string, admin bool) D {
	p := u.lookPalette(u.lookOf(u.memberTag.chatID))
	w := gtx.Constraints.Max.X
	pad := gtx.Dp(14)
	inner := record(gtx, func(gtx C) D {
		gtx.Constraints = layout.Exact(image.Pt(w-2*pad, gtx.Constraints.Max.Y))
		gtx.Constraints.Min.Y = 0
		av := record(gtx, func(gtx C) D { return u.avatar(gtx, u.meID, u.meName(), false, 30) })
		bx := av.size.X + gtx.Dp(14)
		bw := w - 2*pad - bx - gtx.Dp(6)
		bp := gtx.Dp(14)
		body := record(gtx, func(gtx C) D {
			gtx.Constraints = layout.Exact(image.Pt(bw-2*bp, gtx.Constraints.Max.Y))
			gtx.Constraints.Min.Y = 0
			name := "@" + u.meName() + " (You)"
			col := u.senderColor(u.memberTag.chatID, u.meID, u.meName())
			under := tag
			underCol := p.TextSecondary
			if under == "" {
				under = "Member tag appears here"
			}
			bar := func(frac float32) layout.Widget {
				return func(gtx C) D {
					h := gtx.Dp(12)
					bw := int(float32(gtx.Constraints.Max.X) * frac)
					fillRRect(gtx, image.Rect(0, 0, bw, h), h/2, mix(p.BubbleIn, p.TextSecondary, 0.25))
					return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
				}
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						// The name gives way first: the pill keeps its width.
						layout.Flexed(1, func(gtx C) D {
							gtx.Constraints.Min.X = 0
							return u.label(15.5, name, col, labelOpts{weight: font.Medium, maxLines: 1}).Layout(gtx)
						}),
						layout.Rigid(func(gtx C) D {
							if !admin {
								return D{}
							}
							return layout.Inset{Left: 6}.Layout(gtx, func(gtx C) D {
								fg, fill, rim := u.adminColors(p.BubbleIn)
								return u.adminPill(gtx, fg, fill, rim)
							})
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 2}.Layout),
				layout.Rigid(u.label(14, under, underCol, labelOpts{maxLines: 1}).Layout),
				layout.Rigid(layout.Spacer{Height: 8}.Layout),
				layout.Rigid(bar(1)),
				layout.Rigid(layout.Spacer{Height: 5}.Layout),
				layout.Rigid(bar(1)),
				layout.Rigid(layout.Spacer{Height: 5}.Layout),
				layout.Rigid(bar(0.4)),
			)
		})
		bh := body.size.Y + 2*gtx.Dp(10)
		av.at(gtx, 0, 0)
		fillRRect(gtx, image.Rect(bx, 0, bx+bw, bh), gtx.Dp(8), p.BubbleIn)
		body.at(gtx, bx+bp, gtx.Dp(10))
		return D{Size: image.Pt(w-2*pad, max(bh, av.size.Y))}
	})
	h := inner.size.Y + 2*gtx.Dp(12)
	box := image.Rect(0, 0, w, h)
	rad := gtx.Dp(10)
	fillRRect(gtx, box, rad, u.pal.PopupBorder)
	t := op.Offset(image.Pt(1, 1)).Push(gtx.Ops)
	u.wallBox(gtx, box.Inset(1).Size(), rad-1, p, 1)
	t.Pop()
	inner.at(gtx, pad, gtx.Dp(12))
	return D{Size: box.Size()}
}

// floatingField is an outlined editor whose label sits inside it while
// it's empty and unfocused, and on the outline's top edge (green while
// focused) otherwise, with hint inside until something is typed.
func (u *UI) floatingField(gtx C, ed *widget.Editor, label, hint string) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	focused := gtx.Focused(ed)
	float := focused || ed.Len() > 0
	col := p.TextSecondary
	if focused {
		col = p.Green
	}
	lbl := record(gtx, u.label(13, label, col, labelOpts{maxLines: 1}).Layout)
	top := lbl.size.Y / 2
	h := gtx.Dp(52)
	box := image.Rect(0, top, w, top+h)
	line := max(1, gtx.Dp(1))
	if focused {
		line = max(2, gtx.Dp(2))
	}
	edge := col
	if !focused {
		edge = mix(p.Dialog, p.TextSecondary, 0.7)
	}
	r := gtx.Dp(12)
	borderRRect(gtx, box, r, edge, edge)
	fillRRect(gtx, box.Inset(line), r-line, p.Dialog)
	if float {
		lx := gtx.Dp(16)
		fillRect(gtx, image.Rect(lx-gtx.Dp(4), top-line, lx+lbl.size.X+gtx.Dp(4), top+line), p.Dialog)
		lbl.at(gtx, lx, 0)
	}
	t := op.Offset(image.Pt(gtx.Dp(18), top)).Push(gtx.Ops)
	eg := gtx
	eg.Constraints = layout.Exact(image.Pt(w-gtx.Dp(36), h))
	vcenter(eg, h, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		e := material.Editor(u.th, ed, "")
		if float {
			e.Hint = hint
		} else {
			e.Hint = label
		}
		e.HintColor = p.TextSecondary
		e.TextSize = 17
		e.Color = p.Text
		return e.Layout(gtx)
	})
	t.Pop()
	return D{Size: image.Pt(w, top+h)}
}

// senderAdmin reports whether a group message's sender administers the
// group, as its member list says.
func (u *UI) senderAdmin(m *model.Message) bool {
	if m.FromMe || m.SenderID == "" || strings.HasSuffix(m.ChatID, "@newsletter") {
		return false
	}
	info := u.chatMembers(m.ChatID)
	if info == nil || !info.IsGroup {
		return false
	}
	a := &u.conv.admins
	if a.of != info {
		a.of, a.ids = info, map[string]bool{}
		for _, mem := range info.Members {
			if mem.Admin && !mem.Me && mem.ShowAdmin {
				a.ids[memberKey(mem.ID, "")] = true
				if mem.AltID != "" {
					a.ids[memberKey(mem.AltID, "")] = true
				}
			}
		}
	}
	return a.ids[memberKey(m.SenderID, "")]
}

// adminCache is the open group's admins by memberKey, from its member list.
type adminCache struct {
	of  *model.ChatInfo
	ids map[string]bool
}

// adminColors are the Admin pill's text (and icon), fill and edge on a
// bubble of bg: WhatsApp's amber, over a faint wash of it inside a thin
// rim of it.
func (u *UI) adminColors(bg color.NRGBA) (text, fill, rim color.NRGBA) {
	a := u.pal.AdminBadge
	fill, rim = mix(bg, a, 0.1), mix(bg, a, 0.3)
	toward := color.NRGBA{A: 255}
	if u.dark {
		rim = mix(bg, a, 0.38)
		toward = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	// The 11sp text needs 4.5:1 on its fill. A palette's bubble (Everforest's)
	// can leave the amber short: it's lightened, or darkened, until it does.
	text = a
	for t := float32(0.1); contrast(text, fill) < 4.5 && t <= 1; t += 0.1 {
		text = mix(a, toward, t)
	}
	return text, fill, rim
}

// adminPill is the Admin pill alone, for the preview.
func (u *UI) adminPill(gtx C, fg, fill, rim color.NRGBA) D {
	gtx.Constraints.Min = image.Point{}
	pad, ic, gap := gtx.Dp(7), gtx.Dp(13), gtx.Dp(4)
	l := record(gtx, u.label(13, "Admin", fg, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout)
	h := l.size.Y + gtx.Dp(4)
	wd := pad + ic + gap + l.size.X + pad
	borderRRect(gtx, image.Rect(0, 0, wd, h), h/2, fill, rim)
	t := op.Offset(image.Pt(pad, (h-ic)/2)).Push(gtx.Ops)
	drawIcon(gtx, icAdminBadge, 13, fg)
	t.Pop()
	l.at(gtx, pad+ic+gap, (h-l.size.Y)/2)
	return D{Size: image.Pt(wd, h)}
}
