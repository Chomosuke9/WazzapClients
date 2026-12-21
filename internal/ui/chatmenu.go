package ui

import (
	"image"
	"image/color"
	"net/url"
	"strings"
	"time"

	"gioui.org/layout"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// The open chat's ⋮ menu, and the chat settings it shares with the info
// panel: disappearing messages, the chat's theme, its encryption, adding
// members and the group's invite link.

// openConvMenu opens the conversation header's ⋮ menu at the pointer.
func (u *UI) openConvMenu() {
	if c := u.selected; c != nil {
		u.ctx = ctxMenu{kind: ctxConv, chatID: c.ID, at: u.mouse, all: u.backend.Lists()}
	}
}

// convMenuItems mirrors WhatsApp's ⋮ menu of an open chat.
func (u *UI) convMenuItems(c *model.Chat) []menuItem {
	b, id := u.backend, c.ID
	var items []menuItem
	add := func(it menuItem) { items = append(items, it) }
	if isChannelID(id) {
		if ch := u.channelByID(id); ch != nil {
			return u.channelMenuItems(ch, true)
		}
		add(menuItem{key: "close", ic: icCancel, label: "Close channel", run: u.closeChat})
		return items
	}
	if c.IsGroup {
		if u.canAddMembers(c) && !c.Left {
			add(menuItem{key: "add", ic: icPersonAdd, label: "Add member", run: func() { u.openAddMembers(c) }})
		}
		add(menuItem{key: "info", ic: icInfo, label: "Group info", run: func() { u.openInfo(id) }})
		if u.extendedMentions && !c.Left {
			add(menuItem{key: "mentions", ic: icGroups, label: "Custom mentions", run: func() {
				u.openInfo(id)
				u.openInfoSub(infoMentions)
			}})
		}
	} else {
		add(menuItem{key: "info", ic: icInfo, label: "Contact info", run: func() { u.openInfo(id) }})
	}
	add(menuItem{key: "search", ic: icSearch, label: "Search", run: u.openChatSearch})
	add(menuItem{key: "select", ic: icCheckBox, label: "Select messages", run: u.startSelectNone})
	if u.translationsOn() {
		add(menuItem{key: "translate", ic: icTranslate, label: "Translate messages", run: func() { u.openTranslateDialog(id, nil) }})
	}
	if !c.Self || c.Muted {
		add(u.muteRow(c))
	}
	if !c.Left {
		add(menuItem{key: "timer", glyph: disappearingIcon, label: "Disappearing messages", run: func() { u.openTimerMenu(c) }})
	}
	add(menuItem{key: "theme", ic: icPalette, label: "Chat theme", run: func() { u.openChatTheme(c) }})
	if c.Favorite {
		add(menuItem{key: "fav", ic: icHeart, label: "Remove from favourites", run: func() { b.SetFavorite(id, false) }})
	} else {
		add(menuItem{key: "fav", ic: icHeart, label: "Add to favourites", run: func() { b.SetFavorite(id, true) }})
	}
	add(u.listsRow(c))
	add(menuItem{key: "export", ic: icDownload, label: "Export chat", run: func() { u.exportChat(id) }})
	add(menuItem{key: "close", ic: icCancel, label: "Close chat", run: u.closeChat})
	add(menuItem{divider: true})
	if !c.IsGroup && !c.Self && !isAgentID(id) {
		add(menuItem{key: "report", ic: icThumbDown, label: "Report", run: u.reportUnsupported})
		add(menuItem{key: "block", ic: icBlock, label: "Block", run: func() { u.confirmBlock(id, c.Name) }})
	}
	add(menuItem{key: "clear", ic: icClear, label: "Clear chat", run: func() { u.confirmClearChat(id) }})
	if c.IsGroup && c.Left {
		add(menuItem{key: "delete", ic: icDelete, label: "Delete group", run: func() { u.confirmDeleteGroup(id, c.Name) }})
	} else if cm := u.announcementsOf(c); cm != nil {
		// A community's row (its announcements): WhatsApp exits the
		// whole community from it.
		add(menuItem{key: "exit", ic: icLogout, label: "Exit community", run: func() { u.confirmExitCommunity(cm.ID, cm.Name) }})
	} else if c.IsGroup {
		add(menuItem{key: "exit", ic: icLogout, label: "Exit group", run: func() { u.confirmExitGroup(id, c.Name) }})
	} else {
		add(menuItem{key: "delete", ic: icDelete, label: "Delete chat", run: func() { u.confirmDeleteChat(id) }})
	}
	return items
}

// startSelectNone starts select mode with nothing picked yet.
func (u *UI) startSelectNone() {
	u.conv.selecting = true
	u.conv.picked = map[string]bool{}
}

func (u *UI) confirmBlock(id, name string) {
	u.confirm("Block "+name+"?", "Blocked contacts will no longer be able to call you or send you messages.",
		dialogButton{label: "Block", primary: true, danger: true, run: func() { u.backend.SetBlocked(id, true) }})
}

// callsUnsupported answers the call buttons.
func (u *UI) callsUnsupported() {
	u.toast("Calls aren't supported in this app yet. Call from your phone.")
}

// inform shows a notice with a single OK.
func (u *UI) inform(title, body string) {
	u.dialog = dialogState{kind: dialogConfirm, title: title, body: body,
		buttons: []dialogButton{{label: "OK", primary: true}}}
}

// Disappearing messages.

// timerChoices are WhatsApp's disappearing message timers.
var timerChoices = []struct {
	label string
	d     time.Duration
}{
	{"Off", 0}, {"24 hours", 24 * time.Hour}, {"7 days", 7 * 24 * time.Hour}, {"90 days", 90 * 24 * time.Hour},
}

// prefTimerIntro is set once the disappearing messages intro was shown.
const prefTimerIntro = "timer_intro_seen"

// openPrivacyPromise is WhatsApp's "Your chats and calls are private",
// the Encryption dialog of a group, with an illustration of our own.
func (u *UI) openPrivacyPromise() {
	p := u.pal
	u.dialog = dialogState{kind: dialogConfirm, centred: true,
		title: "Your chats and calls are private",
		body: "End-to-end encryption keeps your personal messages and calls between you and the people you choose. " +
			"No one outside of the chat, not even WhatsApp, can read, listen to, or share them. This includes your:",
		art: func(gtx C) D {
			sz := gtx.Dp(104)
			fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(p.Dialog, p.Green, 0.18))
			l := record(gtx, iconW(icLock, 56, p.Green))
			l.at(gtx, (sz-l.size.X)/2, (sz-l.size.Y)/2)
			return D{Size: image.Pt(sz, sz)}
		},
		bullets: []dialogBullet{
			{ic: icon.Chat, text: "Text and voice messages"},
			{ic: icCall, text: "Audio and video calls"},
			{ic: icPhotoLibrary, text: "Photos, videos and documents"},
			{ic: icLocation, text: "Location sharing"},
			{glyph: func(gtx C, col color.NRGBA) D { return statusIcon(gtx, 24, col, false) }, text: "Statuses"},
		},
		buttons: []dialogButton{
			{label: "OK", primary: true},
			{label: "Learn more", flat: true, run: func() { u.openLink(helpCentreURL) }},
		},
	}
}

// timerIntro shows WhatsApp's "Get started with disappearing messages" the
// first time a timer is chosen, and reports whether it did: then next
// runs after its OK.
func (u *UI) timerIntro(next func()) bool {
	if u.backend.Pref(prefTimerIntro) != "" {
		return false
	}
	u.backend.SetPref(prefTimerIntro, "1")
	p := u.pal
	u.dialog = dialogState{kind: dialogConfirm, stacked: true, closeX: true,
		title: "Get started with disappearing messages",
		body:  "This increases your privacy and can improve storage on your device.",
		art: func(gtx C) D {
			sz := gtx.Dp(72)
			fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, p.Green)
			g := record(gtx, func(gtx C) D { return disappearingGlyph(gtx, 52, p.OnGreen) })
			g.at(gtx, (sz-g.size.X)/2, (sz-g.size.Y)/2)
			return D{Size: image.Pt(sz, sz)}
		},
		bullets: []dialogBullet{
			{ic: icSchedule, text: "New messages disappear for everyone after the selected duration."},
			{ic: icKeep, text: "Anyone can keep or unkeep messages in the chat. Group admins can limit this."},
			{ic: icInfo, text: "People may find other ways to save messages."},
		},
		buttons: []dialogButton{
			{label: "OK", primary: true, run: next},
			{label: "Learn more", run: func() { u.openLink(helpCentreURL) }},
		},
	}
	return true
}

// openTimerMenu opens the info panel's page of disappearing message timers.
func (u *UI) openTimerMenu(c *model.Chat) {
	if u.timerIntro(func() { u.openTimerMenu(c) }) {
		return
	}
	if c.IsGroup {
		if info := u.backend.Info(c.ID); info != nil && info.Locked && len(info.Members) > 0 && !u.isAdminIn(info) {
			u.inform("Only admins can change this", "Only group admins can change disappearing messages in this group.")
			return
		}
	}
	if !u.info.open || u.info.chatID != c.ID {
		u.openInfo(c.ID)
	}
	u.openInfoSub(infoTimer)
}

// isAdminIn reports whether you administer the group info describes.
func (u *UI) isAdminIn(info *model.ChatInfo) bool {
	for _, m := range info.Members {
		if m.Me {
			return m.Admin
		}
	}
	return false
}

// timerInfo is the chat's info for its timer: the open panel's, or the
// one the composer loaded.
func (u *UI) timerInfo(id string) *model.ChatInfo {
	if u.info.chatID == id && u.info.data != nil {
		return u.info.data
	}
	return u.chatMembers(id)
}

// Encryption.

// secCode is the security code being shown, or fetched.
type secCode struct {
	chatID, code, err string
}

// openEncryption explains a chat's encryption; a contact's also shows
// the security code to compare with theirs.
func (u *UI) openEncryption(c *model.Chat, name string) {
	if c.IsGroup {
		u.openPrivacyPromise()
		return
	}
	u.secCode = secCode{chatID: c.ID}
	u.backend.SecurityCode(c.ID)
	id := c.ID
	u.dialog = dialogState{kind: dialogConfirm, title: "Verify security code",
		bodyFn: func() string {
			s := u.secCode
			intro := "Messages and calls with " + name + " are end-to-end encrypted. To verify it, compare this code with the one on their phone.\n\n"
			switch {
			case s.chatID != id:
				return intro
			case s.err != "":
				return intro + s.err
			case s.code == "":
				return intro + "Getting the security code…"
			}
			return intro + groupDigits(s.code)
		},
		buttons: []dialogButton{
			{label: "Copy code", primary: true, run: func() {
				if u.secCode.chatID == id && u.secCode.code != "" {
					u.pendingCopy = u.secCode.code
					u.toast("Code copied")
				}
			}},
			{label: "Close"},
		},
	}
}

// groupDigits spaces a security code in groups of five, four to a line.
func groupDigits(code string) string {
	var b strings.Builder
	for i := 0; i < len(code); i += 5 {
		if i > 0 {
			if i%20 == 0 {
				b.WriteByte('\n')
			} else {
				b.WriteString("   ")
			}
		}
		b.WriteString(code[i:min(len(code), i+5)])
	}
	return b.String()
}

// Members and invites.

// canAddMembers reports whether you may add people to a group.
func (u *UI) canAddMembers(c *model.Chat) bool {
	if !c.IsGroup || u.announcementsOf(c) != nil {
		return false
	}
	info := u.timerInfo(c.ID)
	if info == nil || len(info.Members) == 0 {
		return false
	}
	return u.isAdminIn(info) || !info.AdminsAdd
}

// canShareHistory reports whether you may share a group's recent messages
// with the people you add: unless its Send message history is off, which
// leaves it to admins.
func (u *UI) canShareHistory(chatID string) bool {
	info := u.chatMembers(chatID) // fetched again on every InfoEvent
	return info == nil || !info.AdminsShare || u.isAdminIn(info)
}

// openAddMembers picks people to add to a group.
func (u *UI) openAddMembers(c *model.Chat) {
	u.dialog = dialogState{kind: dialogForward, contacts: true, addTo: c.ID}
	u.dialog.search.SingleLine = true
	u.dialog.list.Axis = layout.Vertical
	if info := u.timerInfo(c.ID); info != nil {
		for _, m := range info.Members {
			u.dialog.members = append(u.dialog.members, m.ID)
		}
	}
	u.requestFocus(&u.dialog.search)
}

// addMembers adds the picked people and says how it went.
func (u *UI) addMembers(chat string, ids []string, share bool) {
	slashHost{u: u}.Group(model.GroupRequest{ChatID: chat, Action: model.GroupAdd, Members: ids, ShareHistory: share}, func(e model.GroupEvent) {
		if e.Err != "" {
			u.toast(e.Err)
			return
		}
		added, failed := 0, []string{}
		for _, r := range e.Members {
			if r.Err == "" {
				added++
			} else {
				failed = append(failed, r.Name)
			}
		}
		var msg string
		switch {
		case len(failed) == 0 && added == 1:
			msg = "Added 1 member"
		case len(failed) == 0:
			msg = "Added " + itoa(added) + " members"
		default:
			// At most three names, so the toast's two lines hold it all.
			who := strings.Join(failed, ", ")
			if len(failed) > 3 {
				who = strings.Join(failed[:2], ", ") + " and " + itoa(len(failed)-2) + " others"
			}
			msg = "Couldn't add " + who + ". Invite them with the group link instead."
		}
		if e.Note != "" && added > 0 {
			// Why the recent messages weren't shared, first: the toast shows
			// two lines, and a long list of names would cut it off.
			msg = e.Note + " " + msg
			if !strings.HasSuffix(msg, ".") {
				msg += "."
			}
		}
		u.toast(msg)
	})
}

// groupLink is the invite link the link dialog shows.
type groupLink struct {
	chatID, link, err string
}

// fetchGroupLink asks for a group's invite link (a new one when reset),
// and runs then with it.
func (u *UI) fetchGroupLink(chat string, reset bool, then func(link string)) {
	u.link = groupLink{chatID: chat}
	slashHost{u: u}.Group(model.GroupRequest{ChatID: chat, Action: model.GroupLink, On: reset}, func(e model.GroupEvent) {
		if u.link.chatID != chat {
			return
		}
		u.link.link, u.link.err = e.Link, e.Err
		if e.Err == "" && then != nil {
			then(e.Link)
		}
	})
}

// openInviteLink opens the info panel's "Invite to group via link" page,
// as WhatsApp does, and asks for the link.
func (u *UI) openInviteLink(chat string) {
	u.fetchGroupLink(chat, false, nil)
	if !u.info.open || u.info.chatID != chat {
		u.openInfo(chat)
	}
	u.openInfoSub(infoLink)
}

// confirmResetLink asks before making a new invite link.
func (u *UI) confirmResetLink(chat string) {
	u.confirm("Reset this link?", "The current link will stop working and a new one will be made.",
		dialogButton{label: "Reset link", primary: true, danger: true, run: func() {
			u.fetchGroupLink(chat, true, nil)
		}})
}

// inviteByEmail opens a new email with the group's invite link.
func (u *UI) inviteByEmail(chat, name string) {
	u.toast("Getting the link…")
	u.fetchGroupLink(chat, false, func(link string) {
		if !openMail("Join my WhatsApp group", "Follow this link to join my WhatsApp group \""+name+"\": "+link) {
			u.toast("Couldn't open your email app.")
		}
	})
}

// openMail opens the default email app with a new message.
func openMail(subject, body string) bool {
	return openTarget("mailto:?subject=" + url.PathEscape(subject) + "&body=" + url.PathEscape(body))
}
