package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Posting your own status updates. The Status page's ⊕ (and "My status"
// before you've posted anything) offers photos and videos, which go
// through the send view like files for a chat, with statusChatID as their
// chat, or text, which is written in a full-window composer on a colored
// background.

// postingStatus reports whether the send view holds status updates.
func (u *UI) postingStatus() bool {
	return len(u.attach.files) > 0 && isStatusDestination(u.attach.chatID)
}

// statusFiles keeps the photos and videos among files: nothing else can be
// a status.
func (u *UI) statusFiles(files []*attachFile) []*attachFile {
	var keep []*attachFile
	for _, f := range files {
		if f.Media == model.MediaImage || f.Media == model.MediaVideo || u.status.groupID != "" && (f.Media == model.MediaAudio || f.Media == model.MediaVoice) {
			keep = append(keep, f)
		} else {
			removeTemps([]*attachFile{f})
		}
	}
	if len(keep) < len(files) {
		message := "Only photos and videos can be posted to your status."
		if u.status.groupID != "" {
			message = "Choose photos, videos or audio for this group status."
		}
		u.toast(message)
	}
	return keep
}

// openStatusAdd opens the ⊕ menu at the pointer.
func (u *UI) openStatusAdd() {
	u.ctx = ctxMenu{kind: ctxStatusAdd, at: u.mouse}
}

func (u *UI) statusAddItems() []menuItem {
	items := []menuItem{
		{key: "st-photos", ic: icPhotosFill, label: "Photos & videos", run: u.pickStatusMedia},
		{key: "st-text", ic: icEdit, label: "Text", run: u.openStatusText},
	}
	if u.status.groupID != "" {
		items = append(items, menuItem{key: "st-audio", ic: icMic, label: "Audio", run: u.pickGroupStatusAudio})
	}
	return items
}

func (u *UI) statusMenuItems() []menuItem {
	return []menuItem{
		{key: "st-privacy", ic: icLockOutline, label: "Status privacy", run: u.openStatusPrivacy},
	}
}

// pickStatusMedia opens the file dialog for photos and videos to post.
func (u *UI) pickStatusMedia() {
	if a := &u.attach; len(a.files) > 0 && a.chatID != u.statusDestination() {
		u.toast("Send or close the files you're attaching to a chat first.")
		return
	}
	u.pickFiles(u.statusDestination(), "Choose photos and videos", []filepick.Filter{
		{Name: "Photos and videos", Exts: append(append([]string(nil), photoExts...), videoExts...)},
	})
}

// statusColors are the backgrounds a text status cycles through, from
// WhatsApp's.
var statusColors = []uint32{
	0xff54c265, 0xff26c4dc, 0xff5696ff, 0xff8294ca, 0xff6e257e, 0xffa62c71,
	0xffff8a8c, 0xffc1a03f, 0xff90a841, 0xff7acba5, 0xff792138, 0xff243640,
}

// maxStatusText is how long a text status can be.
const maxStatusText = 700

// statusTextState is the text status composer.
type statusTextState struct {
	groupID string
	open    bool
	closing bool // fading out
	anim    tween
	ed      widget.Editor
	color   int // index in statusColors
	font    int // index in statusFonts, which Aa cycles
	// audience says who it goes to (statusAudienceLabel), "" while unknown.
	audience string
	// privacy: its audience chip opened Status privacy, drawn over the
	// composer's left side as WhatsApp does, rather than in the list.
	privacy bool
}

func (s *statusTextState) isOpen() bool { return s.open && !s.closing }

func (u *UI) openStatusText() {
	s := &u.status.text
	s.open, s.closing = true, false
	s.groupID = u.status.groupID
	s.ed.Submit, s.ed.MaxLen, s.ed.Alignment = true, maxStatusText, text.Middle
	s.ed.SetText("")
	s.color = int(u.now().Unix()/60) % len(statusColors)
	s.font = 0
	s.audience = statusAudienceLabel(u.backend.StatusPrivacy())
	u.requestFocus(&s.ed)
}

// statusAudienceLabel says who your status goes to, "" if it isn't known.
func statusAudienceLabel(p *model.StatusPrivacy) string {
	if p == nil {
		return ""
	}
	who := "Contacts"
	switch p.Audience {
	case model.AudienceExcept:
		who = itoa(p.Count) + " excluded"
	case model.AudienceOnly:
		who = itoa(p.Count) + " included"
	case model.AudienceClose:
		who = "Close friends"
	case model.AudienceList:
		l := p.List(p.ListID)
		if l == nil {
			return ""
		}
		who = l.Name
	}
	return "Status (" + who + ")"
}

func (u *UI) closeStatusText() {
	s := &u.status.text
	if s.isOpen() {
		if u.picker.mode == pickStatus {
			u.closePicker()
		}
		s.closing = true
		u.requestFocus(nil)
	}
	if s.privacy {
		u.closeStatusPrivacy() // opened from its audience chip
		s.privacy = false
	}
}

// postStatusText posts the typed text and closes the composer.
func (u *UI) postStatusText() {
	s := &u.status.text
	txt := trimSpace(s.ed.Text())
	if !s.isOpen() || txt == "" {
		return
	}
	u.backend.PostStatus(model.StatusPost{GroupID: s.groupID, Text: txt, Background: statusColors[s.color], Font: statusFonts[s.font].proto})
	u.closeStatusText()
}

// statusTextSize shrinks the text as it gets longer, like WhatsApp.
func statusTextSize(n int) unit.Sp {
	switch {
	case n <= 80:
		return 34
	case n <= 240:
		return 27
	}
	return 21
}

// layoutStatusText draws the text status composer over the whole window:
// the text in the middle of its background, close, emoji and color buttons
// at the top, who it goes to and the send button in the bottom corners.
func (u *UI) layoutStatusText(gtx C) {
	s := &u.status.text
	if !s.open {
		return
	}
	p := u.pal
	if s.isOpen() {
		if u.btn("stt:close").Clicked(gtx) {
			u.closeStatusText()
		}
		if u.btn("stt:color").Clicked(gtx) {
			s.color = (s.color + 1) % len(statusColors)
			u.requestFocus(&s.ed)
		}
		if u.btn("stt:font").Clicked(gtx) {
			s.font = (s.font + 1) % len(statusFonts)
			u.requestFocus(&s.ed)
		}
		if u.btn("stt:emoji").Clicked(gtx) {
			u.openPicker(pickStatus, nil)
		}
		for {
			ev, ok := s.ed.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				u.postStatusText()
			}
		}
		if u.btn("stt:send").Clicked(gtx) {
			u.postStatusText()
		}
	}
	a := s.anim.step(gtx, s.isOpen(), durDialog)
	if a == 0 && s.closing {
		s.open, s.closing = false, false
		s.ed.SetText("")
		return
	}
	if !s.isOpen() {
		var done func()
		gtx, done = fadeOut(gtx)
		defer done()
	}
	sz := gtx.Constraints.Max
	e := easeOut(a)
	// The background fades and the rest fades with it, as in the status
	// viewer.
	fillRect(gtx, image.Rectangle{Max: sz}, faded(argbColor(statusColors[s.color]), e))
	if s.isOpen() {
		// Nothing underneath takes clicks; a click anywhere types.
		bg := u.btn("stt:bg")
		if noFocus(bg).Clicked(gtx) {
			u.requestFocus(&s.ed)
		}
		bgtx := gtx
		bgtx.Constraints = layout.Exact(sz)
		noFocus(bg).Layout(bgtx, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	}
	defer pushFx(gtx, e, f32.Affine2D{}).Pop()
	white := rgb(0xffffff)

	tr := op.Offset(image.Pt(gtx.Dp(16), gtx.Dp(16))).Push(gtx.Ops)
	u.iconButton(gtx, u.btn("stt:close"), icClose, 48, 30, white)
	tr.Pop()
	tr = op.Offset(image.Pt(sz.X-gtx.Dp(64), gtx.Dp(16))).Push(gtx.Ops)
	u.iconButton(gtx, u.btn("stt:color"), icPalette, 48, 26, white)
	tr.Pop()
	tr = op.Offset(image.Pt(sz.X-gtx.Dp(116), gtx.Dp(16))).Push(gtx.Ops)
	u.statusFontButton(gtx, white)
	tr.Pop()
	tr = op.Offset(image.Pt(sz.X-gtx.Dp(168), gtx.Dp(16))).Push(gtx.Ops)
	u.iconButton(gtx, u.btn("stt:emoji"), icEmoji, 48, 26, white)
	tr.Pop()

	// The text, centered in what's left.
	n := len([]rune(s.ed.Text()))
	w := min(sz.X-2*gtx.Dp(80), gtx.Dp(720))
	box := record(gtx, func(gtx C) D {
		gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, max(0, sz.Y-gtx.Dp(200)))}
		ed := u.editor(&s.ed, "Type a status")
		ed.TextSize = statusTextSize(n)
		ed.Color = white
		ed.HintColor = argb(0xffffff, 0xb0)
		ed.SelectionColor = argb(0xffffff, 0x50)
		f := statusFonts[s.font]
		ed.Font.Typeface, ed.Font.Weight, ed.Font.Style = f.face, f.weight, f.style
		return ed.Layout(gtx)
	})
	box.at(gtx, (sz.X-w)/2, (sz.Y-box.size.Y)/2)

	if s.groupID != "" {
		name := "Group status"
		if c := u.chatByID(s.groupID); c != nil {
			name = "Status · " + c.Name
		}
		label := record(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			gtx.Constraints.Max.X = max(0, sz.X-gtx.Dp(96))
			return u.label(16, name, white, labelOpts{maxLines: 1}).Layout(gtx)
		})
		label.at(gtx, (sz.X-label.size.X)/2, gtx.Dp(76))
	}

	// Characters left, once it's getting long.
	if left := maxStatusText - n; left <= 100 {
		cnt := record(gtx, u.label(14, itoa(left), argb(0xffffff, 0xc0)).Layout)
		cnt.at(gtx, (sz.X-cnt.size.X)/2, (sz.Y+box.size.Y)/2+gtx.Dp(12))
	}

	if s.audience != "" && s.groupID == "" {
		// WhatsApp's audience chip: an outlined pill that opens Status
		// privacy, to change who sees it before posting.
		chip := u.btn("stt:audience")
		if chip.Clicked(gtx) && s.isOpen() {
			s.privacy = true
			u.openStatusPrivacy()
		}
		who := record(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			gtx.Constraints.Max.X = max(0, sz.X-gtx.Dp(148))
			return clickable(gtx, chip, func(gtx C) D {
				in := layout.Inset{Left: 14, Right: 16, Top: 8, Bottom: 8}
				m := op.Record(gtx.Ops)
				d := in.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return statusIcon(gtx, 20, white, false) }),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(u.label(15, s.audience, white, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
					)
				})
				c := m.Stop()
				rr := d.Size.Y / 2
				if a := u.hover(gtx, chip); a > 0 {
					fillRRect(gtx, image.Rectangle{Max: d.Size}, rr, argb(0xffffff, uint8(0x26*a)))
				}
				strokeRRect(gtx, image.Rectangle{Max: d.Size}, rr, float32(max(1, gtx.Dp(1))), argb(0xffffff, 0xb0))
				c.Add(gtx.Ops)
				return d
			})
		})
		who.at(gtx, gtx.Dp(24), sz.Y-gtx.Dp(62)-who.size.Y/2)
	}
	if s.privacy {
		if !u.status.privacy.open() && !u.statusPrivacyShown() {
			s.privacy = false
		} else {
			// Over the composer's left side, the width of the chat list.
			w := u.listWidth(gtx, sz.X-gtx.Dp(railWidth))
			pg := gtx
			pg.Constraints = layout.Exact(image.Pt(w, sz.Y))
			fillRect(pg, image.Rectangle{Max: image.Pt(w, sz.Y)}, p.Panel)
			u.layoutStatusPrivacy(pg)
		}
	}

	{
		// The send button is always there, as WhatsApp's: dim until there's
		// something to post.
		ready := trimSpace(s.ed.Text()) != ""
		d := gtx.Dp(60)
		tr := op.Offset(image.Pt(sz.X-gtx.Dp(32)-d, sz.Y-gtx.Dp(32)-d)).Push(gtx.Ops)
		c := u.btn("stt:send")
		draw := func(gtx C) D {
			bg, fg := mix(p.Green, white, 0.12*u.hover(gtx, c)), p.OnGreen
			if !ready {
				bg, fg = faded(p.Green, 0.45), faded(p.OnGreen, 0.55)
			}
			fillCircle(gtx, image.Pt(d/2, d/2), d/2, bg)
			return centerIn(gtx, d, iconW(icSend, 26, fg))
		}
		if ready {
			clickable(gtx, c, draw)
		} else {
			draw(gtx)
		}
		tr.Pop()
	}
}

// A separate UI destination prevents a group story becoming a chat attachment.
const groupStatusPrefix = "group-status:"

func isStatusDestination(id string) bool {
	return id == statusChatID || strings.HasPrefix(id, groupStatusPrefix)
}
func statusGroup(id string) string {
	if strings.HasPrefix(id, groupStatusPrefix) {
		return strings.TrimPrefix(id, groupStatusPrefix)
	}
	return ""
}
func (u *UI) statusDestination() string {
	if u.status.groupID != "" {
		return groupStatusPrefix + u.status.groupID
	}
	return statusChatID
}
func (u *UI) pickGroupStatusAudio() {
	if a := &u.attach; len(a.files) > 0 && a.chatID != u.statusDestination() {
		u.toast("Send or close your current attachments first.")
		return
	}
	u.pickFiles(u.statusDestination(), "Choose audio for group status", []filepick.Filter{{Name: "Audio", Exts: []string{"ogg", "opus", "mp3", "m4a", "wav", "aac"}}})
}
func (u *UI) openGroupStatus(id string) {
	u.setPage(pageStatus)
	u.status.groupID = id
}

// statusFonts are the typefaces Aa cycles through, each with the number
// the protocol sends it as, so phones show it in theirs.
var statusFonts = []struct {
	face   font.Typeface
	weight font.Weight
	style  font.Style
	proto  int32
}{
	{"", font.Normal, font.Regular, 0},       // SYSTEM
	{"", font.Bold, font.Regular, 6},         // SYSTEM_BOLD
	{"Go Mono", font.Bold, font.Regular, 10}, // COURIERPRIME_BOLD
	{"Go", font.Normal, font.Italic, 2},      // FB_SCRIPT
}

// statusFontButton is the composer's Aa, which moves to the next typeface.
func (u *UI) statusFontButton(gtx C, col color.NRGBA) D {
	c := u.btn("stt:font")
	return clickable(gtx, c, func(gtx C) D {
		sz := gtx.Dp(48)
		if a := u.hover(gtx, c); a > 0 {
			fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, argb(0xffffff, uint8(0x26*a)))
		}
		return centerIn(gtx, sz, u.label(17, "Aa", col, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
	})
}
