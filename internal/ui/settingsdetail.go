package ui

import (
	"image"
	"image/color"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/desktop"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// Preferences of the Chats and Account settings (Backend.Pref keys).
const (
	prefTheme     = "theme"      // "light", "dark" or "" (the system's, the default)
	prefClock     = "clock"      // "12", "24" or "" (the system's, the default)
	prefDoodles   = "doodles"    // wallpaper doodles, unless a chat's own theme says (bareWall); on unless "off"
	prefEnterSend = "enter_send" // Enter sends; on unless "off"
	// Archived is a button on the rail instead of the chat list's first
	// row; off unless "on".
	prefArchivedRail = "archived_rail"
	prefSecurityMsg  = "security_notifications"
	// Previews of the links you send, which ask the linked site for its
	// title and picture; on unless "off".
	prefLinkPreviews = "link_previews"
)

// The profile fields that can be edited (settingsState.editing).
const (
	editName = iota + 1
	editAbout
)

// WhatsApp's limits for your name and about.
const (
	maxNameLen  = 25
	maxAboutLen = 139
)

// settingKind is how a settings row is drawn and what clicking it does.
type settingKind int

const (
	setLink    settingKind = iota // runs run; sub is its current value
	setToggle                     // a switch, at the right unless left
	setRadio                      // one of a choice's options
	setInfo                       // read-only; clicking copies sub
	setContact                    // a contact's picture and name
	setAccount                    // an account's picture and name (acct)
	setKeys                       // a keyboard shortcut, drawn by the dialog (shortcutsPanel)
	setCustom                     // w draws it
)

// settingRow is one row of a settings page.
type settingRow struct {
	key        string // names its button (see btn)
	kind       settingKind
	ic         *icon.Icon
	glyph      func(gtx C, col color.NRGBA) D // drawn in ic's place
	title, sub string
	on         bool   // setToggle and setRadio
	left       bool   // setToggle: the switch goes before the title
	id         string // setContact
	acct       *accountRow
	keys       []string // setKeys
	danger     bool
	dim        bool       // greyed, as WhatsApp shows a row with nothing to do
	trailing   *icon.Icon // e.g. a chevron for rows that open a page
	value      string     // before trailing, e.g. "On" for a page's only switch
	run        func()
	w          layout.Widget // setCustom
	// show hides the row while it returns false; nil shows it.
	show func() bool
}

func (r *settingRow) shown() bool { return r.show == nil || r.show() }

// settingsSection is a heading and the settings under it.
type settingsSection struct {
	title string
	rows  []settingRow
	note  string // shown after the rows
	// details says the switches are of one in a section above, not features
	// of their own, for the Extra features page's counts.
	details bool
}

// settingsViews names settings pages for ShowPage (screenshots).
var settingsViews = map[string]struct {
	category int
	sub      string
}{
	"general":       {settingGeneral, ""},
	"profile":       {settingProfile, ""},
	"account":       {settingAccount, ""},
	"privacy":       {settingPrivacy, ""},
	"lastseen":      {settingPrivacy, "lastseen"},
	"blocked":       {settingPrivacy, "blocked"},
	"applockpage":   {settingPrivacy, "applock"},
	"groupprivacy":  {settingPrivacy, "groups"},
	"security":      {settingAccount, "security"},
	"username":      {settingProfile, "username"},
	"accountinfo":   {settingAccount, "accountinfo"},
	"chatsettings":  {settingChats, ""},
	"theme":         {settingChats, "theme"},
	"uploadquality": {settingChats, "uploadquality"},
	"autodlquality": {settingChats, "autodlquality"},
	"autodownload":  {settingChats, "autodownload"},
	"appearance":    {settingAppearance, ""},
	"apptheme":      {settingAppearance, ""},
	"emojistyle":    {settingChats, "emoji"},
	"emojianim":     {settingChats, "emojianim"},
	"notifications": {settingNotifications, ""},
	"notifygroups":  {settingNotifications, "notifygroups"},
	"notifystatus":  {settingNotifications, "notifystatus"},
	"shortcuts":     {settingShortcuts, ""},
	"performance":   {settingPerformance, ""},
	"advanced":      {settingPerformance, "advanced"},
	"stickers":      {settingPerformance, "stickers"},
	"extras":        {settingExtras, ""},
	// With demo accounts: the Account page's list of them, and the
	// pages of the second (always connected) and third (checked).
	"accounts":       {settingAccount, ""},
	"accountmode":    {settingAccount, "acct:accounts/2"},
	"accountcheck":   {settingAccount, "acct:accounts/3"},
	extraSlash:       {settingExtras, extraSlash},
	extraMessages:    {settingExtras, extraMessages},
	extraMedia:       {settingExtras, extraMedia},
	extraScreen:      {settingExtras, extraScreen},
	extraWatch:       {settingExtras, extraWatch},
	"snippets":       {settingExtras, "snippets"},
	"gray":           {settingExtras, "gray"},
	"commands":       {settingExtras, "commands"},
	"bots":           {settingExtras, "bots"},
	"transcripts":    {settingChats, "transcripts"},
	"transcriptlang": {settingChats, "transcriptlang"},
	"translations":   {settingChats, "translations"},
	"translateto":    {settingChats, "translateto"},
	"help":           {settingHelp, ""},
	"videovoice":     {settingMedia, ""},
	"microphone":     {settingMedia, "mic"},
	"storage":        {settingChats, "autodownload"},
}

// openSettings opens a settings category (an index of settingsItems).
func (u *UI) openSettings(k int) {
	s := &u.settings
	u.closeStatusPrivacy()
	if k == settingShortcuts {
		u.openShortcuts()
		return
	}
	s.detail = k + 1
	s.sub = ""
	s.editing = 0
	s.account = u.backend.Account()
	s.detailList.Position = layout.Position{}
	s.stale = true
	s.snippets = nil
}

// openSettingsSub opens a page inside the open category.
func (u *UI) openSettingsSub(sub string) {
	s := &u.settings
	s.sub = sub
	s.detailList.Position = layout.Position{}
	s.stale = true
	s.snippets = nil
	if sub == "snippets" {
		u.loadSnippetSettings()
	}
}

// settingsRows returns the open page's rows. They are listed again only
// when something changed (stale), since prefs are read from the database.
func (u *UI) settingsRows() []settingsSection {
	s := &u.settings
	if s.stale || s.page == nil || u.transcriptPageStale() || u.translatePageStale() {
		s.page, s.stale = u.settingsPage(), false
	}
	return s.page
}

// settingsBack goes up a level: from a page to its category, from a
// category to the list. Editing a profile field is cancelled first.
func (u *UI) settingsBack() {
	s := &u.settings
	if s.sub == "snippets" && s.snippets != nil && s.snippets.editing {
		u.loadSnippetSettings()
		return
	}
	s.stale = true
	switch {
	case s.editing != 0:
		s.editing = 0
	case strings.HasPrefix(s.sub, "knob:"), s.sub == "stickers": // a page of the Advanced page
		u.openSettingsSub("advanced")
	case s.sub == "emojianim":
		u.openSettingsSub("emoji")
	case s.sub == "transcriptlang":
		u.openSettingsSub("transcripts")
	case s.sub == "translateto":
		u.openSettingsSub("translations")
	case s.sub == "commands":
		u.openSettingsSub(extraSlash)
	case s.sub != "":
		u.openSettingsSub("")
	default:
		s.detail = 0
	}
}

// settingsTitle is the header of the open settings page.
func (u *UI) settingsTitle() string {
	s := &u.settings
	if t := settingsSubTitle(s.sub); t != "" {
		return t
	}
	if dir, ok := strings.CutPrefix(s.sub, "acct:"); ok {
		if a := u.accountByDir(dir); a != nil {
			return u.accountTitle(a)
		}
		return "Account"
	}
	return settingsItems[s.detail-1].title
}

// settingsSubTitle names a page inside a category.
func settingsSubTitle(sub string) string {
	switch sub {
	case "lastseen":
		return "Last seen and online"
	case "photo":
		return "Profile picture"
	case "about":
		return "About"
	case "groups":
		return "Groups"
	case "timer":
		return "Default message timer"
	case "blocked":
		return "Blocked contacts"
	case "applock":
		return "App lock"
	case "security":
		return "Security"
	case "username":
		return "Username"
	case "accountinfo":
		return "Request account info"
	case "theme":
		return "Theme"
	case "uploadquality":
		return "Media upload quality"
	case "autodownload":
		return "Media auto-download"
	case "autodlquality":
		return "Auto-download quality"
	case "notifymessages":
		return "Messages"
	case "notifygroups":
		return "Groups"
	case "notifystatus":
		return "Status"
	case extraSlash:
		return "Slash commands"
	case extraMessages:
		return "Messages"
	case extraMedia:
		return "Media"
	case extraScreen:
		return "Screen privacy"
	case extraWatch:
		return "Smartwatch and remote"
	case "gray":
		return "Ethically gray features"
	case "commands":
		return "Your commands"
	case "bots":
		return "Bot builder"
	case "snippets":
		return "Snippets"
	case "transcripts":
		return "Transcripts"
	case "transcriptlang":
		return "Transcript language"
	case "translations":
		return "Translations"
	case "translateto":
		return "Translate to"
	case "advanced":
		return "Advanced"
	case "emoji":
		return "Emoji style"
	case "stickers":
		return "Stickers"
	case "emojianim":
		return "Animated emojis"
	case "camera":
		return "Camera"
	case "mic":
		return "Microphone"
	case "speaker":
		return "Speakers"
	}
	if k := knobNamed(strings.TrimPrefix(sub, "knob:")); k != nil {
		return k.title
	}
	return ""
}

// settingsPage lists the settings of the open page.
func (u *UI) settingsPage() []settingsSection {
	s := &u.settings
	if dir, ok := strings.CutPrefix(s.sub, "acct:"); ok {
		if u.accountByDir(dir) != nil {
			return u.accountPage(dir)
		}
		s.sub = "" // logged out meanwhile
		return u.accountSettings()
	}
	if s.sub != "" {
		return u.settingsSubPage(s.sub)
	}
	return u.categoryPage(s.detail - 1)
}

// settingsSubPage lists the settings of a page inside a category.
func (u *UI) settingsSubPage(sub string) []settingsSection {
	if key, ok := strings.CutPrefix(sub, "knob:"); ok {
		return u.knobSettings(key)
	}
	switch sub {
	case "lastseen", "photo", "about", "groups":
		return u.privacyChoices(sub)
	case "timer":
		return u.timerChoices()
	case "blocked":
		return u.blockedContacts()
	case "applock":
		return u.appLockSettings()
	case "security":
		return u.securitySettings()
	case "username":
		return u.usernameSettings()
	case "accountinfo":
		return u.accountInfoSettings()
	case extraSlash:
		return u.slashSettings()
	case extraMessages:
		return u.extraMessageSettings()
	case extraMedia:
		return u.extraMediaSettings()
	case extraScreen:
		return u.privacyExtras()
	case extraWatch:
		return u.remoteSettings()
	case "gray":
		return u.graySettings()
	case "commands":
		return u.userCommandSettings()
	case "bots":
		return u.botSettings()
	case "snippets":
		return u.snippetSettingsRows()
	case "transcripts":
		return u.transcriptSettings()
	case "transcriptlang":
		return u.transcriptLangSettings()
	case "translations":
		return u.translationSettings()
	case "translateto":
		return u.translateToSettings()
	case "advanced":
		return u.advancedSettings()
	case "emoji":
		return u.emojiStyleSettings()
	case "stickers":
		return u.stickerSettings()
	case "emojianim":
		return u.emojiPlaceSettings()
	case "theme":
		t := u.backend.Pref(prefTheme)
		return []settingsSection{{rows: []settingRow{
			{key: "light", kind: setRadio, title: themeNames["light"], on: t == "light", run: func() { u.setTheme("light") }},
			{key: "dark", kind: setRadio, title: themeNames["dark"], on: t == "dark", run: func() { u.setTheme("dark") }},
			{key: "system", kind: setRadio, title: themeNames[""], on: t != "light" && t != "dark", run: func() { u.setTheme("") }},
		}}}
	case "uploadquality":
		return u.uploadQuality()
	case "autodownload":
		return u.autoDownloads()
	case "autodlquality":
		return u.autoQuality()
	case "notifymessages", "notifygroups", "notifystatus":
		return u.notifySettings(sub)
	case "camera", "mic", "speaker":
		return u.deviceChoices(sub)
	}
	return nil
}

// categoryPage lists the settings of category k's own page.
func (u *UI) categoryPage(k int) []settingsSection {
	b := u.backend
	pref := func(key, title, sub string) settingRow {
		on := prefOn(b, key)
		return settingRow{key: key, kind: setToggle, title: title, sub: sub, on: on, run: func() { setPref(b, key, !on) }}
	}
	switch k {
	case settingMedia:
		return u.mediaSettings()
	case settingNotifications:
		kind := func(sub, key string, ic *icon.Icon) settingRow {
			v := "Off"
			if prefOn(b, key) {
				v = "On"
			}
			return settingRow{key: sub, ic: ic, title: settingsSubTitle(sub), sub: v,
				trailing: icChevronRight, run: func() { u.openSettingsSub(sub) }}
		}
		return []settingsSection{
			{rows: []settingRow{
				kind("notifymessages", prefNotifyMessages, icBubble),
				kind("notifygroups", prefNotifyGroups, icGroupsLine),
				func() settingRow {
					r := kind("notifystatus", prefNotifyStatus, nil)
					r.glyph = func(gtx C, col color.NRGBA) D { return statusIcon(gtx, 24, col, false) }
					return r
				}(),
			}},
			{rows: []settingRow{pref(prefNotifyPreviews, "Show previews", "Preview message text inside message notifications."),
				{key: prefOutSound, kind: setToggle, title: "Play sound for outgoing messages", on: b.Pref(prefOutSound) == "on",
					run: func() {
						v := "on"
						if b.Pref(prefOutSound) == "on" {
							v = ""
						}
						b.SetPref(prefOutSound, v)
					}},
			}},
		}
	case settingGeneral:
		return u.generalSettings(pref)
	case settingProfile:
		return u.profileSettings()
	case settingAccount:
		return u.accountSettings()
	case settingPrivacy:
		return u.privacySettings()
	case settingChats:
		secs := []settingsSection{
			{title: "Display", rows: []settingRow{
				{key: "theme", title: "Theme", sub: u.themeSummary(),
					trailing: icChevronRight, run: u.openThemeDialog},
				{key: prefClock, title: "Time format", sub: clockNames[b.Pref(prefClock)],
					trailing: icChevronRight, run: u.openClockDialog},
				{key: "chattheme", title: "Default chat theme",
					trailing: icChevronRight, run: func() { u.openChatTheme(nil) }},
				{key: prefEmojiStyle, title: "Emoji style", sub: emojiStyles[emojiStyle()].title,
					trailing: icChevronRight, run: func() { u.openSettingsSub("emoji") }},
				{key: prefArchivedRail, kind: setToggle, title: "Archived in the sidebar",
					sub: "Above your profile picture instead of at the top of the chat list", on: u.rail.archive,
					run: func() {
						if on := !u.rail.archive; setExtra(b, prefArchivedRail, on) {
							u.rail.archive = on
						}
					}},
			}},
			{title: "Chat settings", rows: []settingRow{
				{key: "uploadquality", title: "Media upload quality",
					trailing: icChevronRight, run: func() { u.openSettingsSub("uploadquality") }},
				{key: "autodlquality", title: "Auto-download quality", sub: autoQualityLabel(b),
					trailing: icChevronRight, run: func() { u.openSettingsSub("autodlquality") }},
				{key: "autodownload", title: "Media auto-download",
					trailing: icChevronRight, run: func() { u.openSettingsSub("autodownload") }},
				{key: prefEmojiReplace, kind: setToggle, title: "Replace text with emoji",
					sub: "Emoji will replace specific text as you type", on: prefOn(b, prefEmojiReplace),
					run: func() {
						v := "off"
						if !prefOn(b, prefEmojiReplace) {
							v = "on"
						}
						b.SetPref(prefEmojiReplace, v)
					}},
				{key: prefEnterSend, kind: setToggle, title: "Enter is send", sub: "Enter key will send your message",
					on: prefOn(b, prefEnterSend), run: func() { u.setEnterSend(!prefOn(b, prefEnterSend)) }},
			}},
		}
		if rows := u.transcriptRows(); rows != nil {
			secs = append(secs, settingsSection{title: "Voice messages", rows: rows})
		}
		if rows := u.translationRows(); rows != nil {
			secs = append(secs, settingsSection{title: "Translations", rows: rows})
		}
		return secs
	case settingAppearance:
		return []settingsSection{{title: "Palette", rows: u.schemeRows()},
			{title: "App theme color", rows: []settingRow{{key: "accent", kind: setCustom, w: u.accentRows()}}}}
	case settingShortcuts:
		return shortcutSettings(prefOn(b, prefEnterSend))
	case settingPerformance:
		return u.perfSettingsPage()
	case settingExtras:
		return u.extrasSettings()
	case settingHelp:
		return u.helpSettings()
	}
	return nil
}

func (u *UI) generalSettings(pref func(key, title, sub string) settingRow) []settingsSection {
	sec := settingsSection{title: "Startup and close"}
	h := u.host
	if h != nil && h.tray && h.o.Relaunch != nil {
		on := desktop.StartAtLogin()
		sec.rows = append(sec.rows, settingRow{
			key: "login", kind: setToggle, on: on,
			title: "Start " + appName + " at login",
			sub:   "Open in the background when you sign in, so messages notify you",
			run: func() {
				args := append(append([]string(nil), h.o.Relaunch...), "-background")
				if err := desktop.SetStartAtLogin(!on, args); err != nil {
					u.toast("Couldn't change the startup setting.")
				}
			},
		})
	}
	if h != nil && h.tray {
		sec.rows = append(sec.rows, pref(prefBackground, "Keep running in the background",
			"Closing the window keeps "+appName+" in the notification area, so messages still notify you"))
	}
	if len(sec.rows) == 0 {
		sec.note = "Closing the window quits " + appName + " on this system."
	}
	secs := []settingsSection{sec, {title: "Font size",
		rows: []settingRow{{key: "zoom", kind: setCustom, w: u.zoomField, run: u.openZoomMenu}},
		note: "Use " + shortcutMod() + " + / - to increase or decrease text size"}}
	if u.canClaimLinks() {
		secs = append(secs, u.linkSettings())
	}
	return secs
}

// linkSettings is the WhatsApp links section: whether whatsapp: links
// (wa.me's "Continue to chat", group invites) open here (applink.go).
func (u *UI) linkSettings() settingsSection {
	sub := "Open chat and group links from websites here instead of in WhatsApp"
	if u.linksHere() {
		sub = "On: WhatsApp links open in " + appName
	}
	return settingsSection{title: "WhatsApp links", rows: []settingRow{{
		key: "links", ic: icLink, title: "Open WhatsApp links in " + appName, sub: sub,
		trailing: icOpenInNew, run: u.claimLinks,
	}}}
}

// profileSettings is the Profile page: your picture, name, about and
// phone number.
func (u *UI) profileSettings() []settingsSection {
	s := &u.settings
	a := s.account
	photo := settingsSection{rows: []settingRow{
		{key: "bigphoto", kind: setCustom, w: func(gtx C) D {
			return layout.Inset{Top: 12, Bottom: 16}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.N.Layout(gtx, func(gtx C) D {
					return clickable(gtx, u.btn("settings:bigphoto"), func(gtx C) D {
						return u.avatar(gtx, u.meID, u.meName(), false, 200)
					})
				})
			})
		}, run: func() {
			// WhatsApp's menu on the picture, in place of rows under it.
			u.ctx = ctxMenu{kind: ctxMyPhoto, at: u.mouse}
		}},
	}}
	name := a.Name
	if name == "" {
		name = u.me
	}
	field := func(which int, key, value, hint string) settingRow {
		if s.editing == which {
			return settingRow{key: key, kind: setCustom, w: u.profileEditor}
		}
		title := value
		if title == "" {
			title = hint
		}
		return settingRow{key: key, title: title, trailing: icEdit, run: func() {
			s.editing = which
			s.editor.SingleLine, s.editor.Submit = true, true
			s.editor.MaxLen = maxNameLen
			if which == editAbout {
				s.editor.MaxLen = maxAboutLen
			}
			s.editor.SetText(value)
			n := s.editor.Len()
			s.editor.SetCaret(n, n)
			u.requestFocus(&s.editor)
		}}
	}
	secs := []settingsSection{
		photo,
		{title: "About", rows: []settingRow{field(editAbout, "about", a.About, "Add a few words about you")}},
		{title: "Name", rows: []settingRow{field(editName, "name", name, "Add your name")},
			note: "This is not your username or PIN. This name will be visible to your WhatsApp contacts."},
	}
	if a.Phone != "" {
		phone := u.settingInfoRow("phone", a.Phone, "")
		phone.trailing = icCopy // WhatsApp's copy button
		secs = append(secs, settingsSection{title: "Phone", rows: []settingRow{phone}})
	}
	if a.Username != "" {
		// After Name, as WhatsApp lists it, with its own page.
		at := func(gtx C, col color.NRGBA) D { return u.label(22, "@", col, labelOpts{maxLines: 1}).Layout(gtx) }
		user := settingsSection{title: "Reserved Username", rows: []settingRow{{key: "username", glyph: at,
			title: a.Username, trailing: icChevronRight, run: func() { u.openSettingsSub("username") }}}}
		secs = append(secs[:3], append([]settingsSection{user}, secs[3:]...)...)
	}
	return secs
}

// profileEditor is the name or about being edited, with a tick to save.
func (u *UI) profileEditor(gtx C) D {
	p := u.pal
	s := &u.settings
	return layout.Inset{Left: 29.5, Right: 22, Top: 4, Bottom: 8}.Layout(gtx, func(gtx C) D {
		d := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				ed := u.editor(&s.editor, "")
				ed.TextSize = 17
				ed.Color = p.Text
				return layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, ed.Layout)
			}),
			layout.Rigid(func(gtx C) D {
				left := s.editor.MaxLen - s.editor.Len()
				return layout.Inset{Left: 8, Right: 4}.Layout(gtx, u.label(14, strconv.Itoa(left), p.TextSecondary).Layout)
			}),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &s.save, icTick, 40, 24, p.Icon) }),
		)
		h := max(1, gtx.Dp(2))
		fillRect(gtx, image.Rect(0, d.Size.Y-h, d.Size.X, d.Size.Y), p.Green)
		return d
	})
}

// saveProfileField saves the field being edited.
func (u *UI) saveProfileField() {
	s := &u.settings
	v := trimSpace(s.editor.Text())
	switch s.editing {
	case editName:
		if v == "" {
			u.toast("Your name can't be empty.")
			return
		}
		if v != s.account.Name {
			u.backend.SetProfileName(v)
			s.account.Name, u.me = v, v
		}
	case editAbout:
		if v != s.account.About {
			u.backend.SetAbout(v)
			s.account.About = v
		}
	}
	s.editing = 0
	s.stale = true
}

// pickProfilePhoto asks for a picture to use as your profile picture.
func (u *UI) pickProfilePhoto() {
	s := &u.settings
	if s.picking {
		return
	}
	if s.picked == nil {
		s.picked = make(chan string, 1)
	}
	s.picking = true
	notify, picked := u.images.invalidate, s.picked
	go func() {
		paths, err := filepick.Open("Choose a profile picture", false,
			filepick.Filter{Name: "Pictures", Exts: []string{"jpg", "jpeg", "png", "webp"}})
		path := ""
		if err == nil && len(paths) > 0 {
			path = paths[0]
		}
		picked <- path
		if notify != nil {
			notify()
		}
	}()
}

// updateProfilePhoto takes the picture the Open dialog returned.
func (u *UI) updateProfilePhoto() {
	s := &u.settings
	select {
	case path := <-s.picked:
		s.picking = false
		if path != "" {
			u.backend.SetProfilePhoto(path)
		}
	default:
	}
}

// settingInfoRow shows a value that can't be changed here; clicking copies it.
func (u *UI) settingInfoRow(key, title, sub string) settingRow {
	v := sub
	if v == "" {
		v = title
	}
	return settingRow{key: key, kind: setInfo, title: title, sub: sub, run: func() {
		u.pendingCopy = v
		u.toast("Copied")
	}}
}

// accountSettings is the Account page.
func (u *UI) accountSettings() []settingsSection {
	a := u.settings.account
	var info []settingRow
	if a.Phone != "" {
		info = append(info, u.settingInfoRow("phone", "Phone number", a.Phone))
	}
	if a.LID != "" {
		info = append(info, u.settingInfoRow("lid", "Linked ID (LID)", a.LID))
	}
	if !a.Linked.IsZero() {
		info = append(info, u.settingInfoRow("linked", "Linked on", a.Linked.Format("2 January 2006, "+daytime.Layout())))
	}
	info = append(info, u.settingInfoRow("device", "This device", appName+" on "+osName()))
	secs := []settingsSection{{rows: []settingRow{
		{key: "security", title: "Security notifications", trailing: icChevronRight, run: func() { u.openSettingsSub("security") }},
		{key: "accountinfo", title: "Request account info", trailing: icChevronRight, run: func() { u.openSettingsSub("accountinfo") }},
		{key: "deleteaccount", title: "How to delete my account", trailing: icChevronRight, run: func() { u.openLink(deleteAccountHelp) }},
	}}}
	secs = append(secs, u.accountsSection()...)
	return append(secs, settingsSection{title: "Account info", rows: info})
}

func osName() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	}
	return runtime.GOOS
}

// whoLabel names a privacy value.
func whoLabel(v string) string {
	switch v {
	case model.WhoEveryone:
		return "Everyone"
	case model.WhoContacts:
		return "My contacts"
	case model.WhoContactsExcept:
		return "My contacts except…"
	case model.WhoNobody:
		return "Nobody"
	case model.WhoSameAsLastSeen:
		return "Same as last seen"
	}
	return "Not loaded yet"
}

// timerLabel names a disappearing messages timer.
func timerLabel(d time.Duration) string {
	switch {
	case d <= 0:
		return "Off"
	case d%(24*time.Hour) == 0:
		if n := int(d / (24 * time.Hour)); n != 1 {
			return strconv.Itoa(n) + " days"
		}
		return "24 hours"
	case d%time.Hour == 0:
		return strconv.Itoa(int(d/time.Hour)) + " hours"
	}
	return d.String()
}

// privacySettings is the Privacy page.
func (u *UI) privacySettings() []settingsSection {
	a := u.settings.account
	link := func(sub, title, value string) settingRow {
		return settingRow{key: sub, title: title, sub: value, trailing: icChevronRight, run: func() { u.openSettingsSub(sub) }}
	}
	rr := a.Privacy[model.PrivacyReadReceipts]
	receipts := settingRow{key: "receipts", kind: setToggle, on: rr != model.WhoNobody && rr != "",
		title: "Read receipts",
		sub:   "If turned off, you won't send or receive read receipts. Read receipts are always sent for group chats.",
		run: func() {
			if rr == "" {
				u.toast("Privacy settings haven't loaded yet.")
				return
			}
			v := model.WhoNobody
			if rr == model.WhoNobody {
				v = model.WhoEveryone
			}
			u.setPrivacy(model.PrivacyReadReceipts, v)
		}}
	timer := "Unknown" // WhatsApp sends it only when a device is linked
	if a.TimerKnown {
		timer = timerLabel(a.DefaultTimer)
	}
	blocked := "Not loaded yet"
	if a.BlockedKnown {
		blocked = "None"
		if n := len(a.Blocked); n > 0 {
			blocked = strconv.Itoa(n)
		}
	}
	return []settingsSection{
		{title: "Who can see my personal info", rows: []settingRow{
			link("lastseen", "Last seen and online", whoLabel(a.Privacy[model.PrivacyLastSeen])),
			link("photo", "Profile picture", whoLabel(a.Privacy[model.PrivacyPhoto])),
			link("about", "About", whoLabel(a.Privacy[model.PrivacyAbout])),
			{key: "statusprivacy", title: "Status", sub: chosenAudienceTitle(u.backend.StatusPrivacy()),
				trailing: icChevronRight, run: u.openStatusPrivacy},
			receipts,
		}},
		{title: "Disappearing messages", rows: []settingRow{link("timer", "Default message timer", timer)},
			note: "Start new chats with disappearing messages set to your timer."},
		{rows: []settingRow{
			link("groups", "Groups", whoLabel(a.Privacy[model.PrivacyGroups])),
			link("blocked", "Blocked contacts", blocked),
			{key: "applock", title: "App lock", sub: "Require password to unlock " + appName,
				trailing: icChevronRight, run: func() { u.openSettingsSub("applock") }},
		}},
		{title: "Advanced", rows: []settingRow{{key: "defense", kind: setToggle,
			on:    a.Privacy[model.PrivacyDefense] == "on_standard",
			title: "Block unknown account messages",
			sub: "To protect your account and improve device performance, WhatsApp will block messages from unknown " +
				"accounts if they exceed a certain volume.",
			run: func() {
				cur := a.Privacy[model.PrivacyDefense]
				if cur == "" {
					u.toast("Privacy settings haven't loaded yet.")
					return
				}
				v := "on_standard"
				if cur == "on_standard" {
					v = "off"
				}
				u.setPrivacy(model.PrivacyDefense, v)
			}}, {key: "linkpreviews", kind: setToggle,
			on:    !prefOn(u.backend, prefLinkPreviews),
			title: "Turn off link previews",
			sub: "To help protect your IP address from being inferred by third-party websites, previews for " +
				"the links you share in chats will no longer be generated.",
			run: func() {
				v := "off"
				if !prefOn(u.backend, prefLinkPreviews) {
					v = "on"
				}
				u.backend.SetPref(prefLinkPreviews, v)
			}}}},
	}
}

// chosenAudienceTitle names the chosen audience.
func chosenAudienceTitle(p *model.StatusPrivacy) string {
	if p == nil {
		return "Not loaded yet"
	}
	return audienceTitle(p, p.Audience, slices.IndexFunc(p.Lists, func(l model.StatusList) bool { return l.ID == p.ListID }))
}

// setPrivacy changes a privacy setting, showing the new value right away.
func (u *UI) setPrivacy(key, v string) {
	a := u.settings.account
	p := make(map[string]string, len(a.Privacy)+1)
	for k, v := range a.Privacy {
		p[k] = v
	}
	p[key] = v
	a.Privacy = p
	u.backend.SetPrivacy(key, v)
}

// privacyChoices is the page of one privacy setting's options.
func (u *UI) privacyChoices(sub string) []settingsSection {
	a := u.settings.account
	choices := func(title, key string, values ...string) settingsSection {
		cur := a.Privacy[key]
		sec := settingsSection{title: title}
		var opts []string
		for _, v := range values {
			opts = append(opts, v)
			if v == model.WhoContacts && key != model.PrivacyOnline {
				// Listed as WhatsApp lists it; its exceptions are chosen
				// on the phone, so it's greyed here until chosen there.
				opts = append(opts, model.WhoContactsExcept)
			}
		}
		for _, v := range opts {
			r := settingRow{key: key + ":" + v, kind: setRadio, title: whoLabel(v), on: cur == v}
			if v == model.WhoContactsExcept {
				r.sub, r.dim = "Choose the exceptions on your phone", cur != v
			} else {
				r.run = func() { u.setPrivacy(key, v) }
			}
			sec.rows = append(sec.rows, r)
		}
		return sec
	}
	switch sub {
	case "lastseen":
		online := choices("Who can see when I'm online", model.PrivacyOnline, model.WhoEveryone, model.WhoSameAsLastSeen)
		online.note = "If you don't share when you were last seen or online, you won't be able to see when other people were last seen or online."
		return []settingsSection{
			choices("Who can see my last seen", model.PrivacyLastSeen, model.WhoEveryone, model.WhoContacts, model.WhoNobody),
			online,
		}
	case "photo":
		return []settingsSection{choices("Who can see my profile picture", model.PrivacyPhoto,
			model.WhoEveryone, model.WhoContacts, model.WhoNobody)}
	case "about":
		return []settingsSection{choices("Who can see my About", model.PrivacyAbout,
			model.WhoEveryone, model.WhoContacts, model.WhoNobody)}
	case "groups":
		sec := choices("Who can add me to groups", model.PrivacyGroups, model.WhoEveryone, model.WhoContacts)
		sec.note = "Admins who can't add you to a group will have the option of inviting you privately instead.\n\n" +
			"This setting doesn't apply to community announcement groups. If you're added to a community, " +
			"you'll always be added to a community announcement group."
		return []settingsSection{sec}
	}
	return nil
}

// timerChoices is the Default message timer page.
func (u *UI) timerChoices() []settingsSection {
	a := u.settings.account
	sec := settingsSection{title: "Start new chats with disappearing messages",
		note: "When turned on, all new one-to-one chats you start will begin with disappearing messages set to this " +
			"timer. Your existing chats aren't affected."}
	for _, d := range []time.Duration{0, 24 * time.Hour, 7 * 24 * time.Hour, 90 * 24 * time.Hour} {
		sec.rows = append(sec.rows, settingRow{key: "timer:" + d.String(), kind: setRadio, title: timerLabel(d),
			on: a.TimerKnown && a.DefaultTimer == d, run: func() {
				a.DefaultTimer, a.TimerKnown = d, true
				u.backend.SetDefaultTimer(d)
			}})
	}
	return []settingsSection{sec}
}

// blockedContacts lists blocked contacts; clicking one offers to unblock.
func (u *UI) blockedContacts() []settingsSection {
	a := u.settings.account
	sec := settingsSection{note: "Blocked contacts can no longer call you or send you messages."}
	// WhatsApp Web's Add blocked contact, first.
	sec.rows = append(sec.rows, settingRow{key: "blocked:add", kind: setLink, ic: icPersonAdd, title: "Add blocked contact",
		run: u.openBlockPicker})
	switch {
	case !a.BlockedKnown:
		sec.note = "Blocked contacts haven't loaded yet. They load once you're connected."
	case len(a.Blocked) == 0:
		sec.note = "No blocked contacts yet. " + sec.note
	}
	for _, c := range a.Blocked {
		sub := c.About
		if c.Inactive {
			sub = "Inactive" // WhatsApp's badge for an account no longer in use
		}
		sec.rows = append(sec.rows, settingRow{key: "blocked:" + c.ID, kind: setContact, id: c.ID, title: c.Name, sub: sub,
			trailing: icClose, // WhatsApp's × unblocks
			run: func() {
				u.confirm("Unblock "+c.Name+"?", "",
					dialogButton{label: "Unblock", primary: true, run: func() { u.backend.SetBlocked(c.ID, false) }})
			}})
	}
	return []settingsSection{sec}
}

// openBlockPicker picks contacts to block.
func (u *UI) openBlockPicker() {
	u.openContactPicker()
	u.dialog.toBlock = true
}

// confirmBlockPicked asks before blocking the people picked, then blocks
// them.
func (u *UI) confirmBlockPicked(ids []string) {
	name := itoa(len(ids)) + " contacts"
	if len(ids) == 1 {
		name = u.contactName(ids[0])
	}
	u.confirm("Block "+name+"?", "Blocked contacts will no longer be able to call you or send you messages.",
		dialogButton{label: "Block", danger: true, run: func() {
			for _, id := range ids {
				u.backend.SetBlocked(id, true)
			}
		}})
}

// themeNames names the values of prefTheme.
var themeNames = map[string]string{"": "System default", "light": "Light", "dark": "Dark"}

// openThemeDialog picks the app's theme in WhatsApp's dialog: Light,
// Dark or System default, applied on OK.
func (u *UI) openThemeDialog() {
	values := []string{"light", "dark", ""}
	d := &u.dialog
	u.confirm("Theme", "", dialogButton{label: "OK", primary: true, run: func() { u.setTheme(values[d.choice]) }})
	d.choices = []string{themeNames["light"], themeNames["dark"], themeNames[""]}
	d.choice = 2
	if i := slices.Index(values, u.backend.Pref(prefTheme)); i >= 0 {
		d.choice = i
	}
}

// themeSummary is what the Theme row says: the theme chosen.
func (u *UI) themeSummary() string { return themeNames[u.backend.Pref(prefTheme)] }

// clockNames names the values of prefClock.
var clockNames = map[string]string{"": "System default", "12": "12-hour", "24": "24-hour"}

// openClockDialog picks how times are written, the way the theme is picked.
func (u *UI) openClockDialog() {
	values := []string{"12", "24", ""}
	d := &u.dialog
	u.confirm("Time format", "", dialogButton{label: "OK", primary: true, run: func() { u.setClock(values[d.choice]) }})
	d.choices = []string{clockNames["12"] + " (9:05 PM)", clockNames["24"] + " (21:05)", clockNames[""]}
	d.choice = 2
	if i := slices.Index(values, u.backend.Pref(prefClock)); i >= 0 {
		d.choice = i
	}
}

// setClock remembers the clock ("12", "24" or "" for the system's) and
// writes times by it.
func (u *UI) setClock(c string) {
	u.backend.SetPref(prefClock, c)
	u.readClock()
	u.settings.stale = true
}

// systemDark asks the system for its theme (tests pin it).
var systemDark = desktop.SystemDark

// setTheme remembers the theme ("light", "dark" or "" for the system's)
// and switches the palette to it.
func (u *UI) setTheme(t string) {
	u.backend.SetPref(prefTheme, t)
	u.applyTheme()
}

// applyTheme switches the palette to the chosen theme. The system's is
// read again each time, so it is also called when the window gets focus,
// to follow a change made while the app ran. A system that doesn't say
// gets the dark theme, which was the app's own default.
func (u *UI) applyTheme() {
	dark := true
	switch u.backend.Pref(prefTheme) {
	case "light":
		dark = false
	case "dark":
	default:
		if d, ok := systemDark(); ok {
			dark = d
		}
	}
	a, s, sa := u.backend.Pref(prefAccent), u.backend.Pref(prefScheme), u.backend.Pref(prefSchemeAccent)
	if dark != u.dark || u.pal == nil || a != u.accent || s != u.scheme || sa != u.schemeAccent {
		u.accent, u.scheme, u.schemeAccent = a, s, sa
		u.SetDark(dark)
	}
}

// setEnterSend makes Enter send (and Shift+Enter add a line), or Enter
// add a line (and Ctrl+Enter send).
func (u *UI) setEnterSend(on bool) {
	setPref(u.backend, prefEnterSend, on)
	u.conv.composer.Submit = on
}

// shortcutMod names the shortcut key: Cmd on macOS, Ctrl elsewhere.
func shortcutMod() string {
	if runtime.GOOS == "darwin" {
		return "Cmd"
	}
	return "Ctrl"
}

// shortcutSettings lists the keyboard shortcuts the app handles.
func shortcutSettings(enterSend bool) []settingsSection {
	mod := shortcutMod()
	k := func(title string, keys ...string) settingRow {
		return settingRow{key: "key:" + title, kind: setKeys, title: title, keys: keys}
	}
	send, line := k("Send message", "Enter"), k("New line", "Shift", "Enter")
	if !enterSend {
		send, line = k("Send message", mod, "Enter"), k("New line", "Enter")
	}
	return []settingsSection{
		{title: "Moving around", rows: []settingRow{
			k("Next button, field or row", "Tab"),
			k("Previous button, field or row", "Shift", "Tab"),
			k("Press the focused button, open the focused chat or message menu", "Enter"),
			k("Move along the chat list, a chat's messages or a menu", "↑", "↓"),
			k("First chat or message", "Home"),
			k("Last chat or message", "End"),
			k("Open the focused chat's or message's menu", "Shift", "F10"),
			k("Back to the composer from a message", "Esc"),
			k("Next part of the window: chat list, messages, composer", "F6"),
			k("Newest message of the chat", mod, "Alt", "↑"),
		}},
		{title: "Chats", rows: []settingRow{
			k("Mark as unread", mod, "Alt", "Shift", "U"),
			k("Mute", mod, "Alt", "Shift", "M"),
			k("Archive chat", mod, "Alt", "Shift", "E"),
			k("Pin chat", mod, "Alt", "Shift", "P"),
			k("Search", mod, "Alt", "/"),
			k("Search chat", mod, "Shift", "F"),
			k("New chat", mod, "Alt", "N"),
			k("Next chat", mod, "Alt", "Shift", "]"),
			k("Previous chat", mod, "Alt", "Shift", "["),
			k("Close chat", "Esc"),
			k("New group", mod, "Alt", "Shift", "N"),
			k("Profile and About", mod, "Alt", "P"),
			k("Settings", mod, "Alt", ","),
			k("Emoji panel", mod, "Alt", "E"),
			k("GIF panel", mod, "Alt", "G"),
			k("Sticker panel", mod, "Alt", "S"),
			k("Lock app", mod, "Alt", "L"),
			k("Open chat info", "Alt", "I"),
			k("Block chat", mod, "Shift", "B"),
			k("Reply", "Alt", "R"),
			k("Reply privately", mod, "Alt", "R"),
			k("Forward", mod, "Alt", "D"),
			k("Star message", "Alt", "8"),
			k("Open attachment dropdown", "Alt", "A"),
			k("Start PTT recording", mod, "Alt", "Shift", "R"),
			k("Pause PTT recording", "Alt", "P"),
			k("Send PTT", mod, "Enter"),
			k("Edit last message", mod, "↑"),
		}},
		{title: "Also in " + appName, rows: []settingRow{
			k("New chat", mod, "N"),
			k("New group", mod, "Shift", "N"),
			k("Search chats", mod, "F"),
			k("Next chat", mod, "Tab"),
			k("Previous chat", mod, "Shift", "Tab"),
			k("Open the first to ninth chat", mod, "1…9"),
			k("Emoji picker", mod, "Shift", "E"),
			k("Settings", mod, ","),
			k("Profile", mod, "P"),
		}},
		{title: "Composer", rows: []settingRow{
			send, line,
			k("Schedule message", mod, "Shift", "Enter"),
			k("The send button's menu, with the button focused: Schedule message, View once", "Shift", "F10"),
			k("Bold", mod, "B"),
			k("Italic", mod, "I"),
			k("Strikethrough", mod, "Shift", "X"),
			k("Monospace", mod, "Shift", "M"),
			k("Paste files or a picture", mod, "V"),
		}},
		{title: "Messages", rows: []settingRow{
			k("Copy selected text", mod, "C"),
			k("Select all of a message's text", mod, "A"),
		}},
		{title: "Photos and videos", rows: []settingRow{
			k("Previous", "←"),
			k("Next", "→"),
			k("Play or pause a video", "Space"),
		}},
		{title: "Photo editor", rows: []settingRow{
			k("Undo", mod, "Z"),
			k("Delete the selected drawing or text", "Delete"),
		}},
		{title: "Everywhere", rows: []settingRow{
			k("Close a menu, dialog, panel or reply, then the search, then the chat", "Esc"),
			k("Show or hide the chat list", mod, "Shift", "L"),
			k("Turn privacy mode on or off (Extra features)", mod, "Shift", "P"),
			k("Zoom in", mod, "+"),
			k("Zoom out", mod, "-"),
			k("Reset zoom", mod, "0"),
		}},
	}
}

// Links of the Help page.
const (
	helpCentreURL = "https://faq.whatsapp.com/"
	issuesURL     = "https://github.com/Chomosuke9/WazzapClients/issues"
	sourceURL     = "https://github.com/Chomosuke9/WazzapClients"
	legalURL      = "https://www.whatsapp.com/legal/"
)

func (u *UI) helpSettings() []settingsSection {
	link := func(key string, ic *icon.Icon, title, sub, url string) settingRow {
		return settingRow{key: key, ic: ic, title: title, sub: sub, trailing: icOpenInNew, run: func() { openURL(url) }}
	}
	return []settingsSection{
		{title: "Help", rows: []settingRow{
			link("faq", icHelp, "Help centre", "Get help with WhatsApp", helpCentreURL),
			link("issues", icBubble, "Report a problem", "Tell us about a bug in "+appName, issuesURL),
		}},
		{title: "About", rows: append(u.updateRows(),
			link("source", icLink, "Source code", "github.com/Chomosuke9/WazzapClients", sourceURL),
			link("legal", icDocument, "Terms and Privacy Policy", "WhatsApp's terms apply to your account", legalURL),
		), note: appName + " is an unofficial WhatsApp client. It isn't made by or affiliated with WhatsApp or Meta."},
	}
}

// layoutSettingsDetail draws an open settings page: a header with a back
// arrow, then its rows under their headings.
func (u *UI) layoutSettingsDetail(gtx C) D {
	p := u.pal
	s := &u.settings
	if s.sub == "snippets" && s.snippets != nil && !s.snippets.editing {
		for {
			if _, ok := s.snippets.search.Update(gtx); !ok {
				break
			}
		}
		if q := s.snippets.search.Text(); q != s.snippets.query {
			s.snippets.query = q
			s.stale = true
		}
	}
	if s.back.Clicked(gtx) {
		u.settingsBack()
		if s.detail == 0 {
			return u.layoutSettingsList(gtx)
		}
	}
	if s.editing != 0 {
		for {
			ev, ok := s.editor.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				u.saveProfileField()
			}
		}
		if s.save.Clicked(gtx) {
			u.saveProfileField()
		}
	}
	// Clicks run first, then the page is listed again with their effect.
	for _, sec := range u.settingsRows() {
		for _, r := range sec.rows {
			if r.run != nil && r.shown() && u.btn("settings:"+r.key).Clicked(gtx) {
				r.run()
				s.stale = true
			}
		}
	}
	if s.detail == 0 {
		return u.layoutSettingsList(gtx)
	}
	type row struct {
		heading string
		note    string
		r       *settingRow
	}
	var rows []row
	for i, sec := range u.settingsRows() {
		if sec.title != "" {
			rows = append(rows, row{heading: sec.title})
		} else if i > 0 {
			rows = append(rows, row{heading: " "})
		}
		for j := range sec.rows {
			if sec.rows[j].shown() {
				rows = append(rows, row{r: &sec.rows[j]})
			}
		}
		if sec.note != "" {
			rows = append(rows, row{note: sec.note})
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return vcenter(gtx, gtx.Dp(68), func(gtx C) D {
				return layout.Inset{Left: 10, Right: 16}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &s.back, icBack, 40, 24, p.Icon) }),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, u.label(19, u.settingsTitle(), p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
					)
				})
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &s.detailList, len(rows), func(gtx C, i int) D {
				r := rows[i]
				switch {
				case r.heading != "":
					top := unit.Dp(18)
					if i == 0 {
						top = 6
					}
					return u.sectionLabel(gtx, r.heading, layout.Inset{Left: 29.5, Right: 29, Top: top, Bottom: 8}, labelOpts{})
				case r.note != "":
					return layout.Inset{Left: 29.5, Right: 29, Top: 4, Bottom: 8}.Layout(gtx, func(gtx C) D {
						l := u.label(14, r.note, p.TextSecondary)
						l.MaxLines = 0
						return l.Layout(gtx)
					})
				}
				return u.layoutSettingRow(gtx, r.r)
			})
		}),
	)
}

func (u *UI) layoutSettingRow(gtx C, r *settingRow) D {
	p := u.pal
	if r.kind == setCustom {
		return r.w(gtx)
	}
	it := listItem{ic: r.ic, title: r.title, sub: r.sub, danger: r.danger, dim: r.dim, glyph: r.glyph}
	if r.trailing != nil {
		ic, value := r.trailing, r.value
		it.trailing = func(gtx C) D {
			return layout.Inset{Left: 8, Right: 14}.Layout(gtx, func(gtx C) D {
				if value == "" {
					return drawIcon(gtx, ic, 22, p.TextSecondary)
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(u.label(14, value, p.Green, labelOpts{maxLines: 1}).Layout),
					layout.Rigid(layout.Spacer{Width: 2}.Layout),
					layout.Rigid(iconW(ic, 22, p.TextSecondary)))
			})
		}
	}
	switch r.kind {
	case setToggle:
		it.wrap = true
		sw := func(gtx C) D { return u.themeSwitch(gtx, "settings:"+r.key, r.on) }
		if r.left {
			it.glyph = func(gtx C, _ color.NRGBA) D { return sw(gtx) }
		} else {
			it.trailing = func(gtx C) D { return layout.Inset{Left: 16, Right: 10}.Layout(gtx, sw) }
		}
	case setRadio:
		on := r.on
		it.glyph = func(gtx C, _ color.NRGBA) D { return u.radio(gtx, on) }
	case setContact:
		id, name := r.id, r.title
		it.glyph = func(gtx C, _ color.NRGBA) D { return u.avatar(gtx, id, name, false, 40) }
	case setAccount:
		a := r.acct
		it.glyph = func(gtx C, _ color.NRGBA) D { return u.accountAvatar(gtx, a, 40) }
	}
	g := settingsGeom
	if it.ic == nil && it.glyph == nil {
		// No icon: the text lines up with the headings.
		it.glyph = func(gtx C, _ color.NRGBA) D { return D{} }
		g = settingsGeomPlain
	}
	return u.layoutListItem(gtx, u.btn("settings:"+r.key), it, g)
}

// settingsGeomPlain is settingsGeom for rows without an icon.
var settingsGeomPlain = func() listGeom {
	g := settingsGeom
	g.iconCenter, g.textLeft = 0, 11
	g.height, g.subHeight = 56, 68
	return g
}()

// openShortcuts opens the Keyboard shortcuts dialog.
func (u *UI) openShortcuts() {
	u.dialog = dialogState{kind: dialogShortcuts, shortcuts: shortcutSettings(prefOn(u.backend, prefEnterSend))}
	u.dialog.list.Axis = layout.Vertical
}

// shortcutsPanel is the Keyboard shortcuts dialog: the shortcuts in two
// columns under their headings, or in one where the window is narrow.
func (u *UI) shortcutsPanel(gtx C) D {
	d := &u.dialog
	p := u.pal
	if u.btn("shortcuts:ok").Clicked(gtx) {
		u.closeDialog()
	}
	w := min(gtx.Dp(820), gtx.Constraints.Max.X-gtx.Dp(32))
	h := min(gtx.Dp(666), gtx.Constraints.Max.Y-gtx.Dp(48))
	cols := 2
	if w < gtx.Dp(640) {
		cols = 1
	}
	var rows []layout.Widget
	for _, sec := range d.shortcuts {
		rows = append(rows, func(gtx C) D {
			top := unit.Dp(18)
			if sec.title == d.shortcuts[0].title {
				top = 0
			}
			return u.sectionLabel(gtx, sec.title, layout.Inset{Top: top, Bottom: 8}, labelOpts{})
		})
		for i := 0; i < len(sec.rows); i += cols {
			rows = append(rows, func(gtx C) D {
				var cells []layout.FlexChild
				for c := range cols {
					if c > 0 {
						cells = append(cells, layout.Rigid(layout.Spacer{Width: 40}.Layout))
					}
					cells = append(cells, layout.Flexed(1/float32(cols), func(gtx C) D {
						if i+c >= len(sec.rows) {
							return D{Size: image.Pt(gtx.Constraints.Max.X, 0)}
						}
						return u.layoutShortcut(gtx, sec.rows[i+c].title, sec.rows[i+c].keys)
					}))
				}
				return layout.Flex{}.Layout(gtx, cells...)
			})
		}
	}
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 34, Right: 34, Top: 24, Bottom: 18}.Layout(gtx,
				u.label(21, "Keyboard shortcuts", p.Text, labelOpts{maxLines: 1}).Layout)
		}),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &d.list, len(rows), func(gtx C, i int) D {
				return layout.Inset{Left: 34, Right: 43}.Layout(gtx, rows[i])
			})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 28, Right: 28, Top: 14, Bottom: 22}.Layout(gtx, func(gtx C) D {
				return layout.E.Layout(gtx, func(gtx C) D {
					return u.dialogButton(gtx, "shortcuts:ok", dialogButton{label: "OK", primary: true})
				})
			})
		}),
	)
}

// layoutShortcut is a shortcut of that dialog: what it does, then its
// keys.
func (u *UI) layoutShortcut(gtx C, title string, keys []string) D {
	return vcenter(gtx, gtx.Dp(48), func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				d := u.label(16, title, u.pal.Text, labelOpts{maxLines: 2}).Layout(gtx)
				d.Size.X = gtx.Constraints.Max.X
				return d
			}),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(func(gtx C) D { return u.keyCaps(gtx, keys) }),
		)
	})
}

// radio draws a radio button.
func (u *UI) radio(gtx C, on bool) D {
	p := u.pal
	sz := gtx.Dp(20)
	c := image.Pt(sz/2, sz/2)
	ring := p.TextSecondary
	if on {
		ring = p.Green
	}
	fillCircle(gtx, c, sz/2, ring)
	fillCircle(gtx, c, sz/2-max(1, gtx.Dp(2)), p.Panel)
	if on {
		fillCircle(gtx, c, sz/2-gtx.Dp(5), p.Green)
	}
	return D{Size: image.Pt(sz, sz)}
}

// keyCaps draws the keys of a shortcut as small rounded boxes.
func (u *UI) keyCaps(gtx C, keys []string) D {
	p := u.pal
	children := make([]layout.FlexChild, 0, 2*len(keys))
	for i, k := range keys {
		if i > 0 {
			children = append(children, layout.Rigid(layout.Spacer{Width: 6}.Layout))
		}
		children = append(children, layout.Rigid(func(gtx C) D {
			m := record(gtx, func(gtx C) D {
				return layout.Inset{Left: 9, Right: 9, Top: 3, Bottom: 3}.Layout(gtx,
					u.label(13.5, k, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
			})
			r := image.Rectangle{Max: m.size}
			borderRRect(gtx, r, gtx.Dp(6), p.Panel, p.Divider)
			m.at(gtx, 0, 0)
			return D{Size: m.size}
		}))
	}
	return layout.Inset{Left: 12}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

// myPhotoItems is the menu on your picture on the Profile page.
func (u *UI) myPhotoItems() []menuItem {
	has := u.avatarImage(u.meID) != nil
	var items []menuItem
	if has {
		id, name := u.meID, u.meName()
		items = append(items, menuItem{key: "myphoto:view", ic: icImage, label: "View photo",
			run: func() { u.openPicView(id, name, avatarPerson, image.Rectangle{}) }})
	}
	items = append(items, menuItem{key: "myphoto:upload", ic: icAddPhoto, label: "Upload photo", run: u.pickProfilePhoto})
	if has {
		items = append(items, menuItem{key: "myphoto:remove", ic: icDelete, label: "Remove photo", run: func() {
			u.confirm("Remove your profile picture?", "",
				dialogButton{label: "Remove", danger: true, run: func() { u.backend.SetProfilePhoto("") }})
		}})
	}
	return items
}
