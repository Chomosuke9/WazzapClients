package ui

import (
	"slices"
	"time"

	"gioui.org/op"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Chat actions shared by the chat list's menu and the info panels (and any
// other place that offers them): each asks first where WhatsApp does.

// muteStatus describes a muted chat's mute, or "" if it isn't muted.
func muteStatus(c *model.Chat) string {
	switch {
	case !c.Muted:
		return ""
	case c.MuteUntil.IsZero():
		return "Muted always"
	}
	return "Muted until " + shortDate(c.MuteUntil) + " " + daytime.Format(c.MuteUntil)
}

// muteRow is a chat's mute in its menus: a submenu of WhatsApp's
// durations, or unmuting.
func (u *UI) muteRow(c *model.Chat) menuItem {
	b, id := u.backend, c.ID
	if c.Muted {
		return menuItem{key: "mute", ic: icBellLine, label: "Unmute notifications", sub: muteStatus(c), run: func() { b.SetMuted(id, false, 0) }}
	}
	mute := func(d time.Duration) func() { return func() { b.SetMuted(id, true, d) } }
	return menuItem{key: "mute", ic: icMuted, label: "Mute notifications", arrow: true, more: func() []menuItem {
		return []menuItem{
			{key: "8h", label: "8 hours", run: mute(8 * time.Hour)},
			{key: "week", label: "1 week", run: mute(7 * 24 * time.Hour)},
			{key: "always", label: "Always", run: mute(0)},
		}
	}}
}

// listsRow is a chat's lists in its menus, a submenu of checkboxes.
func (u *UI) listsRow(c *model.Chat) menuItem {
	label := "Add to list"
	for _, l := range u.ctx.all {
		if slices.Contains(l.Chats, c.ID) {
			label = "Change list"
		}
	}
	return menuItem{key: "lists", ic: icAddToList, label: label, arrow: true, more: func() []menuItem { return u.listItems(c) }}
}

// listLabel is how WhatsApp's info pages name the lists row: "Change
// list" once the chat is in one, as its menus say.
func (u *UI) listLabel(id string) string {
	for _, l := range u.lists {
		if slices.Contains(l.Chats, id) {
			return "Change list"
		}
	}
	return "Add to list"
}

// openMuteMenu opens the mute choices at the pointer.
func (u *UI) openMuteMenu(c *model.Chat) {
	u.ctx = ctxMenu{kind: ctxMute, chatID: c.ID, at: u.mouse}
}

// muteMenuItems are WhatsApp's mute durations, with the current choice
// ticked.
func (u *UI) muteMenuItems(c *model.Chat) []menuItem {
	b, id := u.backend, c.ID
	mute := func(d time.Duration) func() { return func() { b.SetMuted(id, true, d) } }
	always := c.Muted && c.MuteUntil.IsZero()
	items := []menuItem{
		{key: "all", label: "All messages", tick: !c.Muted, run: func() { b.SetMuted(id, false, 0) }},
	}
	if c.Muted && !always {
		items = append(items, menuItem{key: "until", label: muteStatus(c), tick: true})
	}
	return append(items,
		menuItem{key: "8h", label: "Mute for 8 hours", run: mute(8 * time.Hour)},
		menuItem{key: "week", label: "Mute for 1 week", run: mute(7 * 24 * time.Hour)},
		menuItem{key: "always", label: "Mute always", tick: always, run: mute(0)},
		menuItem{divider: true},
		menuItem{note: true, label: "Muted chats still notify you when you're mentioned or replied to."},
	)
}

// expireMutes unmutes the chats whose timed mute has ended, which the
// backend doesn't announce, and wakes the window when the next one ends.
func (u *UI) expireMutes(gtx C) {
	var next time.Time
	for _, c := range u.chats {
		switch {
		case !c.Muted || c.MuteUntil.IsZero():
		case !gtx.Now.Before(c.MuteUntil):
			c.Muted, c.MuteUntil = false, time.Time{}
		case next.IsZero() || c.MuteUntil.Before(next):
			next = c.MuteUntil
		}
	}
	if !next.IsZero() {
		gtx.Execute(op.InvalidateCmd{At: next})
	}
}

// openListsMenu opens the "Add to list" checkboxes at the pointer. It stays
// open while boxes are ticked.
func (u *UI) openListsMenu(c *model.Chat) {
	u.ctx = ctxMenu{kind: ctxLists, chatID: c.ID, at: u.mouse, all: u.backend.Lists()}
}

func (u *UI) confirmClearChat(id string) {
	title := "Clear this chat?"
	if c := u.chatByID(id); c != nil && c.Name != "" {
		title = "Clear \"" + c.Name + "\" chat?"
	}
	d := &u.dialog
	u.confirm(title, "This chat will be empty but will remain in your chat list.",
		dialogButton{label: "Clear chat", danger: true, run: func() { u.backend.ClearChat(id, d.toggleOn) }})
	d.stacked, d.toggle = true, "Keep starred messages"
}

// confirmExitGroup asks like WhatsApp: exit, or exit and delete the chat,
// with the "Report to WhatsApp" switch (reports only go from the phone, so
// switching it on says so after leaving).
func (u *UI) confirmExitGroup(id, name string) {
	d := &u.dialog
	report := func() {
		if d.toggleOn {
			u.reportUnsupported()
		}
	}
	u.confirm("Exit group: \""+name+"\"?", "Only admins are notified when you leave a group.",
		dialogButton{label: "Exit group", danger: true, run: func() { u.backend.LeaveGroup(id); report() }},
		dialogButton{label: "Exit and delete for me", danger: true, run: func() {
			u.backend.LeaveGroup(id)
			u.deleteChat(id)
			report()
		}})
	d.stacked, d.toggle = true, "Report to WhatsApp"
	d.toggleSub = "The last 5 messages in this chat will be sent to WhatsApp. No one in the group will know about this report."
}

// confirmExitCommunity offers to leave a community and all of its groups.
func (u *UI) confirmExitCommunity(id, name string) {
	u.confirm("Exit \""+name+"\"?", "You'll exit the community and all of its groups. Only admins are notified.",
		dialogButton{label: "Exit community", danger: true, run: func() { u.backend.LeaveGroup(id) }})
}

func (u *UI) confirmDeleteChat(id string) {
	u.confirm("Delete this chat?", "Messages will be removed from this device and your other linked devices.",
		dialogButton{label: "Delete chat", primary: true, danger: true, run: func() { u.deleteChat(id) }})
}

// confirmDeleteGroup offers to delete a group you're no longer a member of.
func (u *UI) confirmDeleteGroup(id, name string) {
	u.confirm("Delete \""+name+"\"?", "Messages will be removed from this device and your other linked devices.",
		dialogButton{label: "Delete group", primary: true, danger: true, run: func() { u.deleteChat(id) }})
}

func (u *UI) deleteChat(id string) {
	if u.selected != nil && u.selected.ID == id {
		u.closeChat()
	}
	u.dropDraft(id)
	u.backend.DeleteChat(id)
}

// reportUnsupported answers the Report actions: reports go to Meta, which
// only the phone app can reach.
func (u *UI) reportUnsupported() {
	u.toast("Reporting isn't supported in this app yet. Report from your phone.")
}

// confirmReport answers a message's Report with WhatsApp's question. The
// report itself only goes from the phone (hypermeow has no call for it),
// so the dialog says so and offers what this app can do: block the
// sender (a group member, or the contact).
func (u *UI) confirmReport(c *model.Chat, m *model.Message) {
	const title = "Report this message to WhatsApp?"
	body := "WhatsApp would get this message, and its sender won't be notified. " +
		"This app can't send reports yet: report it from your phone."
	who, name := c.ID, c.Name
	if c.IsGroup {
		who, name = m.SenderID, plainText(m.Sender)
	}
	if who == "" || c.Self {
		u.inform(title, body)
		return
	}
	name = shortName(name)
	u.confirm(title, body+" You can block "+name+" here.",
		dialogButton{label: "Block " + name, danger: true, run: func() { u.backend.SetBlocked(who, true) }})
}
