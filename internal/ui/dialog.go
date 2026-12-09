package ui

import (
	"image"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
)

type dialogKind int

const (
	dialogNone dialogKind = iota
	dialogConfirm
	dialogForward
	dialogPoll
	dialogInvite     // a group's invite link (invite.go)
	dialogTheme      // every chat's theme (chattheme.go); title is lookAll
	dialogEdits      // an edited message's earlier texts (edit.go)
	dialogPayload    // a message's payload (/catch, snippets.go)
	dialogList       // a bot's list of choices (listpick.go)
	dialogEvent      // the attach menu's Create event (eventnew.go)
	dialogAppLock    // App lock's password and auto-lock (applock.go)
	dialogPack       // a sticker pack (stickerpack.go)
	dialogMyPacks    // Your stickers: the packs added to the picker (stickermanage.go)
	dialogChannel    // Create channel (channelinfo.go)
	dialogSchedule   // Schedule message (scheduled.go)
	dialogTranscript // why a voice message has no transcript (transcripts.go)
	dialogShortcuts  // Keyboard shortcuts (settingsdetail.go)
	dialogSync       // the history sync's progress (syncprogress.go)
	dialogLockCode   // Chat lock's secret code (chatlock.go)
	dialogPollOption // adding an option to a poll (polladd.go)
	dialogTranslate  // a chat's translations: its language, automatically (translations.go)
	dialogMemberTag  // your member tag in a group (membertag.go)
)

type dialogButton struct {
	label    string
	primary  bool // filled green
	danger   bool // filled red
	flat     bool // green text alone, without the outline
	disabled bool
	run      func()
}

// dialogState is the open modal: a confirmation or the forward picker.
type dialogState struct {
	kind    dialogKind
	title   string
	body    string
	snippet *snippetDialog // dialogPayload's
	bodyFn  func() string  // a body that can change while it's open, instead of body
	buttons []dialogButton
	scrim   widget.Clickable
	closing bool // fading out
	anim    tween

	// Optional acknowledgment: primary actions wait until it is checked.
	agreement string
	agreed    bool

	// Forward picker, which also picks contacts to share, or the chats to
	// share one contact with.
	contacts bool
	share    string // the contact to share
	// shareText makes it the picker of a share link with no number
	// (applink.go): the chat picked opens with the text in its composer.
	shareText string
	addTo     string // the group to add the picked people to
	// shareHistory shares the group's recent messages with them
	// (grouphistory.go's Share recent messages).
	shareHistory bool
	members      []string // addTo's members, left out of the list
	fwd          []*model.Message
	// statusQuality is what a share to My status goes out at, picked in the
	// forward bar like the send view's photo quality.
	statusQuality model.Quality
	// mentionFor makes it the editor of a custom mention of that group
	// (custommention.go): a name, then the members it mentions, in listName
	// and picked. mentionEdit is the one being changed, "" for a new one.
	mentionFor, mentionEdit string
	listName                widget.Editor
	picked                  []string // chat IDs, in the order they were picked
	search                  widget.Editor
	list                    widget.List
	rows                    []fwdRow          // the list: headers, chats and contacts, a buffer reused every frame
	people                  []*model.Contact  // saved contacts with no chat, read once the picker opens
	abouts                  map[string]string // the contacts' abouts, by ID
	read                    bool              // people was read
	bar                     tween             // the send bar, shown once a chat is picked

	poll     pollState
	listPick listPick
	pack     packView
	myPacks  myPacks
	event    newEventState
	invite   inviteState

	// viewOnce marks a confirm dialog that shows a view once text
	// (viewonce.go): the window is kept out of screenshots meanwhile.
	viewOnce bool

	// Edit history: the message and its earlier texts.
	editOf   *model.Message
	versions []model.Version

	transcriptOf string            // dialogTranscript's chat
	translate    translateDialog   // dialogTranslate's
	shortcuts    []settingsSection // dialogShortcuts'
}

// isOpen reports whether a dialog is open and not fading out.
func (d *dialogState) isOpen() bool { return d.kind != dialogNone && !d.closing }

// closeDialog fades the dialog out.
func (u *UI) closeDialog() { u.dialog.closing = true }

// confirm asks before a destructive action. A Cancel button is added.
func (u *UI) confirm(title, body string, buttons ...dialogButton) {
	u.dialog = dialogState{kind: dialogConfirm, title: title, body: body,
		buttons: append(buttons, dialogButton{label: "Cancel"})}
}

// confirmDelete offers "Delete for everyone" when all messages are yours,
// or you administer the group, and they are still recent, like WhatsApp
// (which allows about two days).
func (u *UI) confirmDelete(msgs []*model.Message) {
	b := u.backend
	everyone := len(msgs) > 0
	admin := false
	if c := u.selected; c != nil && c.IsGroup {
		admin = u.amAdmin(c.ID)
	}
	for _, m := range msgs {
		if (!m.FromMe && !admin) || m.Kind == model.KindDeleted || !m.Revoked.IsZero() || u.now().Sub(m.Time) > 60*time.Hour {
			everyone = false
		}
	}
	title := "Delete message?"
	if len(msgs) > 1 {
		title = "Delete " + itoa(len(msgs)) + " messages?"
	}
	var buttons []dialogButton
	if everyone {
		buttons = append(buttons, dialogButton{label: "Delete for everyone", danger: true, run: func() {
			for _, m := range msgs {
				b.Delete(m, true)
			}
			u.endSelect()
		}})
	}
	buttons = append(buttons, dialogButton{label: "Delete for me", danger: !everyone, run: func() {
		for _, m := range msgs {
			b.Delete(m, false)
		}
		u.endSelect()
	}})
	u.confirm(title, "", buttons...)
}

func (u *UI) openForward(msgs []*model.Message) {
	var keep []*model.Message
	for _, m := range msgs {
		if m.Kind != model.KindViewOnce { // can't be forwarded, as in WhatsApp
			keep = append(keep, m)
		}
	}
	if msgs = keep; len(msgs) == 0 {
		return
	}
	u.dialog = dialogState{kind: dialogForward, fwd: msgs, statusQuality: savedQuality(u.backend, u.rawPhotos)}
	u.dialog.search.SingleLine = true
	u.dialog.list.Axis = layout.Vertical
	u.requestFocus(&u.dialog.search)
}

func (u *UI) layoutDialog(gtx C) {
	d := &u.dialog
	if d.kind == dialogNone {
		return
	}
	p := u.pal
	if d.isOpen() && noFocus(&d.scrim).Clicked(gtx) {
		u.closeDialog()
	}
	v := d.anim.step(gtx, d.isOpen(), durDialog)
	if v == 0 && d.closing {
		u.dialog = dialogState{}
		return
	}
	e := easeOut(v)
	sz := gtx.Constraints.Max
	if d.closing {
		var done func()
		gtx, done = fadeOut(gtx)
		defer done()
		fillRect(gtx, image.Rectangle{Max: sz}, faded(p.Scrim, e))
	} else {
		sgtx := gtx
		sgtx.Constraints = layout.Exact(sz)
		focusTrap(gtx)
		noFocus(&d.scrim).Layout(sgtx, func(gtx C) D { return fill(gtx, faded(p.Scrim, e)) })
	}

	var panel part
	switch d.kind {
	case dialogConfirm:
		panel = record(gtx, u.confirmPanel)
	case dialogForward:
		panel = record(gtx, u.forwardPanel)
	case dialogPoll:
		panel = record(gtx, u.pollPanel)
	case dialogInvite:
		panel = record(gtx, u.invitePanel)
	case dialogTheme:
		panel = record(gtx, u.themePanel)
	case dialogEdits:
		panel = record(gtx, u.editsPanel)
	case dialogPayload:
		panel = record(gtx, u.snippetPanel)
	case dialogList:
		panel = record(gtx, u.listPickPanel)
	case dialogEvent:
		panel = record(gtx, u.newEventPanel)
	case dialogAppLock:
		panel = record(gtx, u.appLockPanel)
	case dialogPack:
		panel = record(gtx, u.packPanel)
	case dialogMyPacks:
		panel = record(gtx, u.myPacksPanel)
	case dialogChannel:
		panel = record(gtx, u.createChannelPanel)
	case dialogSchedule:
		panel = record(gtx, u.schedulePanel)
	case dialogTranscript:
		panel = record(gtx, u.transcriptWhyPanel)
	case dialogShortcuts:
		panel = record(gtx, u.shortcutsPanel)
	case dialogSync:
		panel = record(gtx, u.syncPanel)
	case dialogLockCode:
		panel = record(gtx, u.lockCodePanel)
	case dialogPollOption:
		panel = record(gtx, u.pollOptionPanel)
	case dialogTranslate:
		panel = record(gtx, u.translatePanel)
	case dialogMemberTag:
		panel = record(gtx, u.memberTagPanel)
	}
	x, y := (sz.X-panel.size.X)/2, (sz.Y-panel.size.Y)/2
	r := gtx.Dp(16)
	rect := image.Rectangle{Max: panel.size}.Add(image.Pt(x, y))
	defer pushFx(gtx, e, scaleAt(rect.Min.Add(rect.Size().Div(2)), lerp(0.95, 1, e))).Pop()
	fillRRect(gtx, rect.Add(image.Pt(0, gtx.Dp(4))).Inset(-gtx.Dp(3)), r+gtx.Dp(3), p.Shadow)
	fillRRect(gtx, rect, r, p.Dialog)
	if !d.closing {
		// Swallow clicks on the panel so they don't reach the scrim.
		t := op.Offset(rect.Min).Push(gtx.Ops)
		pg := gtx
		pg.Constraints = layout.Exact(panel.size)
		noFocus(u.btn("dialog:panel")).Layout(pg, func(gtx C) D { return D{Size: panel.size} })
		t.Pop()
	}
	panel.at(gtx, x, y)
}

func (u *UI) confirmPanel(gtx C) D {
	d := &u.dialog
	p := u.pal
	if d.agreement != "" && d.isOpen() && u.btn("dialog:agreement").Clicked(gtx) {
		d.agreed = !d.agreed
	}
	for i, bt := range d.buttons {
		blocked := bt.disabled || (d.agreement != "" && bt.primary && !d.agreed)
		if u.btn("dialog:"+itoa(i+1)).Clicked(gtx) && d.isOpen() && !blocked {
			u.closeDialog() // and keep drawing it as it fades
			if bt.run != nil {
				bt.run()
			}
			break
		}
	}
	w := min(gtx.Dp(480), gtx.Constraints.Max.X-gtx.Dp(32))
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	return layout.UniformInset(24).Layout(gtx, func(gtx C) D {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx C) D {
				l := u.label(19.5, d.title, p.Text, labelOpts{weight: font.Medium})
				l.MaxLines = 0
				return l.Layout(gtx)
			}),
		}
		body := d.body
		if d.bodyFn != nil {
			body = d.bodyFn()
		}
		if body != "" {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: 12}.Layout),
				layout.Rigid(func(gtx C) D {
					l := u.label(14.5, body, p.TextSecondary)
					l.MaxLines = 0
					return l.Layout(gtx)
				}))
		}
		if d.agreement != "" {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: 18}.Layout),
				layout.Rigid(u.dialogAgreement))
		}
		children = append(children, layout.Rigid(layout.Spacer{Height: 26}.Layout))
		// Buttons: stacked when there are three (delete), in a row otherwise.
		stack := len(d.buttons) > 2
		var btns []layout.FlexChild
		for i, bt := range d.buttons {
			i, bt := i, bt
			bt.disabled = bt.disabled || (d.agreement != "" && bt.primary && !d.agreed)
			if i > 0 {
				if stack {
					btns = append(btns, layout.Rigid(layout.Spacer{Height: 10}.Layout))
				} else {
					btns = append(btns, layout.Rigid(layout.Spacer{Width: 12}.Layout))
				}
			}
			btns = append(btns, layout.Rigid(func(gtx C) D {
				return u.dialogButton(gtx, "dialog:"+itoa(i+1), bt)
			}))
		}
		if stack {
			children = append(children, layout.Rigid(func(gtx C) D {
				return layout.E.Layout(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.End}.Layout(gtx, btns...)
				})
			}))
		} else {
			// Cancel goes first (left), the action last, like WhatsApp.
			for i, j := 0, len(btns)-1; i < j; i, j = i+1, j-1 {
				btns[i], btns[j] = btns[j], btns[i]
			}
			children = append(children, layout.Rigid(func(gtx C) D {
				return layout.E.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, btns...)
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (u *UI) dialogAgreement(gtx C) D {
	d, p := &u.dialog, u.pal
	return clickable(gtx, u.btn("dialog:agreement"), func(gtx C) D {
		semantic.CheckBox.Add(gtx.Ops)
		semantic.SelectedOp(d.agreed).Add(gtx.Ops)
		semantic.LabelOp(d.agreement).Add(gtx.Ops)
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		box, col := icCheckBoxEmpty, p.TextSecondary
		if d.agreed {
			box, col = icCheckBox, p.Green
		}
		return layout.Flex{Alignment: layout.Start}.Layout(gtx,
			layout.Rigid(iconW(box, 24, col)),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Flexed(1, func(gtx C) D {
				l := u.label(14.5, d.agreement, p.Text)
				l.MaxLines = 0
				return l.Layout(gtx)
			}),
		)
	})
}

// dialogButton is a pill button: green or red when it's the action,
// outlined otherwise.
func (u *UI) dialogButton(gtx C, key string, bt dialogButton) D {
	p := u.pal
	c := u.btn(key)
	if bt.disabled {
		gtx = gtx.Disabled()
	}
	return clickable(gtx, c, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		fg, bg, border := p.Green, p.Dialog, p.PopupBorder
		switch {
		case bt.disabled:
			fg, bg, border = p.TextSecondary, p.PopupBorder, p.PopupBorder
		case bt.danger:
			fg, bg, border = p.OnGreen, p.Danger, p.Danger
		case bt.primary:
			fg, bg, border = p.OnGreen, p.Green, p.Green
		}
		if !bt.disabled {
			bg = mix(bg, p.Text, 0.08*u.hover(gtx, c))
		}
		if bt.flat {
			border = bg
		}
		lbl := record(gtx, u.label(14.5, bt.label, fg, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		h := gtx.Dp(40)
		w := lbl.size.X + gtx.Dp(48)
		borderRRect(gtx, image.Rect(0, 0, w, h), h/2, bg, border)
		lbl.at(gtx, (w-lbl.size.X)/2, (h-lbl.size.Y)/2)
		return D{Size: image.Pt(w, h)}
	})
}

// forwardPanel lists chats to forward to, with search and a send bar.
func (u *UI) forwardPanel(gtx C) D {
	d := &u.dialog
	p := u.pal
	if u.btn("fwd:close").Clicked(gtx) {
		u.closeDialog()
	}
	if d.mentionEdit != "" && u.btn("fwd:deletemention").Clicked(gtx) && d.isOpen() {
		u.confirmDeleteCustomMention(d.mentionFor, d.mentionEdit)
		return D{} // the confirmation took the dialog's place
	}
	if d.addTo != "" && u.btn("fwd:sharehist").Clicked(gtx) {
		d.shareHistory = !d.shareHistory
	}
	sent := u.btn("fwd:send").Clicked(gtx) && d.isOpen()
	if sent && d.mentionFor != "" {
		u.saveCustomMention(d)
	} else if sent && len(d.picked) > 0 {
		if d.addTo != "" {
			// Ticked is sent even if the group since let only admins share:
			// the backend checks and says why it didn't share.
			u.addMembers(d.addTo, d.picked, d.shareHistory)
		} else if d.share != "" {
			for _, id := range d.picked {
				m := u.backend.SendContacts(id, []string{d.share})
				if m != nil && u.selected != nil && u.selected.ID == id {
					u.upsertMessage(m)
					u.scrollMessages(layout.Position{})
				}
			}
		} else if d.contacts {
			if u.selected != nil {
				if m := u.backend.SendContacts(u.selected.ID, d.picked); m != nil {
					u.upsertMessage(m)
					u.scrollMessages(layout.Position{})
				}
			}
		} else {
			chats := d.picked
			if i := indexOf(chats, statusRowID); i >= 0 {
				// A channel's posts shared to your status, each an update.
				chats = append(chats[:i:i], chats[i+1:]...)
				for _, m := range d.fwd {
					u.shareToStatus(m, d.statusQuality)
				}
			}
			if len(chats) > 0 {
				u.backend.Forward(d.fwd, chats)
			}
			u.endSelect()
		}
		u.closeDialog()
	}
	ready := len(d.picked) > 0
	problem := ""
	if d.mentionFor != "" {
		problem = u.customMentionProblem(d.mentionFor, d.listName.Text(), d.mentionEdit)
		ready = ready && problem == "" && trimSpace(d.listName.Text()) != ""
	}
	named := d.mentionFor != ""
	bar := easeOut(d.bar.step(gtx, ready, durGrow))
	if !d.read {
		u.readForwardPeople(d)
	}
	rows := u.forwardRows(d)
	for _, r := range rows {
		if r.header == "" && d.shareText != "" && u.btn("fwd:"+r.id).Clicked(gtx) && d.isOpen() {
			u.closeDialog()
			u.openLinkedChat(r.id, u.forwardName(d, r.id), d.shareText)
			continue
		}
		if r.header == "" && u.btn("fwd:"+r.id).Clicked(gtx) {
			if i := indexOf(d.picked, r.id); i >= 0 {
				d.picked = append(d.picked[:i:i], d.picked[i+1:]...)
			} else {
				d.picked = append(d.picked, r.id)
			}
		}
	}
	title := "Forward message to"
	switch {
	case d.mentionEdit != "":
		title = "Edit custom mention"
	case d.mentionFor != "":
		title = "New custom mention"
	case d.addTo != "":
		title = "Add member"
	case d.share != "":
		title = "Share contact"
	case d.shareText != "":
		title = "Send message to"
	case d.contacts:
		title = "Share contacts"
	}
	w := min(gtx.Dp(460), gtx.Constraints.Max.X-gtx.Dp(32))
	h := min(gtx.Dp(640), gtx.Constraints.Max.Y-gtx.Dp(48))
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	defer clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(16)).Push(gtx.Ops).Pop()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return vcenter(gtx, gtx.Dp(64), func(gtx C) D {
				return layout.Inset{Left: 12, Right: 20}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn("fwd:close"), icClose, 40, 24, p.IconStrong) }),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(1, u.label(18, title, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
						layout.Rigid(func(gtx C) D {
							if d.mentionEdit == "" {
								return D{}
							}
							return u.iconButton(gtx, u.btn("fwd:deletemention"), icDelete, 40, 24, p.IconStrong)
						}),
					)
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			if !named {
				return D{}
			}
			return layout.Inset{Left: 4, Right: 4, Bottom: 14}.Layout(gtx, func(gtx C) D {
				return u.pollField(gtx, &d.listName, "Name, like Tim frontend")
			})
		}),
		layout.Rigid(func(gtx C) D {
			if problem == "" {
				return D{}
			}
			return layout.Inset{Left: 24, Right: 24, Bottom: 12}.Layout(gtx,
				u.label(13.5, problem, p.Danger, labelOpts{maxLines: 2}).Layout)
		}),
		layout.Rigid(func(gtx C) D {
			if !named {
				return D{}
			}
			return u.sectionLabel(gtx, "People it mentions", layout.Inset{Left: 24, Right: 24, Bottom: 8}, labelOpts{})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 16, Right: 16, Bottom: 8}.Layout(gtx, func(gtx C) D {
				return u.searchField(gtx, &d.search, "Search name or number")
			})
		}),
		layout.Rigid(func(gtx C) D {
			if d.addTo == "" || !u.canShareHistory(d.addTo) {
				return D{}
			}
			// Adding people can share the group's recent messages with
			// them, as WhatsApp's phones offer (grouphistorysend.go).
			return layout.Inset{Left: 8, Right: 8, Bottom: 4}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.pollCheck(gtx, "fwd:sharehist", "Share recent messages", d.shareHistory) }),
					layout.Rigid(func(gtx C) D {
						return layout.Inset{Left: 16, Right: 16, Bottom: 4}.Layout(gtx,
							u.label(13, "Up to 100 messages from the last 14 days. People whose WhatsApp can't show them yet won't see them.", p.TextSecondary, labelOpts{maxLines: 3}).Layout)
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			if len(rows) == 0 {
				empty := "No chats or contacts found"
				if d.mentionFor != "" {
					empty = "No members found"
				}
				return layout.Inset{Top: 32}.Layout(gtx, func(gtx C) D {
					return layout.N.Layout(gtx, u.label(15, empty, p.TextSecondary).Layout)
				})
			}
			return u.scrollList(gtx, &d.list, len(rows), func(gtx C, i int) D {
				r := rows[i]
				if r.header != "" {
					return layout.Inset{Left: 24, Right: 20, Top: 14, Bottom: 8}.Layout(gtx,
						u.label(15, r.header, p.TextSecondary, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
				}
				on := indexOf(d.picked, r.id) >= 0
				cl := u.btn("fwd:" + r.id)
				return clickable(gtx, cl, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					bg := mix(p.Dialog, p.Hover, u.hover(gtx, cl))
					return background(gtx, bg, 0, func(gtx C) D {
						return vcenter(gtx, gtx.Dp(68), func(gtx C) D {
							return layout.Inset{Left: 20, Right: 20}.Layout(gtx, func(gtx C) D {
								box, col := icCheckBoxEmpty, p.TextSecondary
								if on {
									box, col = icCheckBox, p.Green
								}
								// A share link's picker opens the chat clicked: no boxes.
								check, gap := iconW(box, 24, col), layout.Spacer{Width: 18}.Layout
								if d.shareText != "" {
									check, gap = layout.Spacer{}.Layout, layout.Spacer{}.Layout
								}
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(check),
									layout.Rigid(gap),
									layout.Rigid(func(gtx C) D {
										if r.id == statusRowID {
											return u.avatar(gtx, u.meID, "", false, 44) // your own picture
										}
										return u.avatar(gtx, r.id, r.name, r.group, 44)
									}),
									layout.Rigid(layout.Spacer{Width: 14}.Layout),
									layout.Flexed(1, func(gtx C) D {
										if r.about == "" {
											return u.label(16, r.name, p.Text, labelOpts{maxLines: 1}).Layout(gtx)
										}
										return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
											layout.Rigid(u.label(16, r.name, p.Text, labelOpts{maxLines: 1}).Layout),
											layout.Rigid(layout.Spacer{Height: 2}.Layout),
											layout.Rigid(u.label(14, r.about, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
										)
									}),
								)
							})
						})
					})
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			if bar == 0 {
				return D{}
			}
			// The bar slides up as the list makes room for it.
			full := record(gtx, func(gtx C) D { return u.forwardBar(gtx, d) })
			h := lerpInt(0, full.size.Y, bar)
			defer clip.Rect{Max: image.Pt(full.size.X, h)}.Push(gtx.Ops).Pop()
			full.at(gtx, 0, 0)
			return D{Size: image.Pt(full.size.X, h)}
		}),
	)
}

// fwdRow is a row of the forward picker: a section's header, or a chat or
// contact to pick.
type fwdRow struct {
	header          string
	id, name, about string
	group           bool
}

// readForwardPeople reads the saved contacts once: their abouts, and the
// ones with no chat for the Contacts section.
func (u *UI) readForwardPeople(d *dialogState) {
	d.read = true
	chats := make(map[string]bool, len(u.chats))
	for _, c := range u.chats {
		chats[c.ID] = true
	}
	d.abouts = map[string]string{}
	for _, ct := range u.backend.Contacts() {
		if ct.About != "" {
			d.abouts[ct.ID] = ct.About
		}
		if !chats[ct.ID] {
			d.people = append(d.people, ct)
		}
	}
}

// forwardRows lists the chats that match the search under "Recent chats",
// then the saved contacts you have no chat with under "Contacts", each
// person with their about, like WhatsApp.
func (u *UI) forwardRows(d *dialogState) []fwdRow {
	if d.mentionFor != "" {
		return u.customMentionRows(d)
	}
	q := strings.ToLower(trimSpace(d.search.Text()))
	digits, number := typedDigits(q)
	keep := func(id string, group bool) bool {
		switch {
		case d.contacts && (group || isChannelID(id)):
			return false // only people can be shared
		case d.share != "" && (id == d.share || isChannelID(id)):
			return false
		case d.addTo != "" && (group || indexOf(d.members, id) >= 0):
			return false // already in the group
		}
		return true
	}
	rows := d.rows[:0] // reused every frame
	if statusShareable(d.fwd) && (q == "" || strings.Contains("my status", q)) {
		// As phones offer a channel's post: your status first.
		rows = append(rows, fwdRow{header: "Status"}, fwdRow{id: statusRowID, name: "My status", about: "Share to your status"})
	}
	n := len(rows)
	for _, c := range u.chats {
		if !keep(c.ID, c.IsGroup) || (d.contacts && c.Self) || c.Locked {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(c.Name), q) {
			if len(rows) == n {
				rows = append(rows, fwdRow{header: "Recent chats"})
			}
			r := fwdRow{id: c.ID, name: c.Name, group: c.IsGroup}
			if !c.IsGroup {
				r.about = d.abouts[c.ID]
			}
			rows = append(rows, r)
		}
	}
	n = len(rows)
	for _, ct := range d.people {
		if !keep(ct.ID, false) {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(ct.Name), q) ||
			(number && strings.Contains(digitsOf(ct.Phone), digits)) {
			if len(rows) == n {
				rows = append(rows, fwdRow{header: "Contacts"})
			}
			rows = append(rows, fwdRow{id: ct.ID, name: ct.Name, about: ct.About})
		}
	}
	d.rows = rows
	return rows
}

// statusQualityRow offers the qualities a share to My status can go out
// at, as the send view's quality menu does: Standard, HD and, while that
// extra feature is on, Raw.
func (u *UI) statusQualityRow(gtx C, d *dialogState) D {
	p := u.pal
	qs := []model.Quality{model.QualityStandard, model.QualityHD}
	if u.rawPhotos {
		qs = append(qs, model.QualityRaw)
	}
	names := map[model.Quality]string{model.QualityStandard: "Standard", model.QualityHD: "HD", model.QualityRaw: "Raw"}
	kids := []layout.FlexChild{
		layout.Rigid(u.label(14, "Status quality", p.TextSecondary, labelOpts{maxLines: 1}).Layout),
	}
	for _, q := range qs {
		c := u.btn("fwd:quality:" + qualityPrefs[q])
		if c.Clicked(gtx) {
			d.statusQuality = q
			u.backend.SetPref(prefPhotoQuality, qualityPrefs[q])
		}
		var on float32
		if d.statusQuality == q {
			on = 1
		}
		kids = append(kids, layout.Rigid(layout.Spacer{Width: 8}.Layout), layout.Rigid(func(gtx C) D {
			return u.chip(gtx, c, on, func(gtx C) D {
				col := p.ChipText
				if on > 0 {
					col = p.ChipActiveText
				}
				return layout.Inset{Left: 12, Right: 12}.Layout(gtx, u.label(14, names[q], col, labelOpts{maxLines: 1}).Layout)
			})
		}))
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return background(gtx, p.Panel, 0, func(gtx C) D {
		return layout.Inset{Left: 24, Right: 16, Top: 12}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
		})
	})
}

// shareToStatus posts m, a channel's post, to your status as phones share
// one: a picture of its card (statuscard.go), which the backend turns into
// a video of a video post. A photo or sticker not downloaded yet is shared
// once it is (shareDownloaded): its card would show nothing.
func (u *UI) shareToStatus(m *model.Message, q model.Quality) {
	if (m.Media == model.MediaImage || m.Media == model.MediaSticker) && u.backend.MediaData(m.ChatID, m.ID) == nil {
		u.statusShares = append(u.statusShares, pendingShare{m, q})
		u.toast("Sharing to status once it downloads…")
		return
	}
	u.postShare(m, q)
}

func (u *UI) postShare(m *model.Message, q model.Quality) {
	path, sh, err := u.renderShareCard(m)
	if err != nil {
		u.toast("Couldn't share to status")
		return
	}
	u.backend.PostStatus(model.StatusPost{File: &model.Attachment{Path: path, Media: model.MediaImage, Quality: q}, Share: &sh})
}

// pendingShare is a post shared to status waiting for its picture.
type pendingShare struct {
	m *model.Message
	q model.Quality
}

// shareDownloaded shares the posts that waited for e's download.
func (u *UI) shareDownloaded(e model.MediaEvent) {
	keep := u.statusShares[:0]
	for _, p := range u.statusShares {
		switch {
		case p.m.ChatID != e.ChatID || p.m.ID != e.MsgID:
			keep = append(keep, p)
		case e.Failed:
			u.toast("Couldn't share to status: the post didn't download")
		default:
			u.postShare(p.m, p.q)
		}
	}
	u.statusShares = keep
}

// statusRowID is the forward picker's My status row.
const statusRowID = "status@broadcast"

// statusShareable reports whether msgs can all go to your status: posts of
// a channel, or messages forwarded from one, that are text, a photo, a
// video, a GIF or a sticker, as phones share them.
func statusShareable(msgs []*model.Message) bool {
	for _, m := range msgs {
		if !isChannelID(m.ChatID) && m.FromChannel == nil {
			return false
		}
		switch {
		case m.Kind == model.KindDeleted || m.Kind == model.KindUnsupported || m.Kind == model.KindWaiting:
			return false
		case m.Media == model.MediaImage, m.Media == model.MediaGIF, m.Media == model.MediaSticker,
			m.Media == model.MediaVideo && !m.Round:
		case m.Media == model.MediaNone && trimSpace(m.Text) != "" && !hasCard(m):
		default:
			return false
		}
	}
	return len(msgs) > 0
}

// digitsOf returns the digits of a phone number.
func digitsOf(phone string) string {
	d, _ := typedDigits(phone)
	return d
}

// forwardName is the name of a chat or contact in the forward picker.
func (u *UI) forwardName(d *dialogState, id string) string {
	if d.mentionFor != "" {
		return u.customMentionMember(d.mentionFor, id)
	}
	if id == statusRowID {
		return "My status"
	}
	if c := u.chatByID(id); c != nil {
		return c.Name
	}
	for _, ct := range d.people {
		if ct.ID == id {
			return ct.Name
		}
	}
	return ""
}

// forwardBar names the picked chats next to the send button.
func (u *UI) forwardBar(gtx C, d *dialogState) D {
	var names []string
	for _, id := range d.picked {
		if n := u.forwardName(d, id); n != "" {
			names = append(names, n)
		}
	}
	send := icSend
	if d.mentionFor != "" {
		send = icTick
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	if indexOf(d.picked, statusRowID) >= 0 {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.statusQualityRow(gtx, d) }),
			layout.Rigid(func(gtx C) D { return u.forwardSendRow(gtx, names, send) }),
		)
	}
	return u.forwardSendRow(gtx, names, send)
}

// forwardSendRow is the forward bar's row of the names picked and Send.
func (u *UI) forwardSendRow(gtx C, names []string, send *icon.Icon) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return background(gtx, p.Panel, 0, func(gtx C) D {
		return vcenter(gtx, gtx.Dp(72), func(gtx C) D {
			return layout.Inset{Left: 24, Right: 16}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, u.label(15, strings.Join(names, ", "), p.TextSecondary, labelOpts{maxLines: 1}).Layout),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Rigid(func(gtx C) D {
						c := u.btn("fwd:send")
						return clickable(gtx, c, func(gtx C) D {
							sz := gtx.Dp(52)
							fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(p.Green, p.Text, 0.1*u.hover(gtx, c)))
							return centerIn(gtx, sz, iconW(send, 24, p.OnGreen))
						})
					}),
				)
			})
		})
	})
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// searchField is a rounded search box around an editor.
func (u *UI) searchField(gtx C, ed *widget.Editor, hint string) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return background(gtx, p.Search, 20, func(gtx C) D {
		return vcenter(gtx, gtx.Dp(40), func(gtx C) D {
			return layout.Inset{Left: 14, Right: 12}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(iconW(icSearch, 20, p.TextSecondary)),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Flexed(1, func(gtx C) D {
						e := material.Editor(u.th, ed, hint)
						e.TextSize = 15
						e.Color = p.Text
						e.HintColor = p.TextSecondary
						return e.Layout(gtx)
					}),
				)
			})
		})
	})
}

// toastState is a short notice at the bottom of the window.
type toastState struct {
	text  string
	until time.Time
	anim  tween
}

func (u *UI) toast(s string) { u.toastMsg.text, u.toastMsg.until = s, u.now().Add(4*time.Second) }

func (u *UI) layoutToast(gtx C) {
	t := &u.toastMsg
	if t.text == "" {
		return
	}
	on := u.now().Before(t.until)
	v := t.anim.step(gtx, on, durDialog)
	if v == 0 && !on {
		t.text = ""
		return
	}
	if on {
		gtx.Execute(op.InvalidateCmd{At: t.until})
	}
	p := u.pal
	sz := gtx.Constraints.Max
	card := record(gtx, func(gtx C) D {
		gtx.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(560), sz.X-gtx.Dp(32)), sz.Y)}
		return layout.Inset{Left: 20, Right: 20, Top: 13, Bottom: 13}.Layout(gtx,
			u.label(14.5, t.text, p.ToastText, labelOpts{maxLines: 2, align: text.Start}).Layout)
	})
	x := gtx.Dp(railWidth) + gtx.Dp(24)
	y := sz.Y - card.size.Y - gtx.Dp(24)
	// It rises into place and sinks away.
	e := easeOut(v)
	defer pushFx(gtx, e, moveBy(0, float32(gtx.Dp(16))*(1-e))).Pop()
	rect := image.Rectangle{Max: card.size}.Add(image.Pt(x, y))
	fillRRect(gtx, rect.Add(image.Pt(0, gtx.Dp(2))).Inset(-gtx.Dp(1)), gtx.Dp(9), p.Shadow)
	fillRRect(gtx, rect, gtx.Dp(8), p.Toast)
	card.at(gtx, x, y)
}
