package ui

import (
	"bytes"
	"image"
	"image/color"
	"io"
	"runtime"
	"slices"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/osclip"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// trackMouse records where the pointer is, in content coordinates, so
// menus can open where the user clicked. It is registered on top of
// everything and lets events pass through.
func (u *UI) trackMouse(gtx C) {
	u.updateMouse(gtx)
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.mouseTag)
}

func (u *UI) updateMouse(gtx C) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &u.mouseTag, Kinds: pointer.Move | pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			if e.Kind != pointer.Cancel {
				u.mouse = e.Position.Round()
				u.touchLock()
			}
			if e.Kind == pointer.Press || e.Kind == pointer.Release {
				// Many buttons act on their click while they're laid out,
				// after parts of the window that show the change were
				// drawn. Without another frame those waited for the
				// pointer to move.
				gtx.Execute(op.InvalidateCmd{})
			}
			switch e.Kind {
			case pointer.Press:
				if e.Buttons.Contain(pointer.ButtonPrimary) {
					u.mousePress = u.mouse
				}
				u.mouseDown = u.mouseDown || e.Buttons.Contain(pointer.ButtonPrimary)
				if e.Buttons.Contain(pointer.ButtonPrimary) {
					u.blurOnClick(gtx)
				}
			case pointer.Release, pointer.Cancel:
				u.mouseDown = false
			}
			// A click anywhere but on selectable text (or in a menu, which
			// may copy the selection) clears the selection.
			if e.Kind == pointer.Press && e.Buttons.Contain(pointer.ButtonPrimary) &&
				e.Time != u.textSel.pressed && !u.ctx.isOpen() {
				u.textSel.clear()
			}
		}
	}
}

// rightClick reports a secondary-button press on an area of size sz at the
// current offset. Other handlers underneath still get the event.
func (u *UI) rightClick(gtx C, key string, sz image.Point) bool {
	right, _, _ := u.pressArea(gtx, key, image.Rectangle{Max: sz})
	return right
}

// pressArea is rightClick on area that also reports where the right click
// was, and a double left-click.
func (u *UI) pressArea(gtx C, key string, area image.Rectangle) (right bool, rightAt image.Point, double bool) {
	tag := u.btn("rc:" + key) // only its address is used, as an event tag
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		switch {
		case !ok:
		case e.Buttons.Contain(pointer.ButtonSecondary):
			right, rightAt = true, e.Position.Round()
		case e.Buttons.Contain(pointer.ButtonPrimary):
			if u.lastPress.key == key && e.Time-u.lastPress.at < 400*time.Millisecond {
				double = true
				u.lastPress.key = ""
			} else {
				u.lastPress.key, u.lastPress.at = key, e.Time
			}
		}
	}
	defer clip.Rect(area).Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	return right, rightAt, double
}

// menuItem is one row of a popup menu, or a divider.
type menuItem struct {
	key     string
	ic      *icon.Icon
	glyph   func(gtx C, col color.NRGBA) D // drawn instead of ic
	label   string
	sub     string // second line, e.g. "Muted always"
	arrow   bool   // opens the submenu that more lists
	more    func() []menuItem
	check   int         // 1 checked box, -1 empty box, 0 none
	tick    bool        // a check mark on the right: the chosen option
	count   string      // a number on the right, like the chip menu's unread
	note    bool        // explanatory text under the options, wrapped
	col     color.NRGBA // the icon's color, if not the text's
	divider bool
	stay    bool // a click leaves the menu open, for the next one
	run     func()
}

type ctxKind int

const (
	ctxNone ctxKind = iota
	ctxChat
	ctxMessage
	ctxViewer        // the media viewer's ⋮ menu
	ctxAttach        // the composer's attach menu
	ctxQuality       // the attach tray's photo quality menu
	ctxMute          // a chat's mute durations
	ctxLists         // a chat's "Add to list" checkboxes, on their own
	ctxStatusAdd     // the Status page's ⊕: post photos and videos, or text
	ctxStatusMenu    // the Status page's ⋮
	ctxStatusRow     // a contact's status updates: Hide or Unhide (chatID is theirs)
	ctxStatusList    // an audience of your own's ⋮ (statusprivacy.go)
	ctxGroupPhoto    // the new group's picture
	ctxCommunity     // the announcements' groups (chatID is the community's)
	ctxConv          // the open chat's ⋮ menu
	ctxReply         // a reply to an announcement (replies.go)
	ctxGallerySort   // the Media panel's sort order
	ctxScheduled     // a scheduled message's (scheduled.go)
	ctxZoom          // the Font size choices (scale.go)
	ctxAcctMode      // an account's background modes (chatID is its Dir)
	ctxInfoPhoto     // a group's picture in its info panel (groupedit.go)
	ctxReact         // a message's reaction bar alone, from its React button (sidebuttons.go)
	ctxPick          // what to do with the chats picked (selectchats.go)
	ctxPickMute      // mute durations for them
	ctxChips         // the filter chips that didn't fit (chips.go)
	ctxStarred       // Starred messages' ⋮ (starredpanel.go)
	ctxPinned        // the pinned banner's ⌄ (pins.go)
	ctxCommon        // a group in common's ⌄ in contact info (contactinfo.go)
	ctxStatusView    // the status viewer's ⋮ on someone's update (status.go)
	ctxStatusMine    // its ⋮ on one of your own
	ctxCommunityHome // a community's home page ⋮ (communities.go)
	ctxGalleryItem   // a Docs or Links row's ⌄ in the Media panel (gallerytable.go)
	ctxMyPhoto       // your picture on the Profile page (settingsdetail.go)
	ctxChannel       // a channel's row in the Channels page (channelinfo.go)
	ctxChannelAdd    // the Channels page's ⊕
	ctxSend          // the composer's send button, right-clicked or held (scheduled.go)
	ctxFlow          // the blocks to pick from in the flow editor, over it (flowcanvas.go)
	ctxCallCamera    // a call's camera button's arrow: the cameras to choose from (call.go)
)

// ctxMenu is the open context menu: a chat's (right-click in the chat
// list) or a message's (right-click or the bubble's chevron).
type ctxMenu struct {
	kind   ctxKind
	chatID string
	msg    *model.Message
	fav    bool        // msg is a favourite sticker
	job    string      // the scheduled message's ID, for ctxScheduled, or the reply's, for ctxReply
	at     image.Point // where it was opened, in content coordinates
	scrim  widget.Clickable
	all    []*model.ChatList
	sub    submenu // the open submenu (submenu.go)

	// A closed menu fades out showing the items it had.
	closing bool
	anim    tween
	items   []menuItem
	chevron bool // opened from a message's chevron, which at is on
	// barMoved is set once the reaction bar's "+" opened the picker,
	// which draws the bar from then on: the closing menu leaves it out.
	barMoved bool
}

// isOpen reports whether the menu is open and not fading out.
func (m *ctxMenu) isOpen() bool { return m.kind != ctxNone && !m.closing }

func (u *UI) openChatMenu(c *model.Chat) {
	u.ctx = ctxMenu{kind: ctxChat, chatID: c.ID, at: u.mouse, all: u.backend.Lists()}
}

func (u *UI) openMessageMenu(m *model.Message) {
	u.ctx = ctxMenu{kind: ctxMessage, chatID: m.ChatID, msg: m, at: u.mouse}
	if m.Media == model.MediaSticker && m.Kind != model.KindDeleted {
		u.ctx.fav = u.backend.FavoriteSticker(m)
	}
}

// openChevronMenu opens a message's menu from its chevron: under it, like
// WhatsApp's, rather than at the pointer.
func (u *UI) openChevronMenu(m *model.Message) {
	u.ctx = ctxMenu{kind: ctxMessage, chatID: m.ChatID, msg: m, at: u.mouse, chevron: true}
	if m.Media == model.MediaSticker && m.Kind != model.KindDeleted {
		u.ctx.fav = u.backend.FavoriteSticker(m)
	}
}

func (u *UI) closeMenu() { u.ctx.closing = true }

// chatMenuItems mirrors WhatsApp's chat context menu.
func (u *UI) chatMenuItems(c *model.Chat) []menuItem {
	b := u.backend
	id := c.ID
	var items []menuItem
	add := func(it menuItem) { items = append(items, it) }
	// A community's row (its announcements) has neither Mute nor Lock chat
	// in WhatsApp, and exits the whole community.
	community := u.announcementsOf(c)
	switch {
	case c.Locked:
		add(menuItem{key: "lock", ic: icLockOpen, label: "Unlock chat", run: func() { u.lockChat(c, false) }})
	case c.Archived:
		add(menuItem{key: "archive", ic: icArchive, label: "Unarchive chat", run: func() { b.SetArchived(id, false) }})
	default:
		add(menuItem{key: "archive", ic: icArchive, label: "Archive chat", run: func() { b.SetArchived(id, true) }})
	}
	if (!c.Self || c.Muted) && community == nil {
		add(u.muteRow(c))
	}
	if !c.Archived && !c.Locked {
		if c.Pinned {
			add(menuItem{key: "pin", ic: icPin, label: "Unpin chat", run: func() { b.SetPinned(id, false) }})
		} else {
			add(menuItem{key: "pin", ic: icPin, label: "Pin chat", run: func() { b.SetPinned(id, true) }})
		}
	}
	if c.Unread != 0 {
		add(menuItem{key: "read", ic: icMarkUnread, label: "Mark as read", run: func() {
			b.Open(id)
			c.Unread = 0
		}})
	} else {
		add(menuItem{key: "read", ic: icMarkUnread, label: "Mark as unread", run: func() {
			b.SetUnread(id, true)
			if u.selected != nil && u.selected.ID == id {
				u.closeChat()
			}
		}})
	}
	if c.Favorite {
		add(menuItem{key: "fav", ic: icHeart, label: "Remove from favourites", run: func() { b.SetFavorite(id, false) }})
	} else {
		add(menuItem{key: "fav", ic: icHeart, label: "Add to favourites", run: func() { b.SetFavorite(id, true) }})
	}
	if !c.Locked {
		add(u.listsRow(c))
	}
	if !c.Locked && !isChannelID(id) && community == nil {
		add(menuItem{key: "lock", ic: icLockOutline, label: "Lock chat", run: func() { u.lockChat(c, true) }})
	}
	add(menuItem{divider: true})
	if !c.IsGroup && !c.Self && !isChannelID(id) && !isAgentID(id) {
		name := c.Name
		add(menuItem{key: "block", ic: icBlock, label: "Block", run: func() { u.confirmBlock(id, name) }})
	}
	add(menuItem{key: "clear", ic: icClear, label: "Clear chat", run: func() { u.confirmClearChat(id) }})
	if c.IsGroup && c.Left {
		name := c.Name
		add(menuItem{key: "delete", ic: icDelete, label: "Delete group", run: func() { u.confirmDeleteGroup(id, name) }})
	} else if community != nil {
		cm := community
		add(menuItem{key: "exit", ic: icLogout, label: "Exit community", run: func() { u.confirmExitCommunity(cm.ID, cm.Name) }})
	} else if c.IsGroup {
		name := c.Name
		add(menuItem{key: "exit", ic: icLogout, label: "Exit group", run: func() { u.confirmExitGroup(id, name) }})
	} else {
		add(menuItem{key: "delete", ic: icDelete, label: "Delete chat", run: func() { u.confirmDeleteChat(id) }})
	}
	return items
}

// messageMenuItems mirrors WhatsApp's message menu. "Ask Meta AI" is left
// out (it needs Meta's services), and Report only asks (confirmReport).
func (u *UI) messageMenuItems(c *model.Chat, m *model.Message) []menuItem {
	b := u.backend
	var items []menuItem
	add := func(it menuItem) { items = append(items, it) }
	if m.Kind == model.KindWaiting || m.Call != nil {
		// Nothing came to act on yet, or a call (which the phone only
		// deletes). A waiting one can be asked for again: your phone sent
		// nothing while the chat's Restricted chat was on.
		if m.Kind == model.KindWaiting {
			add(menuItem{key: "requestagain", ic: icRefresh, label: "Request again", run: func() { b.RequestAgain(m) }})
		}
		add(menuItem{key: "delete", ic: icDelete, label: "Delete", run: func() { u.confirmDelete([]*model.Message{m}) }})
		return items
	}
	if ms := u.albumOf(c, m); len(ms) > 1 {
		return u.albumMenuItems(c, ms)
	}
	deleted := m.Kind == model.KindDeleted
	// A message kept after its sender deleted it is gone for everyone else,
	// but can still be replied to: the reply quotes what it said.
	revoked := !m.Revoked.IsZero()
	if m.FromMe && !deleted && !isChannelID(c.ID) && m.Receipt != model.Pending && m.Receipt != model.Failed {
		add(menuItem{key: "info", ic: icInfo, label: "Message info", run: func() { u.openMsgInfo(m) }})
	}
	if !deleted && !isChannelID(c.ID) && u.sendBlocked(c) == "" {
		add(menuItem{key: "reply", ic: icReply, label: "Reply", run: func() { u.startReply(m) }})
	}
	if u.announcementsOf(c) != nil && u.takesReplies(m) {
		label := "Reply to announcement"
		if m.Replies > 0 {
			label = "View " + repliesLabel(m.Replies)
		}
		add(menuItem{key: "replies", ic: icChats, label: label, run: func() { u.openReplies(m) }})
	}
	if c.IsGroup && !m.FromMe && m.SenderID != "" && !deleted {
		add(menuItem{key: "private", ic: icReplyPrivate, label: "Reply privately", run: func() { u.replyPrivately(m) }})
		add(menuItem{key: "dm", ic: icChats, label: "Message " + shortName(plainText(m.Sender)), run: func() { u.openDirect(m.SenderID, m.Sender) }})
	}
	if txt := plainText(m.Text); txt != "" && !deleted && m.Kind != model.KindViewOnce {
		if sel := u.textSel.selected(m.ID); sel != "" {
			txt = sel
		}
		add(menuItem{key: "copy", ic: icCopy, label: "Copy", run: func() { u.copyText(stripIsolates(txt)) }})
	} else if u.canCopyPhoto(m) {
		add(menuItem{key: "copy", ic: icCopy, label: "Copy", run: func() { u.copyPhoto(m) }})
	}
	items = append(items, u.transcriptItems(m)...)
	items = append(items, u.translationItems(m)...)
	if canReact(c.ID, m) && !revoked {
		add(menuItem{key: "react", ic: icReact, label: "React", run: func() { u.openPicker(pickReaction, m) }})
	}
	if u.editHistory && !m.Edited.IsZero() && !deleted {
		add(menuItem{key: "edits", ic: icEditNote, label: "Edit history", run: func() { u.openEditHistory(m) }})
	}
	if canSave(m) {
		// It saves the file in the Downloads folder, getting it first when
		// it isn't on this computer yet.
		add(menuItem{key: "save", ic: icDownload, label: "Download", run: func() { b.SaveMedia(m) }})
	}
	if !deleted {
		if m.Kind != model.KindUnsupported && m.Kind != model.KindViewOnce {
			add(menuItem{key: "forward", ic: icForward, label: "Forward", run: func() { u.startSelect(m) }})
		}
		if !isChannelID(c.ID) && !revoked {
			if m.Pinned {
				add(menuItem{key: "pin", ic: icPin, label: "Unpin", run: func() { b.PinMessage(m, 0) }})
			} else {
				add(menuItem{key: "pin", ic: icPin, label: "Pin", run: func() { u.openPinMenu(m) }})
			}
		}
		if m.Starred {
			add(menuItem{key: "star", ic: icStar, label: "Unstar", run: func() { b.Star(m, false) }})
		} else {
			add(menuItem{key: "star", ic: icStar, label: "Star", run: func() { b.Star(m, true) }})
		}
		// Edit comes after Star, as in WhatsApp's menu.
		if m.CanEdit(u.now()) && (!isChannelID(c.ID) || u.ownsChannel(c.ID)) && u.sendBlocked(c) == "" {
			add(menuItem{key: "edit", ic: icEdit, label: "Edit", run: func() { u.startEdit(m) }})
		}
		// A channel post's own link, as WhatsApp Web's Copy link copies it.
		if ch := u.channelByID(c.ID); ch != nil && ch.Invite != "" {
			link := model.ChannelLink(ch.Invite)
			add(menuItem{key: "postlink", ic: icLink, label: "Copy link", run: func() {
				if sid := b.PostServerID(m.ChatID, m.ID); sid > 0 {
					link += "/" + itoa(sid) // the post's own link
				}
				u.pendingCopy = link
				u.toast("Link copied")
			}})
		}
		// Keep in chat, in a chat with disappearing messages.
		if !revoked && !isChannelID(c.ID) && u.sendBlocked(c) == "" {
			if m.Kept {
				add(menuItem{key: "keep", ic: icKeep, label: "Unkeep", run: func() { b.KeepInChat(m, false) }})
			} else if m.Disappears || c.Disappearing > 0 {
				add(menuItem{key: "keep", ic: icKeep, label: "Keep in chat", run: func() { b.KeepInChat(m, true) }})
			}
		}
		if m.Media == model.MediaSticker && !isChannelID(c.ID) {
			if u.ctx.fav {
				add(menuItem{key: "favsticker", ic: icHeart, label: "Remove from favourites", run: func() { b.SetFavoriteSticker(m, false) }})
			} else {
				add(menuItem{key: "favsticker", ic: icHeart, label: "Add to favourites", run: func() { b.SetFavoriteSticker(m, true) }})
			}
		}
	}
	if len(items) > 0 {
		add(menuItem{divider: true})
	}
	if !m.FromMe && !deleted && !isChannelID(c.ID) {
		add(menuItem{key: "report", ic: icThumbDown, label: "Report", run: func() { u.confirmReport(c, m) }})
	}
	add(menuItem{key: "delete", ic: icDelete, label: "Delete", run: func() { u.confirmDelete([]*model.Message{m}) }})
	return items
}

// canReact reports whether m, in chat chatID, takes reactions.
func canReact(chatID string, m *model.Message) bool {
	return m.Kind != model.KindDeleted && m.Kind != model.KindWaiting && m.Call == nil
}

func canSave(m *model.Message) bool {
	if m.Kind == model.KindViewOnce {
		return false
	}
	switch m.Media {
	case model.MediaImage, model.MediaVideo, model.MediaGIF, model.MediaDocument, model.MediaAudio,
		model.MediaVoice, model.MediaSticker:
		return m.Kind != model.KindDeleted
	}
	return false
}

// stripIsolates removes the invisible marks around resolved @mentions.
func stripIsolates(s string) string {
	return mentionMarks.Replace(s)
}

func (u *UI) copyText(s string) {
	u.pendingCopy = s
	u.toast("Message copied")
}

// canCopyPhoto reports whether Copy can put m's photo on the clipboard:
// once it's on this computer, and not on macOS (osclip).
func (u *UI) canCopyPhoto(m *model.Message) bool {
	return runtime.GOOS != "darwin" && m.Media == model.MediaImage && m.Kind != model.KindDeleted &&
		m.Kind != model.KindViewOnce && u.fileReady(m)
}

// copyPhoto puts m's photo on the clipboard; renderDone says how it went.
func (u *UI) copyPhoto(m *model.Message) {
	if u.attach.renders == nil {
		u.attach.renders = make(chan *renderJob, 16)
	}
	out, notify, b := u.attach.renders, u.images.invalidate, u.backend
	var owner uintptr
	if u.host != nil {
		owner = u.host.hwnd
	}
	go func() {
		j := &renderJob{sink: sinkCopy, done: true}
		defer func() {
			out <- j
			if notify != nil {
				notify()
			}
		}()
		data := b.MediaData(m.ChatID, m.ID)
		release := acquireDecode(data)
		defer release()
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			j.err = err
			return
		}
		j.err = osclip.SetImage(owner, img)
	}()
}

// layoutCtxMenu draws the open context menu over everything.
func (u *UI) layoutCtxMenu(gtx C) {
	m := &u.ctx
	if m.kind == ctxNone {
		return
	}
	if m.kind == ctxReact {
		u.layoutReactMenu(gtx)
		return
	}
	if m.isOpen() {
		if noFocus(&m.scrim).Clicked(gtx) {
			u.closeMenu()
		}
	}
	if m.isOpen() {
		var items []menuItem
		switch m.kind {
		case ctxChat:
			if c := u.chatByID(m.chatID); c != nil {
				items = u.chatMenuItems(c)
			}
		case ctxMessage:
			if u.selected != nil && u.selected.ID == m.chatID {
				items = u.messageMenuItems(u.selected, m.msg)
			}
		case ctxViewer:
			items = u.viewerMenuItems()
		case ctxAttach:
			if u.selected != nil && u.selected.ID == m.chatID {
				items = u.attachMenuItems(u.selected)
			}
		case ctxQuality:
			if len(u.attach.files) > 0 && u.attach.chatID == m.chatID {
				items = u.qualityMenuItems()
			}
		case ctxGroupPhoto:
			if u.newChat.step == ncGroup {
				items = u.groupPhotoItems()
			}
		case ctxMute:
			if c := u.chatByID(m.chatID); c != nil {
				items = u.muteMenuItems(c)
			}
		case ctxLists:
			if c := u.chatByID(m.chatID); c != nil {
				items = u.listItems(c)
			}
		case ctxChannel:
			if ch := u.channelByID(m.chatID); ch != nil {
				items = u.channelMenuItems(ch, false)
			}
		case ctxChannelAdd:
			items = u.channelAddItems()
		case ctxConv:
			if c := u.selected; c != nil && c.ID == m.chatID {
				items = u.convMenuItems(c)
			}
		case ctxGallerySort:
			if u.gallery.open {
				items = u.gallerySortItems()
			}
		case ctxReply:
			items = u.replyItems()
		case ctxCommunity:
			for _, cm := range u.communities {
				if cm.ID == m.chatID {
					items = u.communityMenuItems(cm)
				}
			}
		case ctxScheduled:
			if u.selected != nil && u.selected.ID == m.chatID {
				items = u.scheduledMenuItems(m.chatID, m.job)
			}
		case ctxSend:
			if u.selected != nil && u.selected.ID == m.chatID {
				items = u.sendMenuItems()
			}
		case ctxStatusAdd:
			items = u.statusAddItems()
		case ctxCallCamera:
			items = u.callCameraItems()
		case ctxStatusMenu:
			items = u.statusMenuItems()
		case ctxStatusRow:
			items = u.statusRowItems(m.chatID)
		case ctxStatusView:
			items = u.statusViewerItems(m.chatID)
		case ctxStatusMine:
			items = u.myStatusItems()
		case ctxCommunityHome:
			items = u.communityHomeItems(m.chatID)
		case ctxGalleryItem:
			items = u.galleryItemMenu(m.chatID)
		case ctxStatusList:
			items = u.statusListItems()
		case ctxZoom:
			items = u.zoomMenuItems()
		case ctxAcctMode:
			if u.acctMenu.open {
				items = u.acctModeItems(m.chatID)
			}
		case ctxInfoPhoto:
			if u.info.open {
				items = u.infoPhotoItems(m.chatID)
			}
		case ctxPick:
			items = u.pickItems()
		case ctxPickMute:
			if u.sidebar.pick.on {
				items = u.pickMuteItems()
			}
		case ctxChips:
			items = u.chipMenuItems()
		case ctxFlow:
			items = u.flowMenuItems()
		case ctxStarred:
			if u.newChat.step == ncStarred {
				items = u.starredMenuItems()
			}
		case ctxMyPhoto:
			if u.page == pageSettings {
				items = u.myPhotoItems()
			}
		case ctxCommon:
			if u.chatByID(u.ctx.chatID) != nil {
				items = u.commonGroupMenuItems(u.ctx.chatID)
			}
		case ctxPinned:
			if pm := u.conv.pins.shown(); pm != nil && u.selected != nil && pm.ChatID == u.selected.ID {
				items = u.pinnedMenuItems(pm)
			}
		}
		if items == nil {
			u.ctx = ctxMenu{} // its chat went away
			return
		}
		m.items = items
		// Run the action of an item clicked last frame.
		for _, it := range items {
			if it.key == "" || !u.btn("menu:"+it.key).Clicked(gtx) {
				continue
			}
			if it.more != nil {
				u.openSubmenu(gtx, it)
				break
			}
			if !it.stay {
				u.closeMenu()
			}
			if it.run != nil {
				it.run()
			}
			break
		}
		u.updateSubmenu(gtx)
		if m.items == nil {
			return // the action opened another menu
		}
	}
	v := m.anim.step(gtx, m.isOpen(), popDur(m.isOpen()))
	if v == 0 && m.closing {
		u.ctx = ctxMenu{}
		return
	}
	items := m.items

	sz := gtx.Constraints.Max
	if m.closing {
		var done func()
		gtx, done = fadeOut(gtx)
		defer done()
	} else {
		sgtx := gtx
		sgtx.Constraints = layout.Exact(sz)
		focusTrap(gtx)
		noFocus(&m.scrim).Layout(sgtx, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	}

	menu := record(gtx, func(gtx C) D { return u.menuPanel(gtx, "menu:", items) })
	u.hoverSubmenu(gtx)
	reactH := 0
	if m.kind == ctxMessage && canReact(m.chatID, m.msg) {
		reactH = gtx.Dp(43 + 7)
	}
	// Open below and to the right of the click, flipping to stay on screen.
	pos := m.at
	if m.chevron && m.msg != nil {
		// Under the chevron (26dp, about centered on the click): leftwards
		// from it for your own messages, rightwards for others'.
		pos = image.Pt(m.at.X-gtx.Dp(13), m.at.Y+gtx.Dp(15))
		if m.msg.FromMe {
			pos.X = m.at.X + gtx.Dp(13) - menu.size.X
		}
		pos.X = max(gtx.Dp(8), min(pos.X, sz.X-gtx.Dp(8)-menu.size.X))
	}
	if pos.X+menu.size.X > sz.X-gtx.Dp(8) {
		pos.X = max(gtx.Dp(8), pos.X-menu.size.X)
	}
	if pos.Y+menu.size.Y > sz.Y-gtx.Dp(8) {
		pos.Y = max(reactH+gtx.Dp(8), sz.Y-gtx.Dp(8)-menu.size.Y)
	}
	pos.Y = max(pos.Y, reactH+gtx.Dp(8))
	switch m.kind {
	case ctxAttach:
		// It opens upwards from the attach button, its right edge about
		// 100dp past the button as on WhatsApp Web, over the chat list.
		x := min(m.at.X+gtx.Dp(98), sz.X-gtx.Dp(8)) - menu.size.X
		pos = image.Pt(max(gtx.Dp(8), x), max(gtx.Dp(8), m.at.Y-gtx.Dp(30)-menu.size.Y))
	case ctxSend:
		// It opens upwards from the send button, ending at its right.
		x := min(m.at.X+gtx.Dp(24), sz.X-gtx.Dp(8)) - menu.size.X
		pos = image.Pt(max(gtx.Dp(8), x), max(gtx.Dp(8), m.at.Y-gtx.Dp(30)-menu.size.Y))
	case ctxQuality:
		// It hangs under the send view's HD button.
		x := min(m.at.X-menu.size.X/2, sz.X-gtx.Dp(8)-menu.size.X)
		pos = image.Pt(max(gtx.Dp(8), x), m.at.Y+gtx.Dp(26))
	}
	// It grows out of the corner nearest to where it was opened.
	origin := image.Pt(min(max(m.at.X, pos.X), pos.X+menu.size.X), min(max(m.at.Y, pos.Y), pos.Y+menu.size.Y))
	defer pushPopup(gtx, v, origin).Pop()
	menu.at(gtx, pos.X, pos.Y)
	if reactH > 0 && !m.barMoved {
		u.layoutReactionBar(gtx, u.reactTarget(m.msg), image.Pt(pos.X+menu.size.X/2, pos.Y-gtx.Dp(7)))
	}
	u.layoutSubmenu(gtx, image.Rectangle{Min: pos, Max: pos.Add(menu.size)})
}

// listItems is the "Add to list" submenu. Clicks toggle membership.
func (u *UI) listItems(c *model.Chat) []menuItem {
	var items []menuItem
	for _, l := range u.ctx.all {
		l := l
		in := false
		for _, id := range l.Chats {
			in = in || id == c.ID
		}
		// WhatsApp ticks the lists it's in, at the left, with no boxes.
		mi := menuItem{key: l.ID, label: l.Name, glyph: func(gtx C, col color.NRGBA) D { return D{} }, stay: true}
		if in {
			mi.glyph, mi.ic = nil, icTick
		}
		mi.run = func() {
			u.backend.SetInList(c.ID, l.ID, !in)
			if in {
				l.Chats = removeString(l.Chats, c.ID)
			} else {
				l.Chats = append(l.Chats, c.ID)
			}
		}
		items = append(items, mi)
	}
	id := c.ID
	if len(items) > 0 {
		items = append(items, menuItem{divider: true})
	}
	items = append(items, menuItem{key: "newlist", ic: icAdd, label: "New list", run: func() { u.openNewList([]string{id}) }})
	return items
}

func removeString(s []string, v string) []string {
	var out []string
	for _, x := range s {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// menuPanel draws a popup menu's rows on its bordered, rounded panel. Row
// clicks are read by the caller through u.btn(prefix+key).
func (u *UI) menuPanel(gtx C, prefix string, items []menuItem) D {
	p := u.pal
	gtx.Constraints.Min = image.Point{}
	// Width fits the longest row.
	w := gtx.Dp(150)
	for _, it := range items {
		if it.divider {
			continue
		}
		if it.note {
			w = max(w, gtx.Dp(300)) // it wraps to the menu's width
			continue
		}
		l := record(gtx, u.label(15, it.label, p.Text, labelOpts{maxLines: 1}).Layout)
		extra := 49 + 24
		if it.arrow {
			extra += 28
		}
		if it.ic == nil && it.glyph == nil && it.check == 0 {
			extra = 24 + 24
		}
		if it.tick {
			extra += 36
		}
		if it.count != "" {
			extra += 28
		}
		w = max(w, l.size.X+gtx.Dp(unit.Dp(extra)))
	}
	w = min(w, gtx.Dp(320))
	rec := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	dims := layout.Inset{Top: 9, Bottom: 9}.Layout(mgtx, func(gtx C) D {
		var children []layout.FlexChild
		y := 0
		for _, it := range items {
			it := it
			children = append(children, layout.Rigid(func(gtx C) D {
				if u.submenuOf(prefix, it) {
					u.ctx.sub.y = y
				}
				d := u.menuRow(gtx, prefix, it)
				y += d.Size.Y
				return d
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := rec.Stop()
	r := gtx.Dp(12)
	rect := image.Rectangle{Max: dims.Size}
	fillRRect(gtx, rect.Add(image.Pt(0, gtx.Dp(3))).Inset(-gtx.Dp(2)), r+gtx.Dp(2), p.Shadow)
	borderRRect(gtx, rect, r, p.Popup, p.PopupBorder)
	defer clip.UniformRRect(rect, r).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return dims
}

func (u *UI) menuRow(gtx C, prefix string, it menuItem) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	if it.divider {
		h := gtx.Dp(9)
		y := h / 2
		fillRect(gtx, image.Rect(gtx.Dp(14), y, gtx.Constraints.Max.X-gtx.Dp(14), y+max(1, gtx.Dp(1))), p.PopupDivider)
		return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
	}
	if it.note {
		return layout.Inset{Left: 24, Right: 20, Top: 8, Bottom: 8}.Layout(gtx,
			u.label(13, it.label, p.PopupSub, labelOpts{}).Layout)
	}
	content := func(gtx C) D {
		h := gtx.Dp(36) // WhatsApp's rows
		if it.sub != "" {
			h = gtx.Dp(54)
		}
		return vcenter(gtx, h, func(gtx C) D {
			left := unit.Dp(49)
			if it.ic == nil && it.glyph == nil && it.check == 0 {
				left = 24
			}
			return layout.Inset{Left: left, Right: 20}.Layout(gtx, func(gtx C) D {
				col := p.Text
				if it.key == "" {
					col = p.TextSecondary
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(u.label(15, it.label, col, labelOpts{maxLines: 1}).Layout),
							layout.Rigid(func(gtx C) D {
								if it.sub == "" {
									return D{}
								}
								return layout.Inset{Top: 2}.Layout(gtx, u.label(13, it.sub, p.PopupSub, labelOpts{maxLines: 1}).Layout)
							}),
						)
					}),
					layout.Rigid(func(gtx C) D {
						switch {
						case it.count != "":
							return layout.Inset{Left: 12}.Layout(gtx, u.label(13, it.count, p.PopupSub, labelOpts{maxLines: 1}).Layout)
						case it.arrow:
							return drawIcon(gtx, icSubmenu, 20, p.Text)
						case it.tick:
							return layout.Inset{Left: 12}.Layout(gtx, iconW(icTick, 22, p.Green))
						}
						return D{}
					}),
				)
			})
		})
	}
	draw := func(gtx C, hover float32) D {
		m := op.Record(gtx.Ops)
		dims := content(gtx)
		call := m.Stop()
		if hover > 0 {
			fillRect(gtx, image.Rectangle{Max: dims.Size}, faded(p.PopupHover, hover))
		}
		ic := it.ic
		switch it.check {
		case 1:
			ic = icCheckBox
		case -1:
			ic = icCheckBoxEmpty
		}
		if it.glyph != nil {
			g := record(gtx, func(gtx C) D { return it.glyph(gtx, p.Text) })
			g.at(gtx, gtx.Dp(26)-g.size.X/2, (dims.Size.Y-g.size.Y)/2)
		}
		if ic != nil {
			sz := gtx.Dp(22)
			col := p.Text
			switch {
			case it.check == 1:
				col = p.Green
			case it.col.A > 0:
				col = it.col
			}
			t := op.Offset(image.Pt(gtx.Dp(26)-sz/2, (dims.Size.Y-sz)/2)).Push(gtx.Ops)
			drawIcon(gtx, ic, 22, col)
			t.Pop()
		}
		call.Add(gtx.Ops)
		return dims
	}
	if it.key == "" {
		return draw(gtx, 0)
	}
	c := u.btn(prefix + it.key)
	return clickable(gtx, c, func(gtx C) D {
		h := u.hover(gtx, c)
		if u.submenuOf(prefix, it) {
			h = 1
		}
		return draw(gtx, h)
	})
}

// quickReactions are the reaction bar's emoji, as in WhatsApp.
var quickReactions = []string{"👍", "❤️", "😂", "😮", "😢", "🙏"}

// prefRecentReactions keeps the reactions you gave last, newest first.
const prefRecentReactions = "recent_reactions"

// barReactions are the reaction bar's emoji for a message: its group's own
// (Chat.Reactions, set with WhatsApp Plus), or else the ones you reacted
// with lately and then WhatsApp's, six in all, as WhatsApp's bar follows
// what you use.
func (u *UI) barReactions(m *model.Message) []string {
	if c := u.chatByID(m.ChatID); c != nil && len(c.Reactions) > 0 {
		return c.Reactions
	}
	n := len(quickReactions)
	out := make([]string, 0, n)
	for _, e := range strings.Fields(u.backend.Pref(prefRecentReactions)) {
		if len(out) < n-1 && !slices.Contains(out, e) { // one of WhatsApp's stays
			out = append(out, e)
		}
	}
	for _, e := range quickReactions {
		if len(out) < n && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// reacted remembers a reaction you gave from the picker, for the bar.
func (u *UI) reacted(e string) {
	if e == "" {
		return
	}
	rec := []string{e}
	for _, r := range strings.Fields(u.backend.Pref(prefRecentReactions)) {
		if r != e && len(rec) < 12 {
			rec = append(rec, r)
		}
	}
	u.backend.SetPref(prefRecentReactions, strings.Join(rec, " "))
}

// layoutReactionBar draws the emoji pill above a message menu, centered on
// top (its bottom-center point).
func (u *UI) layoutReactionBar(gtx C, m *model.Message, top image.Point) {
	u.reactionBar(gtx, m, top, false)
}

// reactionBar draws the emoji pill, in a menu or, once its "+" opened the
// reaction picker, over that picker (inPicker): there its buttons react
// and close the picker, and "+" closes it.
func (u *UI) reactionBar(gtx C, m *model.Message, top image.Point, inPicker bool) {
	defer u.emojiIn(emojiReactions)()
	p := u.pal
	reactions := u.barReactions(m)
	pre := "react:"
	if inPicker {
		pre = "preact:" // the closing menu's bar may still be laid out
	}
	// The bar keeps drawing after a click: the menu fades out with it.
	for i, e := range reactions {
		if u.btn(pre + itoa(i+1)).Clicked(gtx) {
			if m.MyReaction == e {
				e = ""
			}
			u.backend.React(m, e)
			u.closeMenu()
			if inPicker {
				u.closePicker()
			}
		}
	}
	if u.btn(pre + "more").Clicked(gtx) {
		if inPicker {
			u.closePicker()
		} else {
			// WhatsApp Web keeps the bar and opens the picker under it.
			u.closeMenu()
			u.ctx.barMoved = true
			u.openPicker(pickReaction, m)
			u.picker.fromBar, u.picker.barTop = true, top
		}
	}
	bar := record(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		return layout.Inset{Left: 8, Right: 8, Top: 4, Bottom: 4}.Layout(gtx, func(gtx C) D {
			var children []layout.FlexChild
			cell := func(key string, w layout.Widget, active bool) layout.FlexChild {
				return layout.Rigid(func(gtx C) D {
					c := u.btn(key)
					return clickable(gtx, c, func(gtx C) D {
						sz := gtx.Dp(35)
						h := u.hover(gtx, c)
						if active {
							h = 1
						}
						if h > 0 {
							fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, faded(p.PopupHover, h))
						}
						return centerIn(gtx, sz, w)
					})
				})
			}
			for i, e := range reactions {
				children = append(children, cell(pre+itoa(i+1), u.label(22, e, p.Text).Layout, m.MyReaction == e))
				children = append(children, layout.Rigid(layout.Spacer{Width: 3}.Layout))
			}
			children = append(children, cell(pre+"more", iconW(icAdd, 24, p.Icon), false))
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
		})
	})
	x := min(max(gtx.Dp(8), top.X-bar.size.X/2), gtx.Constraints.Max.X-bar.size.X-gtx.Dp(8))
	y := top.Y - bar.size.Y
	r := bar.size.Y / 2
	rect := image.Rectangle{Max: bar.size}.Add(image.Pt(x, y))
	fillRRect(gtx, rect.Add(image.Pt(0, gtx.Dp(3))).Inset(-gtx.Dp(2)), r+gtx.Dp(2), p.Shadow)
	borderRRect(gtx, rect, r, p.Popup, p.PopupBorder)
	bar.at(gtx, x, y)
}

// chevronButton is the round "⌄" button that appears on a hovered chat row
// or message bubble and opens its menu.
func (u *UI) chevronButton(gtx C, c *widget.Clickable, bg, fg color.NRGBA) D {
	return clickable(gtx, c, func(gtx C) D {
		sz := gtx.Dp(26)
		if bg.A > 0 {
			fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, bg)
		}
		return centerIn(gtx, sz, iconW(icChevron, 22, fg))
	})
}

// flushClipboard writes text queued by copyText; it needs a frame context.
func (u *UI) flushClipboard(gtx C) {
	if u.pendingCopy == "" {
		return
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(u.pendingCopy))})
	u.pendingCopy = ""
}
