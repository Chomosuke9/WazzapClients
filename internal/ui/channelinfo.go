package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

// A channel's menus (its row's right click and the open channel's ⋮),
// its info panel, the Follow bar under a channel you don't follow yet, and
// the Channels page's ⊕: Create channel and Find channels.

// channelMenuItems are what you can do with a channel. open adds the
// items of the open channel's ⋮ menu.
func (u *UI) channelMenuItems(ch *model.Channel, open bool) []menuItem {
	b, id := u.backend, ch.ID
	var items []menuItem
	add := func(it menuItem) { items = append(items, it) }
	add(menuItem{key: "info", ic: icInfo, label: "Channel info", run: func() {
		if u.selected == nil || u.selected.ID != id {
			u.open(channelChat(ch))
		}
		u.openInfo(id)
	}})
	if open && ch.Following {
		// The open channel's ⋮, as WhatsApp Web's: mute is the header's
		// bell and the link is on the info page.
		add(menuItem{key: "select", ic: icCheckBox, label: "Select updates", run: u.startSelectNone})
		add(menuItem{key: "close", ic: icCancel, label: "Close channel", run: u.closeChat})
		add(menuItem{divider: true})
		add(menuItem{key: "report", ic: icThumbDown, label: "Report", run: func() { u.confirmReportChannel(ch) }})
		if ch.Owner {
			add(menuItem{key: "delete", ic: icDelete, label: "Delete channel", run: func() { u.confirmDeleteChannel(ch) }})
		} else {
			add(menuItem{key: "unfollow", ic: icLogout, label: "Unfollow", run: func() { u.confirmUnfollow(ch) }})
		}
		return items
	}
	if ch.Following {
		if ch.Muted {
			add(menuItem{key: "mute", ic: icBellLine, label: "Unmute notifications", run: func() { b.MuteChannel(id, false) }})
		} else {
			add(menuItem{key: "mute", ic: icMuted, label: "Mute notifications", run: func() { b.MuteChannel(id, true) }})
		}
	}
	if ch.Invite != "" {
		link := model.ChannelLink(ch.Invite)
		add(menuItem{key: "link", ic: icLink, label: "Copy link", run: func() {
			u.pendingCopy = link
			u.toast("Link copied")
		}})
	}
	add(menuItem{divider: true})
	switch {
	case ch.Owner && ch.Following:
		add(menuItem{key: "delete", ic: icDelete, label: "Delete channel", run: func() { u.confirmDeleteChannel(ch) }})
	case ch.Following:
		add(menuItem{key: "unfollow", ic: icLogout, label: "Unfollow channel", run: func() { u.confirmUnfollow(ch) }})
	default:
		add(menuItem{key: "follow", ic: icAddCircle, label: "Follow channel", run: func() { b.FollowChannel(id) }})
	}
	if open {
		add(menuItem{key: "close", ic: icCancel, label: "Close channel", run: u.closeChat})
	}
	return items
}

// channelAddItems is the Channels page's ⊕ menu.
func (u *UI) channelAddItems() []menuItem {
	return []menuItem{
		{key: "create", glyph: newChannelGlyph, label: "Create channel", run: u.openCreateChannel},
		{key: "find", ic: icSearch, label: "Find channels", run: u.findChannels},
	}
}

// findChannels asks for more suggestions and shows them.
func (u *UI) findChannels() {
	u.channel.discovering = true
	u.backend.DiscoverChannels()
	u.channel.list.Position = layout.Position{First: len(u.channels)}
}

func (u *UI) confirmUnfollow(ch *model.Channel) {
	id := ch.ID
	u.confirm("Unfollow "+ch.Name+"?",
		"You'll stop getting its updates. You can follow it again from its link or in Find channels.",
		dialogButton{label: "Unfollow", primary: true, run: func() { u.backend.UnfollowChannel(id) }},
		dialogButton{label: "Cancel", run: func() {}},
	)
}

func (u *UI) confirmDeleteChannel(ch *model.Channel) {
	id := ch.ID
	u.confirm("Delete "+ch.Name+"?",
		"The channel and its updates will be deleted for everyone. Its followers won't be able to see it any more. This can't be undone.",
		dialogButton{label: "Delete channel", danger: true, run: func() {
			if u.selected != nil && u.selected.ID == id {
				u.closeChat()
			}
			u.backend.DeleteChannel(id)
		}},
		dialogButton{label: "Cancel", run: func() {}},
	)
}

// channelFooter is what takes the composer's place in a channel: nothing
// in one you follow, the composer in your own, and in one you don't follow
// yet WhatsApp's note that it hides your number, until it's closed (its
// Follow button is in the header). It returns nil when the composer goes
// there.
func (u *UI) channelFooter(c *model.Chat) layout.Widget {
	ch := u.channelByID(c.ID)
	switch {
	case ch != nil && ch.Owner && ch.Following:
		return nil
	case ch != nil && ch.Following, u.channel.privacyGone[c.ID]:
		return func(gtx C) D { return D{} }
	}
	id := c.ID
	return func(gtx C) D {
		p := u.pal
		if u.btn("channel-privacy-x").Clicked(gtx) {
			if u.channel.privacyGone == nil {
				u.channel.privacyGone = map[string]bool{}
			}
			u.channel.privacyGone[id] = true
		}
		if u.btn("channel-privacy-more").Clicked(gtx) {
			openURL(channelPrivacyHelp)
		}
		w := gtx.Constraints.Max.X
		h := gtx.Dp(62)
		fillRect(gtx, image.Rect(0, 0, w, h), p.Panel)
		x := record(gtx, func(gtx C) D { return u.iconButton(gtx, u.btn("channel-privacy-x"), icClose, 36, 24, p.IconStrong) })
		x.at(gtx, w-x.size.X-gtx.Dp(12), (h-x.size.Y)/2)
		tgtx := gtx
		tgtx.Constraints = layout.Constraints{Max: image.Pt(max(0, w-2*(x.size.X+gtx.Dp(20))), h)}
		tgtx.Constraints.Min.X = tgtx.Constraints.Max.X
		txt := record(tgtx, func(gtx C) D {
			f := font.Font{Typeface: typeface}
			link := f
			link.Weight = font.Medium
			spans := []styledtext.SpanStyle{
				{Font: f, Size: 14.5, Color: p.TextSecondary, Content: "This channel has added privacy for your profile and phone number. "},
				{Font: link, Size: 14.5, Color: p.Green, Content: "Learn more"},
			}
			return u.layoutSpansAligned(gtx, spans, nil, 20, text.Middle, func(gtx C, idx int, d D) {
				if idx == 1 {
					clickable(gtx, u.btn("channel-privacy-more"), func(gtx C) D { return D{Size: d.Size} })
				}
			}, nil)
		})
		txt.at(gtx, (w-txt.size.X)/2, (h-txt.size.Y)/2)
		return D{Size: image.Pt(w, h)}
	}
}

// channelPrivacyHelp is the preview bar's Learn more page.
const channelPrivacyHelp = "https://faq.whatsapp.com/549900560675125"

// channelHeaderButton is what a channel's header has before its menu, in
// the place of a chat's search: Copy link in your own, Follow in one you
// don't follow yet, search in the others.
func (u *UI) channelHeaderButton(gtx C, c *model.Chat) D {
	p := u.pal
	ch := u.channelByID(c.ID)
	switch {
	case ch != nil && ch.Owner && ch.Following:
		b := u.btn("channel-head-link")
		if b.Clicked(gtx) {
			u.pendingCopy = model.ChannelLink(ch.Invite)
			u.toast("Link copied")
		}
		return u.iconButton(gtx, b, icLink, 40, 26, p.IconStrong)
	case ch != nil && ch.Following:
		// The bell mutes or unmutes it, as WhatsApp Web's header does.
		b := u.btn("channel-head-mute")
		if b.Clicked(gtx) {
			u.backend.MuteChannel(ch.ID, !ch.Muted)
		}
		ic := icBellLine
		if ch.Muted {
			ic = icMuted
		}
		return u.iconButton(gtx, b, ic, 40, 24, p.IconStrong)
	case ch == nil || !ch.Following:
		b := u.btn("channel-follow")
		if b.Clicked(gtx) {
			u.backend.FollowChannel(c.ID)
		}
		return clickable(gtx, b, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			lbl := record(gtx, u.label(15, "Follow", p.OnGreen, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
			w, h := lbl.size.X+gtx.Dp(44), gtx.Dp(38)
			fillRRect(gtx, image.Rect(0, 0, w, h), h/2, mix(p.Green, p.Text, 0.08*u.hover(gtx, b)))
			lbl.at(gtx, (w-lbl.size.X)/2, (h-lbl.size.Y)/2)
			return D{Size: image.Pt(w, h)}
		})
	}
	return u.iconButton(gtx, &u.conv.search, icSearch, 40, 26, p.IconStrong)
}

// channelInfoRows are a channel's info panel: its picture, name and
// followers, description, notifications, link and what you can do.
func (u *UI) channelInfoRows(gtx C, c *model.Chat) []layout.Widget {
	p := u.pal
	ch := u.channelByID(c.ID)
	if ch == nil {
		ch = &model.Channel{ID: c.ID, Name: c.Name}
	}
	for _, it := range u.channelMenuItems(ch, false) {
		if it.key != "" && it.key != "info" && u.btn("info:ch-"+it.key).Clicked(gtx) && it.run != nil {
			it.run()
		}
	}
	rows := []layout.Widget{func(gtx C) D {
		return layout.Inset{Top: 28, Bottom: 22, Left: infoPadX, Right: infoPadX}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.avatarOf(gtx, ch.ID, avatarChannel, 130) }),
				layout.Rigid(layout.Spacer{Height: 16}.Layout),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = 0 // centred, as WhatsApp Web's
					return u.nameWithBadge(gtx, ch.Name, 22, p.Text, ch.Verified)
				}),
				layout.Rigid(layout.Spacer{Height: 4}.Layout),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = 0
					return u.label(15.5, "Channel · "+followers(ch.Followers), p.TextSecondary, labelOpts{maxLines: 1}).Layout(gtx)
				}),
			)
		})
	}}
	// WhatsApp Web's round buttons under the name: Following (a click
	// unfollows), Forward (the link, to chats you pick) and Copy link.
	link := ""
	if ch.Invite != "" {
		link = model.ChannelLink(ch.Invite)
	}
	if u.btn("info-action:ch-following").Clicked(gtx) {
		u.confirmUnfollow(ch)
	}
	if u.btn("info-action:ch-forward").Clicked(gtx) && link != "" {
		u.openShareText(link)
	}
	if u.btn("info-action:ch-copy").Clicked(gtx) && link != "" {
		u.pendingCopy = link
		u.toast("Link copied")
	}
	var acts []layout.FlexChild
	act := func(key string, ic *icon.Icon, label string) {
		if len(acts) > 0 {
			acts = append(acts, layout.Rigid(layout.Spacer{Width: 18}.Layout))
		}
		acts = append(acts, layout.Rigid(func(gtx C) D { return u.infoAction(gtx, key, ic, label) }))
	}
	if ch.Following && !ch.Owner {
		act("ch-following", icon.Check, "Following")
	}
	if link != "" {
		act("ch-forward", icForward, "Forward")
		act("ch-copy", icLink, "Copy link")
	}
	if len(acts) > 0 {
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Bottom: 24}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Center.Layout(gtx, func(gtx C) D { return layout.Flex{}.Layout(gtx, acts...) })
			})
		})
	}
	rows = append(rows, u.infoDivider(0, 8))
	if ch.Description != "" {
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Left: infoPadX, Right: 24, Top: 8, Bottom: 14}.Layout(gtx, func(gtx C) D {
				l := u.label(15.5, ch.Description, p.Text, labelOpts{align: text.Start})
				l.MaxLines = 0
				return l.Layout(gtx)
			})
		})
	}
	if !ch.Created.IsZero() {
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Left: infoPadX, Right: 24, Bottom: 14}.Layout(gtx,
				u.label(14, "Created "+shortDate(ch.Created)+" at "+daytime.Format(ch.Created), p.TextSecondary, labelOpts{maxLines: 1}).Layout)
		})
	}
	if ch.Following {
		// Muted, a switch, as WhatsApp Web's row.
		b := u.btn("info:ch-muted")
		if b.Clicked(gtx) {
			u.backend.MuteChannel(ch.ID, !ch.Muted)
		}
		ic := icBellLine
		if ch.Muted {
			ic = icMuted
		}
		rows = append(rows, func(gtx C) D {
			return u.layoutListItem(gtx, b, listItem{ic: ic, title: "Muted",
				trailing: u.infoSwitch("ch-muted:"+ch.ID, ch.Muted)}, infoGeom)
		})
	}
	rows = append(rows,
		func(gtx C) D {
			return u.layoutListItem(gtx, u.btn("info:ch-public"), listItem{ic: icPublic, title: "Public channel",
				sub: "Anyone can find this channel and see what's been shared."}, infoGeom)
		},
		func(gtx C) D {
			c := u.btn("info:ch-privacy")
			if c.Clicked(gtx) {
				openURL(channelPrivacyHelp)
			}
			return u.layoutListItem(gtx, c, listItem{glyph: dotsGlyph, title: "Profile privacy",
				sub: "This channel has added privacy for your profile and phone number. Click to learn more."}, infoGeom)
		},
		u.infoDivider(6, 6),
	)
	switch {
	case ch.Owner && ch.Following:
		rows = append(rows, u.infoItem("ch-delete", listItem{ic: icDelete, title: "Delete channel", danger: true}))
	case ch.Following:
		rows = append(rows, u.infoItem("ch-unfollow", listItem{ic: icLogout, title: "Unfollow channel", danger: true}))
	default:
		rows = append(rows, u.infoItem("ch-follow", listItem{ic: icAddCircle, title: "Follow channel"}))
	}
	if u.btn("info:ch-report").Clicked(gtx) {
		u.confirmReportChannel(ch)
	}
	rows = append(rows, u.infoItem("ch-report", listItem{ic: icThumbDown, title: "Report channel", danger: true}), layout.Spacer{Height: 28}.Layout)
	return rows
}

// prefChannelIntro is set once the Create channel intro was shown.
const prefChannelIntro = "channel_intro_seen"

// openCreateChannel opens the Create channel dialog, after WhatsApp's
// intro the first time.
func (u *UI) openCreateChannel() {
	if u.backend.Pref(prefChannelIntro) == "" {
		u.openChannelIntro()
		return
	}
	u.openChannelForm()
}

// openChannelIntro is WhatsApp's "Create a channel to reach unlimited
// followers", with an illustration of our own; Continue goes on to the
// form.
func (u *UI) openChannelIntro() {
	p := u.pal
	u.dialog = dialogState{kind: dialogConfirm, centred: true,
		title: "Create a channel to reach unlimited followers",
		art: func(gtx C) D {
			sz := gtx.Dp(96)
			fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, p.Green)
			g := record(gtx, func(gtx C) D { return channelsIcon(gtx, 52, p.OnGreen, p.Green, false) })
			g.at(gtx, (sz-g.size.X)/2, (sz-g.size.Y)/2)
			return D{Size: image.Pt(sz, sz)}
		},
		bullets: []dialogBullet{
			{ic: icon.Public, green: true, text: "Anyone can discover your channel",
				sub: "Channels are public, so anyone can find them and see 30 days of history."},
			{ic: icon.VisibilityOff, green: true, text: "People see your channel, not you",
				sub: "Followers can't see your phone number, profile picture or name, but other admins can."},
			{ic: icon.Security, green: true, text: "You're responsible for your channel",
				sub: "Your channel needs to follow our guidelines and is reviewed against them."},
		},
		buttons: []dialogButton{
			{label: "Continue", primary: true, run: func() {
				u.backend.SetPref(prefChannelIntro, "1")
				u.openChannelForm()
			}},
			{label: "Close", flat: true},
		},
	}
}

// openChannelForm opens New channel, a page over the list as WhatsApp
// Web's: a picture, the name and a description.
func (u *UI) openChannelForm() {
	nc := &u.newChat
	u.ctx = ctxMenu{}
	nc.step, nc.base = ncChanForm, ncChanForm
	nc.chanName.SingleLine, nc.chanName.Submit = true, true
	nc.chanName.MaxLen = groupNameMax
	nc.chanDesc.MaxLen = 2048
	nc.chanName.SetText("")
	nc.chanDesc.SetText("")
	nc.photo = nil
	u.requestFocus(&nc.chanName)
}

// updateChannelForm handles New channel's buttons.
func (u *UI) updateChannelForm(gtx C) {
	nc := &u.newChat
	if nc.step != ncChanForm {
		return
	}
	for {
		ev, ok := nc.chanName.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			u.requestFocus(&nc.chanDesc)
		}
	}
	if u.btn("nc:chanphoto").Clicked(gtx) {
		if nc.photo == nil {
			u.pickGroupPhoto()
		} else {
			u.ctx = ctxMenu{kind: ctxGroupPhoto, at: u.mouse}
		}
	}
	name := trimSpace(nc.chanName.Text())
	if u.btn("nc:chancreate").Clicked(gtx) && name != "" && !u.channel.creating {
		u.channel.creating = true
		u.backend.CreateChannel(name, trimSpace(nc.chanDesc.Text()), nc.photo)
	}
}

// layoutChannelForm draws New channel: the picture in a camera circle, the
// name with its emoji button, the description box and Create channel.
func (u *UI) layoutChannelForm(gtx C) D {
	nc := &u.newChat
	u.updateChannelForm(gtx)
	label := "Create channel"
	if u.channel.creating {
		label = "Creating…"
	}
	off := trimSpace(nc.chanName.Text()) == "" || u.channel.creating
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.ncHeader(gtx, "New channel") }),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 44, Bottom: 52}.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.N.Layout(gtx, u.channelPhotoButton)
					})
				}),
				layout.Rigid(func(gtx C) D { return u.emojiField(gtx, "nc:chanemoji", &nc.chanName, "Channel name") }),
				layout.Rigid(layout.Spacer{Height: 46}.Layout),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
						return u.descBox(gtx, "nc:chandescemoji", &nc.chanDesc, "Channel description",
							"Describe your channel. Include information to help people understand what your channel is about.")
					})
				}),
			)
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: 16, Bottom: 38}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Center.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(220))
					return u.wideButton(gtx, "nc:chancreate", label, off)
				})
			})
		}),
	)
}

// channelPhotoButton is the new channel's picture, or a gray circle with a
// camera asking for one.
func (u *UI) channelPhotoButton(gtx C) D {
	nc := &u.newChat
	p := u.pal
	c := u.btn("nc:chanphoto")
	px := gtx.Dp(120)
	return clickable(gtx, c, func(gtx C) D {
		r := image.Rect(0, 0, px, px)
		if nc.photo != nil {
			data := nc.photo
			if e := u.images.get("ngp:"+itoa(nc.photoN), avatarPx*2, func() []byte { return data }); e.state == imgReady {
				cl := clip.UniformRRect(r, px/2).Push(gtx.Ops)
				paintCover(gtx, e.op, e.size, r)
				fillRect(gtx, r, faded(rgb(0x000000), 0.3*u.hover(gtx, c)))
				cl.Pop()
				return D{Size: r.Size()}
			}
		}
		fillCircle(gtx, image.Pt(px/2, px/2), px/2, mix(p.Panel, p.Text, 0.06+0.05*u.hover(gtx, c)))
		return centerIn(gtx, px, iconW(icAddPhoto, 40, p.Text))
	})
}

// channelCreated opens the channel CreateChannel made, or says why it
// couldn't.
func (u *UI) channelCreated(e model.ChannelCreatedEvent) {
	if !u.channel.creating {
		return // another computer's window asked (control.go)
	}
	u.channel.creating = false
	if e.Err != "" {
		u.toast(e.Err)
		return
	}
	if u.newChat.step == ncChanForm {
		u.newChat.step = ncNone // the page made it
	}
	if ch := u.channelByID(e.ID); ch != nil {
		u.openChannel(e.ID)
	}
}

// newChannelGlyph is Create channel's icon, as WhatsApp's: the Channels
// bubble with a plus at its top right.
func newChannelGlyph(gtx C, col color.NRGBA) D {
	px := gtx.Dp(24)
	t := op.Offset(image.Pt(-gtx.Dp(1), gtx.Dp(2))).Push(gtx.Ops)
	channelsIcon(gtx, 21, col, color.NRGBA{}, false)
	t.Pop()
	// The plus, its arms 2dp thick, over the bubble's corner.
	cx, cy, arm, w := px-gtx.Dp(4), gtx.Dp(4), gtx.Dp(4), max(1, gtx.Dp(2))
	fillRect(gtx, image.Rect(cx-arm, cy-w/2, cx+arm, cy-w/2+w), col)
	fillRect(gtx, image.Rect(cx-w/2, cy-arm, cx-w/2+w, cy+arm), col)
	return D{Size: image.Pt(px, px)}
}

// confirmReportChannel answers Report with WhatsApp's question. Reports
// only go from the phone, so the dialog says so; a channel you follow can
// be unfollowed here.
func (u *UI) confirmReportChannel(ch *model.Channel) {
	const title = "Report this channel to WhatsApp?"
	body := "WhatsApp would get the channel's most recent updates, and its admins won't be notified. " +
		"This app can't send reports yet: report it from your phone."
	if ch.Owner || !ch.Following {
		u.inform(title, body)
		return
	}
	u.confirm(title, body+" You can unfollow it here.",
		dialogButton{label: "Unfollow", danger: true, run: func() { u.backend.UnfollowChannel(ch.ID) }})
}

// dotsGlyph is Profile privacy's icon: a grid of dots, as a keypad's.
func dotsGlyph(gtx C, col color.NRGBA) D {
	sz := gtx.Dp(24)
	r := max(1, gtx.Dp(1.4))
	for row := 0; row < 4; row++ {
		for c := 0; c < 3; c++ {
			x := sz/2 + (c-1)*gtx.Dp(5)
			y := gtx.Dp(4) + row*gtx.Dp(5)
			fillCircle(gtx, image.Pt(x, y), r, col)
		}
	}
	return D{Size: image.Pt(sz, sz)}
}
