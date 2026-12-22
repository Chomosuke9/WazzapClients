package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/camera"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/osclip"
	"github.com/chomosuke9/wazzapclients/internal/photo"
)

// The composer's attach menu: files picked with the system's dialog,
// pasted or dropped on the window open the send view (sendview.go), where
// each gets a caption and photos can be edited before they go out.
// Contacts and polls open their own dialogs.

// attachState holds the files picked to send.
type attachState struct {
	files   []*attachFile
	cur     int             // the file the send view shows
	chatID  string          // the chat they go to
	draft   string          // a status's: the composer's text before; the composer holds captions meanwhile
	results chan pickResult // from the file dialog's goroutine, and pastes
	picking bool            // a file dialog is open
	// cameraStop stops waiting for the camera app's photo (takePhoto).
	cameraStop context.CancelFunc

	// quality is how photos are sent. est holds, per photo, what each
	// quality makes of it, for the quality menu; estimating a photo
	// decodes it, so it waits until the menu opens.
	quality   model.Quality
	est       map[string]*photoEst
	estimates chan photoEst

	// The send view slides in and out; ghost is what it showed, while
	// it slides away. refocus gives the composer the keys once it's gone:
	// the composer's editor isn't laid out while it slides, and Gio drops
	// the focus of a handler a frame leaves out.
	anim     tween
	ghost    []*attachFile
	ghostCur int
	refocus  bool
	ed       editState
	dropAnim tween // the hint while files are dragged over the window

	outbox  []*outItem      // files on their way out, see editrender.go
	held    []*heldCmd      // commands that took files, waiting for their renders (whisper.go)
	renders chan *renderJob // edited photos being rendered

	demoEdit string // cmd/screenshot's sample edit still to make: edit, crop or filter

	pastes  chan pasteProbe // what a Ctrl+V found on the system clipboard
	pasting bool            // a pasteProbe is on its way
}

// pasteProbe is what pasteFiles found on the system clipboard.
type pasteProbe struct {
	chatID string
	paths  []string    // files copied in a file manager
	img    image.Image // a picture, when there's no text
}

// attachFile is a file in the send view.
type attachFile struct {
	model.Attachment
	caption string
	edit    photoEdit
	orig    image.Point // a photo's full size, once the editor has decoded it
	temp    bool        // the app's own file (a pasted picture), removed once sent or dropped
}

// current returns the file the send view shows, or nil.
func (a *attachState) current() *attachFile {
	if a.cur >= 0 && a.cur < len(a.files) {
		return a.files[a.cur]
	}
	return nil
}

type photoEst struct {
	path string
	photo.Estimate
	ready bool // false while it is being worked out
}

type pickResult struct {
	chatID string
	files  []model.Attachment
	temp   bool // files the app wrote (pasted pictures)
	camera bool // from the camera app (takePhoto)
	err    error
}

// Extensions the attach menu's dialogs offer, and how each is sent.
var (
	photoExts = []string{"jpg", "jpeg", "png", "webp", "gif"}
	videoExts = []string{"mp4", "m4v", "3gp"}
	audioExts = []string{"mp3", "m4a", "aac", "ogg", "opus", "oga", "wav", "amr"}
)

func hasExt(path string, exts []string) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	for _, e := range exts {
		if e == ext {
			return true
		}
	}
	return false
}

// Colors of the attach menu's icons, from WhatsApp.
var (
	attachDocument    = rgb(0x7f66ff)
	attachPhotos      = rgb(0x007bfc)
	attachAudio       = rgb(0xfa6533)
	attachContact     = rgb(0x009de2)
	attachPoll        = rgb(0xffbc38)
	attachCamera      = rgb(0xff2e74)
	attachEvent       = rgb(0xff2e74)
	attachInteractive = rgb(0x53bdeb)
	attachSticker     = rgb(0x02a698)
)

// openAttachMenu opens the attach menu above the pointer (the attach
// button).
func (u *UI) openAttachMenu() {
	if u.selected == nil {
		return
	}
	u.ctx = ctxMenu{kind: ctxAttach, chatID: u.selected.ID, at: u.mouse}
}

// attachMenuItems mirrors WhatsApp's attach menu. Camera takes the photo
// with the system's camera app (takePhoto), and New sticker is /sticker's
// maker.
func (u *UI) attachMenuItems(c *model.Chat) []menuItem {
	if isChannelID(c.ID) {
		// A channel's posts are photos, videos, stickers and polls.
		return []menuItem{
			{key: "photos", ic: icPhotosFill, col: attachPhotos, label: "Photos & videos", run: func() {
				u.pickFiles(c.ID, "Choose photos and videos", []filepick.Filter{
					{Name: "Photos and videos", Exts: append(append([]string(nil), photoExts...), videoExts...)},
				})
			}},
			{key: "camera", ic: icCameraFill, col: attachCamera, label: "Camera", run: func() { u.takePhoto(c.ID) }},
			{key: "poll", ic: pollIcon, col: attachPoll, label: "Poll", run: func() { u.openPoll() }},
			{key: "newsticker", ic: icStickerFill, col: attachSticker, label: "New sticker", run: func() { u.makeSticker(c) }},
		}
	}
	items := []menuItem{
		{key: "doc", ic: icDocumentFill, col: attachDocument, label: "Document", run: func() {
			u.pickFiles(c.ID, "Choose documents", nil)
		}},
		{key: "photos", ic: icPhotosFill, col: attachPhotos, label: "Photos & videos", run: func() {
			u.pickFiles(c.ID, "Choose photos and videos", []filepick.Filter{
				{Name: "Photos and videos", Exts: append(append([]string(nil), photoExts...), videoExts...)},
			})
		}},
		{key: "camera", ic: icCameraFill, col: attachCamera, label: "Camera", run: func() { u.takePhoto(c.ID) }},
		{key: "audio", ic: icHeadphonesFill, col: attachAudio, label: "Audio", run: func() {
			u.pickFiles(c.ID, "Choose audio", []filepick.Filter{{Name: "Audio", Exts: audioExts}})
		}},
	}
	items = append(items,
		menuItem{key: "contact", ic: icPerson, col: attachContact, label: "Contact", run: func() { u.openContactPicker() }},
		menuItem{key: "poll", ic: pollIcon, col: attachPoll, label: "Poll", run: func() { u.openPoll() }},
		menuItem{key: "event", ic: icEventFill, col: attachEvent, label: "Event", run: func() { u.openNewEvent() }})
	if u.interactive { // an extra feature
		items = append(items, menuItem{key: "interactive", ic: icList, col: attachInteractive, label: "Interactive message", run: func() { u.openInteractive() }})
	}
	return append(items,
		menuItem{key: "newsticker", ic: icStickerFill, col: attachSticker, label: "New sticker", run: func() { u.makeSticker(c) }})
}

// openFiles is the system's file dialog (tests replace it).
var openFiles = filepick.Open

// pickFiles opens the system's file dialog in the background. Files of
// the dialog's filters go out as photos, videos or audio; everything else
// (and anything from "Document") as a document.
func (u *UI) pickFiles(chatID, title string, filters []filepick.Filter) {
	a := &u.attach
	if a.picking {
		return
	}
	if a.results == nil {
		a.results = make(chan pickResult, 1)
	}
	a.picking = true
	notify, results := u.images.invalidate, a.results
	asDocs := filters == nil
	if asDocs {
		filters = []filepick.Filter{{Name: "All files"}}
	} else {
		filters = append(filters, filepick.Filter{Name: "All files"})
	}
	go func() {
		paths, err := openFiles(title, true, filters...)
		r := pickResult{chatID: chatID, err: err}
		for _, p := range paths {
			media := model.MediaDocument
			if !asDocs {
				media = fileMedia(p)
			}
			r.files = append(r.files, model.Attachment{Path: p, Media: media})
		}
		results <- r
		if notify != nil {
			notify()
		}
	}()
}

// fileMedia is how a picked file goes out, by its extension.
func fileMedia(path string) model.Media {
	switch {
	case hasExt(path, photoExts):
		return model.MediaImage
	case hasExt(path, videoExts):
		return model.MediaVideo
	case hasExt(path, audioExts):
		return model.MediaAudio
	}
	return model.MediaDocument
}

// takePhoto opens the system's camera app and, once it saves a photo or
// video, opens the send view with it, ready to go to chatID. WhatsApp
// Desktop draws its own viewfinder; capturing here would need each
// system's capture API, which the camera app already wraps.
func (u *UI) takePhoto(chatID string) {
	a := &u.attach
	if a.results == nil {
		a.results = make(chan pickResult, 1)
	}
	if a.cameraStop != nil {
		a.cameraStop() // a second Camera waits for the newest photo only
	}
	ctx, stop := context.WithCancel(context.Background())
	a.cameraStop = stop
	notify, results := u.images.invalidate, a.results
	u.toast("Take a photo in the Camera app. It opens here to send.")
	go func() {
		defer stop()
		path, err := camera.Take(ctx)
		if errors.Is(err, context.Canceled) {
			return // a newer Camera took over
		}
		r := pickResult{chatID: chatID, camera: true, err: err}
		if path != "" {
			media := model.MediaImage
			if hasExt(path, videoExts) || hasExt(path, []string{"mov", "webm"}) {
				media = model.MediaVideo
			}
			r.files = []model.Attachment{{Path: path, Media: media}}
		}
		results <- r
		if notify != nil {
			notify()
		}
	}()
}

// updateAttach takes the files the dialog returned.
func (u *UI) updateAttach() {
	a := &u.attach
	select {
	case r := <-a.results:
		if !r.temp && !r.camera {
			a.picking = false
		}
		switch {
		case r.camera && r.err != nil:
			u.toast("No camera app found.")
		case r.camera && len(r.files) == 0:
			// Cancelled, or nothing was taken.
		case r.err == filepick.ErrUnsupported:
			u.toast("No file dialog found. Install xdg-desktop-portal (or zenity) to attach files.")
		case r.err != nil:
			u.toast("Couldn't open the file dialog: " + r.err.Error())
		default:
			if r.chatID == "" && len(r.files) > 0 { // Send document: to which chat?
				u.dialog = dialogState{kind: dialogForward, sendFiles: r.files}
				u.dialog.search.SingleLine = true
				u.dialog.list.Axis = layout.Vertical
				u.requestFocus(&u.dialog.search)
				break
			}
			files := make([]*attachFile, len(r.files))
			for i, f := range r.files {
				files[i] = &attachFile{Attachment: f, temp: r.temp}
			}
			u.addFiles(r.chatID, files)
		}
	default:
	}
	u.updateRenders()
	for {
		select {
		case e := <-a.estimates:
			if a.est[e.path] != nil {
				*a.est[e.path] = e
			}
			continue
		default:
		}
		break
	}
	if len(a.files) == 0 {
		a.est = nil // nothing left to estimate for
	}
}

// hasPhotos reports whether a picked file goes out as a photo.
func (a *attachState) hasPhotos() bool {
	for _, f := range a.files {
		if f.Media == model.MediaImage {
			return true
		}
	}
	return false
}

// openQualityMenu opens the photo quality menu above the pointer (the
// tray's quality button), and starts estimating the photos' sizes.
func (u *UI) openQualityMenu() {
	if len(u.attach.files) == 0 {
		return
	}
	u.ctx = ctxMenu{kind: ctxQuality, chatID: u.attach.chatID, at: u.mouse}
	a := &u.attach
	if a.est == nil {
		a.est = map[string]*photoEst{}
	}
	if a.estimates == nil {
		a.estimates = make(chan photoEst, 16)
	}
	var paths []string
	for _, f := range a.files {
		if f.Media == model.MediaImage && a.est[f.Path] == nil {
			a.est[f.Path] = &photoEst{path: f.Path}
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 {
		return
	}
	notify, out := u.images.invalidate, a.estimates
	go func() {
		for _, path := range paths {
			e := photoEst{path: path, ready: true}
			if data, err := os.ReadFile(path); err == nil {
				release := acquireDecode(data)
				e.Estimate, _ = photo.Estimates(data)
				release()
			}
			out <- e
			if notify != nil {
				notify()
			}
		}
	}()
}

// prefPhotoQuality is the quality last picked in the quality menu, which
// the next photos go out at, after a restart too: "" (Standard), "hd" or
// "raw". It's an app preference (appPrefs).
const prefPhotoQuality = "photo_quality"

var qualityPrefs = map[model.Quality]string{model.QualityStandard: "", model.QualityHD: "hd", model.QualityRaw: "raw"}

// savedQuality is the quality last picked: Raw only while that extra
// feature is on, HD otherwise.
func savedQuality(b model.Backend, raw bool) model.Quality {
	switch b.Pref(prefPhotoQuality) {
	case "hd":
		return model.QualityHD
	case "raw":
		if raw {
			return model.QualityRaw
		}
		return model.QualityHD
	}
	return model.QualityStandard
}

// qualityMenuItems mirrors WhatsApp's photo quality menu, plus Raw when
// that extra feature is on.
func (u *UI) qualityMenuItems() []menuItem {
	a := &u.attach
	if !a.hasPhotos() {
		return nil
	}
	item := func(key, label string, q model.Quality) menuItem {
		return menuItem{key: key, label: label, sub: a.qualitySub(q), tick: a.quality == q, run: func() {
			if q == model.QualityHD && !a.hdHelps() {
				u.inform("Can't set to HD", "This media isn't HD resolution.")
				return
			}
			a.quality = q
			u.backend.SetPref(prefPhotoQuality, qualityPrefs[q])
		}}
	}
	items := []menuItem{
		item("std", "Standard quality", model.QualityStandard),
		item("hd", "HD quality", model.QualityHD),
	}
	note := "HD photos are clearer. Standard photos use less storage space and are faster to send."
	if u.rawPhotos { // an extra feature
		items = append(items, item("raw", "Raw quality", model.QualityRaw))
		note += " Raw photos are sent as they are."
	}
	return append(items, menuItem{divider: true}, menuItem{note: true, label: note})
}

// hdHelps reports whether HD would send any of the photos bigger than
// Standard. It's true while their sizes are still being worked out.
func (a *attachState) hdHelps() bool {
	for _, f := range a.files {
		if f.Media != model.MediaImage {
			continue
		}
		e := a.est[f.Path]
		if e == nil || !e.ready {
			return true
		}
		if e.W[model.QualityHD] != e.W[model.QualityStandard] || e.H[model.QualityHD] != e.H[model.QualityStandard] {
			return true
		}
	}
	return false
}

// qualitySub is a quality's size, "116 kB · 1600 x 900", or the total
// size for several photos.
func (a *attachState) qualitySub(q model.Quality) string {
	n, total := 0, 0
	var one *photoEst
	for _, f := range a.files {
		if f.Media != model.MediaImage {
			continue
		}
		e := a.est[f.Path]
		if e == nil || !e.ready {
			return "…"
		}
		n, total, one = n+1, total+e.Bytes[q], e
	}
	switch {
	case n == 0 || total == 0:
		return ""
	case n == 1:
		return formatSize(int64(total)) + " · " + itoa(one.W[q]) + " x " + itoa(one.H[q])
	}
	return formatSize(int64(total)) + " · " + itoa(n) + " photos"
}

var qualityNames = [...]string{model.QualityStandard: "Standard", model.QualityHD: "HD", model.QualityRaw: "Raw"}

// maxAttach is how many files WhatsApp sends at once.
const maxAttach = 100

// addFiles adds files to the send view, opening it, and shows the first
// new one.
func (u *UI) addFiles(chatID string, files []*attachFile) {
	a := &u.attach
	if len(files) == 0 {
		return
	}
	if u.ghostMode() {
		removeTemps(files)
		u.toast(auto.GhostText)
		return
	}
	if isStatusDestination(chatID) {
		if u.page != pageStatus || chatID != u.statusDestination() {
			// The Status page was left while the file dialog was open.
			removeTemps(files)
			return
		}
		if statusGroup(chatID) != "" {
			for _, f := range files {
				if f.Media == model.MediaDocument && hasExt(f.Path, audioExts) {
					f.Media = model.MediaAudio
				}
			}
		}
		files = u.statusFiles(files)
	} else if (u.selected == nil || u.selected.ID != chatID) && !isChannelID(chatID) && u.chatByID(chatID) != nil {
		// Another chat opened while the file dialog was open: the files
		// wait in the chat's draft.
		u.draftFiles(chatID, files)
		return
	}
	if len(a.files) > 0 && a.chatID != chatID || !isStatusDestination(chatID) &&
		(u.selected == nil || u.selected.ID != chatID || u.closedChannel(chatID)) {
		removeTemps(files)
		return
	}
	if isChannelID(chatID) {
		if files = u.channelFiles(files); len(files) == 0 {
			return
		}
	}
	if len(files) == 0 {
		return
	}
	if len(a.files)+len(files) > maxAttach {
		u.toast("You can send up to " + itoa(maxAttach) + " files at once.")
		removeTemps(files[max(0, maxAttach-len(a.files)):])
		files = files[:max(0, maxAttach-len(a.files))]
		if len(files) == 0 {
			return
		}
	}
	if len(a.files) == 0 {
		// The composer becomes the caption field, and its text the first
		// file's caption. A status's caption starts empty; the text waits.
		a.chatID, a.cur, a.ghost = chatID, 0, nil
		if isStatusDestination(chatID) {
			a.draft = u.conv.composer.Text()
			u.conv.composer.SetText("")
		}
		u.resetEditor()
		u.closePicker()
		a.files = files
	} else {
		n := len(a.files)
		a.files = append(a.files, files...)
		u.showFile(n)
	}
	u.requestFocus(&u.conv.composer)
}

// closedChannel reports whether id is a channel you can't post in: files
// dropped, pasted or picked for it go nowhere.
func (u *UI) closedChannel(id string) bool { return isChannelID(id) && !u.ownsChannel(id) }

// channelFiles keeps the photos and videos of files, which a channel's
// posts can be, and says the rest went.
func (u *UI) channelFiles(files []*attachFile) []*attachFile {
	var keep, drop []*attachFile
	for _, f := range files {
		if f.Media == model.MediaImage || f.Media == model.MediaVideo || f.Media == model.MediaGIF {
			keep = append(keep, f)
		} else {
			drop = append(drop, f)
		}
	}
	if len(drop) > 0 {
		removeTemps(drop)
		u.toast("Channels can only post photos and videos here.")
	}
	return keep
}

// classify tells how a file is sent: photos and videos as media, the
// rest as documents.
func classify(path string) model.Media {
	switch {
	case hasExt(path, photoExts):
		return model.MediaImage
	case hasExt(path, videoExts):
		return model.MediaVideo
	}
	return model.MediaDocument
}

// attachPaths adds dropped or pasted files to the open chat's send view.
func (u *UI) attachPaths(paths []string) {
	statusPage := u.page == pageStatus && (len(u.attach.files) == 0 || isStatusDestination(u.attach.chatID))
	if !statusPage && (u.selected == nil || u.closedChannel(u.selected.ID) || u.selPage != u.page) {
		u.toast("Open a chat to send files to it.")
		return
	}
	var files []*attachFile
	skipped := 0
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			skipped++
			continue
		}
		files = append(files, &attachFile{Attachment: model.Attachment{Path: p, Media: classify(p)}})
	}
	if skipped > 0 {
		u.toast("Folders can't be sent.")
	}
	if statusPage {
		// Dropped on the Status page, they become status updates.
		u.addFiles(u.statusDestination(), files)
		return
	}
	u.addFiles(u.selected.ID, files)
}

// pasteFiles looks for files or a picture on the system clipboard, on a
// goroutine: reading the clipboard asks its owner for the data, and when
// that's this app (text copied from a chat) the window's thread has to
// answer, so the UI goroutine mustn't wait for it. takePaste handles what
// it finds. Text comes first: apps like Word put a picture of copied text
// on the clipboard too.
func (u *UI) pasteFiles() {
	a := &u.attach
	if a.pastes == nil {
		a.pastes = make(chan pasteProbe, 1)
	}
	if a.pasting {
		return
	}
	a.pasting = true
	chatID, out, notify := u.selected.ID, a.pastes, u.images.invalidate
	go func() {
		// Windows' clipboard is opened and closed by the same thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		p := pasteProbe{chatID: chatID}
		if p.paths = osclip.Files(); len(p.paths) == 0 && !osclip.HasText() {
			p.img = osclip.Image()
		}
		out <- p
		if notify != nil {
			notify()
		}
	}()
}

// takePaste attaches the files or the picture pasteFiles found, or else
// pastes the clipboard's text into the composer.
func (u *UI) takePaste(gtx C, p pasteProbe) {
	if u.selected == nil || u.selected.ID != p.chatID {
		return
	}
	switch {
	case len(p.paths) > 0:
		u.attachPaths(p.paths)
	case p.img != nil:
		u.pasteImage(p.img)
	case gtx.Focused(&u.conv.composer):
		gtx.Execute(clipboard.ReadCmd{Tag: &u.conv.composer})
	}
}

// pasteImage attaches a pasted picture, written to a temporary PNG.
func (u *UI) pasteImage(img image.Image) {
	a := &u.attach
	if a.results == nil {
		a.results = make(chan pickResult, 1)
	}
	chatID, results, notify := u.selected.ID, a.results, u.images.invalidate
	go func() {
		r := pickResult{chatID: chatID, temp: true}
		var buf bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err == nil {
			if path, err := writeTemp("Pasted image.png", buf.Bytes()); err == nil {
				r.files = []model.Attachment{{Path: path, Media: model.MediaImage}}
			}
		}
		results <- r
		if notify != nil {
			notify()
		}
	}()
}

// updatePaste attaches files and pictures pasted with Ctrl+V into the
// composer (or onto a photo in the send view), and files dropped on the
// window. Pasted text still goes to the composer.
func (u *UI) updatePaste(gtx C) {
	if u.host != nil {
	drain:
		for {
			select {
			case paths := <-u.host.drops:
				u.attachPaths(paths)
			default:
				break drain
			}
		}
	}
	select {
	case p := <-u.attach.pastes:
		u.attach.pasting = false
		u.takePaste(gtx, p)
	default:
	}
	filters := []event.Filter{key.Filter{Focus: &u.conv.composer, Name: "V", Required: key.ModShortcut}}
	if len(u.attach.files) > 0 {
		filters = append(filters, key.Filter{Focus: &u.attach.ed.canvas, Name: "V", Required: key.ModShortcut})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); !ok || ke.State != key.Press {
			continue
		}
		switch {
		case u.selected != nil && !u.closedChannel(u.selected.ID):
			u.pasteFiles()
		case gtx.Focused(&u.conv.composer):
			gtx.Execute(clipboard.ReadCmd{Tag: &u.conv.composer})
		}
	}
}

// showFile shows file i in the send view, swapping the captions.
func (u *UI) showFile(i int) {
	a := &u.attach
	if i == a.cur || i < 0 || i >= len(a.files) {
		return
	}
	u.finishTyping()
	if f := a.current(); f != nil {
		f.caption = u.conv.composer.Text()
	}
	u.resetEditor()
	a.cur = i
	ed := &u.conv.composer
	ed.SetText(a.files[i].caption)
	ed.SetCaret(ed.Len(), ed.Len())
}

// removeFile takes file i out of the send view; the view closes with the
// last one.
func (u *UI) removeFile(i int) {
	a := &u.attach
	if i < 0 || i >= len(a.files) {
		return
	}
	if len(a.files) == 1 {
		u.closeSendView(false)
		return
	}
	u.finishTyping()
	if f := a.current(); f != nil {
		f.caption = u.conv.composer.Text()
	}
	removeTemps(a.files[i : i+1])
	a.files = append(a.files[:i:i], a.files[i+1:]...)
	if i == a.cur || a.cur >= len(a.files) {
		u.resetEditor()
	}
	if a.cur > i || a.cur >= len(a.files) {
		a.cur--
	}
	ed := &u.conv.composer
	ed.SetText(a.files[a.cur].caption)
	ed.SetCaret(ed.Len(), ed.Len())
}

// closeSendView closes the send view (sent or not) and gives the composer
// its text back: a chat's composer keeps the caption it shows if nothing
// was sent, a status's gets what it had before.
func (u *UI) closeSendView(sent bool) {
	a := &u.attach
	if len(a.files) == 0 {
		return
	}
	u.finishTyping()
	if !sent {
		removeTemps(a.files)
	}
	a.ghost, a.ghostCur = a.files, a.cur
	a.files, a.cur = nil, 0
	a.ed.tool, a.ed.sel = toolNone, -1
	ed := &u.conv.composer
	if sent || isStatusDestination(a.chatID) {
		ed.SetText(a.draft)
	}
	ed.SetCaret(ed.Len(), ed.Len())
	a.draft = ""
	if u.picker.mode == pickMedia {
		u.closePicker()
	}
	u.requestFocus(ed)
	a.refocus = !isStatusDestination(a.chatID)
}

// askDiscardSendView asks before the send view closes and its files and
// edits are lost, like WhatsApp's "Discard selection?" (its ✕ and Esc).
func (u *UI) askDiscardSendView() {
	if len(u.attach.files) == 0 {
		return
	}
	u.confirm("Discard selection?", "",
		dialogButton{label: "Discard", danger: true, run: func() { u.closeSendView(false) }})
}

// dropAttachments forgets the send view at once, as when another chat
// opens (stashDraft has taken a chat's files first); the composer's text
// is the caller's.
func (u *UI) dropAttachments() {
	a := &u.attach
	removeTemps(a.files)
	a.files, a.ghost, a.cur, a.draft = nil, nil, 0, ""
	a.refocus = false
	a.anim.snap(false)
	u.resetEditor()
}

// removeTemps deletes the app's own copies among files.
func removeTemps(files []*attachFile) {
	for _, f := range files {
		if f.temp {
			_ = os.Remove(f.Path)
		}
	}
}

// sendAttachments sends the files of the send view, each with its own
// caption; the first one carries the reply. Two or more photos and videos
// go as an album.
func (u *UI) sendAttachments() {
	if u.blockWhisperFallback() {
		return
	}
	u.stopOutgoingTyping()
	a := &u.attach
	u.finishTyping()
	if f := a.current(); f != nil {
		f.caption = u.conv.composer.Text()
	}
	for i, f := range a.files {
		if whisperText(f.caption) {
			// Typed on another file: it runs from that file's caption.
			u.showFile(i)
			u.toast("Send /whisper from the caption it's typed in.")
			return
		}
	}
	status := isStatusDestination(a.chatID)
	if !status {
		u.openAlbum(a.chatID, a.files)
	}
	for i, f := range a.files {
		if status {
			// A caption has no mentions or reply.
			u.queueSend(a.chatID, f, model.Draft{Text: trimSpace(f.caption)})
			continue
		}
		d := u.draftFrom(trimSpace(f.caption))
		if i == 0 {
			d.Reply = u.conv.reply
		}
		u.queueSend(a.chatID, f, d)
	}
	if !status {
		u.conv.reply, u.conv.mentions = nil, nil
	}
	u.closeSendView(true)
	u.flushOutbox()
}

// openContactPicker opens Send contacts: the picker of the contacts to
// send to the open chat.
func (u *UI) openContactPicker() {
	u.openChatPicker(nil)
	u.dialog.contacts = true
}

// openShareContact opens the forward picker to send a contact's card to
// other chats.
func (u *UI) openShareContact(id string) {
	u.openChatPicker(nil)
	u.dialog.share = id
}

// pollState is the poll being written in the poll dialog.
type pollState struct {
	question widget.Editor
	options  []*widget.Editor
	multiple bool
	hide     bool // hide voter names
	// ends sets an end time: endDate (2006-01-02) and endTime (15:04),
	// local time.
	ends             bool
	endDate, endTime widget.Editor
	list             widget.List
	// drag is an option being dragged by its handle (polldrag.go).
	drag packDrag
}

// maxPollOptions is WhatsApp's limit.
const maxPollOptions = model.PollMaxOptions

func (u *UI) openPoll() {
	u.dialog = dialogState{kind: dialogPoll}
	pl := &u.dialog.poll
	pl.question.SingleLine = true
	pl.question.Submit = true
	pl.multiple = true
	pl.list.Axis = layout.Vertical
	for _, ed := range []*widget.Editor{&pl.endDate, &pl.endTime} {
		ed.SingleLine, ed.Submit = true, true
	}
	for range 2 {
		pl.options = append(pl.options, &widget.Editor{SingleLine: true, Submit: true})
	}
	u.requestFocus(&pl.question)
}

// poll returns the poll to send, or false while it lacks a question
// or two options, or its end time isn't one after now.
func (pl *pollState) poll(now time.Time) (model.Poll, bool) {
	q := model.Poll{Question: trimSpace(pl.question.Text()), Multiple: pl.multiple, HideVoters: pl.hide}
	for _, ed := range pl.options {
		if o := trimSpace(ed.Text()); o != "" {
			q.Options = append(q.Options, o)
		}
	}
	ok := q.Question != "" && len(q.Options) >= 2
	if pl.ends {
		end, valid := pl.end(now)
		q.End, ok = end, ok && valid
	}
	return q, ok
}

// end reads the end time, and whether it is a time after now.
func (pl *pollState) end(now time.Time) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02 15:04",
		trimSpace(pl.endDate.Text())+" "+trimSpace(pl.endTime.Text()), now.Location())
	return t, err == nil && t.After(now)
}

// startEnd fills in the end time WhatsApp suggests: a day from now, at
// the next whole minute.
func (pl *pollState) startEnd(now time.Time) {
	t := now.Truncate(time.Minute).Add(time.Minute + 24*time.Hour)
	pl.endDate.SetText(t.Format("2006-01-02"))
	pl.endTime.SetText(t.Format("15:04"))
}

// pollPanel is the "Create poll" dialog: a question, options that grow as
// you fill them, whether voters may pick several, whether their names
// are hidden, and when voting ends.
func (u *UI) pollPanel(gtx C) D {
	d := &u.dialog
	pl := &d.poll
	p := u.pal
	if u.btn("poll:close").Clicked(gtx) {
		u.closeDialog()
	}
	if u.btn("poll:multi").Clicked(gtx) {
		pl.multiple = !pl.multiple
	}
	if u.btn("poll:hide").Clicked(gtx) {
		pl.hide = !pl.hide
	}
	now := u.now().Local()
	if u.btn("poll:ends").Clicked(gtx) {
		if pl.ends = !pl.ends; pl.ends {
			pl.startEnd(now)
		}
	}
	// Enter moves to the next field.
	fields := append([]*widget.Editor{&pl.question}, pl.options...)
	if pl.ends {
		fields = append(fields, &pl.endDate, &pl.endTime)
	}
	for i, ed := range fields {
		for {
			ev, ok := ed.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok && i+1 < len(fields) {
				u.requestFocus(fields[i+1])
			}
		}
	}
	// A filled last option makes room for another.
	if n := len(pl.options); n < maxPollOptions && trimSpace(pl.options[n-1].Text()) != "" {
		pl.options = append(pl.options, &widget.Editor{SingleLine: true, Submit: true})
	}
	poll, ok := pl.poll(now)
	if u.btn("poll:send").Clicked(gtx) && ok && d.isOpen() && u.selected != nil {
		if m := u.backend.SendPoll(u.selected.ID, poll); m != nil {
			u.upsertMessage(m)
			u.scrollMessages(layout.Position{})
		}
		u.closeDialog()
	}

	// Tall, from near the top of the window, as WhatsApp Web's is.
	w := min(gtx.Dp(520), gtx.Constraints.Max.X-gtx.Dp(32))
	h := min(gtx.Dp(940), gtx.Constraints.Max.Y-gtx.Dp(56))
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	defer clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(16)).Push(gtx.Ops).Pop()
	heading := func(s string) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Top: 22, Bottom: 12}.Layout(gtx,
				u.label(18, s, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout)
		}
	}
	rows := []layout.Widget{
		heading("Question"),
		func(gtx C) D { return u.emojiField(gtx, "poll:emoji:q", &pl.question, "Ask question") },
		layout.Spacer{Height: 12}.Layout,
		heading("Options"),
		u.pollOptions,
	}
	rows = append(rows,
		layout.Spacer{Height: 16}.Layout,
		func(gtx C) D { return u.pollSwitch(gtx, "poll:multi", "Allow multiple answers", pl.multiple) },
		func(gtx C) D { return u.pollSwitch(gtx, "poll:hide", "Hide voter names", pl.hide) },
		func(gtx C) D { return u.pollSwitch(gtx, "poll:ends", "Set end time", pl.ends) },
	)
	if pl.ends {
		_, valid := pl.end(now)
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Left: 24, Right: 24, Bottom: 8}.Layout(gtx, func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, &pl.endDate, "YYYY-MM-DD", !valid) }),
					layout.Rigid(layout.Spacer{Width: 16}.Layout),
					layout.Flexed(1, func(gtx C) D { return u.pollLine(gtx, &pl.endTime, "HH:MM", !valid) }),
				)
			})
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.formHeader(gtx, "poll:close", "Create poll") }),
		layout.Flexed(1, func(gtx C) D {
			return u.scrollList(gtx, &pl.list, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
		}),
		layout.Rigid(func(gtx C) D { return u.formFooter(gtx, "poll:send", ok) }),
	)
}

// formFooter is the poll dialog's bottom bar, as WhatsApp Web has it: a
// strip with the send button standing out of its top, bright even before
// the poll is ready (a click then does nothing).
func (u *UI) formFooter(gtx C, key string, ok bool) D {
	p := u.pal
	w := gtx.Constraints.Max.X
	bar, fab := gtx.Dp(54), gtx.Dp(72)
	sz := gtx.Dp(70)
	_ = ok
	fillRect(gtx, image.Rect(0, fab-bar, w, fab), p.Panel)
	c := u.btn(key)
	t := op.Offset(image.Pt(w-gtx.Dp(30)-sz, 0)).Push(gtx.Ops)
	clickable(gtx, c, func(gtx C) D {
		fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(p.Green, p.Text, 0.1*u.hover(gtx, c)))
		return centerIn(gtx, sz, iconW(icSend, 30, p.OnGreen))
	})
	t.Pop()
	return D{Size: image.Pt(w, fab)}
}

// formHeader is the title row of the poll and event dialogs, with the
// close button before it.
func (u *UI) formHeader(gtx C, closeKey, title string) D {
	p := u.pal
	return vcenter(gtx, gtx.Dp(64), func(gtx C) D {
		return layout.Inset{Left: 12, Right: 20}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, u.btn(closeKey), icClose, 40, 24, p.IconStrong) }),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Flexed(1, u.label(18, title, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout),
			)
		})
	})
}

// formSend is the round send button at the bottom right of the poll and
// event dialogs, faded while the form isn't ready (ok).
func (u *UI) formSend(gtx C, key string, ok bool) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Inset{Top: 8, Bottom: 16, Right: 20}.Layout(gtx, func(gtx C) D {
		return layout.E.Layout(gtx, func(gtx C) D {
			c := u.btn(key)
			col := p.Green
			if !ok {
				col = mix(p.Green, p.Dialog, 0.6) // opaque: Gio blends in linear space
			}
			return clickable(gtx, c, func(gtx C) D {
				sz := gtx.Dp(52)
				fillCircle(gtx, image.Pt(sz/2, sz/2), sz/2, mix(col, p.Text, 0.1*u.hover(gtx, c)))
				return centerIn(gtx, sz, iconW(icSend, 24, p.OnGreen))
			})
		})
	})
}

// pollCheck is a row of a dialog's settings that a click turns on and off.
func (u *UI) pollCheck(gtx C, key, label string, on bool) D {
	box, col := icCheckBoxEmpty, u.pal.TextSecondary
	if on {
		box, col = icCheckBox, u.pal.Green
	}
	return u.formRow(gtx, key, label, iconW(box, 24, col))
}

// pollSwitch is pollCheck with a switch, as the poll and event dialogs
// have.
func (u *UI) pollSwitch(gtx C, key, label string, on bool) D {
	return u.formRow(gtx, key, label, func(gtx C) D { return u.themeSwitch(gtx, key, on) })
}

// formRow is a clickable row of a dialog: its label, and end on the right.
func (u *UI) formRow(gtx C, key, label string, end layout.Widget) D {
	p := u.pal
	cl := u.btn(key)
	return clickable(gtx, cl, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, mix(p.Dialog, p.Hover, u.hover(gtx, cl)), 0, func(gtx C) D {
			return vcenter(gtx, gtx.Dp(56), func(gtx C) D {
				return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, u.label(15, label, p.Text, labelOpts{maxLines: 1}).Layout),
						layout.Rigid(end),
					)
				})
			})
		})
	})
}

// pollField is a line of text with an underline that turns green while
// focused.
func (u *UI) pollField(gtx C, ed *widget.Editor, hint string) D {
	return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D { return u.pollLine(gtx, ed, hint, false) })
}

// emojiField is pollField with WhatsApp's emoji button at its end, which
// opens the emoji picker for it (New list's name, a new group's subject).
func (u *UI) emojiField(gtx C, key string, ed *widget.Editor, hint string) D {
	p := u.pal
	b := u.btn(key)
	if b.Clicked(gtx) {
		u.openPicker(pickField, nil)
		u.picker.field = ed
	}
	return layout.Inset{Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		m := op.Record(gtx.Ops)
		dims := layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					e := u.editor(ed, hint)
					e.TextSize = 15.5
					e.Color = p.Text
					e.HintColor = p.TextSecondary
					return e.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D { return u.iconButton(gtx, b, icEmoji, 30, 24, p.TextSecondary) }),
			)
		})
		m.Stop().Add(gtx.Ops)
		line, col := max(1, gtx.Dp(1)), p.Divider
		if gtx.Focused(ed) {
			line, col = gtx.Dp(2), p.Green
		}
		fillRect(gtx, image.Rect(0, dims.Size.Y-line, dims.Size.X, dims.Size.Y), col)
		return dims
	})
}

// pollLine is pollField without its margins; bad underlines it in red
// while it isn't focused.
func (u *UI) pollLine(gtx C, ed *widget.Editor, hint string, bad bool) D {
	p := u.pal
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
		e := u.editor(ed, hint)
		e.TextSize = 15.5
		e.Color = p.Text
		e.HintColor = p.TextSecondary
		return e.Layout(gtx)
	})
	call := m.Stop()
	call.Add(gtx.Ops)
	line, col := max(1, gtx.Dp(1)), p.Divider
	switch {
	case gtx.Focused(ed):
		line, col = gtx.Dp(2), p.Green
	case bad:
		line, col = gtx.Dp(2), p.Danger
	}
	fillRect(gtx, image.Rect(0, dims.Size.Y-line, dims.Size.X, dims.Size.Y), col)
	return dims
}
