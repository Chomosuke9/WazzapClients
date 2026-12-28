package ui

import (
	"fmt"
	"image"
	"os"

	"gioui.org/font"
	"gioui.org/layout"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

// Extra features are this app's own, which WhatsApp doesn't have. Each is
// off until it's turned on, on the Extra features settings page.

// Preferences of the extra features (Backend.Pref keys), on when "on".
const (
	prefSlash            = "slash_commands"      // slash.go
	prefExtendedMentions = "admin_mention"       // "@admin" and custom mentions (custommention.go), and mentioning the other person, or yourself, in a private chat (compose.go)
	prefRawPhotos        = "raw_photos"          // Raw quality for photos
	prefEditHistory      = "edit_history"        // the earlier texts of edited messages (edit.go)
	prefInteractive      = "interactive_builder" // the attach menu's Interactive message (interactivenew.go)
	prefHideMetaAI       = "hide_meta_ai"        // no Meta AI button on the rail or the home page (rail.go, conversation.go)
)

// grayCmdPref is the preference that turns on a gray command.
func grayCmdPref(name string) string { return "cmd_" + name }

// commandOn reports whether a command can be used: a gray one only once
// its own switch is on.
func (u *UI) commandOn(c *command.Command) bool { return !c.Gray || u.grayCmds[c.Name] }

// extraOn reports whether an extra feature is turned on.
func extraOn(b model.Backend, key string) bool { return b != nil && b.Pref(key) == "on" }

// setExtra saves a switch and reports whether it's stored as asked. When it
// isn't (the save failed, or reading it back did), the caller keeps the
// switch as it was.
func setExtra(b model.Backend, key string, on bool) bool {
	v := "off"
	if on {
		v = "on"
	}
	b.SetPref(key, v)
	return b.Pref(key) == v
}

// loadExtras reads which extra features are on.
func (u *UI) loadExtras() {
	b := u.backend
	u.slash.on = extraOn(b, prefSlash)
	u.extendedMentions = extraOn(b, prefExtendedMentions)
	u.rawPhotos = extraOn(b, prefRawPhotos)
	u.interactive = extraOn(b, prefInteractive)
	u.setFPS(os.Getenv("WAZZAP_FPS") == "1")
	u.editHistory = extraOn(b, prefEditHistory)
	if b != nil {
		u.attach.quality = savedQuality(b, u.rawPhotos)
	}
	u.hideMetaAI = extraOn(b, prefHideMetaAI)
	u.loadGIFPrefs()
	u.loadShared()
	u.loadTranscripts()
	u.loadTranslations()
	u.loadUserCommands()
	// A window opening in ghost mode shows it at once.
	u.ghostFx.bar.snap(u.ghostMode())
	u.ghostFx.compose.snap(u.ghostMode())
}

// loadShared reads the switches another computer can change too
// (wire.SharedPrefs).
func (u *UI) loadShared() {
	b := u.backend
	u.keepDeleted = extraOn(b, model.PrefKeepDeleted)
	u.viewOnceReplay = extraOn(b, model.PrefViewOnceReplay)
	u.premiumStickers = extraOn(b, model.PrefPremiumStickers)
	u.sendPremium = extraOn(b, model.PrefSendPremium)
	if b != nil {
		u.autoPhotos = model.AutoDownload(b.Pref, model.MediaImage)
	}
	u.login.history = "" // read again when it shows
	u.grayCmds = map[string]bool{}
	for _, c := range command.All {
		if c.Gray && extraOn(b, grayCmdPref(c.Name)) {
			u.grayCmds[c.Name] = true
		}
	}
	u.slash.cacheOK = false
}

// commandIcons are the commands' icons in the picker and in settings.
var commandIcons = map[string]*icon.Icon{
	"add":         icPersonAdd,
	"kick":        icPersonRemove,
	"promote":     icAddModerator,
	"demote":      icRemoveModerator,
	"link":        icLink,
	"lockdown":    icLockOutline,
	"description": icEditNote,
	"sticker":     icSticker,
	"purge":       icDeleteSweep,
	"raffle":      icCasino,
	"calc":        icCalculate,
	"afk":         icBedtime,
	"ghost":       icVisibilityOff,
	"whisper":     icVisibilityOff,
	"snippet":     icDocument,
	"catch":       icTerminal,
}

func commandIcon(name string) *icon.Icon {
	if ic := commandIcons[name]; ic != nil {
		return ic
	}
	return icTerminal
}

// extraToggle is the switch of an extra feature, kept in flag. changed,
// when set, runs after it flips.
func (u *UI) extraToggle(key, title, sub string, flag *bool, changed func()) settingRow {
	b, on := u.backend, *flag
	return settingRow{key: key, kind: setToggle, on: on, title: title, sub: sub, run: func() {
		if setExtra(b, key, !on) {
			*flag = !on
		}
		if changed != nil {
			changed()
		}
	}}
}

// grayToggle asks for an acknowledgment before enabling a gray feature.
// Disabling it is immediate, and each new activation asks again.
func (u *UI) grayToggle(key, title, sub string, flag *bool, changed func()) settingRow {
	r := u.extraToggle(key, title, sub, flag, changed)
	toggle, on := r.run, r.on
	r.run = func() {
		if on {
			toggle()
			return
		}
		enable := func() {
			toggle()
			u.settings.stale = true // the switch changes after the dialog, not the row's click
		}
		heading, action := "Enable "+title+"?", "Enable feature"
		if key == grayCmdPref("whisper") {
			heading, action = heading+" (1/2)", "Continue"
			activate := enable
			enable = func() { u.confirmWhisperRisk(activate) }
		}
		u.confirm(heading, sub+"\n\n"+
			"This is an ethically gray feature. It may go against other people's privacy expectations, "+
			"and they may feel uncomfortable or offended when you use it. Please respect their choices and decide wisely.",
			dialogButton{label: action, primary: true, run: enable})
		u.dialog.agreement = "I understand this feature is ethically gray and may affect other people's privacy. I agree to use it responsibly."
	}
	return r
}

// The pages inside Extra features (settingsState.sub), besides "commands",
// "snippets", "bots" and "gray".
const (
	extraSlash    = "extraslash"
	extraMessages = "extramessages"
	extraMedia    = "extramedia"
	extraScreen   = "extrascreen"
	extraWatch    = "extrawatch"
)

// extrasSettings is the Extra features page: a short list of pages, each
// with the switches of one kind and what they do. A new switch goes on one
// of those pages, not here, and a row's description stays on one line.
func (u *UI) extrasSettings() []settingsSection {
	page := func(sub string, ic *icon.Icon, desc, value string) settingRow {
		return settingRow{key: sub, ic: ic, title: settingsSubTitle(sub), sub: desc, value: value,
			trailing: icChevronRight, run: func() { u.openSettingsSub(sub) }}
	}
	// A page says how many of its switches are on, one with a single
	// feature that it's on, and either nothing while all is off.
	on := func(b bool) string {
		if b {
			return "On"
		}
		return ""
	}
	count := func(secs []settingsSection) string {
		n := 0
		for _, sec := range secs {
			for _, r := range sec.rows {
				if r.kind == setToggle && r.on && !sec.details {
					n++
				}
			}
		}
		if n == 0 {
			return ""
		}
		return itoa(n) + " on"
	}
	return []settingsSection{
		{rows: []settingRow{
			page(extraSlash, icTerminal, "Type / to run one", on(u.slash.on)),
			page("snippets", icDocument, "Messages saved for reuse", ""),
			page("bots", icRobot, "Automatic answers", on(u.bots != nil && u.bots.Enabled())),
			page(extraMessages, icBubble, "Mentions, buttons", count(u.extraMessageSettings())),
			page(extraMedia, icPhotoLibrary, "Photos, GIFs, stickers", count(u.extraMediaSettings())),
			page(extraScreen, icVisibilityOff, "Hide chats from others", count(u.privacyExtras())),
			page(extraWatch, icDevices, "Your accounts on a watch or another computer", on(extraOn(u.backend, prefRemote))),
		}},
		{rows: []settingRow{
			page("gray", icExtensionGray, "Edit history and more", count(u.graySettings())),
		}, note: "Extra features aren't made by WhatsApp. They only use what WhatsApp lets every linked device do."},
	}
}

// slashSettings is the Slash commands page: the switch, your own commands
// and the list of the app's.
func (u *UI) slashSettings() []settingsSection {
	yours := "Add your own from JavaScript files"
	if n := len(u.userCmds); n > 0 {
		yours = fmt.Sprintf("%d added", n)
	}
	list := settingsSection{title: "Commands", note: "More are in Ethically gray features, each with a switch of its own."}
	for _, c := range command.All {
		if c.Gray {
			continue
		}
		list.rows = append(list.rows, settingRow{key: "cmd:" + c.Name, kind: setCustom, w: func(gtx C) D {
			return layout.Inset{Left: 18.5, Right: 29}.Layout(gtx, func(gtx C) D {
				return u.layoutCommandRow(gtx, c, -1, nil, gtx.Dp(64))
			})
		}})
	}
	return []settingsSection{
		{rows: []settingRow{
			u.extraToggle(prefSlash, "Slash commands", "Type / at the start of a message to run a command, like in Discord",
				&u.slash.on, func() { u.conv.richFor = "" }), // the composer starts or stops showing commands
			{key: "commands", title: settingsSubTitle("commands"), sub: yours,
				trailing: icChevronRight, run: func() { u.openSettingsSub("commands") }},
		}, note: "Start a message with // to send it as text. Commands run on this computer, from your account. Group commands work in groups you administer."},
		list,
	}
}

// extraMessageSettings is the Messages page of the extra features.
func (u *UI) extraMessageSettings() []settingsSection {
	return []settingsSection{
		{rows: []settingRow{
			u.extraToggle(prefExtendedMentions, "Extended mentions",
				"@admin mentions a group's admins, and names you make, like @Tim frontend, the people you pick",
				&u.extendedMentions, nil),
		}, note: "Make custom mentions from a group's ⋮ menu or its info. They're kept on this computer, for this account. " +
			"In a private chat, type @ to mention the person you're talking to, or yourself."},
		{rows: []settingRow{
			u.extraToggle(prefInteractive, "Interactive message builder",
				"Send buttons, lists, carousels, offers, forms and payments, as bots do, from the attach menu",
				&u.interactive, nil),
		}, note: "WhatsApp's apps don't show every kind. The builder says which ones do before you send."},
		{rows: []settingRow{
			u.extraToggle(prefHideMetaAI, "Hide Meta AI",
				"Take its buttons off the left bar and the start page. Its chat stays in your chat list",
				&u.hideMetaAI, nil),
		}},
	}
}

// extraMediaSettings is the Media page of the extra features.
func (u *UI) extraMediaSettings() []settingsSection {
	return []settingsSection{
		{rows: []settingRow{
			u.extraToggle(prefRawPhotos, "Raw quality", "Offer to send JPEG and PNG photos as they are, not scaled or compressed",
				&u.rawPhotos, func() {
					if !u.rawPhotos && u.attach.quality == model.QualityRaw {
						u.attach.quality = model.QualityHD // the pref keeps Raw, for when it's back on
					}
				}),
		}},
		u.gifSettings(),
		{rows: []settingRow{
			u.extraToggle(model.PrefPremiumStickers, "Premium stickers",
				"Add a diamond to the sticker picker. While it's on, people without premium can't save the stickers you send",
				&u.premiumStickers, nil),
		}, note: "They don't get a premium sticker's effect, which is part of its file."},
	}
}

// graySettings is the Ethically gray features page: features that let you
// see or do what the people you talk to wouldn't expect.
func (u *UI) graySettings() []settingsSection {
	secs := []settingsSection{{title: "Messages", rows: []settingRow{
		u.grayToggle(prefEditHistory, "Edit history", "See what an edited message said before: right-click it and pick Edit history",
			&u.editHistory, nil),
		u.grayToggle(model.PrefKeepDeleted, "Keep deleted messages",
			"When a message is deleted for everyone, by you too, or someone deletes a status, keep showing it, marked with who deleted it",
			&u.keepDeleted, nil),
		u.grayToggle(model.PrefViewOnceReplay, "Replay view once",
			"Open view once photos, videos and voice messages as often as you like, and take screenshots of them",
			&u.viewOnceReplay, nil),
	}, note: "These let you see or do what the people you talk to wouldn't expect, so use them with care. " +
		"Messages deleted while Keep deleted messages is off can't be brought back."}}
	cmds := settingsSection{title: "Commands"}
	for _, c := range command.All {
		if !c.Gray {
			continue
		}
		flag := u.grayCmds[c.Name]
		cmds.rows = append(cmds.rows, u.grayToggle(grayCmdPref(c.Name), "/"+c.Name, c.Description, &flag, func() {
			u.grayCmds[c.Name] = flag
			u.slash.cacheOK = false // the picker offers it, or stops
			u.conv.richFor = ""
			if c.Name == "ghost" && !flag && u.ghostMode() {
				u.setGhost(false) // no way left to turn it off
			}
		}))
	}
	if !u.slash.on {
		cmds.note = "These also need Slash commands, in Extra features."
	}
	return append(secs, cmds)
}

// layoutCommandRow draws a command: its icon, its name with a chip per
// option and its description, h px tall. cur is the option being typed
// (-1 for none), and values the options' values so far, which mark the
// filled ones.
func (u *UI) layoutCommandRow(gtx C, c *command.Command, cur int, values [][]command.Value, h int) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return vcenter(gtx, h, func(gtx C) D {
		return layout.Inset{Left: 12, Right: 12}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					d := gtx.Dp(36)
					fillCircle(gtx, image.Pt(d/2, d/2), d/2, p.PopupBorder)
					return centerIn(gtx, d, iconW(commandIcon(c.Name), 21, p.Green))
				}),
				layout.Rigid(layout.Spacer{Width: 14}.Layout),
				layout.Flexed(1, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.commandUsage(gtx, c, cur, values) }),
						layout.Rigid(layout.Spacer{Height: 2}.Layout),
						layout.Rigid(u.label(13.5, c.Description, p.PopupSub, labelOpts{maxLines: 1}).Layout),
					)
				}),
			)
		})
	})
}

// commandUsage is "/name" and a chip per option. The option being typed
// is outlined in green; filled ones are dimmed.
func (u *UI) commandUsage(gtx C, c *command.Command, cur int, values [][]command.Value) D {
	p := u.pal
	children := []layout.FlexChild{
		layout.Rigid(u.label(15.5, "/"+c.Name, p.Text, labelOpts{weight: font.SemiBold, maxLines: 1}).Layout),
	}
	for i, o := range c.Options {
		filled := i < len(values) && len(values[i]) > 0
		children = append(children, layout.Rigid(layout.Spacer{Width: 6}.Layout), layout.Rigid(func(gtx C) D {
			txt, col := o.Name, p.Text
			if !o.Required {
				txt, col = o.Name+" (optional)", p.TextSecondary
			}
			if filled && i != cur {
				col = p.TextSecondary
			}
			if i == cur {
				col = p.Text // readable on the green of the option being typed
			}
			m := record(gtx, func(gtx C) D {
				return layout.Inset{Left: 7, Right: 7, Top: 1, Bottom: 2}.Layout(gtx,
					u.label(13, txt, col, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
			})
			r := image.Rectangle{Max: m.size}
			border := p.CodeBg
			if i == cur {
				border = p.Green
			}
			borderRRect(gtx, r, gtx.Dp(5), p.CodeBg, border)
			m.at(gtx, 0, 0)
			return D{Size: m.size}
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}
