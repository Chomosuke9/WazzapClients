package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/desktop"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/notify"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// Preferences (Backend.Pref) of Settings > Notifications and General.
// Each is on unless set to "off".
const (
	prefNotifyMessages = "notify_messages" // one-to-one chats
	prefNotifyGroups   = "notify_groups"
	prefNotifyPreviews = "notify_previews" // message text in notifications
	prefNotifySound    = "notify_sound"    // one-to-one chats'
	// Groups' sound: "on" or "off"; "" is as prefNotifySound, which was
	// both's (groupSound).
	prefNotifyGroupSound = "notify_group_sound"
	// Reactions to your messages, on unless "off" (WhatsApp's Show reaction
	// notifications), for one-to-one chats and groups.
	prefNotifyReactMessages = "notify_react_messages"
	prefNotifyReactGroups   = "notify_react_groups"
	// Status: reactions to your status, on unless "off".
	prefNotifyStatus      = "notify_status"
	prefNotifyStatusReact = "notify_status_react"
	prefNotifyStatusSound = "notify_status_sound"
	// prefOutSound plays a sound as you send a message when "on".
	prefOutSound   = "out_sound"
	prefBackground = "background" // keep running when the window closes
)

func prefOn(b model.Backend, key string) bool { return b.Pref(key) != "off" }

func setPref(b model.Backend, key string, on bool) {
	v := ""
	if !on {
		v = "off"
	}
	b.SetPref(key, v)
}

// groupSound reports whether group notifications play a sound.
func groupSound(b model.Backend) bool {
	switch b.Pref(prefNotifyGroupSound) {
	case "on":
		return true
	case "off":
		return false
	}
	return prefOn(b, prefNotifySound)
}

// setSound turns the sound of a kind of notifications on or off, and
// leaves the other kind's as it is.
func setSound(b model.Backend, groups, on bool) {
	g := groupSound(b)
	if groups {
		g = on
	} else {
		setPref(b, prefNotifySound, on)
	}
	v := "off"
	if g {
		v = "on"
	}
	b.SetPref(prefNotifyGroupSound, v)
}

// notifySettings is the page of a kind of notifications in Settings >
// Notifications. Status updates and reactions have none: they don't notify.
func (u *UI) notifySettings(sub string) []settingsSection {
	b, groups := u.backend, sub == "notifygroups"
	if sub == "notifystatus" {
		on, react, sound := prefOn(b, prefNotifyStatus), prefOn(b, prefNotifyStatusReact), prefOn(b, prefNotifyStatusSound)
		return []settingsSection{
			{rows: []settingRow{
				{key: prefNotifyStatus, kind: setToggle, title: "Show notifications", on: on, run: func() { setPref(b, prefNotifyStatus, !on) }},
				{key: prefNotifyStatusReact, kind: setToggle, title: "Show reaction notifications", on: on && react, dim: !on,
					run: func() {
						if on {
							setPref(b, prefNotifyStatusReact, !react)
						}
					}},
			}},
			{rows: []settingRow{{key: prefNotifyStatusSound, kind: setToggle, title: "Play sound", on: sound,
				run: func() { setPref(b, prefNotifyStatusSound, !sound) }}}},
		}
	}
	key, react, sound := prefNotifyMessages, prefNotifyReactMessages, prefOn(b, prefNotifySound)
	sec := settingsSection{}
	if groups {
		key, react, sound = prefNotifyGroups, prefNotifyReactGroups, groupSound(b)
	} else {
		sec.note = "For one-to-one chats, and the updates of channels you follow."
	}
	on, reactOn := prefOn(b, key), prefOn(b, react)
	sec.rows = []settingRow{
		{key: key, kind: setToggle, title: "Show notifications", on: on, run: func() { setPref(b, key, !on) }},
		{key: react, kind: setToggle, title: "Show reaction notifications", on: on && reactOn, dim: !on, run: func() {
			if on {
				setPref(b, react, !reactOn)
			}
		}},
		{key: sub + ":sound", kind: setToggle, title: "Play sound", on: sound, run: func() { setSound(b, groups, !sound) }},
	}
	return []settingsSection{sec}
}

// notifyDelay is how long new messages wait before they notify, so a
// burst (messages that came while offline) makes one notification per
// chat, and the chat's own update, which may follow its first message,
// is in.
const notifyDelay = 400 * time.Millisecond

// notifier decides which new messages show a notification, as WhatsApp
// does: one per chat, replaced as more come and taken away once the chat
// is read. Muted and archived chats stay quiet unless a message mentions
// you or replies to you. Nothing shows while the window has focus, unless
// the messages are a background account's, which the window doesn't show.
//
// Each account has one, the open one's and those in the background
// (background.go). It runs on the UI goroutine and sees every event of
// its account's backend, with or without a window.
type notifier struct {
	b       model.Backend
	enabled bool // notify.Init succeeded
	// prefix goes before chat IDs in the IDs of notifications (noteID):
	// the account's, when there are accounts.
	prefix string
	// account names the account in titles while it's in the background.
	account string
	// app holds the app's preferences (privacy mode), which only the open
	// account's backend has up to date; nil reads them from b.
	app func() model.Backend

	// What the notifier does; tests replace them.
	show    func(notify.Notification)
	remove  func(id string)
	tooltip func(string)
	focused func() bool // the window has focus
	locked  func() bool // App lock has locked the app: nothing is shown, as in WhatsApp
	quiet   func() bool // the account doesn't notify here at all; nil for the open one
	// late is set for an account of another computer: what came while this
	// one was away from it comes as the chats alone, not as messages.
	late bool
	now  func() time.Time
	// arm tells the host that pending messages wait for flushAt; nil in
	// tests.
	arm func()

	meID    string
	chats   map[string]chatInfo
	listed  time.Time        // when the last list of them came
	pending []*model.Message // new messages waiting for flush
	flushAt time.Time        // when pending flushes; zero while none wait
	shown   map[string]int   // chats with a notification: messages it counts
	unread  int              // chats with unread messages, for the tooltip
}

// chatInfo is what the notifier knows of a chat. It's a copy: the UI
// changes its chats in place.
type chatInfo struct {
	name            string
	group, archived bool
	locked          bool // in Locked chats: the notification says nothing
	muted           bool
	muteAll         bool // Mute @all mentions
	muteUntil       time.Time
	unread          int
	last            *model.Message
}

// showNote and removeNote show and remove system notifications; tests
// replace them.
var (
	showNote   = notify.Show
	removeNote = notify.Remove
)

func newNotifier(b model.Backend, h *host) *notifier {
	return &notifier{
		b:       b,
		show:    func(x notify.Notification) { showNote(x) },
		remove:  func(id string) { removeNote(id) },
		tooltip: desktop.SetTooltip,
		focused: func() bool { return h.focused },
		locked:  func() bool { return h.lock != nil && h.lock.locked },
		now:     time.Now,
		chats:   map[string]chatInfo{},
		shown:   map[string]int{},
		unread:  -1,
	}
}

func infoOf(c *model.Chat) chatInfo {
	return chatInfo{name: c.Name, group: c.IsGroup, archived: c.Archived, locked: c.Locked, muted: c.Muted, muteAll: c.MuteAll,
		muteUntil: c.MuteUntil, unread: c.Unread, last: c.Last}
}

func (n *notifier) setChats(chats []*model.Chat) {
	had, since := maps.Clone(n.chats), n.listed
	clear(n.chats)
	for _, c := range chats {
		n.chats[c.ID] = infoOf(c)
		if !n.late {
			continue
		}
		if old, ok := had[c.ID]; ok {
			n.missed(old, c)
		} else if !since.IsZero() && c.Last != nil && c.Last.Time.After(since) {
			// It began meanwhile. An older one came with the history.
			n.missed(chatInfo{}, c)
		}
	}
	if len(chats) > 0 {
		n.listed = n.now()
	}
	for id := range n.shown {
		if n.chats[id].unread == 0 {
			n.read(id)
		}
	}
	n.updateTooltip()
}

// event takes in a backend event.
func (n *notifier) event(ev model.Event) {
	switch e := ev.(type) {
	case model.ConnEvent:
		if e.MeID != "" {
			n.meID = e.MeID
		}
	case model.ChatsEvent:
		n.setChats(e.Chats)
	case model.ChatEvent:
		old, had := n.chats[e.Chat.ID]
		n.chats[e.Chat.ID] = infoOf(e.Chat)
		if had && old.unread != 0 && e.Chat.Unread == 0 {
			n.read(e.Chat.ID) // read on another device
		}
		n.updateTooltip()
	case model.ReactionNoticeEvent:
		n.reaction(e)
	case model.MessageEvent:
		if e.New && !e.Msg.FromMe {
			n.add(e.Msg)
		}
	}
}

// add has a new message notify soon.
func (n *notifier) add(m *model.Message) {
	n.pending = append(n.pending, m)
	if n.flushAt.IsZero() {
		n.flushAt = n.now().Add(notifyDelay)
		if n.arm != nil {
			n.arm()
		}
	}
}

// missed notifies of a chat that has new messages nothing told of, which
// was old before: its last one stands for them.
func (n *notifier) missed(old chatInfo, c *model.Chat) {
	m := c.Last
	if m == nil || m.FromMe || c.Unread <= 0 || old.last != nil && (m.ID == old.last.ID || !m.Time.After(old.last.Time)) ||
		slices.ContainsFunc(n.pending, func(p *model.Message) bool { return p.ID == m.ID }) {
		return
	}
	cp := *m
	cp.ChatID = c.ID
	n.add(&cp)
}

// noteID is the ID of chat id's notification.
func (n *notifier) noteID(id string) string { return n.prefix + id }

// splitNoteID splits a notification's ID into the account's Dir and the
// chat. ok is false for an ID without an account (no accounts, or a
// notification from before they had one), which is the open account's.
func splitNoteID(id string) (dir, chat string, ok bool) {
	dir, chat, ok = strings.Cut(id, "|")
	if !ok {
		return "", id, false
	}
	return dir, chat, true
}

// prefs is the backend that holds the app's preferences.
func (n *notifier) prefs() model.Backend {
	if n.app != nil {
		return n.app()
	}
	return n.b
}

// read takes the notification of a chat that was read away.
func (n *notifier) read(id string) {
	c, ok := n.chats[id]
	if n.shown[id] == 0 && (!ok || c.unread == 0) {
		return
	}
	delete(n.shown, id)
	if ok {
		c.unread = 0
		n.chats[id] = c
	}
	if n.enabled {
		n.remove(n.noteID(id))
	}
	n.updateTooltip()
}

// flush shows the notifications of the pending messages.
func (n *notifier) flush() {
	msgs := n.pending
	n.pending, n.flushAt = nil, time.Time{}
	if !n.enabled || n.focused() || n.locked != nil && n.locked() || n.quiet != nil && n.quiet() {
		return
	}
	var order []string
	byChat := map[string][]*model.Message{}
	for _, m := range msgs {
		if byChat[m.ChatID] == nil {
			order = append(order, m.ChatID)
		}
		byChat[m.ChatID] = append(byChat[m.ChatID], m)
	}
	for _, id := range order {
		ms := byChat[id]
		c, known := n.chats[id]
		if !n.wanted(id, c, known, ms) {
			continue
		}
		n.shown[id] += len(ms)
		n.show(n.notification(id, c, ms[len(ms)-1], n.shown[id]))
	}
}

// wanted reports whether new messages ms in chat id notify.
func (n *notifier) wanted(id string, c chatInfo, known bool, ms []*model.Message) bool {
	if id == statusChatID {
		return false
	}
	if isChannelID(id) {
		// A followed channel's updates, unless it's muted (as channels
		// are when followed on the phone).
		ch := n.channel(id)
		return ch != nil && ch.Following && !ch.Muted && prefOn(n.b, prefNotifyMessages)
	}
	group := c.group || strings.HasSuffix(id, "@g.us")
	if group && !prefOn(n.b, prefNotifyGroups) || !group && !prefOn(n.b, prefNotifyMessages) {
		return false
	}
	silenced := c.archived || c.muted && (c.muteUntil.IsZero() || n.now().Before(c.muteUntil))
	if !known || !silenced {
		return true
	}
	for _, m := range ms {
		if m.ForMeBut(n.meID, c.muteAll && c.muted) {
			return true
		}
	}
	return false
}

// channel returns channel id as the backend has it, or nil.
func (n *notifier) channel(id string) *model.Channel {
	if !isChannelID(id) {
		return nil
	}
	for _, ch := range n.b.Channels() {
		if ch.ID == id {
			return ch
		}
	}
	return nil
}

// forMe reports whether m mentions you (or everyone) or replies to you.
func (n *notifier) forMe(m *model.Message) bool { return m.ForMe(n.meID) }

// notification describes the notification of chat id, whose newest
// message is m, for count messages.
func (n *notifier) notification(id string, c chatInfo, m *model.Message, count int) notify.Notification {
	title := c.name
	channel := isChannelID(id)
	if ch := n.channel(id); ch != nil {
		title = ch.Name
	}
	if title == "" {
		title = id
		if i := strings.IndexByte(id, '@'); i > 0 {
			title = id[:i]
			if strings.HasSuffix(id, "@s.whatsapp.net") {
				title = "+" + title
			}
		}
	}
	body := notificationText(m)
	if (c.group || strings.HasSuffix(id, "@g.us")) && m.Sender != "" {
		body = plainText(m.Sender) + ": " + body
	}
	if n.account != "" {
		title += " · " + n.account
	}
	sound := prefOn(n.b, prefNotifySound)
	if c.group || strings.HasSuffix(id, "@g.us") {
		sound = groupSound(n.b)
	}
	footer := ""
	if count > 1 {
		footer = fmt.Sprintf("%d new messages", count)
	}
	if !prefOn(n.b, prefNotifyPreviews) {
		body = "New message"
		if count > 1 {
			body, footer = footer, ""
		}
	}
	img := n.b.Avatar(id)
	if img == nil {
		img = defaultPicture(c.group)
	}
	if privacyNotice(n.prefs()) || c.locked {
		// Privacy mode, or a locked chat (as phones show one): not who,
		// not what.
		title, body, footer, img = appName, "New message", "", defaultPicture(false)
		if count > 1 {
			body = fmt.Sprintf("%d new messages", count)
		}
	}
	return notify.Notification{
		ID:     n.noteID(id),
		Title:  plainText(title),
		Body:   body,
		Footer: footer,
		Image:  img,
		Time:   m.Time,
		Silent: !sound,
		Reply:  !channel && !c.locked, // only a channel's admins post
	}
}

// notificationText is how a notification quotes a message: its text
// without formatting, or what it holds ("📷 Photo").
func notificationText(m *model.Message) string {
	var s string
	switch {
	case m.Kind == model.KindViewOnce:
		s = viewOnceLabel(m)
	case m.LocationRequest:
		s = "📍 Location request"
	case m.Call != nil:
		s = m.Call.Title(m.FromMe)
	case m.Media == model.MediaNone:
		s = m.Text
		if s == "" {
			s = "Message"
		}
	case m.Media == model.MediaVoice:
		s = "🎤 Voice message"
		if m.Duration > 0 {
			s += fmt.Sprintf(" (%d:%02d)", m.Duration/60, m.Duration%60)
		}
	default:
		s = mediaLabel(m)
		if e := mediaEmoji[m.Media]; e != "" {
			s = e + " " + s
		}
	}
	s = displayText(plainText(s))
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400]) + "…"
	}
	return s
}

var mediaEmoji = map[model.Media]string{
	model.MediaImage:       "📷",
	model.MediaVideo:       "🎥",
	model.MediaGIF:         "🎥",
	model.MediaAudio:       "🎵",
	model.MediaDocument:    "📄",
	model.MediaSticker:     "💟",
	model.MediaLocation:    "📍",
	model.MediaContact:     "👤",
	model.MediaPoll:        "📊",
	model.MediaEventInvite: "📅",
	model.MediaStickerPack: "💟",
}

func (n *notifier) updateTooltip() {
	count := 0
	for id, c := range n.chats {
		if c.unread != 0 && !c.archived && !c.locked && !isChannelID(id) {
			count++
		}
	}
	if count == n.unread {
		return
	}
	n.unread = count
	n.tooltip(tooltipText(count))
}

// tooltipText is the tray icon's tooltip with count unread chats.
func tooltipText(count int) string {
	switch count {
	case 0:
		return appName
	case 1:
		return appName + "\n1 unread chat"
	}
	return fmt.Sprintf("%s\n%d unread chats", appName, count)
}

// defaultPicture is the profile picture of chats without one, like the
// window's placeholders in the light theme.
func defaultPicture(group bool) []byte {
	defaultPics.once.Do(func() {
		bg := lightPalette.UserAvatar
		defaultPics.person = encodePNG(icon.Badge(96, bg, icPerson, 0.62, lightPalette.UserAvatarIcon))
		defaultPics.group = encodePNG(icon.Badge(96, lightPalette.GroupAvatar, icGroup, 0.5, lightPalette.GroupAvatarIcon))
	})
	if group {
		return defaultPics.group
	}
	return defaultPics.person
}

var defaultPics struct {
	once          sync.Once
	person, group []byte
}

// reaction shows that someone reacted to a message of yours or to your
// status, as WhatsApp does when Show reaction notifications is on. It
// replaces the chat's notification, like a new message.
func (n *notifier) reaction(e model.ReactionNoticeEvent) {
	if !n.enabled || n.focused() || n.locked != nil && n.locked() || n.quiet != nil && n.quiet() {
		return
	}
	p := n.b
	if e.Status {
		if !prefOn(p, prefNotifyStatus) || !prefOn(p, prefNotifyStatusReact) {
			return
		}
		body := e.Emoji + " Reacted to your status"
		if !prefOn(p, prefNotifyPreviews) || privacyNotice(n.prefs()) {
			body = "New reaction"
		}
		n.show(notify.Notification{ID: n.noteID(statusChatID), Title: plainText(e.From), Body: body,
			Image: defaultPicture(false), Time: e.Time, Silent: !prefOn(p, prefNotifyStatusSound)})
		return
	}
	c, known := n.chats[e.ChatID]
	group := c.group || strings.HasSuffix(e.ChatID, "@g.us")
	key, react, sound := prefNotifyMessages, prefNotifyReactMessages, prefOn(p, prefNotifySound)
	if group {
		key, react, sound = prefNotifyGroups, prefNotifyReactGroups, groupSound(p)
	}
	if !prefOn(p, key) || !prefOn(p, react) || isChannelID(e.ChatID) {
		return
	}
	if known && (c.archived || c.muted && (c.muteUntil.IsZero() || n.now().Before(c.muteUntil))) {
		return
	}
	title := c.name
	if title == "" {
		title = e.From
	}
	what := "your message"
	if e.Msg != nil {
		if t := notificationText(e.Msg); t != "" {
			what = "\u201c" + t + "\u201d"
		}
	}
	body := "Reacted " + e.Emoji + " to " + what
	if group {
		body = e.From + ": " + body
	}
	img := n.b.Avatar(e.ChatID)
	if img == nil {
		img = defaultPicture(group)
	}
	if !prefOn(p, prefNotifyPreviews) {
		body = "New reaction"
	}
	if privacyNotice(n.prefs()) || c.locked {
		title, body, img = appName, "New reaction", defaultPicture(false)
	}
	n.show(notify.Notification{ID: n.noteID(e.ChatID), Title: plainText(title), Body: body, Image: img,
		Time: e.Time, Silent: !sound, Reply: !c.locked})
}
