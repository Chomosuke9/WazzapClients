package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// infoState is the contact / group info panel beside a conversation.
type infoState struct {
	open bool
	// stale: data is read again once the events being applied are
	// through (a history sync's tags come as a LabelEvent each).
	stale bool
	// from is the open chat the panel belongs to; chatID is whose details
	// it shows: the chat itself, or a group member.
	from, chatID string
	name         string // shown until the details load
	back         []infoPage
	data         *model.ChatInfo
	// media is what the "Media, links and docs" row shows. Counting it
	// reads the whole chat, so it comes later, from Backend.MediaSummary.
	media      model.MediaSummaryEvent
	list       widget.List
	closeBtn   widget.Clickable
	allMembers bool         // the member list is expanded
	allHours   bool         // a business's opening hours are expanded
	allDesc    bool         // a group's whole description shows (readmore.go)
	reactions  reactionEdit // Group reactions being changed
	anim       tween        // sliding in and out
	// memberSearch filters a group's member list by memberQuery.
	memberSearch bool
	memberQuery  widget.Editor
	manageQuery  widget.Editor // Manage members' search
	starQuery    widget.Editor // the chat's Starred messages' search
	starRan      string        // the search the starred list was asked for
	// sub is the page shown inside the panel (infopages.go), or "" for
	// the main one, whose scroll position subPos keeps.
	sub     string
	subPos  layout.Position
	starred galleryList
	gallery galleryState // the Media, links and docs page (infomedia.go)
	changes []model.MemberChange
	admins  map[string]bool // Edit group admins: who'd be made an admin or dismissed
	mention mentionPeople   // the people of a group mention clicked in a message
	// edit is a group's name or description being edited, and its
	// picture being picked (groupedit.go).
	edit groupEdit
	// commTab is Community info's tab: 0 Community, 1 Announcements
	// (communityinfo.go).
	commTab int
}

// infoPage is a panel to return to with the back arrow (a group's info
// under a member's).
type infoPage struct {
	chatID, name string
	pos          layout.Position
}

// shown reports whether the panel is open or still sliding away.
func (s *infoState) shown() bool { return s.open || s.anim.v > 0 }

// hideInfo closes the panel at once, for when the chat or page changes
// under it.
func (u *UI) hideInfo() {
	u.info.open = false
	u.leaveInfoSub()
	u.info.back = nil
	u.info.edit.field = 0
	u.info.anim.snap(false)
}

// infoMembersShown is how many members a group's panel lists before
// "View all", like WhatsApp.
const infoMembersShown = 10

func (u *UI) openInfo(chatID string) {
	if !u.info.open || u.info.chatID != chatID {
		u.info.back = nil
	}
	u.info.open = true
	if u.selected != nil {
		u.info.from = u.selected.ID
	}
	u.showInfo(chatID, "")
}

// openContact shows a person's contact info, from a sender's name in a
// group or the group's member list. The back arrow returns to the group's
// info when that was open.
func (u *UI) openContact(id, name string) {
	if id == "" || u.selected == nil {
		return
	}
	switch {
	case !u.info.open:
		u.info.back = nil
	case u.info.chatID != id:
		u.info.back = append(u.info.back, infoPage{u.info.chatID, u.info.name, u.info.list.Position})
	}
	u.info.open = true
	u.info.from = u.selected.ID
	u.showInfo(id, strings.TrimPrefix(plainText(name), "~"))
}

// infoBack returns to the previous panel.
func (u *UI) infoBack() {
	n := len(u.info.back)
	pg := u.info.back[n-1]
	u.info.back = u.info.back[:n-1]
	u.showInfo(pg.chatID, pg.name)
	u.info.list.Position = pg.pos
}

func (u *UI) showInfo(chatID, name string) {
	u.swapSearchForInfo()
	u.leaveInfoSub()
	if u.info.chatID != chatID {
		u.info.edit.field = 0
		u.info.list.Position = layout.Position{}
		u.info.allMembers = false
		u.info.allHours = false
		u.info.allDesc = false
		u.info.memberSearch = false
		u.info.commTab = 0
	}
	u.info.chatID = chatID
	u.info.name = name
	if isChannelID(chatID) {
		// A channel's details come with it (channelByID), refreshed here.
		u.info.data = nil
		u.backend.RefreshChannel(chatID)
	} else {
		u.info.data = u.backend.Info(chatID)
	}
	if u.info.media.ChatID != chatID {
		u.info.media = model.MediaSummaryEvent{ChatID: chatID}
	}
	u.backend.MediaSummary(chatID)
}

// Geometry of the panel's list rows, in dp from the panel's left edge.
var infoGeom = listGeom{hoverLeft: 11, hoverRight: 18, iconCenter: 41.2, textLeft: 77.4, height: 62,
	padY: 9.4, padBottom: 7, padRight: 30, softDanger: true, noHover: true}

const infoPadX = 21 // left edge of dividers, the description and the footer

func (u *UI) layoutInfo(gtx C) D {
	p := u.pal
	if u.info.closeBtn.Clicked(gtx) {
		if u.info.sub != "" {
			u.closeInfoSub()
		} else if len(u.info.back) > 0 {
			u.infoBack()
		} else {
			u.info.open = false
		}
	}
	c := u.chatByID(u.info.chatID)
	if c == nil {
		// A group member you have no chat with.
		c = &model.Chat{ID: u.info.chatID, Name: u.info.name}
	}
	info := u.info.data
	if info == nil {
		info = &model.ChatInfo{ID: c.ID, Name: c.Name, IsGroup: c.IsGroup}
	}
	if info.Name == "" || (c.Name != "" && !info.IsGroup) {
		info.Name = c.Name
	}
	if info.Name == "" {
		info.Name = info.Phone
	}
	if info.IsGroup {
		info = u.withPending(c.ID, info)
	}
	dims := fill(gtx, p.Panel)
	var rows []layout.Widget
	if u.info.sub != "" {
		rows = u.infoSubRows(gtx, c, info)
	} else {
		rows = u.infoRows(gtx, c, info)
	}
	closeIc := icClose
	if len(u.info.back) > 0 || u.info.sub != "" {
		closeIc = icBack
	}
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			title := "Contact info"
			switch {
			case u.communityOfAnnouncements(c.ID) != nil:
				title = "Community info"
			case c.IsGroup:
				title = "Group info"
			case isChannelID(c.ID):
				title = "Channel info"
			}
			switch u.info.sub {
			case "":
			case infoMentioned:
				title = "@" + u.info.mention.name
			default:
				title = infoSubTitle(u.info.sub)
			}
			return vcenter(gtx, gtx.Dp(64), func(gtx C) D {
				return layout.Inset{Left: 11.5}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.info.closeBtn, closeIc, 40, 25, p.IconStrong) }),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, u.label(16.5, title, p.Text, labelOpts{maxLines: 1}).Layout),
						layout.Rigid(func(gtx C) D {
							// A person's pencil, as WhatsApp Web's: editing
							// contacts is the phone's (Manage contacts).
							if u.info.sub != "" || c.IsGroup || c.Self || isChannelID(c.ID) || info.Business != nil || isBotChat(c) {
								return D{}
							}
							b := u.btn("info:editcontact")
							if b.Clicked(gtx) {
								u.openManageContacts()
							}
							return layout.Inset{Right: 14}.Layout(gtx, func(gtx C) D {
								return u.iconButton(gtx, b, icEdit, 40, 22, p.IconStrong)
							})
						}),
					)
				})
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			if u.info.sub == infoGallery {
				return u.layoutInfoGallery(gtx)
			}
			return u.scrollList(gtx, &u.info.list, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
		}),
		layout.Rigid(func(gtx C) D {
			if u.info.sub != infoAdmins {
				return D{}
			}
			return u.adminsFooter(gtx, c)
		}),
	)
	return dims
}

// infoRows builds the panel's scrolling content.
func (u *UI) infoRows(gtx C, c *model.Chat, info *model.ChatInfo) []layout.Widget {
	p := u.pal
	if isChannelID(c.ID) {
		return u.channelInfoRows(gtx, c)
	}
	if !info.IsGroup {
		return u.contactRows(gtx, c, info)
	}
	// The sections follow WhatsApp Web's: the group, its community, its
	// description, its members, Media, Settings, the chat's privacy, other
	// groups, the chat's actions and leaving it.
	cm := u.inCommunity[c.ID]
	rows := []layout.Widget{
		func(gtx C) D { return u.infoProfile(gtx, c, info) },
	}
	if cm != nil {
		rows = append(rows, u.infoDivider(0, 0), u.infoCommunityRow(cm), u.infoDivider(0, 12))
	}
	rows = append(rows, func(gtx C) D { return u.infoAbout(gtx, c, info) })
	item := u.infoItem
	u.infoChatActions(gtx, c, info)
	if u.btn("info:similar").Clicked(gtx) {
		var members []model.Contact
		for _, m := range info.Members {
			if !m.Me {
				members = append(members, model.Contact{ID: m.ID, Name: m.Name})
			}
		}
		u.openNewGroup(members)
	}
	admin := u.isAdminIn(info)

	// Members.
	membersAt := len(rows)
	rows = append(rows, func(gtx C) D { return u.infoMembersHeader(gtx, info) })
	if chat := u.chatByID(c.ID); chat != nil && u.canAddMembers(chat) {
		rows = append(rows, u.greenAction("add", icPersonAddFill, "Add member", false))
	}
	if admin {
		rows = append(rows, u.greenAction("email", icMail, "Invite to group via email", true))
	}
	members := info.Members
	if u.info.memberSearch {
		members = filterMembers(members, u.info.memberQuery.Text())
		if len(members) == 0 {
			rows = append(rows, func(gtx C) D {
				return layout.Inset{Left: infoPadX, Top: 14, Bottom: 14}.Layout(gtx, u.label(15, "No members found", p.TextSecondary).Layout)
			})
		}
	} else if !u.info.allMembers && len(members) > infoMembersShown {
		members = members[:infoMembersShown]
	}
	for _, m := range members {
		rows = append(rows, func(gtx C) D { return u.infoMember(gtx, m) })
	}
	if admin && !u.info.memberSearch {
		// Admins get WhatsApp Web's Manage members: every member, with a
		// search, each with its admin actions.
		rows = append(rows, func(gtx C) D {
			c := u.btn("info:manage")
			if c.Clicked(gtx) {
				u.openInfoSub(infoMembers)
			}
			return layout.Inset{Left: infoPadX + 66, Top: 14, Bottom: 14}.Layout(gtx, func(gtx C) D {
				return clickable(gtx, c, u.label(16.5, "Manage members", p.Green).Layout)
			})
		})
	} else if more := len(info.Members) - len(members); more > 0 && !u.info.memberSearch {
		rows = append(rows, func(gtx C) D {
			c := u.btn("info:allmembers")
			if c.Clicked(gtx) {
				u.info.allMembers = true
			}
			return layout.Inset{Left: infoPadX + 66, Top: 10, Bottom: 10}.Layout(gtx, func(gtx C) D {
				return clickable(gtx, c, u.label(16.5, fmt.Sprintf("View all (%d more)", more), p.Green).Layout)
			})
		})
	}
	rows = append(rows,
		func(gtx C) D { return layout.Spacer{Height: 1}.Layout(gtx) },
		func(gtx C) D {
			return u.infoCircleRow(gtx, "changes", func(gtx C) D {
				px := gtx.Dp(52)
				fillCircle(gtx, image.Pt(px/2, px/2), px/2, p.Hover)
				return centerIn(gtx, px, iconW(icList, 26, p.IconStrong))
			}, listItem{title: "View member changes"}, 77)
		},
		u.infoDivider(12, 0),
	)
	if u.btn("info:changes").Clicked(gtx) {
		u.openInfoSub(infoChanges)
	}

	// Media.
	mediaAt := len(rows)
	rows = append(rows,
		u.infoSection("Media", false),
		func(gtx C) D { return u.infoMedia(gtx, info) },
		item("starred", listItem{ic: icStar, title: "Starred messages"}),
		u.infoDivider(6, 0),
	)

	// Settings, with the app's own after WhatsApp's.
	rows = append(rows, u.infoSection("Settings", false))
	if admin {
		rows = append(rows, item("perms", listItem{ic: icSettings, title: "Group permissions", sub: "Manage group, member and admin controls"}))
	}
	rows = append(rows,
		u.infoNotifRow(c, "All messages"),
		item("theme", listItem{ic: icPalette, title: "Chat theme"}),
		item("reactions", listItem{ic: icThumbUp, title: "Group reactions"}),
		u.infoTranscriptRow(c.ID),
		u.infoTranslateRow(c.ID),
	)
	if u.extendedMentions && !c.Left {
		rows = append(rows, item("mentions", listItem{ic: icGroups, title: "Custom mentions", sub: customMentionCount(u.customMentionsOf(c.ID))}))
	}

	// The chat's privacy.
	disappearing := "Off"
	if d := info.Disappearing; d > 0 {
		disappearing = durationLabel(d)
	}
	// WhatsApp Web calls the setting Advanced chat privacy while it's on
	// and Restricted chat while it's off.
	privacy := "Restricted chat"
	if info.LimitSharing {
		privacy = "Advanced chat privacy"
	}
	rows = append(rows,
		u.infoDivider(6, 6),
		item("disappearing", listItem{glyph: disappearingIcon, title: "Disappearing messages", sub: disappearing}),
		item("privacy", listItem{ic: icShield, title: privacy, sub: onOff(info.LimitSharing)}),
		item("encryption", listItem{ic: icLockOutline, title: "Encryption", sub: "Messages are end-to-end encrypted. Click to learn more."}),
		u.infoDivider(6, 6),
	)
	if cm == nil {
		rows = append(rows, item("community", listItem{ic: icGroups, title: "Add group to community", sub: "Bring members together in topic-based groups"}))
	}
	rows = append(rows,
		item("similar", listItem{ic: icGroupAdd, title: "Create a similar group", sub: "Start with the same members. You can add or remove people."}),
	)
	// Actions on the chat need it in the chat list.
	if chat := u.chatByID(c.ID); chat != nil {
		id, name := chat.ID, info.Name
		rows = append(rows,
			u.infoDivider(6, 6),
			u.infoFavRow(chat),
			u.infoRow("list", listItem{ic: icAddToList, title: u.listLabel(chat.ID)}, func() { u.openListsMenu(chat) }),
		)
		if !info.LimitSharing {
			// Advanced chat privacy keeps a chat from being exported.
			rows = append(rows, u.infoRow("export", listItem{ic: icDownload, title: "Export chat"}, func() { u.exportChat(id) }))
		}
		rows = append(rows,
			u.infoRow("clear", listItem{ic: icClear, title: "Clear chat", danger: true}, func() { u.confirmClearChat(id) }),
			u.infoDivider(6, 6),
		)
		if cm != nil && admin {
			rows = append(rows, u.infoRow("uncommunity", listItem{ic: icLogout, title: "Remove from community", danger: true}, func() {
				u.inform("Remove from community", "This app can't remove groups from communities yet. "+
					"Do it from WhatsApp on your phone.")
			}))
		}
		exit := u.infoRow("exit", listItem{ic: icLogout, title: "Exit group", danger: true}, func() { u.confirmExitGroup(id, name) })
		if chat.Left {
			exit = u.infoRow("delete", listItem{ic: icDelete, title: "Delete group", danger: true}, func() { u.confirmDeleteGroup(id, name) })
		}
		rows = append(rows, exit)
	}
	rows = append(rows, u.infoRow("report", listItem{ic: icThumbDown, title: "Report group", danger: true}, u.reportUnsupported))
	if comm := u.communityOfAnnouncements(c.ID); comm != nil {
		// A community's announcements: WhatsApp's Community info, its
		// members under the Community tab and the chat's settings under
		// Announcements.
		return u.communityInfoRows(gtx, comm, c, info, rows[membersAt:mediaAt], rows[mediaAt:])
	}
	if !info.Created.IsZero() {
		by := ""
		if info.CreatedBy != "" {
			by = " by " + info.CreatedBy
		}
		txt := "Group created" + by + ", on " + shortDate(info.Created) + " at " + daytime.Format(info.Created)
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Left: infoPadX, Right: 24, Top: 15.5, Bottom: 40}.Layout(gtx,
				u.label(15, txt, p.TextSecondary, labelOpts{maxLines: 2}).Layout)
		})
	}
	return rows
}

// infoCommunityRow is the community a group belongs to, under its name: the
// community's picture, its name and how many of its groups you're in. It
// opens the community's announcements.
func (u *UI) infoCommunityRow(cm *model.Community) layout.Widget {
	return func(gtx C) D {
		b := u.btn("info:incommunity")
		if b.Clicked(gtx) {
			if ch := u.chatByID(cm.Announcements); ch != nil {
				u.open(ch)
			} else {
				u.setPage(pageCommunities)
			}
		}
		// WhatsApp counts the announcements group among the community's
		// groups ("4 groups", as its 101-group limit does).
		n := len(cm.Groups)
		if cm.Announcements != "" {
			n++
		}
		groups := fmt.Sprintf("Community · %d groups", n)
		if n == 1 {
			groups = "Community · 1 group"
		}
		return u.infoCircleRow(gtx, "incommunity", func(gtx C) D {
			return u.avatarOf(gtx, cm.ID, avatarCommunity, 52)
		}, listItem{title: cm.Name, sub: groups}, 92)
	}
}

// infoRow is one of the taller rows at the bottom of an info panel. run
// may be nil while the row does nothing yet.
func (u *UI) infoRow(key string, it listItem, run func()) layout.Widget {
	g := infoGeom
	g.height = 65.5
	return func(gtx C) D {
		b := u.btn("info:" + key)
		if b.Clicked(gtx) && run != nil {
			run()
		}
		return u.layoutListItem(gtx, b, it, g)
	}
}

// infoFavRow adds the chat to favourites or takes it out.
func (u *UI) infoFavRow(chat *model.Chat) layout.Widget {
	title := "Add to favourites" // WhatsApp Web's info panel spells it so
	if chat.Favorite {
		title = "Remove from favourites"
	}
	id, fav := chat.ID, chat.Favorite
	return u.infoRow("fav", listItem{ic: icHeart, title: title}, func() { u.backend.SetFavorite(id, !fav) })
}

// infoNotifRow shows how the chat notifies and opens the mute choices.
// unmuted is its subtitle while the chat isn't muted.
func (u *UI) infoNotifRow(c *model.Chat, unmuted string) layout.Widget {
	sub, ic := unmuted, icBell
	if c.Muted {
		sub, ic = muteStatus(c), icMuted
	}
	// infoChatActions reads its clicks, even while it's scrolled away.
	return func(gtx C) D {
		return u.layoutListItem(gtx, u.btn("info:notif"), listItem{ic: ic, title: "Notification settings", sub: sub}, infoGeom)
	}
}

// infoMuteRow is a contact's mute switch: turning it on asks for how long.
func (u *UI) infoMuteRow(c *model.Chat) layout.Widget {
	ic := icBell
	if c.Muted {
		ic = icMuted
	}
	return func(gtx C) D {
		b := u.btn("info:mute")
		if b.Clicked(gtx) {
			if c.Muted {
				u.backend.SetMuted(c.ID, false, 0)
			} else {
				u.openMuteMenu(c)
			}
		}
		return u.layoutListItem(gtx, b, listItem{ic: ic, title: "Mute notifications", sub: muteStatus(c),
			trailing: u.infoSwitch("mute:"+c.ID, c.Muted)}, infoGeom)
	}
}

// infoSwitch is the switch at a row's right edge.
func (u *UI) infoSwitch(key string, on bool) layout.Widget {
	return func(gtx C) D {
		return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx C) D { return u.themeSwitch(gtx, "info:"+key, on) })
	}
}

func durationLabel(secs uint32) string {
	switch {
	case secs >= 86400*90:
		return "90 days"
	case secs >= 86400*7:
		return "7 days"
	case secs >= 86400:
		return "24 hours"
	}
	return fmt.Sprintf("%d seconds", secs)
}

func (u *UI) infoDivider(top, bottom unit.Dp) layout.Widget {
	return func(gtx C) D {
		return layout.Inset{Left: infoPadX, Right: 30, Top: top, Bottom: bottom}.Layout(gtx, func(gtx C) D {
			h := max(1, gtx.Dp(1))
			fillRect(gtx, image.Rect(0, 0, gtx.Constraints.Max.X, h), u.pal.Hover)
			return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
		})
	}
}

// infoProfile is the picture, name, subtitle and quick actions.
func (u *UI) infoProfile(gtx C, c *model.Chat, info *model.ChatInfo) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	contentW := gtx.Constraints.Max.X - gtx.Dp(8) // scrollbar gutter
	center := func(w layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = contentW
			gtx.Constraints.Max.X = contentW
			return layout.N.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = 0
				return w(gtx)
			})
		})
	}
	var sub layout.Widget
	if info.IsGroup {
		n := len(info.Members)
		members := fmt.Sprintf("%d members", n)
		if n == 1 {
			members = "1 member"
		}
		// "Group · 69 members", or "Group in <community> · 69 members",
		// all grey, as WhatsApp Web writes it.
		txt := "Group"
		if cm := u.inCommunity[c.ID]; cm != nil && cm.Name != "" {
			txt = "Group in " + cm.Name
		}
		if n > 0 {
			txt += " · " + members
		}
		sub = u.label(16.8, txt, p.TextSecondary, labelOpts{maxLines: 1}).Layout
	} else if !isBotChat(u.chatByID(c.ID)) {
		sub = u.contactSubtitle(c, info)
	} else {
		sub = func(gtx C) D { return D{} } // an AI has no number to show
	}
	type action struct {
		key   string
		ic    *icon.Icon
		label string
	}
	var actions []action
	switch {
	case !info.IsGroup && (u.selected == nil || u.selected.ID != c.ID):
		// A group member's info offers to message them instead.
		// WhatsApp Web offers Message alone there.
		actions = []action{{"message", icChats, "Message"}}
	case c.Self, isBotChat(u.chatByID(c.ID)) || isAgentID(c.ID):
		actions = []action{{"search", icSearch, "Search"}} // nobody to call
	case info.IsGroup:
		// WhatsApp Web's Share (the invite link, which only admins get) and
		// Search, then the app's own Status (a group status update).
		if u.isAdminIn(info) {
			actions = append(actions, action{"share", icShare, "Share"})
		}
		actions = append(actions, action{"search", icSearch, "Search"}, action{"status", icAddCircle, "Status"})
	default:
		actions = []action{{"voice", icCallLine, "Voice"}, {"video", icVideoLine, "Video"}, {"search", icSearch, "Search"}}
	}
	if u.btn("info-action:message").Clicked(gtx) {
		u.openDirect(c.ID, info.Name)
	}
	if u.btn("info-action:share").Clicked(gtx) {
		if info.IsGroup {
			u.openInviteLink(c.ID)
		} else {
			u.openShareContact(c.ID)
		}
	}
	if info.IsGroup && u.btn("info-action:status").Clicked(gtx) {
		u.openGroupStatus(c.ID)
	}
	if u.btn("info-action:search").Clicked(gtx) {
		u.openChatSearch()
	}
	if u.btn("info-action:voice").Clicked(gtx) {
		u.startCall(u.chatByID(c.ID), false)
	}
	if u.btn("info-action:video").Clicked(gtx) {
		u.startCall(u.chatByID(c.ID), true)
	}

	photo := u.btn("info:photo")
	if photo.Clicked(gtx) {
		u.infoPhotoClicked(gtx, photo, gtx.Dp(127), c, info)
	}
	editName := u.btn("info:editname")
	if editName.Clicked(gtx) {
		u.startGroupEdit(c, info, editGroupName)
	}
	editing := u.info.edit.field == editGroupName && u.info.edit.chatID == c.ID

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(layout.Spacer{Height: 26}.Layout),
		center(func(gtx C) D {
			return clickable(gtx, photo, func(gtx C) D {
				px := gtx.Dp(127)
				if info.IsGroup {
					if e := u.avatarImage(c.ID); e != nil {
						r := image.Rect(0, 0, px, px)
						defer roundShape(px, px, px/2).Push(gtx.Ops).Pop()
						paintCover(gtx, e.op, e.size, r)
						return D{Size: r.Size()}
					}
					// A group without a photo offers to add one.
					fillCircle(gtx, image.Pt(px/2, px/2), px/2, p.GroupAvatar)
					return centerIn(gtx, px, iconW(icAddPhoto, 56, p.GroupAvatarIcon))
				}
				return u.avatar(gtx, c.ID, c.Name, c.IsGroup, 127)
			})
		}),
		layout.Rigid(layout.Spacer{Height: 19.5}.Layout),
		layout.Rigid(func(gtx C) D {
			if editing {
				return u.infoNameEditor(gtx, contentW)
			}
			// The name is centered; the edit pencil sits at the right edge.
			gtx.Constraints.Min.X = contentW
			gtx.Constraints.Max.X = contentW
			d := layout.N.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = 0
				gtx.Constraints.Max.X = max(0, contentW-2*gtx.Dp(64))
				if info.Business != nil {
					// A business's profile has a smaller, bold name.
					return u.label(20, info.Name, p.Text, labelOpts{weight: font.SemiBold, maxLines: 2, align: text.Middle}).Layout(gtx)
				}
				if isBotChat(u.chatByID(c.ID)) {
					return u.nameWithBadge(gtx, info.Name, 25.5, p.Text, true, labelOpts{maxLines: 1})
				}
				return u.label(25.5, info.Name, p.Text, labelOpts{maxLines: 2, align: text.Middle}).Layout(gtx)
			})
			if info.IsGroup && u.canEditGroup(c, info) {
				pc := gtx.Dp(40)
				part := record(gtx, func(gtx C) D { return u.iconButton(gtx, editName, icEdit, 40, 26, p.IconStrong) })
				part.at(gtx, contentW-gtx.Dp(40)-pc/2, (d.Size.Y-pc)/2)
			}
			return d
		}),
		layout.Rigid(layout.Spacer{Height: 7.3}.Layout),
		center(sub),
		layout.Rigid(func(gtx C) D {
			if info.Business != nil {
				return layout.Spacer{Height: 19}.Layout(gtx)
			}
			return layout.Spacer{Height: 15}.Layout(gtx)
		}),
		center(func(gtx C) D {
			var children []layout.FlexChild
			for i, a := range actions {
				if i > 0 {
					children = append(children, layout.Rigid(layout.Spacer{Width: 17}.Layout))
				}
				children = append(children, layout.Rigid(func(gtx C) D { return u.infoAction(gtx, a.key, a.ic, a.label) }))
			}
			return layout.Flex{}.Layout(gtx, children...)
		}),
		layout.Rigid(layout.Spacer{Height: 23.8}.Layout),
	)
}

// infoAction is one of the pill buttons under the name (Voice, Video, ...).
func (u *UI) infoAction(gtx C, key string, ic *icon.Icon, label string) D {
	p := u.pal
	c := u.btn("info-action:" + key)
	return clickable(gtx, c, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				sz := image.Pt(gtx.Dp(63), gtx.Dp(50.5))
				bg := mix(p.Hover, rgb(0xffffff), 0.06*u.hover(gtx, c))
				fillRRect(gtx, image.Rectangle{Max: sz}, sz.Y/2, bg)
				gtx.Constraints = layout.Exact(sz)
				if key == "status" {
					return layout.Center.Layout(gtx, func(gtx C) D { return statusIcon(gtx, 27, p.IconStrong, false) })
				}
				return layout.Center.Layout(gtx, iconW(ic, 27, p.IconStrong))
			}),
			layout.Rigid(layout.Spacer{Height: 7}.Layout),
			layout.Rigid(u.label(14.5, label, p.Text, labelOpts{maxLines: 1}).Layout),
		)
	})
}

// infoAbout shows a group's description or a contact's about text. A
// group's is edited in place: its pencil, or "Add group description". A
// long one shows its first lines, until "Read more" is clicked.
func (u *UI) infoAbout(gtx C, c *model.Chat, info *model.ChatInfo) D {
	p := u.pal
	edit := u.btn("info:editdesc")
	if edit.Clicked(gtx) {
		u.startGroupEdit(c, info, editGroupDesc)
	}
	if e := &u.info.edit; e.field == editGroupDesc && e.chatID == c.ID {
		return layout.Inset{Left: infoPadX, Right: 22, Top: 0, Bottom: 25}.Layout(gtx, func(gtx C) D {
			e.editor.Alignment = text.Start
			return u.groupFieldEditor(gtx, 17)
		})
	}
	can := info.IsGroup && u.canEditGroup(c, info)
	more := u.btn("info:moredesc")
	if more.Clicked(gtx) {
		u.info.allDesc = true
	}
	if info.About == "" {
		if !can {
			if info.IsGroup {
				return layout.Spacer{Height: 8}.Layout(gtx)
			}
			return D{}
		}
	}
	return layout.Inset{Left: infoPadX, Right: 30, Top: 6, Bottom: 31}.Layout(gtx, func(gtx C) D {
		// The pencil stays beside the first lines of a long one.
		minH := 0
		if can {
			minH = gtx.Dp(40)
		}
		return layout.Flex{}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				return vcenter(gtx, minH, func(gtx C) D {
					if info.About == "" {
						return clickable(gtx, edit, u.label(17, "Add group description", p.Green).Layout)
					}
					t := moreText{text: info.About, size: 17, lineH: 25, col: p.Text, link: p.Green, lines: descLines, more: more}
					if u.info.allDesc {
						t.lines = 0
					}
					return u.layoutMoreText(gtx, t)
				})
			}),
			layout.Rigid(func(gtx C) D {
				if !can {
					return D{}
				}
				return layout.Inset{Left: 9}.Layout(gtx, func(gtx C) D {
					return u.iconButton(gtx, edit, icEdit, 40, 26, p.IconStrong)
				})
			}),
		)
	})
}

// infoMedia is the "Media, links and docs" row with the newest pictures.
func (u *UI) infoMedia(gtx C, info *model.ChatInfo) D {
	p := u.pal
	media := &u.info.media // its clicks: infoChatActions
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.layoutListItem(gtx, u.btn("info:media"), listItem{ic: icPermMedia, title: "Media, links and docs",
				trailing: func(gtx C) D {
					if media.Count == 0 {
						return D{}
					}
					return layout.Inset{Right: 22.5}.Layout(gtx, u.label(16.8, itoa(media.Count), p.TextSecondary).Layout)
				}}, infoGeom)
		}),
		layout.Rigid(func(gtx C) D {
			if len(media.Media) == 0 {
				return D{}
			}
			return layout.Inset{Left: 29.5, Right: 37, Top: 10.5, Bottom: 19.7}.Layout(gtx, func(gtx C) D {
				gap := gtx.Dp(8.3)
				w := (gtx.Constraints.Max.X - 3*gap) / 4
				h := gtx.Dp(90.3)
				for i, m := range media.Media {
					if i == 4 {
						break
					}
					r := image.Rect(i*(w+gap), 0, i*(w+gap)+w, h)
					u.layoutImage(gtx, r, m, u.messageImage(m, 2*w))
				}
				return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
			})
		}),
	)
}

// infoCircleRow is a row led by a 52dp picture instead of an icon.
func (u *UI) infoCircleRow(gtx C, key string, pic layout.Widget, it listItem, height unit.Dp) D {
	g := infoGeom
	if it.trailing != nil && it.sub != "" {
		g.padRight = 40
	}
	g.iconCenter = infoPadX - g.hoverLeft + 26
	g.textLeft = 76
	g.height, g.subHeight = height, height
	it.glyph = func(gtx C, col color.NRGBA) D { return pic(gtx) }
	return u.layoutListItem(gtx, u.btn("info:"+key), it, g)
}

// greenAction is a member-list action with a green round icon.
func (u *UI) greenAction(key string, ic *icon.Icon, title string, isNew bool) layout.Widget {
	return func(gtx C) D {
		p := u.pal
		it := listItem{title: title}
		if isNew {
			it.trailing = func(gtx C) D { return layout.Inset{Right: 12}.Layout(gtx, u.pill("New", 13.5, true)) }
		}
		return u.infoCircleRow(gtx, key, func(gtx C) D {
			px := gtx.Dp(52)
			fillCircle(gtx, image.Pt(px/2, px/2), px/2, p.Green)
			return centerIn(gtx, px, iconW(ic, 27, p.OnGreen))
		}, it, 77)
	}
}

// pill is a small green-tinted label ("Group admin", "New").
func (u *UI) pill(txt string, size unit.Sp, round bool) layout.Widget {
	return func(gtx C) D {
		p := u.pal
		m := record(gtx, func(gtx C) D {
			return layout.Inset{Left: 9, Right: 9, Top: 2.5, Bottom: 3}.Layout(gtx,
				u.label(size, txt, p.ChipActiveText, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout)
		})
		r := gtx.Dp(6)
		if round {
			r = m.size.Y / 2
		}
		fillRRect(gtx, image.Rectangle{Max: m.size}, r, p.ChipActive)
		m.at(gtx, 0, 0)
		return D{Size: m.size}
	}
}

func (u *UI) infoMembersHeader(gtx C, info *model.ChatInfo) D {
	n := len(info.Members)
	txt := fmt.Sprintf("%d members", n)
	if u.communityOfAnnouncements(info.ID) != nil {
		txt = fmt.Sprintf("%d community members", n)
	}
	if n == 1 {
		txt = "1 member"
	}
	// The search button's 40dp box ends 6dp right of its icon.
	return layout.Inset{Left: infoPadX, Right: 34, Top: 32.2 - 6, Bottom: 13.7 - 6}.Layout(gtx, func(gtx C) D {
		return u.membersHeaderRow(gtx, txt)
	})
}

func (u *UI) infoMember(gtx C, m model.Member) D {
	title := memberTitle(m)
	it := listItem{title: title}
	var role layout.Widget
	if m.Admin {
		txt := "Group admin"
		if m.SuperAdmin {
			txt = "Group superadmin"
		}
		role = u.pill(txt, 12.3, false)
	}
	switch phone := memberSub(m); {
	case m.Me || phone != "" || m.Label != "":
		it.content = u.memberLines(title, m.Me, m.Label, phone, role)
	case role != nil:
		it.trailing = func(gtx C) D { return layout.Inset{Right: memberPadRight}.Layout(gtx, role) }
	}
	g := infoGeom
	g.iconCenter = infoPadX - g.hoverLeft + 25.5
	g.textLeft = 75.4
	g.height, g.subHeight = 76, 76
	g.padRight = memberPadRight
	it.glyph = func(gtx C, col color.NRGBA) D { return u.memberAvatar(gtx, m) }
	key := "member:" + m.ID
	c := u.btn(key)
	if c.Clicked(gtx) {
		if m.Me {
			u.openMemberTag(u.info.chatID, m.Label) // its "Add member tag"
		} else {
			u.openContact(m.ID, title)
		}
	}
	t := u.memberStatus(m)
	ring := u.btn("memberring:" + m.ID)
	if t != nil && noFocus(ring).Clicked(gtx) {
		u.status.viewer.show(t)
	}
	dims := u.layoutListItem(gtx, c, it, g)
	if t != nil {
		// Their ringed picture opens their status.
		s := gtx.Dp(51)
		at := image.Pt(gtx.Dp(g.hoverLeft)+gtx.Dp(g.iconCenter)-s/2, (dims.Size.Y-s)/2)
		defer op.Offset(at).Push(gtx.Ops).Pop()
		cg := gtx
		cg.Constraints = layout.Exact(image.Pt(s, s))
		clickable(cg, noFocus(ring), func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	}
	return dims
}

// memberPadRight is how far a member's role and number stop from the row's edge.
const memberPadRight = 17

// memberLines is a member's two lines, like WhatsApp: their name and role
// (nil for none), then their member tag (on your own row a green prompt to
// add one) and, on the right, the number of someone you haven't saved. Each
// side of a line gets the room the other leaves, so a long name still fits
// above a number.
func (u *UI) memberLines(title string, me bool, tag, phone string, role layout.Widget) layout.Widget {
	p := u.pal
	line := func(left, right layout.Widget) layout.Widget {
		return func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					d := left(gtx)
					d.Size.X = gtx.Constraints.Max.X // or the right side would move left
					return d
				}),
				layout.Rigid(func(gtx C) D {
					if right == nil {
						return D{}
					}
					return layout.Inset{Left: 8}.Layout(gtx, right)
				}),
			)
		}
	}
	under := func(gtx C) D { return D{} }
	switch {
	case tag != "":
		under = u.label(14.5, tag, p.TextSecondary, labelOpts{maxLines: 1}).Layout
	case me:
		under = u.label(14.5, "Add member tag", p.Green, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout
	}
	var number layout.Widget
	if phone != "" {
		number = u.label(13, phone, p.TextSecondary, labelOpts{maxLines: 1}).Layout
	}
	return func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(line(u.label(17, title, p.Text, labelOpts{maxLines: 1}).Layout, role)),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(line(under, number)),
		)
	}
}

// memberAvatar draws a member's picture, ringed when they have a status.
func (u *UI) memberAvatar(gtx C, m model.Member) D {
	id, name := m.ID, memberTitle(m)
	if m.Me {
		id, name = u.meID, u.meName()
	}
	if t := u.memberStatus(m); t != nil {
		return u.ringedAvatar(gtx, t, id, name, 51)
	}
	return u.avatar(gtx, id, name, false, 51)
}

// memberStatus is the thread of a member's status updates, or nil.
func (u *UI) memberStatus(m model.Member) *model.StatusThread {
	for _, t := range u.statuses {
		if (t.Mine && m.Me) || (!t.Mine && !t.Unlisted && t.ID == m.ID) {
			return t
		}
	}
	return nil
}

// ringedAvatar is a profile picture inside a status ring.
func (u *UI) ringedAvatar(gtx C, t *model.StatusThread, id, name string, size unit.Dp) D {
	px := gtx.Dp(size)
	u.statusRing(gtx, t, px, 2)
	inset := gtx.Dp(4)
	tr := op.Offset(image.Pt(inset, inset)).Push(gtx.Ops)
	u.avatar(gtx, id, name, t.Group, dp(gtx, px-2*inset))
	tr.Pop()
	return D{Size: image.Pt(px, px)}
}

// disappearingIcon is WhatsApp's disappearing-messages glyph: a timer dial,
// solid on the left and dotted on the right, with a hand.
func disappearingIcon(gtx C, col color.NRGBA) D { return disappearingGlyph(gtx, 26, col) }

// disappearingGlyph is disappearingIcon in a box size dp wide.
func disappearingGlyph(gtx C, size unit.Dp, col color.NRGBA) D {
	px := gtx.Dp(size)
	return cachedGlyph(gtx, glyphKey{name: "disappearing", px: px, col: col},
		func(gtx C) D { return drawDisappearingIcon(gtx, px, col) })
}

func drawDisappearingIcon(gtx C, box int, col color.NRGBA) D {
	px := float32(box)
	u := px / 26
	c := f32.Pt(13*u, 13*u)
	r := 8.5 * u
	strokeArc(gtx, c, r, math.Pi/2, math.Pi, 2*u, col)
	for _, deg := range []float64{-60, -30, 0, 30, 60} {
		a := deg * math.Pi / 180
		p := c.Add(f32.Pt(r*float32(math.Cos(a)), r*float32(math.Sin(a))))
		fillCircle(gtx, image.Pt(int(p.X), int(p.Y)), int(1.25*u+0.5), col)
	}
	// The hand points up and to the right.
	dir := f32.Pt(float32(math.Cos(-math.Pi/4)), float32(math.Sin(-math.Pi/4)))
	var hand clip.Path
	hand.Begin(gtx.Ops)
	hand.MoveTo(c.Add(dir.Mul(0.3 * u)))
	hand.LineTo(c.Add(dir.Mul(5.2 * u)))
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: hand.End(), Width: 2.3 * u}.Op())
	return D{Size: image.Pt(int(px), int(px))}
}
