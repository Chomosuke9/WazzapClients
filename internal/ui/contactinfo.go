package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"
	"unicode"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/styledtext"
)

// contactRows builds the scrolling content of a person's or business's
// info panel, in WhatsApp Desktop's order.
func (u *UI) contactRows(gtx C, c *model.Chat, info *model.ChatInfo) []layout.Widget {
	p := u.pal
	rows := []layout.Widget{
		func(gtx C) D { return u.infoProfile(gtx, c, info) },
	}
	if biz := info.Business; biz != nil {
		rows = append(rows, u.infoRule, func(gtx C) D { return u.businessNotice(gtx) })
		if biz.Description != "" {
			rows = append(rows, u.infoText(biz.Description, p.Text, 15.5, 0, 22))
		}
		if len(biz.Hours) > 0 {
			rows = append(rows, func(gtx C) D { return u.businessHours(gtx, biz) })
		}
		if biz.Address != "" {
			rows = append(rows, u.infoText(biz.Address, p.Text, 16, 10, 16))
		}
		if biz.Email != "" {
			rows = append(rows, u.infoText(biz.Email, p.Green, 16, 10, 16))
		}
		for _, w := range biz.Websites {
			rows = append(rows, u.infoLink(w))
		}
		rows = append(rows, func(gtx C) D { return layout.Spacer{Height: 8}.Layout(gtx) })
	}
	// A person's about, with when they set it, comes before their media.
	// An about of only spaces or invisible characters is none: WhatsApp
	// leaves the section out, where it showed just the date it was set.
	if info.Business == nil && strings.TrimFunc(info.About, invisibleRune) != "" && !isBotChat(u.chatByID(c.ID)) {
		rows = append(rows, u.infoDivider(0, 0), u.infoSection("About", false),
			u.infoText(info.About, p.Text, 17, 0, 0, infoPadX))
		if !info.AboutSet.IsZero() {
			rows = append(rows, u.infoText(dateChip(info.AboutSet.Local(), u.now()), p.TextSecondary, 14, 0, 0, infoPadX))
		}
		rows = append(rows, func(gtx C) D { return layout.Spacer{Height: 14}.Layout(gtx) })
	}
	bot := isBotChat(u.chatByID(c.ID)) || isAgentID(c.ID)
	if bot {
		// WhatsApp's note on an AI's answers, in place of an about.
		rows = append(rows, u.infoDivider(0, 0), u.aiDisclaimer)
	}
	rows = append(rows, u.infoDivider(0, 8),
		func(gtx C) D { return u.infoMedia(gtx, info) },
		u.infoDivider(12.2, 6),
	)
	item := u.infoItem
	u.infoChatActions(gtx, c, info)
	disappearing := "Off"
	if d := info.Disappearing; d > 0 {
		disappearing = durationLabel(d)
	}
	chat := u.chatByID(c.ID)
	rows = append(rows, item("starred", listItem{ic: icStar, title: "Starred messages"}))
	if chat != nil && !chat.Self {
		rows = append(rows, u.infoMuteRow(chat))
	}
	if bot {
		// An AI's chat has no timer, privacy or encryption rows in WhatsApp.
		rows = append(rows, item("theme", listItem{ic: icPalette, title: "Chat theme"}), u.infoDivider(12, 0))
	} else {
		rows = append(rows,
			item("disappearing", listItem{glyph: disappearingIcon, title: "Disappearing messages", sub: disappearing}),
			item("privacy", listItem{ic: icShield, title: "Restricted chat", sub: onOff(info.LimitSharing)}),
			u.infoTranscriptRow(c.ID),
			u.infoTranslateRow(c.ID),
			item("theme", listItem{ic: icPalette, title: "Chat theme"}),
			item("encryption", listItem{ic: icLockOutline, title: "Encryption", sub: "Messages are end-to-end encrypted. Click to verify."}),
			u.infoDivider(12, 0),
		)
	}
	settings := len(rows)

	// A person's phone number is under their name; a business's isn't.
	if info.Business != nil && info.Phone != "" {
		rows = append(rows, u.infoSection("Phone number", true), u.infoText(info.Phone, p.Text, 17, 6, 10, infoPadX))
	}

	if n := len(info.Common); n > 0 {
		title := fmt.Sprintf("%d groups in common", n)
		if n == 1 {
			title = "1 group in common"
		}
		rows = append(rows, func(gtx C) D { return layout.Spacer{Height: 18}.Layout(gtx) }, u.infoSection(title, false))
		for _, g := range info.Common {
			rows = append(rows, func(gtx C) D { return u.infoCommonGroup(gtx, g) })
		}
	}

	// Actions. Those about the chat itself need one to exist.
	action := u.infoRow
	b := u.backend
	id, name := c.ID, info.Name
	if len(rows) > settings {
		rows = append(rows, u.infoDivider(12, 8))
	} else {
		rows = append(rows, func(gtx C) D { return layout.Spacer{Height: 8}.Layout(gtx) })
	}
	if chat != nil {
		rows = append(rows,
			u.infoFavRow(chat),
			action("list", listItem{ic: icAddToList, title: u.listLabel(chat.ID)}, func() { u.openListsMenu(chat) }),
			action("export", listItem{ic: icDownload, title: "Export chat"}, func() { u.exportChat(id) }),
			action("clear", listItem{ic: icClear, title: "Clear chat", danger: true}, func() { u.confirmClearChat(id) }),
		)
	}
	switch {
	case c.Self: // nobody to block or report
	case info.Blocked:
		rows = append(rows, action("block", listItem{ic: icBlock, title: "Unblock " + name, danger: true}, func() { b.SetBlocked(id, false) }))
	default:
		rows = append(rows, action("block", listItem{ic: icBlock, title: "Block " + name, danger: true}, func() {
			u.confirm("Block "+name+"?", "Blocked contacts will no longer be able to call you or send you messages.",
				dialogButton{label: "Block", primary: true, danger: true, run: func() { b.SetBlocked(id, true) }})
		}))
	}
	report := "Report " + name
	if info.Business != nil {
		report = "Report business"
	}
	if !c.Self {
		rows = append(rows, action("report", listItem{ic: icThumbDown, title: report, danger: true}, u.reportUnsupported))
	}
	if chat != nil {
		rows = append(rows, action("delete", listItem{ic: icDelete, title: "Delete chat", danger: true}, func() { u.confirmDeleteChat(id) }))
	}
	return append(rows, func(gtx C) D { return layout.Spacer{Height: 24}.Layout(gtx) })
}

// contactSubtitle is what the profile shows under a contact's name: the
// phone number, or a business's name, category and opening hours.
func (u *UI) contactSubtitle(c *model.Chat, info *model.ChatInfo) layout.Widget {
	p := u.pal
	biz := info.Business
	if biz == nil {
		phone := info.Phone
		if phone == "" {
			phone = u.presence(c)
		}
		return u.label(16.8, phone, p.TextSecondary).Layout
	}
	var lines []layout.FlexChild
	add := func(gap unit.Dp, w layout.Widget) {
		if len(lines) > 0 {
			lines = append(lines, layout.Rigid(layout.Spacer{Height: gap}.Layout))
		}
		lines = append(lines, layout.Rigid(w))
	}
	if biz.Name != "" {
		add(0, u.label(15.5, biz.Name, p.TextSecondary).Layout)
	}
	if biz.Category != "" {
		add(22, u.label(15.5, biz.Category, p.TextSecondary).Layout)
	}
	if st := hoursNow(biz, u.now()); st.known {
		add(10, func(gtx C) D {
			col := p.Green
			if !st.open {
				col = p.Danger
			}
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(u.label(15.5, st.word, col).Layout),
				layout.Rigid(u.label(15.5, " "+st.summary, p.TextSecondary).Layout),
			)
		})
	}
	return func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, lines...)
	}
}

// infoTextX is the left edge of a business's details.
const infoTextX = infoPadX + 10

// infoRule is a divider across the whole panel.
func (u *UI) infoRule(gtx C) D {
	h := max(1, gtx.Dp(1))
	fillRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), u.pal.Hover)
	return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// businessNotice is the "This is a business account." line.
func (u *UI) businessNotice(gtx C) D {
	p := u.pal
	return layout.Inset{Left: infoTextX, Right: 38, Top: 18, Bottom: 44}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, u.label(15, "This is a business account.", p.Text, labelOpts{maxLines: 2}).Layout),
			layout.Rigid(func(gtx C) D { return infoIcon(gtx, p.Green) }),
		)
	})
}

// infoText is a block of text in the panel, like a business description.
func (u *UI) infoText(txt string, col color.NRGBA, size unit.Sp, top, bottom unit.Dp, left ...unit.Dp) layout.Widget {
	x := unit.Dp(infoTextX)
	if len(left) > 0 {
		x = left[0]
	}
	return func(gtx C) D {
		return layout.Inset{Left: x, Right: 46, Top: top, Bottom: bottom}.Layout(gtx, func(gtx C) D {
			l := u.label(size, txt, col, labelOpts{})
			l.MaxLines = 0
			l.LineHeight, l.LineHeightScale = unit.Sp(float32(size)*1.6), 1
			if col == u.pal.Green {
				l.Font.Weight = font.SemiBold
			}
			return l.Layout(gtx)
		})
	}
}

// infoLink is a business's website, opened in the browser when clicked.
func (u *UI) infoLink(link string) layout.Widget {
	return func(gtx C) D {
		c := u.btn("info:link:" + link)
		if c.Clicked(gtx) {
			target := link
			if !strings.Contains(target, "://") {
				target = "https://" + target
			}
			if !openURL(target) {
				u.toast("Couldn't open the link.")
			}
		}
		return layout.Inset{Left: infoTextX, Right: 46, Top: 10, Bottom: 16}.Layout(gtx, func(gtx C) D {
			return clickable(gtx, c, u.label(16, link, u.pal.Green, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout)
		})
	}
}

// infoSection is a section's small grey heading, optionally underlined.
func (u *UI) infoSection(title string, rule bool) layout.Widget {
	return func(gtx C) D {
		p := u.pal
		return layout.Inset{Left: infoPadX, Right: 30, Top: 14, Bottom: 6}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label(15, title, p.TextSecondary, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
				layout.Rigid(func(gtx C) D {
					if !rule {
						return D{}
					}
					top, h := gtx.Dp(8), max(1, gtx.Dp(1))
					fillRect(gtx, image.Rect(0, top, gtx.Constraints.Max.X, top+h), p.Hover)
					return D{Size: image.Pt(gtx.Constraints.Max.X, top+h)}
				}),
			)
		})
	}
}

// businessHours is the "Open now" line, which unfolds into the week.
func (u *UI) businessHours(gtx C, biz *model.Business) D {
	p := u.pal
	c := u.btn("info:hours")
	if c.Clicked(gtx) {
		u.info.allHours = !u.info.allHours
	}
	st := hoursNow(biz, u.now())
	line := func(gtx C) D {
		word, col := "Closed now", p.Danger
		if st.open {
			word, col = "Open now", p.Green
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, u.label(16, word, col, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
			layout.Rigid(u.label(16, dayHours(st.today), p.Text, labelOpts{maxLines: 1}).Layout),
			layout.Rigid(layout.Spacer{Width: 14}.Layout),
			layout.Rigid(func(gtx C) D {
				if !u.info.allHours {
					return drawIcon(gtx, icChevron, 24, p.TextSecondary)
				}
				// Point the chevron up while the week is shown.
				sz := gtx.Dp(24)
				c := f32.Pt(float32(sz)/2, float32(sz)/2)
				defer op.Affine(f32.AffineId().Rotate(c, math.Pi)).Push(gtx.Ops).Pop()
				return drawIcon(gtx, icChevron, 24, p.TextSecondary)
			}),
		)
	}
	return layout.Inset{Left: infoTextX, Right: 38, Top: 12, Bottom: 16}.Layout(gtx, func(gtx C) D {
		children := []layout.FlexChild{layout.Rigid(func(gtx C) D { return clickable(gtx, c, line) })}
		if u.info.allHours {
			days := biz.Hours
			for i := range 7 {
				// The week starts on Monday, like WhatsApp lists it.
				day := time.Weekday((i + 1) % 7)
				var h *model.BusinessHours
				for j := range days {
					if days[j].Day == day {
						h = &days[j]
					}
				}
				children = append(children, layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 8, Right: 38}.Layout(gtx, func(gtx C) D {
						return layout.Flex{}.Layout(gtx,
							layout.Flexed(1, u.label(15.5, day.String(), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
							layout.Rigid(u.label(15.5, dayHours(h), p.TextSecondary, labelOpts{maxLines: 1, align: text.End}).Layout),
						)
					})
				}))
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

// openState is a business's opening state at a given moment.
type openState struct {
	known bool
	open  bool
	today *model.BusinessHours // nil when closed all day
	// word and summary make the profile's line: "Open" "24 hours".
	word, summary string
}

// tzCache holds the time zones businesses are in; LoadLocation reads a file.
var tzCache = map[string]*time.Location{}

func zone(name string) *time.Location {
	if loc, ok := tzCache[name]; ok {
		return loc
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc = time.Local
	}
	tzCache[name] = loc
	return loc
}

// hoursNow works out whether a business is open at now, in its time zone.
func hoursNow(biz *model.Business, now time.Time) openState {
	if len(biz.Hours) == 0 {
		return openState{}
	}
	now = now.In(zone(biz.TimeZone))
	st := openState{known: true}
	for i := range biz.Hours {
		if biz.Hours[i].Day == now.Weekday() {
			st.today = &biz.Hours[i]
		}
	}
	mins := now.Hour()*60 + now.Minute()
	// Yesterday's hours may run past midnight (22:00–02:00).
	for _, h := range biz.Hours {
		if h.Day == (now.Weekday()+6)%7 && h.Mode != "open_24h" && h.Mode != "appointment_only" && h.Close < h.Open && mins < h.Close {
			st.open, st.word, st.summary = true, "Open", "until "+hhmm(h.Close)
			return st
		}
	}
	switch h := st.today; {
	case h == nil:
		st.word, st.summary = "Closed", "today"
	case h.Mode == "open_24h":
		st.open, st.word, st.summary = true, "Open", "24 hours"
	case h.Mode == "appointment_only":
		st.open, st.word, st.summary = true, "Open", "by appointment only"
	case h.Open <= mins && (mins < h.Close || h.Close <= h.Open):
		st.open, st.word, st.summary = true, "Open", "until "+hhmm(h.Close)
	case mins < h.Open:
		st.word, st.summary = "Closed", "· Opens "+hhmm(h.Open)
	default:
		st.word, st.summary = "Closed", "now"
	}
	return st
}

// dayHours describes one day's opening hours.
func dayHours(h *model.BusinessHours) string {
	switch {
	case h == nil:
		return "Closed"
	case h.Mode == "open_24h":
		return "Open 24 hours"
	case h.Mode == "appointment_only":
		return "By appointment only"
	}
	return hhmm(h.Open) + "–" + hhmm(h.Close)
}

func hhmm(mins int) string {
	mins %= 24 * 60
	return fmt.Sprintf("%02d:%02d", mins/60, mins%60)
}

// infoCommonGroup is a row of "groups in common": the picture, the
// community's name, the group's name and its members.
func (u *UI) infoCommonGroup(gtx C, g model.CommonGroup) D {
	p := u.pal
	c := u.btn("info:common:" + g.ID)
	if c.Clicked(gtx) {
		if chat := u.chatByID(g.ID); chat != nil {
			if u.selected != nil && u.selected.ID == chat.ID {
				u.info.open = false // the group is open already, under the panel
			}
			u.setPage(pageChats)
			u.open(chat)
		}
	}
	it := listItem{content: func(gtx C) D {
		var lines []layout.FlexChild
		line := func(w layout.Widget) {
			if len(lines) > 0 {
				lines = append(lines, layout.Rigid(layout.Spacer{Height: 2}.Layout))
			}
			lines = append(lines, layout.Rigid(w))
		}
		if g.Community != "" {
			line(u.label(15, g.Community, p.TextSecondary, labelOpts{maxLines: 1}).Layout)
		}
		line(u.label(17, g.Name, p.Text, labelOpts{maxLines: 1}).Layout)
		if g.Members != "" {
			line(u.label(15, g.Members, p.TextSecondary, labelOpts{maxLines: 1}).Layout)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
	}}
	it.glyph = func(gtx C, _ color.NRGBA) D { return u.commonGroupAvatar(gtx, g) }
	geom := infoGeom
	geom.iconCenter = infoPadX - geom.hoverLeft + 25.5
	geom.textLeft = 75.4
	geom.height, geom.subHeight = 76, 76
	if g.Community != "" {
		geom.subHeight = 96
	}
	more := u.btn("info:common:more:" + g.ID)
	if more.Clicked(gtx) {
		u.ctx = ctxMenu{kind: ctxCommon, chatID: g.ID, at: u.mouse}
	}
	d := u.layoutListItem(gtx, c, it, geom)
	// A ⌄ at the end while the pointer is over the row, as WhatsApp Web
	// shows it, for the group's menu.
	v := max(u.hover(gtx, c), u.hover(gtx, more))
	if u.ctx.kind == ctxCommon && u.ctx.chatID == g.ID {
		v = 1
	}
	if v > 0 {
		sz := gtx.Dp(32)
		tr := op.Offset(image.Pt(d.Size.X-gtx.Dp(24)-sz, (d.Size.Y-sz)/2)).Push(gtx.Ops)
		u.iconButton(gtx, more, icChevron, 32, 22, withAlpha(p.TextSecondary, uint8(255*v)))
		tr.Pop()
	}
	return d
}

// commonGroupMenuItems is a group in common's ⌄ menu: open its chat or
// its info.
func (u *UI) commonGroupMenuItems(id string) []menuItem {
	open := func() {
		if chat := u.chatByID(id); chat != nil {
			u.setPage(pageChats)
			u.open(chat)
		}
	}
	return []menuItem{
		{key: "common:open", ic: icChats, label: "Message group", run: open},
		{key: "common:info", ic: icInfo, label: "Group info", run: func() {
			open()
			u.openInfo(id)
		}},
	}
}

// commonGroupAvatar draws a shared group's picture. A community's group
// shows the community's rounded square with the group's picture over its
// bottom-right corner, like the chat list.
func (u *UI) commonGroupAvatar(gtx C, g model.CommonGroup) D {
	if g.CommunityID == "" {
		return u.avatarOf(gtx, g.ID, avatarGroup, 51)
	}
	return u.communityGroupAvatar(gtx, &model.Chat{ID: g.ID}, &model.Community{ID: g.CommunityID}, u.pal.Panel)
}

// infoIcon is an outlined "i" in a circle.
func infoIcon(gtx C, col color.NRGBA) D {
	return cachedGlyph(gtx, glyphKey{name: "info", px: gtx.Dp(24), col: col}, func(gtx C) D {
		px := float32(gtx.Dp(24))
		s := px / 24
		c := f32.Pt(12*s, 12*s)
		strokeArc(gtx, c, 9*s, 0, 2*math.Pi, 1.9*s, col)
		fillCircle(gtx, image.Pt(int(12*s+0.5), int(8*s+0.5)), int(1.25*s+0.5), col)
		w := 1.9 * s
		fillRRect(gtx, image.Rectangle{Min: image.Pt(int(12*s-w/2+0.5), int(10.6*s)), Max: image.Pt(int(12*s+w/2+0.5), int(16.6*s))},
			int(w/2), col)
		return D{Size: image.Pt(int(px), int(px))}
	})
}

// invisibleRune reports space and characters that draw nothing: zero
// width spaces and joiners, the BOM, variation selectors.
func invisibleRune(r rune) bool {
	switch {
	case unicode.IsSpace(r), r == 0x200b, r == 0x200c, r == 0x200d, r == 0x2060, r == 0xfeff, r >= 0xfe00 && r <= 0xfe0f:
		return true
	}
	return false
}

// metaAIHelp is the AI note's ⓘ and the chat banner's Try it.
const (
	metaAIHelp = "https://faq.whatsapp.com/203220822537614"
	metaAIWeb  = "https://www.meta.ai"
)

// aiDisclaimer is WhatsApp's note in an AI's contact info.
func (u *UI) aiDisclaimer(gtx C) D {
	p := u.pal
	c := u.btn("info:aihelp")
	if c.Clicked(gtx) {
		u.openLink(metaAIHelp)
	}
	return layout.Inset{Left: infoPadX + 3, Right: 18, Top: 14, Bottom: 16}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				l := u.label(15, "Responses are generated by AI. Some may be inaccurate or inappropriate, including for some teens.", p.Text)
				l.MaxLines = 0
				return l.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, c, icInfo, 36, 22, p.Green) }),
		)
	})
}

// prefMetaAIBanner hides the Meta AI chat's banner once closed ("off").
const prefMetaAIBanner = "metaai_banner"

// metaAIBanner is the bar WhatsApp shows over the Meta AI chat, pointing
// to Meta AI on the web, until it's closed.
func (u *UI) metaAIBanner(gtx C) D {
	p := u.pal
	if u.backend.Pref(prefMetaAIBanner) == "off" {
		return D{}
	}
	if u.btn("metaai:bannerx").Clicked(gtx) {
		u.backend.SetPref(prefMetaAIBanner, "off")
		return D{}
	}
	try := u.btn("metaai:try")
	if try.Clicked(gtx) || u.btn("metaai:open").Clicked(gtx) {
		u.openLink(metaAIWeb)
	}
	w := gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	d := layout.Inset{Left: 14, Right: 14, Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("metaai:open"), icOpenInNew, 40, 24, p.IconStrong) }),
			layout.Rigid(layout.Spacer{Width: 14}.Layout),
			layout.Flexed(1, func(gtx C) D {
				f := font.Font{Typeface: typeface}
				link := f
				link.Weight = font.Medium
				spans := []styledtext.SpanStyle{
					{Font: f, Size: 14.5, Color: p.TextSecondary, Content: "On Meta AI web you can organise your Meta AI chats by topic, create AI-powered docs and more. "},
					{Font: link, Size: 14.5, Color: p.Green, Content: "Try it"},
				}
				return u.layoutSpansAligned(gtx, spans, nil, 20, text.Start, func(gtx C, idx int, d D) {
					if idx == 1 {
						clickable(gtx, try, func(gtx C) D { return D{Size: d.Size} })
					}
				}, nil)
			}),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("metaai:bannerx"), icClose, 40, 24, p.IconStrong) }),
		)
	})
	c := m.Stop()
	fillRect(gtx, image.Rect(0, 0, w, d.Size.Y), p.Panel)
	c.Add(gtx.Ops)
	return D{Size: image.Pt(w, d.Size.Y)}
}
