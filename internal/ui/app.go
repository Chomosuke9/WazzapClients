// Package ui implements the WhatsApp Desktop–style interface with Gio.
package ui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"rsc.io/qr"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/linkpreview"
	"github.com/chomosuke9/wazzapclients/internal/model"
	recorder "github.com/chomosuke9/wazzapclients/internal/record"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// Chat list filters, in chip order.
const (
	filterAll = iota
	filterUnread
	filterFavorites
	filterGroups
	filterCommunities // groups of your communities, shown while you're in one
	filterList        // a custom list, sidebar.listID (lists.go)
)

var filterNames = [...]string{"All", "Unread", "Favourites", "Groups", "Communities"}

// UI holds all interface state. Everything is redrawn from it every frame.
// It is only touched from the window goroutine; backend updates arrive
// through Backend.Poll.
type UI struct {
	joining map[string]bool // the invite codes Join was clicked for
	// seed is what Start shows first, read already as the account opened
	// (the host's openSwitch), or nil.
	seed *uiSeed
	// Rows reused while lists scroll (rowcache.go). rowGen counts the
	// backend's events and notified the background work that finished.
	convRows, listRows rowCache
	rowGen             uint64
	// liveDraws counts the draws of things that play on their own
	// (stickers, GIFs, animated emojis): a row that made one is laid out
	// every frame, or its player stops (rowcache.go).
	liveDraws   uint64
	notified    atomic.Uint64
	wake        func()    // asks for a frame, from any goroutine
	scrollInput time.Time // the mouse wheel or touchpad last scrolled a list
	fps         fpsMeter  // the FPS counter, WAZZAP_FPS=1 (fps.go)

	// statusShares are channel posts shared to status that wait for their
	// picture to download (shareToStatus).
	statusShares []pendingShare
	th           *material.Theme
	pal          *Palette
	dark         bool
	// doodles draws the wallpaper's doodles behind conversations.
	doodles bool
	// wallSwatches are the theme page's wallpaper swatches with doodles.
	wallSwatches wallSwatches
	// autoPhotos downloads pictures as they show (Settings > Chats);
	// otherwise their thumbnails show until they're opened.
	autoPhotos bool
	// zoom scales the whole window (scale.go).
	zoom zoomState
	// volume is the sound's volume, 0 to 1 (volume.go).
	volume float32
	// voiceRate is the speed voice messages play at (files.go).
	voiceRate float64
	now       func() time.Time
	window    *app.Window // nil when rendering headless
	host      *host       // nil when rendering headless (see Run)
	deco      widget.Decorations
	// winWidth is the window width in px, for panels sized relative to it.
	winWidth int
	// winHeight is the window height in px, for empty states centred in a
	// scrolling panel.
	winHeight int

	backend model.Backend
	// memberColors are the colors of the names in each chat (sendercolor.go).
	memberColors memberColors
	// lists are the custom chat lists (lists.go); listsStale asks for
	// them again.
	lists      []*model.ChatList
	listsStale bool
	// auto is the backend's scheduled messages and AFK (see withAuto).
	auto *auto.Backend
	// bots are the account's bots (bots.go), and botDrafts their forms
	// closed without saving, by ID.
	bots      bot.Control // nil when the account has none
	botDrafts map[string]*botForm
	botNote   string // under the Bot builder page's New bot
	// flows is the flow editor's, the host's (flowpanel.go).
	flows *flowKept
	// openBotNext is the bot to open once the dialog showing has closed.
	openBotNext string
	conn        model.ConnEvent
	sync        model.SyncEvent // the history sync's progress (syncprogress.go)
	syncBar     follower        // its dialog's bar
	catchUp     catchUp         // the missed messages' progress (catchup.go)
	me          string
	meID        string
	// fetchLink reads a page for a link preview: linkpreview.Fetch, or a
	// stand-in in tests.
	fetchLink func(ctx context.Context, link string) (*linkpreview.Preview, error)

	// drafts are the composers of chats left with something in them
	// (draft.go); the host's, so they outlast the window.
	drafts map[string]*chatDraft

	// idle is how long the user hasn't touched the keyboard or mouse
	// (desktop.IdleTime); nil, in tests, is never idle.
	idle func() time.Duration
	// rest stops animations while the user is idle (resting.go).
	rest resting

	chats      []*model.Chat
	selected   *model.Chat
	selPage    page             // page the selected chat was opened from
	away       bool             // window unfocused or minimized (see markSeen)
	msgs       []*model.Message // loaded window of the selected chat
	msgsVer    int              // bumped whenever msgs changes
	images     *imageCache
	emojiImgs  *imageCache             // the emoji picker's, see layoutEmojiImage
	emojiView  emojiView               // what emojis were drawn with (emojistyle.go)
	emojiAnims emojiAnims              // animated emojis on screen
	emojiKeys  map[emojiAnimKey]string // see textEmojiKey
	// A custom emoji pack is being chosen or copied.
	emojiImporting bool
	// u.textEmoji and u.labelEmoji, bound once: a method value made for
	// every label would be garbage every frame.
	textHook, labelHook bitmapHook
	emojiPlace          emojiPlace // what the hooks are drawing (u.emojiIn)
	players             players    // animated stickers on screen
	fx                  stickerFX  // premium stickers' effects (stickerfx.go)
	bars                map[*widget.List]*scrollbar
	row                 shownRow // the list row being laid out

	page         page
	statusSeen   time.Time // when the Status page was last open
	channelsSeen time.Time // when the Channels page was last open
	statuses     []*model.StatusThread
	channels     []*model.Channel
	suggested    []*model.Channel
	communities  []*model.Community
	// inCommunity maps a community's groups and announcements to it, so
	// the chat list can show which community a group belongs to.
	inCommunity map[string]*model.Community
	clicks      clicks // see btn

	info     infoState
	search   chatSearchState
	msgInfo  msgInfoState
	status   statusState
	channel  channelState
	commun   communityState
	settings settingsState

	login struct {
		retry      widget.Clickable
		switchAcct widget.Clickable
		connect    widget.Clickable // to another computer's account (elsewhere.go)
		qrData     string
		qr         *qr.Code
		// history is model.PrefHistorySync ("" until read), and recent
		// the last number of days picked, for the "Recent messages" row.
		history, recent string
		phone           loginPhone // linking with a phone number (loginphone.go)
	}

	// accounts lists the linked accounts, from the host; nil when there
	// is only one backend.
	accounts []accountRow
	acctMenu acctMenuState

	rail struct {
		chats, calls, status, channels, communities, media, profile widget.Clickable
		metaAI                                                      widget.Clickable
		archived                                                    widget.Clickable // Archived, there when archive is set (prefArchivedRail)
		archive                                                     bool
		tip                                                         railTip // the hovered one's name (railtip.go)
	}
	// metaAIID is Meta AI's chat once resolved (metaAIChat): the LID
	// that the bot's number maps to, when there is one.
	metaAIID string

	// cardPhone is the number of a shared contact whose chat opens once
	// the backend has looked it up, and cardPhoneName their name.
	// cardPhoneText goes in its composer (a WhatsApp link's, applink.go).
	cardPhone, cardPhoneName, cardPhoneText string

	linkBar linkBar // asks to open WhatsApp links here (applink.go)
	// resolving is the code of the link ResolveLink is looking up, and
	// followed a channel followed from a link, opened once it's listed.
	resolving, followed string
	// viewing is the channel a forward's View channel is asking the
	// server for, which opens without a dialog once it comes (viewChannel),
	// and viewed the channels it opened, to preview (channelByID).
	viewing string
	viewed  []*model.Channel

	files fileState // documents and audio on disk
	// transfers are the files uploading and downloading (transfer.go).
	transfers transferState
	voice     voiceState  // the audio message playing
	rec       recState    // the voice message being recorded (voicerec.go)
	attach    attachState // files picked to send

	menu menuState
	// menuFrom is the ⋮ button whose menu is open (iconButton).
	menuFrom *widget.Clickable
	split    splitState // the list column's width, or hidden (split.go)

	// lock is App lock (applock.go), shared with the host's other UIs,
	// and lockDlg its dialog.
	lock    *appLock
	lockDlg lockDialog
	// chatLock is Chat lock: Locked chats and their secret code (chatlock.go).
	chatLock chatLockState
	// pollAdd is the dialog that adds an option to a poll (polladd.go).
	pollAdd pollAddState
	// memberTag is the Add member tag dialog (membertag.go).
	memberTag memberTagState
	far       map[string]*farAccounts // of other computers, by the Dir here
	farUpd    farUpdate               // of the computer the open account is on
	connect   connectState            // using another computer's account (elsewhere.go)

	// Overlays: context menu, modal dialog, emoji picker, media viewer, toast.
	ctx                     ctxMenu
	reacts                  reactionsPopup // who reacted to a message (reactions.go)
	replies                 repliesPopup   // the replies to an announcement (replies.go)
	dialog                  dialogState
	exportFrom, exportTo    widget.Editor // Export chat's custom date range
	picker                  emojiPicker
	gifs                    gifSearch     // the picker's GIF tab (gifs.go)
	stickerFind             stickerFinder // the sticker tab's search (stickersearch.go)
	transcripts             transcripts   // voice messages' (transcripts.go)
	translations            translations  // messages' (translations.go)
	viewer                  mediaViewer
	picView                 picView    // a profile picture shown big (photoview.go)
	call                    callView   // the voice or video call (call.go)
	callPicker              callPicker // the header's call button's card
	toastMsg                toastState
	mouse                   image.Point // last pointer position, in content coordinates
	mousePress              image.Point // primary press, for locating a clicked thumbnail
	mediaChat, mediaGallery viewerViewport
	mouseTag                struct{}
	mouseDown               bool            // the primary button is down
	hovered                 map[string]bool // see hoverArea
	lastPress               struct {        // for double clicks, see pressArea
		key string
		at  time.Duration
	}
	lastButton struct { // see pressButton
		key string
		at  time.Time
	}
	pendingCopy  string              // clipboard text waiting for a frame
	themes       map[string]chatLook // chats' themes and wallpapers, as read from prefs
	lookPal      lookPal             // the palette of the last chat look drawn
	accent       string              // the App theme color (prefAccent)
	scheme       string              // the palette (prefScheme, scheme.go) and
	schemeAccent string              // the hue of it picked as the accent
	appPal       *Palette            // the app's palette, whatever theme the open chat has
	themeUI      themeUI             // the Chat theme panel (or dialog) and its page
	gallery      galleryState        // the Media panel (gallery.go)
	secCode      secCode             // the security code the encryption dialog shows
	link         groupLink           // the invite link the link dialog shows
	textSel      textSelection       // selected message text
	focus        any                 // editor to focus next frame (see requestFocus)
	focusReq     bool
	kb           kbState // keyboard use: focus traps, arrows (keyboard.go)

	anims    animStore                     // keyed fades: hovers, new messages, reactions
	follows  followerStore                 // keyed glides: a poll's bars
	wheels   map[*layout.List]*wheelScroll // lists still easing a wheel scroll
	padGap   time.Duration                 // the touchpad's interval between events (scroll.go)
	pageIn   tween                         // the page content fading in after a switch
	railSel  switcher[*widget.Clickable]   // the active rail button
	pageSeen page                          // page shown last frame, to notice switches

	newChat newChatState // the New chat panel over the chat list
	slash   slashState   // slash commands and their notes (slash.go)
	sched   schedState   // scheduled messages and the send button's menu (scheduled.go)
	codes   shortcodes   // :emoji: names typed in the composer (shortcode.go)
	// Extra features turned on (extras.go); slash commands are slash.on.
	extendedMentions, rawPhotos, interactive, editHistory, keepDeleted, viewOnceReplay, premiumStickers, sendPremium bool
	// ixPics counts the files asked for in the Interactive message builder.
	ixPics int
	// hideMetaAI hides the rail's Meta AI button and the home page's
	// Ask Meta AI (prefHideMetaAI). Its chat stays in the list.
	hideMetaAI bool
	// Custom mentions (custommention.go): each group's as read from its
	// preference, and a count of the changes to them.
	customMentions    map[string][]customMention
	customMentionsVer int
	// captureBlocked keeps the window out of screenshots (viewonce.go).
	captureBlocked bool
	// privacy is privacy mode (privacy.go), and secret how much of what
	// is drawn now it hides, 0 to 1. veiled is how much it would hide of
	// something of another part there (secretOf).
	privacy privacyState
	secret  float32
	veiled  float32
	// grayCmds are the gray commands turned on, by name (extras.go).
	grayCmds map[string]bool
	// userCmds are the commands the user added (usercommands.go), and
	// userCmdNote what became of the last one.
	userCmds    []*userCommand
	userCmdNote string
	ghostFx     ghostAnims // ghost mode coming and going (ghost.go)

	sidebar struct {
		newChat, menu, back widget.Clickable
		archived            widget.Clickable // the Archived row
		search              widget.Editor
		chipBuf             []chipItem // chipItems' buffer
		filter              int
		listID              string // filterList's list
		// listSet holds the chats of listID, for filtering.
		listSet      map[string]bool
		listSetFor   string
		find         listSearchState // the search's contacts and messages
		pick         chatPick        // select mode (selectchats.go)
		chipHidden   int             // the first chip that didn't fit, under ▾ (chips.go)
		chipMoreH    int             // ▾'s height, where its menu opens
		showArchived bool
		showLocked   bool // Locked chats (chatlock.go)
		archivedRow  bool // the list begins with the Archived row
		archivedNew  int  // the unread chats it counts
		list         widget.List
		rows         map[string]*widget.Clickable
		visible      []*model.Chat
		// heights are the list's rows' heights, as laid out (rowcache.go).
		heights []int

		// Highlights of the open chat and of the chat whose menu is open.
		openSel, menuSel switcher[string]
		chipSel          switcher[int]
		order            chatOrder // rows sliding to new places
	}

	conv struct {
		list                widget.List
		composer            widget.Editor
		video, search, menu widget.Clickable
		community           widget.Clickable // the announcements' group picker
		attach, emoji, send widget.Clickable
		// sendWide is set while the send view covers the info panel
		// too (layoutWithInfo draws it).
		sendWide bool
		// paneW and infoShown are the width of the conversation and info
		// area, flush with the window's right edge, and how much of it the
		// side panel covers: a dialog can centre over the conversation.
		paneW, infoShown int
		// editorElsewhere is set while the send view shows: the
		// composer's editor is its caption field.
		editorElsewhere bool
		header          widget.Clickable
		rows            []convRow
		rowsFor         *model.Chat
		rowsVer         int
		rowsJobs        int // the scheduled messages' version (u.sched.ver)
		wallpaper       wallpaper
		nbsp            map[int]float32 // NBSP advance per text size in px
		// cardH is the height of the last message laid out, without the
		// reaction pill that hangs under it.
		cardH int
		// pill is where reactionPill drew the last message's emojis, in
		// its bubble; empty without any (stickerReactions goes around it).
		pill image.Rectangle

		reply            *model.Message // message being replied to
		edit             msgEdit        // the message being edited (edit.go)
		mentions         []mentionRef   // @mentions picked for the draft
		mentionList      widget.List
		mentionSel       int    // the highlighted picker row, which Enter picks
		mentionSelFor    string // the query mentionSel belongs to; a new one resets it
		mentionDismissed string
		selecting        bool            // "Select" mode
		picked           map[string]bool // selected message IDs
		flash            string          // message highlighted after a jump
		flashUntil       time.Time
		composerH        int
		// scrollTo is a scroll position requested while the list may be
		// laying out (from a click inside a message); see scrollMessages.
		scrollTo *layout.Position
		// scrollAbove is room to leave above scrollTo's row.
		scrollAbove unit.Dp
		// float is the ⌄ button and the day pinned over the messages
		// (scrolldown.go).
		float convFloat
		// unread is the "N unread messages" divider (unread.go).
		unread unreadDivider
		// finding is what looks for where that goes, while it does.
		finding *unreadLoad
		// olderMore and newerMore report stored messages past either end
		// of msgs (see paging.go).
		olderMore, newerMore bool
		// page is the next page loading off the UI goroutine (paging.go).
		page       *pageLoad
		scroll     convScroll      // the scrollbar (convscroll.go)
		pins       pinState        // the pinned banner's messages
		members    *model.ChatInfo // group members for @mentions
		membersFor string
		admins     adminCache // members' admin pills (membertag.go)
		// mentionHits' answer for one query.
		hitsKey mentionHitsKey
		hits    []model.Member
		hitsOK  bool

		// Animations. A ghost is what a part showed before it went away,
		// drawn while it fades out.
		replyAnim    tween
		replyGhost   *model.Message
		ghostEdit    bool // replyGhost is the message being edited
		mentionAnim  tween
		mentionGhost *mentionState
		selAnim      tween
		selV         float32                // select mode's progress this frame
		band         [2]int                 // a selected row's band reaches this far above and below it (px)
		sendAnim     tween                  // the mic turning into the send button
		glide        glide                  // smooth scroll to a message
		link         composerLink           // the preview of a link being typed
		typingAnim   tween                  // the typing bubble growing in and out
		typingFor    string                 // chat typingAnim belongs to
		typists      []typistAnim           // whose avatars the bubble shows, kept while it fades out
		typingSeen   time.Time              // last frame someone was typing, for typingGrace
		typingH      int                    // the typing row's height last frame, 0 if not drawn
		takeover     string                 // new message growing from the typing bubble's room
		takeoverH    int                    // and that room in px
		heights      map[int]int            // row heights laid out last frame, by index
		cards        map[string]*cardScroll // where each carousel is scrolled to, by message
		reactions    map[string]string      // reaction shown per message, to pop new ones
		// stickerSpots is where each sticker reaction was last drawn, by
		// its ID (stickerreact.go).
		stickerSpots map[string]*stickerSpot
		expanded     map[string]int // "Read more" clicks per message

		outgoingTyping string // chat receiving our typing presence

		// The formatting toolbar over a selection in the composer.
		fmtAnim    tween
		fmtAt      image.Point // the selection's top center, in the editor
		fmtRegions []widget.Region
		fmtActive  [numFmt]bool // the styles the selection has
		// The composer's text as paintComposerText draws it.
		richEdit
		// composerArea takes clicks around the composer's text.
		composerArea  struct{}
		composerFrom  int // the caret where a press in composerArea started
		composerPress bool
	}
}

// timeNow is the time new UIs read; tests pin it to the mock's (main_test.go).
var timeNow = time.Now

// New builds the UI on top of a backend. Call Start before the first frame.
func New(b model.Backend) *UI {
	b, a := withAuto(b)
	u := &UI{th: newTheme(), now: timeNow, backend: b, auto: a, bots: botsOf(b), flows: &flowKept{}, fetchLink: linkpreview.Fetch}
	u.SetDark(true)
	u.doodles = true
	u.autoPhotos = true
	u.zoom.pct = 100
	u.volume = 1
	u.voiceRate = 1
	u.split.anim.snap(true)
	u.lock = newAppLock(b)
	if b != nil { // nil in some tests
		u.applyTheme()
		u.readClock()
		u.doodles = prefOn(b, prefDoodles)
		u.autoPhotos = model.AutoDownload(b.Pref, model.MediaImage)
		u.loadZoom()
		u.loadVolume()
		u.loadVoiceRate()
		u.loadSplit()
	}
	loadPerf(b)
	u.loadEmojiStyle()
	u.images = newImageCache(240, 32<<20)
	u.images.resize(perf.imageCache)
	u.emojiImgs = newImageCache(600, 4<<20)
	u.textHook, u.labelHook = u.textEmoji, u.labelEmoji
	u.clicks.m = make(map[string]*clickEntry)
	u.drafts = make(map[string]*chatDraft)
	u.info.list.Axis = layout.Vertical
	u.search.list.Axis = layout.Vertical
	u.search.query.SingleLine = true
	u.msgInfo.list.Axis = layout.Vertical
	u.status.list.Axis = layout.Vertical
	u.channel.list.Axis = layout.Vertical
	u.channel.search.SingleLine = true
	u.commun.list.Axis = layout.Vertical
	u.settings.list.Axis = layout.Vertical
	u.settings.detailList.Axis = layout.Vertical
	u.settings.search.SingleLine = true
	u.sidebar.search.SingleLine = true
	u.sidebar.list.Axis = layout.Vertical
	u.sidebar.rows = make(map[string]*widget.Clickable)
	u.conv.list.Axis = layout.Vertical
	u.conv.list.ScrollToEnd = true
	u.conv.composer.Submit = b == nil || prefOn(b, prefEnterSend)
	u.rail.archive = extraOn(b, prefArchivedRail)
	u.loadExtras()
	u.loadPrivacy()
	u.conv.mentionList.Axis = layout.Vertical
	u.hovered = make(map[string]bool)
	return u
}

// Start loads the stored chats and starts the backend. notify is called
// (from any goroutine) whenever the UI should redraw.
func (u *UI) Start(notify func()) {
	wake := notify
	u.wake = wake
	notify = func() {
		u.notified.Add(1) // something may show differently: see rowcache.go
		wake()
	}
	// A picture loaded changes only the rows that asked for it, which
	// rowcache.go tells by their keys.
	u.images.invalidate = wake
	u.emojiImgs.invalidate = wake
	if emojiStore != nil {
		emojiStore.SetNotify(notify)
	}
	if speech != nil {
		speech.SetNotify(notify)
	}
	if translator != nil {
		translator.SetNotify(notify)
	}
	if s := u.seed; s != nil {
		// Read on a goroutine as the account opened (openSwitch).
		u.seed = nil
		u.setChats(s.chats)
		u.setLists(s.lists)
		u.setPages(s.statuses, s.channels, s.suggested, s.communities)
		u.setTransfers(s.transfers)
	} else {
		u.setChats(u.backend.Chats())
		u.loadLists()
		u.loadPages()
		u.loadTransfers()
	}
	u.backend.Start(notify)
}

// loadPages reads what the Status, Channels and Communities pages show.
func (u *UI) loadPages() {
	b := u.backend
	u.setPages(b.Statuses(), b.Channels(), b.SuggestedChannels(), b.Communities())
}

// setPages sets what the Status, Channels and Communities pages show.
func (u *UI) setPages(st []*model.StatusThread, ch, sug []*model.Channel, com []*model.Community) {
	u.statuses, u.channels, u.suggested = st, ch, sug
	u.setCommunities(com)
}

func (u *UI) setCommunities(list []*model.Community) {
	u.communities = list
	if u.inCommunity == nil {
		u.inCommunity = map[string]*model.Community{}
	}
	clear(u.inCommunity)
	// A group joining or leaving a community changes its row's height.
	clear(u.sidebar.order.heights)
	for _, c := range list {
		if c.Announcements != "" {
			u.inCommunity[c.Announcements] = c
		}
		for _, id := range c.Groups {
			u.inCommunity[id] = c
		}
	}
}

// Preview loads stored chats without starting the backend, for rendering
// screenshots of a real session without connecting to WhatsApp.
func (u *UI) Preview() {
	u.setChats(u.backend.Chats())
	u.loadLists()
	u.loadPages()
	u.conn = model.ConnEvent{State: model.StateOnline}
}

// ScrollChatList scrolls the chat list by dy px and reports whether it can
// scroll further that way (used by cmd/memprobe).
func (u *UI) ScrollChatList(dy int) bool {
	l := &u.sidebar.list.List
	l.Position.Offset += dy
	if dy < 0 {
		return l.Position.First > 0 || l.Position.Offset > 0
	}
	return l.Position.BeforeEnd
}

// ScrollChat scrolls the open chat's messages by dy px and reports whether
// they can scroll further that way (used by cmd/memprobe).
func (u *UI) ScrollChat(dy int) bool {
	l := &u.conv.list.List
	if dy < 0 {
		// Let go of the end, or the list snaps back to it.
		l.Position.BeforeEnd = true
	}
	l.Position.Offset += dy
	if dy < 0 {
		return l.Position.First > 0 || l.Position.Offset > 0
	}
	return l.Position.BeforeEnd
}

// ScrollPicker opens the emoji picker if it isn't open, scrolls it by dy px
// and reports whether it can scroll further that way (used by
// cmd/memprobe).
func (u *UI) ScrollPicker(dy int) bool {
	if !u.picker.open {
		u.picker.composerTab = tabEmoji
		u.openPicker(pickComposer, nil)
	}
	l := &u.picker.list.List
	l.Position.Offset += dy
	if dy < 0 {
		return l.Position.First > 0 || l.Position.Offset > 0
	}
	return l.Position.BeforeEnd
}

// AnimatedEmojiBytes returns the bytes of animated emoji frames held
// (used by cmd/memprobe).
func (u *UI) AnimatedEmojiBytes() int {
	u.emojiAnims.mu.Lock()
	defer u.emojiAnims.mu.Unlock()
	return u.emojiAnims.held
}

// SetMe sets the user's own name and JID (used for screenshots).
func (u *UI) SetMe(name, id string) { u.me, u.meID = name, id }

// ShowPage switches the navigation rail to one of "chats", "archived",
// "calls", "status", "channels", "communities" or "settings", or opens
// one of the settingsViews.
func (u *UI) ShowPage(name string) {
	pages := map[string]page{"chats": pageChats, "archived": pageChats, "locked": pageChats, "calls": pageCalls, "status": pageStatus,
		"channels": pageChannels, "communities": pageCommunities, "settings": pageSettings}
	v, isSetting := settingsViews[name]
	if isSetting {
		pages[name] = pageSettings
	}
	u.setPage(pages[name])
	u.sidebar.showArchived = name == "archived"
	u.sidebar.showLocked, u.chatLock.open = name == "locked", name == "locked"
	if isSetting {
		if u.accounts == nil && (name == "accounts" || strings.HasPrefix(v.sub, "acct:")) {
			u.accounts = u.demoAccounts()
		}
		u.openSettings(v.category)
		if v.sub != "" {
			u.openSettingsSub(v.sub)
		}
	}
}

// ShowStatus opens the status viewer on the i-th poster (used for screenshots).
func (u *UI) ShowStatus(i int) {
	u.setPage(pageStatus)
	if i < len(u.statuses) {
		u.status.viewer.show(u.statuses[i])
	}
}

// ShowInfo opens the info panel of the selected chat, scrolled to the
// given list item and pixel offset (used for screenshots).
func (u *UI) ShowInfo(first, offset int) {
	if u.selected == nil {
		return
	}
	u.openInfo(u.selected.ID)
	u.info.list.Position = layout.Position{First: first, Offset: offset}
}

// ShowContact opens the contact info of a group member from the selected
// chat, scrolled like ShowInfo (used for screenshots).
func (u *UI) ShowContact(id string, first, offset int) {
	u.applyEvents()
	u.openContact(id, "")
	u.info.list.Position = layout.Position{First: first, Offset: offset}
}

func (u *UI) setPage(pg page) {
	u.stopOutgoingTyping()
	if u.page == pg && (pg != pageStatus || u.status.groupID == "") {
		return
	}
	if u.page == pageSettings && pg != pageSettings {
		u.settings.snippets = nil
		u.settings.page = nil
	}
	// Leaving a page counts as having seen it, as does opening it.
	for _, p := range []page{u.page, pg} {
		switch p {
		case pageStatus:
			u.statusSeen = u.now()
		case pageChannels:
			u.channelsSeen = u.now()
		}
	}
	u.page = pg
	u.status.groupID = ""
	u.commun.home = "" // a community's home closes with its page
	u.closeNewChat()
	u.closeStatusPrivacy()
	u.settings.detail = 0
	u.hideInfo()
	u.hideChatSearch()
	u.hideMsgInfo()
	u.hideChatTheme()
	u.status.viewer.close()
	u.closeStatusText()
	if u.postingStatus() {
		// Status updates are only written on the Status page.
		u.closeSendView(false)
	}
}

// SelectName opens the first chat with the given name.
func (u *UI) SelectName(name string) {
	for _, c := range u.chats {
		if c.Name == name {
			u.open(c)
			return
		}
	}
}

// SetDark switches between the light and dark palettes.
func (u *UI) SetDark(dark bool) {
	u.dark = dark
	u.pal = appPalette(dark, u.scheme, u.accent, u.schemeAccent)
	u.appPal = u.pal
	u.th.Palette.Fg = u.pal.Text
	u.th.Palette.Bg = u.pal.Panel
	richBlocks.m = nil // spans carry palette colors (mentions, links)
	u.th.Palette.ContrastBg = u.pal.Green
}

// Escape presses Esc, closing the topmost overlay (used for screenshots).
func (u *UI) Escape() { u.escape() }

// SetConn overrides the connection state (used for screenshots).
func (u *UI) SetConn(e model.ConnEvent) { u.conn = e }

// Select opens the chat at index i of the chat list (-1 closes it).
func (u *UI) Select(i int) {
	u.applyEvents()
	if i < 0 || i >= len(u.chats) {
		u.closeChat()
		return
	}
	u.open(u.chats[i])
}

// SelectID opens the chat with the given ID.
func (u *UI) SelectID(id string) {
	u.applyEvents()
	if ch := u.channelByID(id); ch != nil {
		// A channel, followed or a suggestion's preview, opens on its page.
		u.setPage(pageChannels)
		u.open(channelChat(ch))
		ch.Unread = 0
		return
	}
	if c := u.chatByID(id); c != nil {
		u.open(c)
	}
}

func (u *UI) open(c *model.Chat) {
	// Ready to type, like WhatsApp; a chat without a composer (a channel
	// you don't run) lets the focus go.
	u.requestFocus(&u.conv.composer)
	if u.selected != nil && u.selected.ID == c.ID && u.selPage == u.page {
		return
	}
	if c.Locked && !u.chatLock.open {
		u.askLockCode(func() { u.open(c) })
		return
	}
	u.stashDraft()
	u.selPage = u.page
	if u.info.from != c.ID {
		u.hideInfo()
	}
	u.hideChatSearch()
	u.hideMsgInfo()
	u.hideChatTheme()
	u.selected = c
	u.loadLatest()
	unread := c.Unread
	c.Unread = 0
	u.backend.Open(c.ID)
	u.chatRead(c.ID)
	u.conv.list.Position = layout.Position{}
	u.conv.list.ScrollToEnd = true
	u.conv.float = convFloat{below: unread}
	u.showUnread(unread)
	u.conv.composer.SetText("")
	u.conv.reply, u.conv.mentions = nil, nil
	u.conv.edit = msgEdit{}
	u.conv.reactions, u.conv.expanded = nil, nil
	u.endSelect()
	u.resetComposerAnims()
	u.hideViewer()
	u.closePicker()
	u.picker.anim.snap(false)
	u.stopVoice()
	u.discardRecording()
	u.dropAttachments()
	u.restoreDraft()
}

// idleAfter is how long without input makes the user away (markSeen).
const idleAfter = time.Minute

// markSeen marks the open chat read while it is on screen and the window
// has focus, as WhatsApp does: messages that arrive in it never count as
// unread, and ones that came while the window was away are read on return.
// A user who hasn't touched the keyboard or mouse for idleAfter is away
// too, with the window in front: the first input after marks them read.
// It reports whether it marked anything.
func (u *UI) markSeen() bool {
	c := u.selected
	if c == nil || u.away || u.selPage != u.page || u.page == pageStatus || u.page == pageSettings {
		return false
	}
	// An open channel is a copy (channelChat); new posts count in u.channels.
	if ch := u.followedChannel(c.ID); ch != nil && ch.Unread > 0 {
		ch.Unread = 0
		c.Unread = 1
	}
	if c.Unread <= 0 || u.idle != nil && u.idle() >= idleAfter {
		return false
	}
	c.Unread = 0
	u.rowGen++ // its row's badge goes: not a reused row (rowcache.go)
	u.backend.Open(c.ID)
	u.chatRead(c.ID)
	return true
}

// chatRead takes a chat's notification away once the chat is read here.
func (u *UI) chatRead(id string) {
	if u.host != nil {
		u.host.notes.read(id)
	}
}

// idleTrim is how long the window goes without a frame before memory is
// trimmed by default (perf.trimAfter), and awayTrim how long after it
// loses focus or is minimized (awayAfter).
// A trim costs a few milliseconds of page faults on the next frames, as
// the pages still in use come back.
const (
	idleTrim = 10 * time.Second
	awayTrim = 3 * time.Second
)

// Layout draws one frame: custom title bar, then either the login screen or
// nav rail | chat list | conversation.
func (u *UI) Layout(gtx C) D {
	if u.away {
		// An unfocused window may be hidden, and drawn only now and then.
		u.fps.pause()
	}
	u.fps.begin()
	defer u.fps.end()
	u.trackTrap(gtx)
	u.zoomKeys(gtx)
	d := u.layoutWindow(u.applyZoom(gtx))
	u.layoutZoomBubble(gtx)
	u.drawFocusRing(gtx)
	u.layoutFPS(gtx)
	return d
}

// layoutWindow draws the window's contents at the zoom.
func (u *UI) layoutWindow(gtx C) D {
	trimShapes()
	u.updateResting(gtx.Now)
	u.refreshEmoji(gtx)
	u.emojiAnims.setScale(gtx.Metric.PxPerSp)
	u.applyEvents()
	if a := u.deco.Update(gtx); a != 0 && u.window != nil {
		u.window.Perform(a)
	}
	defer u.images.endFrame()
	defer u.emojiImgs.endFrame()
	defer u.players.endFrame()
	defer u.endStickerSound()
	defer u.emojiAnims.endFrame(gtx)
	defer u.anims.endFrame()
	defer u.follows.endFrame()
	defer u.endFrameClicks()
	defer u.endFrameSwatches()
	defer u.memberColors.endFrame(u.backend)

	sz := gtx.Constraints.Max
	u.winWidth, u.winHeight = sz.X, sz.Y
	fillRect(gtx, image.Rectangle{Max: sz}, u.pal.Frame)
	tb := u.layoutTitleBar(gtx)
	u.kb.top = tb.Size.Y
	defer op.Offset(image.Pt(0, tb.Size.Y)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(sz.X, sz.Y-tb.Size.Y))

	// While an account logs out for another to open, it keeps its
	// chats on screen instead of flashing the login screen.
	if !u.conn.State.LoggedIn() && !u.leaving() {
		u.applyFocus(gtx)
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				break
			}
			if e, ok := ev.(key.Event); !ok || e.State != key.Press {
				continue
			}
			switch {
			case u.dialog.isOpen() || u.acctMenu.open:
				u.escape()
			case u.login.phone.on:
				u.setLoginPhone(false)
			}
		}
		u.updateLogin(gtx)
		u.layoutLogin(gtx)
		u.layoutLoginSwitch(gtx)
		u.layoutAccountMenu(gtx)
		u.layoutDialog(gtx) // Connect to another computer
		u.layoutToast(gtx)
		return D{Size: sz}
	}
	u.autoLock(gtx)
	if l := u.lock; l.locked && !u.lockSet() {
		l.locked = false // turned off, or logged out from the lock screen
	} else if l.locked {
		u.applyFocus(gtx)
		u.layoutLockScreen(gtx)
		u.layoutDialog(gtx)
		u.layoutToast(gtx)
		u.trackMouse(gtx)
		return D{Size: sz}
	}
	u.applyFocus(gtx)
	u.expireMutes(gtx)
	u.flushClipboard(gtx)
	u.update(gtx)
	u.layoutMain(gtx)
	// After layout, so it marks only the chat this frame showed (a click
	// may have left it); the next frame drops the badge.
	if u.markSeen() {
		gtx.Execute(op.InvalidateCmd{})
	}
	u.layoutMenu(gtx)
	u.layoutAccountMenu(gtx)
	u.layoutStatusViewer(gtx)
	u.layoutStatusText(gtx)
	u.layoutGallery(gtx)
	u.layoutViewer(gtx)
	u.layoutPicView(gtx)
	u.layoutCallPicker(gtx)
	u.layoutCall(gtx)
	if u.picker.shown() && (u.picker.mode == pickReaction || u.picker.mode == pickMedia || u.picker.mode == pickAudience || u.picker.mode == pickStatus || u.picker.mode == pickGroupReaction) {
		u.layoutPicker(gtx, image.Point{}, gtx.Constraints.Max.X)
	}
	u.layoutReplies(gtx)
	if u.ctx.kind != ctxFlow {
		u.layoutCtxMenu(gtx)
	}
	u.layoutReactions(gtx)
	u.layoutDialog(gtx)
	if u.ctx.kind == ctxFlow {
		u.layoutCtxMenu(gtx) // over the flow editor
	}
	if u.picker.shown() && u.picker.mode == pickField {
		// For a text field, which is often a dialog's: over it.
		u.layoutPicker(gtx, image.Point{}, gtx.Constraints.Max.X)
	}
	u.layoutToast(gtx)
	u.trackMouse(gtx)
	u.flushClipboard(gtx) // copies requested during this frame's layout
	return D{Size: sz}
}

func (u *UI) layoutMain(gtx C) D {
	p := u.pal
	sz := gtx.Constraints.Max
	railW := gtx.Dp(railWidth)
	listW := u.listWidth(gtx, sz.X-railW)
	// A new page's list fades in and rises a little into place.
	if u.page != u.pageSeen {
		u.pageSeen = u.page
		u.pageIn.snap(false)
	}
	pageV := easeOut(u.pageIn.step(gtx, true, durSwitch))

	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(railW, sz.Y))
	u.layoutRail(rgtx)
	u.menu.anchor = image.Pt(railW+listW-gtx.Dp(20), gtx.Dp(58))

	// The panels sit in a rounded, bordered card, like WhatsApp's. It runs
	// past the window's right and bottom edges, so only its top and left
	// borders show.
	//
	// The GPU fills every pixel of every draw, even one that is covered
	// later: a fill of the whole window takes about 0.2 ms of every frame
	// on a 2560x1600 window with integrated graphics. So the card draws no
	// background of its own: the list column fills its own, and so does
	// the right pane (a conversation's wallpaper covers it all).
	defer op.Offset(image.Pt(railW, 0)).Push(gtx.Ops).Pop()
	pw := sz.X - railW
	r := gtx.Dp(8)
	fillRect(gtx, image.Rect(0, 0, pw, 1), p.PanelBorder)
	fillRect(gtx, image.Rect(0, 0, 1, sz.Y), p.PanelBorder)
	// The panes start 1dp in from the borders: fill the rest of that dp.
	in := gtx.Dp(1)
	fillRect(gtx, image.Rect(1, 1, pw, in), p.Panel)
	fillRect(gtx, image.Rect(1, 1, in, sz.Y), p.Panel)
	// A rounded clip would be stenciled over the whole window every frame;
	// clip to the rectangle and round the corner off afterwards instead.
	defer roundCorner(gtx, r, p.PanelBorder, p.Frame)
	defer clip.Rect(image.Rect(1, 1, pw, sz.Y)).Push(gtx.Ops).Pop()

	gtx.Constraints = layout.Exact(image.Pt(pw, sz.Y))
	return u.layoutSplit(gtx, image.Pt(pw, sz.Y), func(gtx C) D {
		w := gtx.Constraints.Max.X
		fillRect(gtx, image.Rect(0, 0, w, sz.Y), p.Panel)
		t := pushFx(gtx, 1, moveBy(0, float32(gtx.Dp(10))*(1-pageV)))
		d := layout.Inset{Top: 1, Left: 1}.Layout(gtx, u.layoutPageSidebar)
		t.Pop()
		u.veil(gtx, image.Rect(1, 1, w, sz.Y), p.Panel, pageV)
		return d
	}, func(gtx C) D {
		return layout.Inset{Top: 1}.Layout(gtx, u.layoutRightPane)
	})
}

// layoutPageSidebar draws the list column of the selected page.
func (u *UI) layoutPageSidebar(gtx C) D {
	openID := ""
	if u.selected != nil && u.selPage == u.page {
		openID = u.selected.ID
	}
	u.sidebar.openSel.step(gtx, openID, durSwitch)
	switch u.page {
	case pageStatus:
		if u.status.text.privacy {
			// The text status composer draws it, over itself.
			return u.layoutStatusList(gtx)
		}
		if u.statusPrivacyCovers() {
			u.layoutStatusPrivacy(gtx)
			return D{Size: gtx.Constraints.Max}
		}
		d := u.layoutStatusList(gtx)
		u.layoutStatusPrivacy(gtx)
		return d
	case pageChannels:
		// New channel slides in over the list, as WhatsApp Web's page does.
		if u.newChat.step == ncChanForm && u.newChatCovers() {
			u.layoutNewChat(gtx)
			return D{Size: gtx.Constraints.Max}
		}
		d := u.layoutChannelList(gtx)
		u.layoutNewChat(gtx)
		return d
	case pageCommunities:
		// New community slides in over the list, as on WhatsApp Web.
		if (u.newChat.step == ncCommIntro || u.newChat.step == ncCommForm) && u.newChatCovers() {
			u.layoutNewChat(gtx)
			return D{Size: gtx.Constraints.Max}
		}
		d := u.layoutCommunityList(gtx)
		u.layoutNewChat(gtx)
		return d
	case pageSettings:
		if u.statusPrivacyCovers() { // opened from Privacy
			u.layoutStatusPrivacy(gtx)
			return D{Size: gtx.Constraints.Max}
		}
		d := u.layoutSettingsList(gtx)
		u.layoutStatusPrivacy(gtx)
		return d
	case pageCalls:
		return u.layoutCallsList(gtx)
	}
	if u.newChatCovers() {
		u.layoutNewChat(gtx)
		return D{Size: gtx.Constraints.Max}
	}
	d := u.layoutSidebar(gtx)
	u.layoutNewChat(gtx)
	return d
}

// layoutRightPane draws the open conversation (with the info panel beside
// it), or the selected page's placeholder. Each of them paints its own
// background over the whole pane: the card under it has none.
func (u *UI) layoutRightPane(gtx C) D {
	u.conv.paneW, u.conv.infoShown = gtx.Constraints.Max.X, 0
	if u.selected != nil && u.selPage == u.page && u.page != pageStatus && u.page != pageSettings {
		if !u.info.shown() && !u.search.shown() && !u.msgInfo.shown() && !u.themeUI.shown() {
			return u.layoutConversation(gtx)
		}
		return u.layoutWithInfo(gtx)
	}
	if u.page == pageStatus && isStatusDestination(u.attach.chatID) {
		// Photos and videos to post cover the pane like a chat's send view.
		if sv := u.sendViewStep(gtx); sv > 0 {
			if sv < 1 {
				u.layoutPlaceholder(gtx)
			}
			u.layoutSendView(gtx, sv)
			return D{Size: gtx.Constraints.Max}
		}
	}
	d := u.layoutPlaceholder(gtx)
	u.veil(gtx, image.Rectangle{Max: d.Size}, u.placeholderBg(), easeOut(u.pageIn.v)) // fades in with the page
	return d
}

// placeholderBg is the background of layoutPlaceholder: Chats' and Calls'
// is the frame's color, as on WhatsApp Web, and the other pages' the panel's.
func (u *UI) placeholderBg() color.NRGBA {
	if u.page == pageChats || u.page == pageCalls {
		return u.pal.EmptyPane
	}
	return u.pal.Panel
}

// layoutPlaceholder draws the right pane of a page without an open chat.
func (u *UI) layoutPlaceholder(gtx C) D {
	switch u.page {
	case pageStatus:
		return u.emptyPane(gtx, func(gtx C, col color.NRGBA) D { return statusIcon(gtx, 56, col, true) },
			"Share statuses", "Share photos, videos and text that disappear after 24 hours.", "",
			paneAction{"st-text", icEdit, "Text status", u.openStatusText},
			paneAction{"st-photos", icCamera, "Photo and video", u.pickStatusMedia})
	case pageChannels:
		return u.emptyPane(gtx, func(gtx C, col color.NRGBA) D { return channelsIcon(gtx, 58, col, u.pal.Panel, true) },
			"Discover channels", "Entertainment, sports, news, lifestyle, people and more. Follow the channels that interest you", "",
			paneAction{"ch-create", icAdd, "Create channel", u.openCreateChannel},
			paneAction{"ch-find", icExplore, "Explore channels", u.findChannels})
	case pageCommunities:
		return u.emptyPane(gtx, iconGlyph(icGroupsFill, 72),
			"Create communities", "Bring members together in topic-based groups and easily send them admin announcements.",
			"Your personal messages in communities are end-to-end encrypted")
	case pageSettings:
		return u.layoutEmpty(gtx) // WhatsApp's quick actions, as on the Chats page
	case pageCalls:
		return u.emptyPane(gtx, iconGlyph(icCallLine, 60), "Calls",
			"Calling from this app isn't supported yet. Use your phone to make and answer calls.", "")
	}
	return u.layoutEmpty(gtx)
}

// layoutWithInfo splits the pane between the conversation and the contact
// or group info panel (or the search panel in its place), which takes
// about 30% of the window like WhatsApp's. The panel slides in from the
// right edge while the conversation narrows.
func (u *UI) layoutWithInfo(gtx C) D {
	sz := gtx.Constraints.Max
	open, panel, anim := u.info.open, u.layoutInfo, &u.info.anim
	if u.search.shown() {
		open, panel, anim = u.search.open, u.layoutChatSearch, &u.search.anim
	}
	if u.msgInfo.shown() {
		open, panel, anim = u.msgInfo.open, u.layoutMsgInfo, &u.msgInfo.anim
	}
	if t := &u.themeUI; t.shown() {
		open, panel, anim = t.open, u.layoutChatTheme, &t.anim
	}
	v := easeOut(anim.step(gtx, open, durPanel))
	infoW := max(gtx.Dp(340), int(float32(u.winWidth)*0.3))
	infoW = min(infoW, sz.X)
	shown := lerpInt(0, infoW, v) // how much of the panel is on screen
	convW := sz.X - shown
	u.conv.infoShown = shown
	u.search.covers = sz.X-infoW < gtx.Dp(380)
	if u.search.covers {
		u.conv.infoShown = 0
	}
	if u.search.covers {
		// Too narrow to share: the panel covers the conversation.
		convW = sz.X
	}
	// The send view covers the panel too, as WhatsApp Web's does.
	sv := u.attach.anim.v
	u.conv.sendWide = sv > 0 && u.selected != nil
	defer func() { u.conv.sendWide = false }()
	cgtx := gtx
	cgtx.Constraints = layout.Exact(image.Pt(convW, sz.Y))
	u.layoutConversation(cgtx)
	if u.conv.sendWide {
		defer func() {
			u.layoutSendPane(gtx, u.selected, easeOut(u.attach.anim.v))
			u.layoutDropHint(gtx)
		}()
		if sv >= 1 {
			return D{Size: sz}
		}
	}
	if shown == 0 {
		return D{Size: sz}
	}
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	t := op.Offset(image.Pt(sz.X-shown, 0)).Push(gtx.Ops)
	igtx := gtx
	if !open {
		var done func()
		igtx, done = fadeOut(igtx)
		defer done()
	}
	igtx.Constraints = layout.Exact(image.Pt(infoW, sz.Y))
	panel(igtx)
	t.Pop()
	return D{Size: sz}
}

// update handles input events before anything is drawn.
func (u *UI) update(gtx C) {
	u.navKeys(gtx) // before Esc and the composer
	u.globalKeys(gtx)
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.escape()
		}
	}
	u.updateMenu(gtx)
	u.updateGroupEdit(gtx)
	u.updateGIFs()
	u.updateStickerFinder()
	u.galleryUpdate(gtx)
	if u.sidebar.menu.Clicked(gtx) {
		u.menu.open = !u.menu.open
	}
	u.updateChips(gtx)
	if u.sidebar.archived.Clicked(gtx) {
		u.openArchived()
	}
	u.updateNewChat(gtx)
	u.updateStatusPrivacy(gtx)
	// The open page's rail button hides its list, or shows it again.
	if chats := u.rail.chats.Clicked(gtx); chats && u.page == pageChats && !u.sidebar.showArchived && !u.sidebar.showLocked && u.newChat.step == ncNone {
		u.setListHidden(!u.split.hidden)
	} else if chats || u.sidebar.back.Clicked(gtx) {
		u.newChat.step = ncNone
		u.sidebar.showArchived = false
		u.leaveLocked()
		u.setPage(pageChats)
		u.setListHidden(false)
		u.sidebar.list.Position = layout.Position{}
	}
	if u.rail.archived.Clicked(gtx) {
		if u.page == pageChats && u.sidebar.showArchived && u.newChat.step == ncNone {
			u.setListHidden(!u.split.hidden)
		} else {
			u.openArchived()
		}
	}
	if u.rail.metaAI.Clicked(gtx) {
		u.setPage(pageChats)
		u.openMetaAI()
	}
	for c, pg := range map[*widget.Clickable]page{&u.rail.calls: pageCalls, &u.rail.status: pageStatus,
		&u.rail.channels: pageChannels, &u.rail.communities: pageCommunities, &u.rail.profile: pageSettings} {
		if c.Clicked(gtx) {
			if u.page == pg {
				u.setListHidden(!u.split.hidden)
			} else {
				u.setPage(pg)
				u.setListHidden(false)
			}
		}
	}
	u.splitKeys(gtx)
	u.updatePrivacy(gtx)
	if u.conv.header.Clicked(gtx) && u.selected != nil {
		if u.info.open {
			u.info.open = false
		} else {
			u.openInfo(u.selected.ID)
		}
	}
	searchKey := false
	for {
		ev, ok := gtx.Event(key.Filter{Name: "F", Required: key.ModShortcut | key.ModShift})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			searchKey = true
		}
	}
	if searchKey && u.selected != nil && u.selPage == u.page {
		u.openChatSearch() // Ctrl+Shift+F, like WhatsApp Desktop
	}
	if u.conv.menu.Clicked(gtx) {
		u.openConvMenu()
	}
	if u.conv.video.Clicked(gtx) {
		if c := u.selected; c != nil && !c.IsGroup {
			u.startCall(c, true) // voice has a button of its own beside it
		} else {
			u.openCallPicker()
		}
	}
	if u.conv.search.Clicked(gtx) {
		if u.search.open {
			u.search.open = false
		} else {
			u.openChatSearch()
		}
	}
	for id, click := range u.sidebar.rows {
		if click.Clicked(gtx) {
			switch c := u.chatByID(id); {
			case c == nil:
			case u.sidebar.pick.on:
				// Select chats: a click anywhere on the row picks it,
				// like WhatsApp's, rather than opening the chat.
				u.pickRow(id)
			default:
				u.open(c)
			}
		}
	}
	u.pickActions(gtx)
	if ms := u.mentionQuery(); ms == nil {
		u.conv.mentionDismissed = ""
	}
	if u.conv.emoji.Clicked(gtx) {
		if u.picker.open {
			u.closePicker()
		} else {
			u.openPicker(pickComposer, nil)
		}
	}
	if u.conv.attach.Clicked(gtx) {
		u.cancelEdit() // what you attach is a new message
		u.openAttachMenu()
	}
	u.updateAttach()
	u.updateWallPick()
	u.updatePaste(gtx)
	u.updateChatLock(gtx)
	u.updateComposerLink(gtx)
	u.scheduleKeys(gtx)
	u.ctrlEnterKeys(gtx)
	u.slashKeys(gtx)
	u.mentionKeys(gtx)
	u.shortcodeKeys(gtx)
	u.listKeys(gtx)
	for {
		before := u.conv.composer.Text()
		ev, ok := u.conv.composer.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			u.touchLock()
			if u.conv.composer.Text() != before {
				u.completeShortcode(before)
				u.replaceEmoticon(before)
				u.reportComposerTyping()
			}
		case widget.SubmitEvent:
			u.sendComposer()
		}
	}
	if u.sendButtonClicked(gtx) && !u.micClicked() {
		u.sendComposer()
	}
	u.updateRecording(gtx)
	if u.conv.outgoingTyping != "" && !u.canReportTyping() {
		u.stopOutgoingTyping()
	}
}

// ctrlEnterKeys sends the composer's message on Ctrl+Enter while Enter
// adds a line (see setEnterSend).
func (u *UI) ctrlEnterKeys(gtx C) {
	ed := &u.conv.composer
	if ed.Submit {
		return
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: ed, Name: key.NameReturn, Required: key.ModShortcut},
			key.Filter{Focus: ed, Name: key.NameEnter, Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.sendComposer()
		}
	}
}

// escape closes the topmost overlay, like WhatsApp's Esc.
func (u *UI) escape() {
	switch {
	case u.ctx.isOpen() && u.ctx.kind == ctxAcctMode:
		u.closeMenu() // over the switcher
	case u.acctMenu.open:
		u.acctMenu.open, u.menu.open = false, false
	case u.menu.open:
		u.menu.open = false
	case u.ctx.isOpen():
		if !u.leaveSubmenu() {
			u.closeMenu()
		}
	case u.reacts.isOpen():
		u.closeReactions()
	case u.picker.open && u.picker.mode == pickField:
		u.closePicker() // over the dialog its field is in
	case u.dialog.isOpen() && u.dialog.flow != nil:
		u.flowEscape(u.dialog.flow)
	case u.dialog.isOpen():
		u.closeDialog()
	case u.replies.isOpen():
		u.closeReplies()
	case u.picView.isOpen():
		u.closePicView()
	case u.picker.open && u.picker.mode == pickStatus:
		u.closePicker() // over the composer
	case u.status.text.isOpen() && u.status.text.privacy && u.status.privacy.open():
		u.statusPrivacyBack() // Status privacy, over the composer
	case u.status.text.isOpen():
		u.closeStatusText()
	case u.picker.open:
		u.closePicker()
	case u.viewer.open:
		u.closeViewer()
	case u.gallery.open:
		g := &u.gallery
		switch {
		case g.selecting:
			g.selecting, g.picked = false, nil
		case g.searching:
			g.searching = false
			g.query.SetText("")
			u.loadGallery()
		default:
			u.closeGallery()
		}
	case u.mentionQuery() != nil:
		ms := u.mentionQuery()
		u.conv.mentionDismissed = string([]rune(u.conv.composer.Text())[ms.start:ms.end])
	case u.slashShown(u.slashQuery()):
		u.slash.dismissed, u.slash.problem = u.conv.composer.Text(), ""
	case u.shortcodeQuery() != nil:
		u.dismissShortcode()
	case len(u.attach.files) > 0:
		// The send view: stop typing, put the tool down, drop the
		// selection, then close.
		ed := &u.attach.ed
		switch {
		case ed.typing >= 0:
			u.finishTyping()
		case ed.tool != toolNone:
			u.setTool(ed.tool)
		case ed.sel >= 0:
			ed.sel = -1
		default:
			u.askDiscardSendView()
		}
	case u.info.edit.field != 0:
		u.cancelGroupEdit()
	case u.search.open:
		u.search.open = false
	case u.msgInfo.open:
		u.msgInfo.open = false
	case u.themeUI.open:
		u.themeBack()
	case u.newChat.open():
		u.newChatBack()
	case u.sidebar.pick.on && u.page == pageChats:
		u.endChatSelect()
	case u.conv.selecting:
		u.endSelect()
	case u.conv.edit.msg != nil:
		u.cancelEdit()
	case u.conv.reply != nil:
		u.conv.reply = nil
	case u.status.viewer.isOpen() && u.status.viewer.views.open:
		u.status.viewer.views.close()
	case u.status.viewer.isOpen() && u.status.viewer.more != "":
		u.status.viewer.more = ""
	case u.status.viewer.isOpen():
		u.status.viewer.close()
	case u.status.privacy.open():
		u.statusPrivacyBack()
	case u.page == pageSettings && u.settings.detail != 0:
		u.settingsBack()
	case u.page == pageChats && u.listQuery() != "":
		u.clearListSearch() // before the chat: Esc closes the search alone
	case u.selected != nil && u.selPage == u.page:
		u.closeChat() // like WhatsApp Web's Esc
	}
}

// applyEvents drains the backend queue into UI state.
func (u *UI) applyEvents() {
	u.takeTranscripts()
	u.takeTranslations()
	u.drainSlashDone() // with no composer on screen too
	for _, ev := range u.backend.Poll() {
		u.rowGen++ // see rowcache.go
		switch e := ev.(type) {
		case model.ConnEvent:
			me, meID := u.me, u.meID
			if e.Me != "" {
				me = e.Me
			}
			if e.MeID != "" {
				meID = e.MeID
			}
			if e.State == model.StateOnline && u.conn.State != model.StateOnline {
				u.images.retryMissing() // downloads were skipped while offline
			}
			u.conn, u.me, u.meID = e, me, meID
			if e.State.LoggedIn() {
				u.loginDone()
			}
		case model.ChatsEvent:
			u.setChats(e.Chats)
			u.listsStale = true
		case model.ListsEvent:
			u.listsStale = true
		case model.ChatEvent:
			u.upsertChat(e.Chat)
		case model.MessageEvent:
			u.newBelow(e)
			u.upsertMessage(e.Msg)
			u.searchChatChanged(e.Msg.ChatID)
			u.votesChanged(e.Msg)
			u.repliesChanged(e.Msg)
			u.reactionsChanged(e.Msg)
		case model.SearchEvent:
			if e.ChatID == "" {
				u.listSearchResults(e)
			} else {
				u.searchResults(e)
			}
		case model.ReceiptEvent:
			u.applyReceipt(e)
			u.msgInfoReceipt(e)
		case model.TypingEvent:
			if c := u.chatByID(e.ChatID); c != nil {
				c.SetTyping(model.Typist{Name: e.Who, ID: e.WhoID}, e.Typing)
			}
		case model.PresenceEvent:
			if c := u.chatByID(e.ChatID); c != nil {
				c.Presence, c.LastSeen = e.Text, e.LastSeen
			}
		case model.SyncEvent:
			u.sync = e
		case model.CatchUpEvent:
			u.catchUp.event(e, u.now())
		case model.AvatarEvent:
			u.images.forget("a:" + e.ID)
		case model.AccountEvent:
			a := u.backend.Account()
			if a.Name != "" {
				u.me = a.Name
			}
			if s := &u.settings; s.detail != 0 || s.account != nil {
				s.account, s.stale, s.hitsFor = a, true, ""
			}
		case model.MediaEvent:
			u.images.forget("m:" + e.ChatID + "/" + e.MsgID)
			if _, _, ok := model.SplitRichMedia(e.MsgID); ok {
				u.images.forgetPrefix(formulaKey(e.ChatID, e.MsgID)) // a formula's picture, in each tint
			}
			if e.ChatID == statusChatID {
				u.images.forget("sm:" + e.MsgID)
			}
			if u.viewer.open && u.viewer.msgID == e.MsgID {
				u.forgetViewerImage(e.MsgID)
			}
			u.videoDownloaded(e)
			u.shareDownloaded(e)
			u.fileDownloaded(e)
			u.gifDownloaded(e)
		case model.TransferEvent:
			u.transferEvent(e)
		case model.NoticeEvent:
			u.toast(e.Text)
		case model.ScheduledEvent:
			u.sched.ver++
		case model.ChatThemeEvent:
			u.themes, u.lookPal = nil, lookPal{}
		case model.CallEvent:
			u.callEvent(e.Call)
		case model.PhoneEvent:
			if !u.slashPhoneEvent(e) && !u.cardPhoneEvent(e) {
				u.phoneEvent(e)
			}
		case model.LinkEvent:
			u.linkResolved(e)
		case model.GroupCreatedEvent:
			u.groupCreated(e)
		case model.MessagesEvent:
			if u.selected != nil && u.selected.ID == e.ChatID {
				u.reloadMessages()
			}
		case model.DeletedEvent:
			u.searchChatChanged(e.ChatID)
			if u.selected != nil && u.selected.ID == e.ChatID {
				u.reloadMessages()
			}
		case model.GroupEvent:
			u.groupAnswered(e)
		case model.SecurityCodeEvent:
			if u.secCode.chatID == e.ChatID {
				u.secCode.code, u.secCode.err = e.Code, e.Err
			}
		case model.GalleryEvent:
			u.galleryLoaded(e)
		case model.MediaSummaryEvent:
			if u.info.media.ChatID == e.ChatID {
				u.info.media = e
			}
		case model.InviteEvent:
			u.inviteLooked(e)
		case model.JoinedEvent:
			u.inviteJoined(e)
		case model.LabelEvent:
			u.labelChanged(e)
		case model.InfoEvent:
			if u.conv.membersFor == e.ChatID {
				u.conv.membersFor = ""
				u.conv.admins = adminCache{} // a backend may hand out the same info, changed
			}
			if u.info.open && u.info.chatID == e.ChatID {
				u.info.data = u.backend.Info(e.ChatID)
			}
		case model.ChatLockEvent:
			u.chatLock.read = false
		case model.BotsEvent:
			u.settings.stale = true
		case model.PrefsEvent:
			u.loadShared()
			u.settings.stale = true
		case model.StatusEvent:
			u.statuses = u.backend.Statuses()
			u.statusPrivacyEvent()
			u.statusViewsChanged()
		case model.StickersEvent:
			u.picker.stickersOK = [3]bool{} // reloaded when next drawn
			u.picker.packsOK = false
			u.myPacksChanged()
		case model.StickerPackEvent:
			u.packLoaded(e)
		case model.ChannelCreatedEvent:
			u.channelCreated(e)
		case model.OlderEvent:
			if u.selected != nil && u.selected.ID == e.ChatID {
				u.conv.olderMore = true // pageMessages reads them as the list nears the top
			}
		case model.ChannelsEvent:
			u.channels = u.backend.Channels()
			u.suggested = u.backend.SuggestedChannels()
			u.channelsChanged()
		case model.CommunitiesEvent:
			u.setCommunities(u.backend.Communities())
		}
	}
	if u.listsStale {
		u.loadLists()
	}
	if u.memberTag.stale {
		u.memberTag.stale = false
		u.memberTagSync(u.memberTag.chatID)
	}
	if u.info.stale { // once for a batch of LabelEvents
		u.info.stale = false
		if u.info.open {
			u.info.data = u.backend.Info(u.info.chatID)
		}
	}
}

func (u *UI) chatByID(id string) *model.Chat {
	for _, c := range u.chats {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// keepLive copies UI-only live fields (typing, presence) from the old copy.
func keepLive(dst, src *model.Chat) {
	if dst.Typing == nil {
		dst.Typing = src.Typing
	}
	if dst.Presence == "" && dst.LastSeen.IsZero() {
		dst.Presence, dst.LastSeen = src.Presence, src.LastSeen
	}
}

func (u *UI) setChats(chats []*model.Chat) {
	for _, c := range chats {
		if old := u.chatByID(c.ID); old != nil {
			keepLive(c, old)
		}
	}
	u.chats = chats
	u.sortChats()
	if u.selected != nil {
		sel := u.chatByID(u.selected.ID)
		if isChannelID(u.selected.ID) {
			sel = u.selected // channels aren't in the chat list
		}
		if sel == nil {
			u.selected = nil
			return
		}
		u.selected = sel
		u.reloadMessages()
	}
}

func (u *UI) upsertChat(c *model.Chat) {
	if isChannelID(c.ID) {
		return // channels have a page of their own
	}
	for i, old := range u.chats {
		if old.ID == c.ID {
			keepLive(c, old)
			u.chats[i] = c
			if u.selected == old {
				u.selected = c
			}
			u.sortChats()
			u.sidebar.order.pending = true
			return
		}
	}
	u.chats = append(u.chats, c)
	u.sortChats()
	u.sidebar.order.pending = true
}

// quietMessage reports whether m shows in its chat without being the
// chat's latest activity: a security code change, which WhatsApp doesn't
// move the chat up for or show in its preview.
func quietMessage(m *model.Message) bool {
	return m.Kind == model.KindSystem && m.Notice == model.NoticeSecurity
}

// listSent puts the open chat in the chat list when m, just sent in it,
// is its first message. A channel stays on its own page.
func (u *UI) listSent(m *model.Message) {
	u.playOutSound()
	if u.chatByID(m.ChatID) == nil && u.selected != nil && u.selected.ID == m.ChatID && !isChannelID(m.ChatID) {
		u.chats = append(u.chats, u.selected)
	}
}

func (u *UI) sortChats() {
	sort.SliceStable(u.chats, func(i, j int) bool {
		a, b := u.chats[i], u.chats[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if a.Pinned && !a.PinnedAt.Equal(b.PinnedAt) {
			return a.PinnedAt.After(b.PinnedAt)
		}
		return a.Time.After(b.Time)
	})
}

func (u *UI) upsertMessage(m *model.Message) {
	c := u.chatByID(m.ChatID)
	if c != nil && quietMessage(m) && (c.Last == nil || !m.Time.Before(c.Last.Time)) {
		c.Notice = m // the preview only
	}
	if c != nil && !quietMessage(m) && (c.Last == nil || c.Last.ID == m.ID || !m.Time.Before(c.Last.Time)) {
		c.Last = m
		if c.Notice != nil && m.Time.After(c.Notice.Time) {
			c.Notice = nil
		}
		if m.Time.After(c.Time) {
			c.Time = m.Time
		}
		if !m.FromMe {
			// They stopped typing to send it; others in a group go on.
			who := model.Typist{}
			if c.IsGroup && m.SenderID != "" {
				who.ID = m.SenderID
			}
			c.SetTyping(who, false)
		}
		u.sortChats()
		u.sidebar.order.pending = true
	}
	if u.selected == nil || u.selected.ID != m.ChatID {
		return
	}
	if m.Pinned || u.conv.pins.has(m.ID) {
		u.loadPins(m.ChatID)
	}
	moved := false
	for i, old := range u.msgs {
		if old.ID == m.ID {
			if old.Time.Unix() == m.Time.Unix() {
				u.msgs[i] = m
				u.msgsVer++
				return
			}
			// The server gave a sent message its own time: move it there.
			u.msgs = slices.Delete(u.msgs, i, i+1)
			moved = true
			break
		}
	}
	// The store orders messages by whole seconds, then by arrival: a message
	// goes after those of its second. Others' times have no milliseconds.
	i := sort.Search(len(u.msgs), func(i int) bool { return u.msgs[i].Time.Unix() > m.Time.Unix() })
	if moved {
		u.msgsVer++
		u.msgs = slices.Insert(u.msgs, i, m)
		return
	}
	switch {
	case i == len(u.msgs) && u.conv.newerMore && m.FromMe:
		// What you send shows with the newest messages.
		u.loadLatest()
		u.upsertMessage(m)
		return
	case i == 0 && u.conv.olderMore, i == len(u.msgs) && u.conv.newerMore:
		return // not loaded yet; it loads with its page
	}
	u.msgsVer++
	if i == len(u.msgs) && m.FromMe {
		u.clearUnread() // you're caught up
	}
	if i == len(u.msgs) && u.now().Sub(m.Time) < time.Minute {
		// A new message slides in at the bottom (history arrives older).
		u.anims.start(animKey{id: m.ID, tag: tagAppear})
		if !m.FromMe && u.conv.typingH > 0 && u.conv.typingFor == m.ChatID {
			// It replaces the typing bubble on screen.
			u.conv.takeover, u.conv.takeoverH = m.ID, u.conv.typingH
			u.conv.typingAnim.snap(false)
			u.conv.typingH = 0
		}
	}
	u.msgs = append(u.msgs, nil)
	copy(u.msgs[i+1:], u.msgs[i:])
	u.msgs[i] = m
}

func (u *UI) applyReceipt(e model.ReceiptEvent) {
	ids := make(map[string]bool, len(e.IDs))
	for _, id := range e.IDs {
		ids[id] = true
	}
	up := func(m *model.Message) {
		if m == nil || !m.FromMe || !ids[m.ID] {
			return
		}
		if m.Receipt < e.Receipt || e.Receipt == model.Failed && m.Receipt == model.Pending {
			m.Receipt = e.Receipt
		}
	}
	if c := u.chatByID(e.ChatID); c != nil {
		up(c.Last)
	}
	if u.selected != nil && u.selected.ID == e.ChatID {
		for _, m := range u.msgs {
			up(m)
		}
	}
}

// ShowOverlay opens a menu, picker or dialog for screenshots: "chatmenu",
// "mute", "lists", "msgmenu", "albummenu" (the first album's: -ochat family), "reactbar" (a hovered message's React button's), "stickermenu" (a received sticker's), "outmenu" (your last message's),
// "keptmenu" (a message kept in the chat), "report" (Report's question for the last message received), "emoji", "sticker", "gifs" (the GIF tab with demo results), "viewer", "forward", "reply", "replyphoto" (a reply to a photo), "linkpreview" (a link's preview
// over the composer) and "linkloading" (the card while it loads), "delete", "select", "edit" (your last message in the composer to edit), "recording" (a voice message
// being recorded) and "recordingpaused" (paused, to play back), "edits" (an edited message's Edit history), "listpick" (a bot's list of choices: -ochat shop), "msginfo" (your last message's Message info), "votes" (the
// first poll's or event's votes), "reactions" (who reacted to the first message with reactions), "stickerreact" (sticker reactions on the chat's last messages), "stickerring" (more of them, around the bubbles), "stickerreactors" (who gave them), "stickersound" (stickers with a sound) and "soundpicker" (the picker with some), "reactpicker" (the reaction picker, under the bar at -at), "reactstickers" (its Sticker tab), "transfers" (files uploading and downloading, at the end of the chat), "skintone" (the picker's tones under its tone button), "emojitones" (👍's tones, a right click at -at in the panel), "attach", "poll", "newevent" (the attach menu's Create event), "contacts", "invite" (a demo group's invite link), "tray", "search" (the search panel, with
// $WAZZAP_DEMO_SEARCH typed in), "membersearch"; the chat list's search "listsearch" (also
// $WAZZAP_DEMO_SEARCH), its first list's chip "listchip" and the New list dialog "newlist"; on the Status page "statusadd",
// "statusmenu", "statusprivacy", "statustext" and "statussend"; the zoom's "zoombubble" and
// Font size "zoommenu"; or the New chat panel:
// "newchat", "newnumber" (a typed phone number), "newmembers" (Create a similar group of the
// open chat) or "newgroup"; the ⋮ menu "menu", its account switcher "accounts", or the
// switcher on the login screen "loginaccounts", linking with a phone number "loginphone", "loginphonewrong",
// "logincode" and "logincodegone", its Starred messages "starredall"; slash commands in a group: the
// picker "slash", /kick's options "slashkick", /calc's answer as you type "slashcalc", the
// notes of commands run "slashrun", scheduled messages and the AFK bar "scheduled", or ghost
// mode turned on with /ghost "ghost". The send button's menu "sendmenu" (-at the button) and
// Schedule message "schedule". The chat list's Select chats "selectchats"; App lock's dialog "applock"
// (setting it up) or "applockon", and its lock screen "lockscreen".
// "catchup" shows how many missed messages came, "syncbar" the history
// sync's banner, and "syncing", "syncwaiting", "syncdone" and "syncstopped"
// its dialog.
// "linkbar" shows the bar that asks to open WhatsApp links here, and
// "channellink" a channel's link, to follow, and "sharelink" a share
// link's chat picker. "pack" opens the last sticker pack the chat shares
// (-ochat clara), "packtab" the sticker picker with the chat's packs
// added, and "mypacks" Your stickers with them ("mypacksdrag": its first
// pack dragged 90 px down).
// "transcripts" shows a voice message's transcript in each of its states
// (-ochat work), "transcriptwhy" why there may be none, "transcriptlang" a
// chat's language, "transcriptinfo" its row in the chat's info and "transcriptsettings" the settings.
// "translated" shows messages translated, kept as they came and
// translating (-ochat work), "translate" a chat's translation dialog,
// "translatepick" its list of languages, "translateinfo" its row in the
// chat's info and "translatesettings" the settings.
// "membertag" opens the Add member tag dialog (-ochat work),
// "membertagtyped" it with a tag typed, and "membertaginfo" the group's
// info with its members' tags.
// "graywarning" opens the acknowledgment for Keep deleted messages.
// Menus open at (x, y) px in content coordinates.
func (u *UI) ShowOverlay(name string, x, y int) {
	u.applyEvents()
	u.mouse = image.Pt(x, y)
	if pg, ok := strings.CutPrefix(name, "page:"); ok {
		// Any page ShowPage knows, such as a settings page (page:blocked).
		u.ShowPage(pg)
		u.applyEvents()
		return
	}
	if strings.HasPrefix(name, "flow-") { // a kind of block's form: flow-choose
		u.showFlowPreview(name)
		return
	}
	var lastIn, lastOut, img, sticker *model.Message
	for _, m := range u.msgs {
		if m.Kind == model.KindSystem {
			continue
		}
		switch {
		case m.Kind == model.KindImage:
			img = m
		case m.Media == model.MediaSticker && !m.FromMe:
			sticker = m
		}
		if m.FromMe {
			lastOut = m
		} else {
			lastIn = m
		}
	}
	switch name {
	case "snippet", "snippets", "snippetedit", "catch":
		u.showSnippetPreview(name)
	case "statusmention", "statusmentioned":
		// A status mention's card (-ochat work), or the status it names.
		for _, m := range u.msgs {
			if m.StatusMention == nil {
				continue
			}
			if name == "statusmention" {
				u.jumpTo(m.ID)
			} else {
				u.openMentionedStatus(m)
			}
			break
		}
	case "privacy", "privacystatus", "privacycommunities":
		// Privacy mode, on the chats, Status or Communities page.
		switch name {
		case "privacystatus":
			u.setPage(pageStatus)
		case "privacycommunities":
			u.setPage(pageCommunities)
		}
		u.SetPrivacy(true)
		u.privacy.fx.snap(true)
		u.privacy.v = 1
	case "menu", "accounts", "loginaccounts", "acctmode":
		// The chat list's ⋮ menu, and its account switcher with more demo
		// accounts (and acctmode, the second one's background modes); or
		// the switcher on the login screen of an account being added.
		if u.accounts == nil {
			u.accounts = u.demoAccounts()
		}
		if name == "loginaccounts" {
			u.accounts[0] = accountRow{Account: accounts.Account{Dir: "accounts/4"}, active: true}
			u.me = ""
			u.conn = model.ConnEvent{State: model.StateQR, QR: "2@demo-qr-code"}
		} else {
			u.menu.open = true
		}
		u.acctMenu.open = name != "menu"
		if name == "acctmode" {
			u.ctx = ctxMenu{kind: ctxAcctMode, chatID: u.accounts[1].Dir, at: image.Pt(x, y)}
		}
	case "loginphone", "loginphonewrong", "logincode", "logincodegone":
		// Linking with a phone number: its form, with what's wrong with the
		// number, its code, and the code once it ran out.
		u.me = ""
		u.conn = model.ConnEvent{State: model.StateQR, QR: "2@demo-qr-code"}
		u.setLoginPhone(true)
		s := &u.login.phone
		switch name {
		case "loginphonewrong":
			s.number.SetText("0812 3456 7890")
			u.askLoginCode()
		case "logincode", "logincodegone":
			s.number.SetText("+62 812 3456 7890")
			s.code, s.sentTo = "WAZZ-DEMO", "6281234567890"
			if name == "logincodegone" {
				u.conn = model.ConnEvent{State: model.StateQRExpired}
			}
		}
	case "connect", "connectwrong", "connectaccounts":
		// Connect to another computer: its form, with what went wrong, and
		// the accounts found there.
		u.openConnect()
		c := &u.connect
		if name != "connect" {
			c.addr.SetText("http://100.64.0.12:8642")
			c.token.SetText("3tT0p9qLr2Vx8mWcY5nZbA7kE1sUhG4d")
		}
		if name == "connectwrong" {
			c.err, c.tried = "The other computer didn't take that token.", c.typed()
		}
		if name == "connectaccounts" {
			c.at.Computer = "studio-pc"
			c.found = &wire.Computer{Accounts: []wire.Account{{ID: "a", Name: "Alya Putri", Phone: "+1 555 0142", Open: true}, {Dir: "accounts/2", ID: "b", Name: "Shop", Phone: "+1 555 0177"}, {Dir: "accounts/3"}}}
		}
	case "selectchats", "selectmenu":
		// Select chats, with the second and third chats picked, and its
		// menu (at -at).
		u.startChatSelect()
		u.sidebar.pick.anim.snap(true)
		for _, c := range u.chats[1:min(3, len(u.chats))] {
			u.pickRow(c.ID)
		}
		if name == "selectmenu" {
			u.openPickMenu()
		}
	case "linkbar":
		u.linkBar.demo = true
	case "catchup":
		u.catchUp.event(model.CatchUpEvent{Done: 45, Total: 120}, u.now().Add(-catchUpDelay))
	case "syncbar", "syncing", "syncwaiting", "syncdone", "syncstopped":
		// The history sync's banner, and its dialog in each state.
		u.sync = model.SyncEvent{Stage: model.SyncOlder, Percent: 43, Waiting: name == "syncwaiting"}
		if name != "syncbar" {
			u.openSyncDialog()
		}
		switch name {
		case "syncdone":
			u.sync.Percent, u.sync.Done = 100, true
		case "syncstopped":
			u.sync.Done = true
		}
	case "sharelink":
		u.openAppLink("https://api.whatsapp.com/send/?text=Look+at+this+https%3A%2F%2Fexample.com")
	case "channellink":
		// The demo backend's code of a suggested channel's link.
		u.openAppLink("https://whatsapp.com/channel/DemoChannelBola")
	case "applock", "applockon", "lockscreen":
		// App lock's dialog, setting it up or once it's on, and the lock
		// screen.
		if name != "applock" {
			u.backend.SetPref(prefAppLock, hashPassword("demo-password"))
		}
		if name == "lockscreen" {
			u.lockNow()
			u.lock.anim.snap(true)
		} else {
			u.openAppLock()
		}
	case "communityinfo", "communityinfo2":
		// A community's info, from its announcements, on either tab.
		for _, cm := range u.communities {
			if ch := u.chatByID(cm.Announcements); ch != nil {
				u.open(ch)
				u.openInfo(ch.ID)
				u.info.anim.snap(true)
				if name == "communityinfo2" {
					u.info.commTab = 1
				}
				break
			}
		}
	case "hdoffer":
		// Auto-download quality Standard: a picture sent in HD shows its
		// HD pill.
		var msgs []*model.Message
		if u.selected != nil {
			msgs = u.backend.Messages(u.selected.ID, 100)
		}
		for _, m := range msgs {
			if m.Kind == model.KindImage && !m.FromMe {
				m.Media = model.MediaImage
				m.HD, m.HDOffered, m.FileSize = false, true, 2400000
				break
			}
		}
	case "favempty":
		// Favourites with none: its empty page.
		for _, c := range u.chats {
			c.Favorite = false
		}
		u.sidebar.filter = filterFavorites
	case "chatmenu":
		if len(u.chats) > 1 {
			u.openChatMenu(u.chats[1])
		}
	case "mute", "lists":
		// The chat menu's mute choices, for the third chat (the second is
		// muted), and the info panel's lists, for the second like chatmenu.
		if len(u.chats) > 2 {
			if name == "mute" {
				u.openChatMenu(u.chats[2])
				u.ctx.sub.key = "mute"
			} else {
				u.openListsMenu(u.chats[1])
			}
		}
	case "msgmenu":
		if lastIn != nil {
			u.openMessageMenu(lastIn)
		}
	case "albummenu":
		// The chat's first album's menu, from its second picture.
		for _, m := range u.msgs {
			if ms := u.albumOf(u.selected, m); len(ms) > 1 {
				u.jumpTo(ms[0].ID)
				u.openMessageMenu(ms[1])
				break
			}
		}
	case "reactbar":
		if lastIn != nil {
			u.openReactBar(lastIn)
		}
	case "stickermenu":
		if sticker != nil {
			u.openMessageMenu(sticker)
		}
	case "outmenu":
		if lastOut != nil {
			u.openMessageMenu(lastOut)
		}
	case "keptmenu", "report":
		// The last message kept in the chat (Keep in chat), or Report's
		// question for the last one received.
		var kept *model.Message
		for _, m := range u.msgs {
			if m.Kept {
				kept = m
			}
		}
		switch {
		case name == "keptmenu" && kept != nil:
			u.openMessageMenu(kept)
		case name == "report" && lastIn != nil && u.selected != nil:
			u.confirmReport(u.selected, lastIn)
		}
	case "emoji":
		u.openPicker(pickComposer, nil)
	case "skintone":
		u.openPicker(pickComposer, nil)
		u.picker.tone = 3
		u.openToneMenu("", image.Point{})
	case "emojitones":
		u.openPicker(pickComposer, nil)
		u.openToneMenu("👍", image.Pt(x, y))
	case "sticker":
		u.picker.composerTab = tabSticker // as if the sticker tab was used last
		u.openPicker(pickComposer, nil)
		if u.gifs.key() == "" {
			u.gifs.on, u.gifs.userKey = true, "demo" // the search box shows
		}
	case "packtab", "mypacks", "mypacksdrag":
		// The chat's sticker packs added to the picker, the last one open.
		for _, m := range u.msgs {
			if m.Pack != nil {
				u.backend.OpenStickerPack(m)
				u.backend.AddStickerPack(m.Pack.ID, true)
			}
		}
		u.applyEvents()
		if name != "packtab" {
			u.openMyPacks()
			if name == "mypacksdrag" && len(u.dialog.myPacks.packs) > 0 {
				dy := 90
				u.dialog.myPacks.drag = packDrag{on: true, id: u.dialog.myPacks.packs[0].ID, startY: u.mouse.Y - dy, dy: dy}
			}
			break
		}
		u.picker.composerTab = tabSticker
		u.openPicker(pickComposer, nil)
		u.picker.stickerSet = model.StickerSet(len(stickerSets) + len(u.pickerPacks()) - 1)
	case "gifs":
		u.openPicker(pickComposer, nil)
		u.picker.tab = tabGIF
		u.showDemoGIFs()
	case "viewer":
		if img != nil {
			u.openViewer(img)
		}
	case "forward", "forwardpick":
		if lastIn != nil {
			u.openForward([]*model.Message{lastIn})
		}
		if name == "forwardpick" && len(u.chats) > 2 {
			// Two chats picked, and the send bar up.
			u.dialog.picked = []string{u.chats[0].ID, u.chats[2].ID}
			u.dialog.bar.v = 1
		}
	case "reply":
		if lastIn != nil {
			u.startReply(lastIn)
		}
	case "replyphoto":
		// A reply to the newest photo someone sent: its thumbnail.
		for i := len(u.msgs) - 1; i >= 0; i-- {
			if m := u.msgs[i]; !m.FromMe && m.Kind == model.KindImage {
				u.startReply(m)
				break
			}
		}
	case "linkpreview":
		const link = "https://villakayu.example/ubud"
		u.conv.composer.SetText("This is the one " + link)
		u.conv.link.url = link
		u.conv.link.got = &linkResult{url: link, prev: &linkpreview.Preview{Title: "Villa Kayu · Ubud, Bali",
			Description: "A private pool villa among the rice fields, 10 minutes from Ubud center."}}
	case "pack":
		// The last sticker pack the chat shares, open.
		for i := len(u.msgs) - 1; i >= 0; i-- {
			if m := u.msgs[i]; m.Pack != nil {
				u.openPackView(m)
				break
			}
		}
	case "linkloading":
		const link = "https://villakayu.example/ubud"
		u.conv.composer.SetText("This is the one " + link)
		u.conv.link.url, u.conv.link.fetching = link, link
	case "delete":
		if lastOut != nil {
			u.confirmDelete([]*model.Message{lastOut})
		}
	case "pindur":
		if lastOut != nil {
			u.openPinMenu(lastOut)
		}
	case "pinbanner":
		// A pinned message: the pin by its time, the banner and its ⌄ menu.
		if lastOut != nil {
			u.backend.PinMessage(lastOut, 7*24*time.Hour)
			lastOut.Pinned = true
			u.loadPins(lastOut.ChatID)
			u.ctx = ctxMenu{kind: ctxPinned, chatID: lastOut.ChatID, at: u.mouse}
		}
	case "timerintro":
		u.backend.SetPref("timer_intro_seen", "")
		if c := u.selected; c != nil {
			u.openTimerMenu(c)
		}
	case "export", "exportrange":
		if c := u.selected; c != nil {
			u.openExportDialog(c.ID)
			if name == "exportrange" {
				u.dialog.choice = 1
			}
		}
	case "chipmenu":
		u.closeChat()
		u.sidebar.filter = filterCommunities
		u.openChipMenu()
	case "home":
		u.closeChat()
	case "managecontacts":
		u.closeChat()
		u.openManageContacts()
	case "groupnotif":
		if c := u.selected; c != nil {
			u.backend.SetMuted(c.ID, true, 0)
			u.applyEvents()
			u.openInfo(c.ID)
			u.openInfoSub(infoNotif)
		}
	case "channelintro":
		u.openChannelIntro()
	case "themedialog":
		u.openThemeDialog()
	case "clockdialog":
		u.ShowPage("chatsettings")
		u.openClockDialog()
	case "groupencryption":
		u.openPrivacyPromise()
	case "clearchat":
		if c := u.selected; c != nil {
			u.confirmClearChat(c.ID)
		}
	case "exitgroup":
		if c := u.selected; c != nil {
			u.confirmExitGroup(c.ID, c.Name)
		}
	case "usercmds", "usercmdadd", "usercmdpick":
		u.showUserCommandPreview(name)
	case "graywarning":
		u.ShowPage("gray")
		for _, sec := range u.graySettings() {
			for _, row := range sec.rows {
				if row.key == model.PrefKeepDeleted && !row.on {
					row.run()
				}
			}
		}
	case "edit":
		if lastOut != nil {
			u.startEdit(lastOut)
		}
	case "recording", "recordingpaused":
		// A voice message 0:07 into recording, or paused to play back.
		if u.selected != nil {
			u.rec.sess, u.rec.chatID = recorder.Sample(7*time.Second, false), u.selected.ID
			if name == "recordingpaused" {
				u.pauseRecording()
			}
		}
	case "edits":
		for _, m := range u.msgs {
			if !m.Edited.IsZero() {
				u.openEditHistory(m)
				break
			}
		}
	case "listpick":
		for _, m := range u.msgs {
			for i, b := range m.Buttons {
				if b.Kind == model.ButtonList {
					u.openListPick(m, i)
					u.dialog.listPick.pick = b.Sections[0].Rows[0].ID
				}
			}
		}
	case "votes":
		for _, m := range u.msgs {
			if m.Poll != nil || m.Event != nil {
				u.openVotes(m)
				u.msgInfo.anim.snap(true)
				break
			}
		}
	case "reactpicker":
		// The picker the reaction bar's "+" opens (the bar's bottom
		// middle at the pointer), with its Sticker tab.
		if lastIn != nil {
			u.openPicker(pickReaction, lastIn)
			u.picker.fromBar, u.picker.barTop = true, u.mouse
			u.picker.anim.snap(true)
		}
	case "stickersound", "soundpicker", "reactstickers":
		// Stickers with a sound, at the chat's end, and in the picker
		// (reactstickers: the reaction picker's Sticker tab, under the bar
		// at the pointer).
		raw := u.backend
		if u.auto != nil {
			raw = u.auto.Backend
		}
		if d, ok := raw.(interface{ DemoSoundStickers(string) }); ok && u.selected != nil {
			d.DemoSoundStickers(u.selected.ID)
			u.applyEvents()
			u.scrollMessages(layout.Position{})
		}
		if name == "soundpicker" {
			u.picker.stickersOK[model.StickersRecent] = true
			for _, m := range u.msgs[max(0, len(u.msgs)-2):] {
				silent := *m
				silent.Sound = false
				u.picker.stickers[model.StickersRecent] = append(u.picker.stickers[model.StickersRecent], m, &silent)
			}
			u.picker.composerTab = tabSticker
			u.openPicker(pickComposer, nil)
		}
		if name == "reactstickers" && lastIn != nil {
			var list []*model.Message
			for range 3 {
				for _, m := range u.msgs[max(0, len(u.msgs)-2):] {
					list = append(list, m)
				}
			}
			u.picker.stickers[model.StickersRecent], u.picker.stickersOK[model.StickersRecent] = list, true
			u.openPicker(pickReaction, lastIn)
			u.picker.fromBar, u.picker.barTop = true, u.mouse
			u.picker.tab, u.picker.stickerSet = tabSticker, model.StickersRecent
			u.picker.anim.snap(true)
		}
	case "transfers":
		// Files uploading and downloading, at the end of the chat.
		raw := u.backend
		if u.auto != nil {
			raw = u.auto.Backend // the demo's, under the wrapper
		}
		if d, ok := raw.(interface{ DemoTransfers(string) []string }); ok && u.selected != nil {
			d.DemoTransfers(u.selected.ID)
			u.applyEvents()
			u.scrollMessages(layout.Position{})
		}
	case "stickerreact", "stickerreactors", "stickerring":
		// Sticker reactions on the chat's last messages, and who gave them.
		raw := u.backend
		if u.auto != nil {
			raw = u.auto.Backend // the demo's, under the wrapper
		}
		if d, ok := raw.(interface{ DemoStickerReactions(string, bool) }); ok && u.selected != nil {
			d.DemoStickerReactions(u.selected.ID, name == "stickerring")
			u.applyEvents()
		}
		if name == "stickerreactors" && lastOut != nil {
			for _, m := range u.msgs {
				if m.ID == lastOut.ID {
					u.mouse = image.Pt(x, y)
					u.openReactions([]*model.Message{m})
					u.reacts.anim.snap(true)
				}
			}
		}
	case "reactions":
		for _, m := range u.msgs {
			if len(m.Reactions) > 0 {
				u.openReactions([]*model.Message{m})
				u.reacts.anim.snap(true)
				break
			}
		}
	case "replies":
		// The replies to an announcement (-ochat work-ann).
		for _, m := range u.msgs {
			if m.Replies > 0 {
				u.mouse = image.Pt(x, y)
				u.openReplies(m)
				u.replies.anim.snap(true)
				break
			}
		}
	case "msginfo":
		if lastOut != nil {
			u.openMsgInfo(lastOut)
			u.msgInfo.anim.snap(true)
		}
	case "select":
		if lastIn != nil {
			u.startSelect(lastIn)
		}
	case "search", "searchdate":
		u.openChatSearch()
		u.search.anim.snap(true)
		if name == "searchdate" {
			now := u.now()
			u.search.dateOpen, u.search.month = true, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
			u.search.dateIn.snap(true)
		}
		q := os.Getenv("WAZZAP_DEMO_SEARCH")
		if q == "" {
			q = "the"
		}
		u.search.query.SetText(q)
	case "listsearch":
		// The chat list's search, with $WAZZAP_DEMO_SEARCH typed in.
		q := os.Getenv("WAZZAP_DEMO_SEARCH")
		if q == "" {
			q = "an"
		}
		u.sidebar.search.SetText(q)
	case "listchip":
		for _, it := range u.chipItems() {
			if it.filter == filterList {
				u.pickChip(it) // the first custom list
				break
			}
		}
	case "newlist":
		u.openNewList([]string{"gym"})
		u.newChat.listName.SetText("Friends")
		u.newChat.snap()
	case "newlistchats":
		u.openNewList([]string{"gym"})
		u.newChat.snap()
		u.openChatPicker(nil)
		u.dialog.toList = true
		u.dialog.picked = []string{"gym"}
	case "contactinfo":
		// A person's info, with the pencil and Message alone (-ochat rina).
		u.openInfo(u.selected.ID)
		u.info.anim.snap(true)
		u.applyEvents()
	case "membersearch":
		u.openInfo(u.selected.ID)
		u.info.anim.snap(true)
		u.info.memberSearch = true
		u.info.memberQuery.SingleLine = true
		u.info.memberQuery.SetText("an")
	case "attach":
		u.openAttachMenu()
	case "poll":
		u.openPoll()
	case "newevent":
		u.openNewEvent()
	case "interactive":
		u.openInteractive()
	case "interactivecarousel", "interactivecarousel2":
		u.openInteractive()
		u.ixDemoCarousel()
		if name == "interactivecarousel2" {
			u.dialog.ix.at.show(1)
			u.dialog.ix.form.Position.First = 4
		}
	case "interactiveimage", "interactivevideo", "interactivedoc":
		u.openInteractive()
		u.ixDemo()
		u.ixDemoMedia(name)
	case "bots", "botrule", "botsteps", "botcode", "botnew":
		u.showBotPreview(name)
	case "flow", "flowempty", "flowtodo", "flowtry", "flowmany", "flowmessage", "flowbuilder", "flowmenu", "flowform", "flowimport":
		u.showFlowPreview(name)
	case "interactivedemo":
		u.openInteractive()
		u.ixDemo()
	case "interactivelist", "interactiveoffer", "interactiveform", "interactivesteps", "interactivepayment", "interactiveways", "interactivepix", "interactiverequest",
		"interactiveupdate", "interactivereminder", "interactiveflow":
		u.openInteractive()
		u.ixDemoType(name)
	case "interactiveemoji":
		// The emoji picker over the builder.
		u.openInteractive()
		u.openPicker(pickField, nil)
		u.picker.field = &u.dialog.ix.body
		u.picker.anim.snap(true)
	case "interactivesent":
		// A carousel in the chat, as it shows once sent.
		u.openInteractive()
		u.ixDemoCarousel()
		if m := u.backend.SendInteractive(u.selected.ID, *u.dialog.ix.draft()); m != nil {
			u.upsertMessage(m)
		}
		u.dialog = dialogState{}
	case "sendmenu", "schedule":
		// The send button's menu (at -at, the send button), or the
		// Schedule message dialog, for a message typed.
		u.conv.composer.SetText("Standup moved to 10:00, see you all there")
		if name == "sendmenu" {
			u.openSendMenu()
		} else {
			u.openSchedule()
		}
	case "contacts":
		u.openContactPicker()
	case "invite":
		u.openInvite("DemoInviteReunion")
	case "zoombubble":
		u.zoom.changed = time.Now() // cmd/screenshot draws at the real time
		u.zoom.bubble.snap(true)
	case "zoommenu":
		u.ShowPage("general")
		u.openZoomMenu()
	case "newchat", "newnumber", "newphone", "newcommunity", "newcommform":
		u.openNewChat()
		nc := &u.newChat
		switch name {
		case "newnumber":
			nc.search.SetText("+62 812 5550 0199")
		case "newphone":
			nc.step = ncPhone
		case "newcommunity":
			nc.step = ncCommIntro
		case "newcommform":
			nc.step = ncCommForm
			nc.commDesc.SetText(communityAbout)
		}
		nc.snap()
	case "newmembers", "newgroup", "newgroupperms":
		var members []model.Contact
		if info := u.backend.Info(u.selected.ID); info != nil {
			for _, m := range info.Members {
				if !m.Me {
					members = append(members, model.Contact{ID: m.ID, Name: m.Name})
				}
			}
		}
		u.openNewGroup(members)
		if name == "newgroupperms" {
			u.newChat.step = ncGroupPerms
		}
		if name == "newgroup" {
			u.newChat.step = ncGroup
			u.newChat.name.SetText("Product Team offsite")
			u.newChat.disappearing = 7 * 86400
		}
		u.newChat.snap()
	case "draft":
		// Drafts left in two chats: the open one's text, and a photo
		// waiting in Budi's send view.
		u.conv.composer.SetText("I'll bring the snacks, see you at 7")
		u.SelectID("budi")
		u.addFiles("budi", []*attachFile{{Attachment: model.Attachment{Path: "beach.jpg", Media: model.MediaImage}}})
		u.SelectID("dewi")
	case "tray", "quality", "sendedit", "senddoc", "sendcrop", "sendfilter", "sendtext", "sendslash":
		// $WAZZAP_DEMO_PHOTO is a real photo to show.
		photo := os.Getenv("WAZZAP_DEMO_PHOTO")
		if photo == "" {
			photo = "beach.jpg"
		}
		u.addFiles(u.selected.ID, []*attachFile{
			{Attachment: model.Attachment{Path: photo, Media: model.MediaImage}},
			{Attachment: model.Attachment{Path: "Quarterly report.pdf", Media: model.MediaDocument}}})
		u.attach.anim.snap(true)
		u.conv.composer.SetText("From last weekend")
		switch name {
		case "senddoc":
			u.showFile(1)
		case "sendedit", "sendcrop", "sendfilter", "sendtext":
			// The edit waits for the photo to decode (see demoEdit).
			u.attach.demoEdit = strings.TrimPrefix(name, "send")
		}
		if name == "quality" {
			u.openQualityMenu()
		}
		if name == "sendslash" {
			// The command picker over the caption.
			u.slash.on = true
			ed := &u.conv.composer
			ed.SetText("/")
			ed.SetCaret(ed.Len(), ed.Len())
			u.requestFocus(ed)
		}
	case "groupstatus", "groupstatustext", "groupstatusviewer":
		if u.selected == nil || !u.selected.IsGroup {
			return
		}
		id, title := u.selected.ID, u.selected.Name
		u.openGroupStatus(id)
		t := &model.StatusThread{ID: id, Name: title, Group: true, Updates: []*model.StatusUpdate{
			{ID: "group-story-preview", Sender: "Rina", SenderID: "rina", Text: "See you all this weekend!", Background: 0xff6e257e, Time: u.now()},
			{ID: "group-story-mine", Sender: "You", SenderID: "me", FromMe: true, Text: "A little update for the group", Background: 0xff1f6f54, Time: u.now()},
		}}
		u.statuses = []*model.StatusThread{t}
		if name == "groupstatustext" {
			u.openStatusText()
			u.status.text.ed.SetText("A little update for the group")
			u.status.text.anim.snap(true)
		}
		if name == "groupstatusviewer" {
			u.status.viewer.showAt(t, len(t.Updates)-1) // your own, with its Delete button
			u.status.viewer.anim.snap(true)
		}
	case "statusadd", "statusmenu", "statusprivacy", "statustext", "statussend",
		"statushidden", "statusrowmenu", "statuspeople", "statusname", "statusnew", "statusaudience", "statusviews", "statusshared", "statussharedphoto":
		// Posting a status, from the Status page; the Hidden section open,
		// a contact's menu (Hide), an update shared with close friends;
		// Status privacy, an audience's people, its name and emoji, and a
		// new audience's.
		u.setPage(pageStatus)
		switch name {
		case "statusadd":
			u.openStatusAdd()
		case "statusmenu":
			u.ctx = ctxMenu{kind: ctxStatusMenu, at: u.mouse}
		case "statushidden":
			u.status.showHidden = true
		case "statusrowmenu":
			u.ctx = ctxMenu{kind: ctxStatusRow, chatID: "budi", at: u.mouse}
		case "statusshared", "statussharedphoto":
			// Tech Daily's latest text post shared to your status, or
			// the latest photo post of a channel.
			var post *model.Message
			for _, ch := range u.channels {
				msgs := u.backend.Messages(ch.ID, 50)
				for i := len(msgs) - 1; i >= 0 && post == nil; i-- {
					m := msgs[i]
					if statusShareable(msgs[i:i+1]) && (name == "statusshared" && m.Media == model.MediaNone && ch.ID == "techdaily@newsletter" ||
						name == "statussharedphoto" && m.Media == model.MediaImage) {
						post = m
					}
				}
			}
			if post != nil {
				u.shareToStatus(post, model.QualityHD)
			}
			u.applyEvents()
			for _, t := range u.statuses {
				if t.Mine {
					u.status.viewer.show(t)
					u.status.viewer.index = len(t.Updates) - 1
					u.status.viewer.paused = true
					u.status.viewer.anim.snap(true)
				}
			}
		case "statusviews":
			for _, t := range u.statuses {
				if t.Mine {
					u.status.viewer.show(t)
					u.status.viewer.paused = true
					u.status.viewer.anim.snap(true)
					u.status.viewer.views.open = true
					u.status.viewer.views.anim.snap(true)
				}
			}
		case "statusaudience":
			for _, t := range u.statuses {
				if t.ID == "rina" && len(t.Updates) > 1 {
					u.status.viewer.show(t)
					u.status.viewer.index = 1
					u.status.viewer.paused = true
					u.status.viewer.anim.snap(true)
				}
			}
		case "statusprivacy", "statuspeople", "statusname", "statusnew":
			u.openStatusPrivacy()
			switch name {
			case "statuspeople":
				u.openAudiencePeople(model.AudienceList, 0, false)
			case "statusname":
				u.openAudiencePeople(model.AudienceList, 0, false)
				u.openAudienceName(0)
			case "statusnew":
				u.openAudienceName(-1)
				u.status.privacy.name.SetText("Weekend crew")
			}
			u.status.privacy.snap()
		case "statustext":
			u.openStatusText()
			u.status.text.ed.SetText("Off to the beach this weekend 🌊")
			u.status.text.anim.snap(true)
		case "statussend":
			photo := os.Getenv("WAZZAP_DEMO_PHOTO")
			if photo == "" {
				photo = "beach.jpg"
			}
			u.addFiles(statusChatID, []*attachFile{{Attachment: model.Attachment{Path: photo, Media: model.MediaImage}}})
			u.attach.anim.snap(true)
			u.conv.composer.SetText("Sunday at the beach")
		}
	case "slash", "slashkick", "slashcalc", "slashrun", "scheduled", "schedpanel", "ghost":
		// Slash commands (open a group with -ochat): the picker of
		// commands, /kick's options, /calc's answer, the notes of commands
		// run, a scheduled message and the AFK bar, or ghost mode turned on
		// with /ghost.
		u.slash.on = true // an extra feature, off by default
		ed := &u.conv.composer
		set := func(s string) {
			ed.SetText(s)
			ed.SetCaret(ed.Len(), ed.Len())
		}
		u.requestFocus(ed)
		switch name {
		case "slash":
			set("/")
		case "slashkick":
			set("/kick ")
		case "slashcalc":
			// Replying to a bill: its amounts are chips.
			if c := u.selected; c != nil {
				u.conv.reply = &model.Message{ID: "bill", ChatID: c.ID, Sender: c.Name, SenderID: c.ID,
					Text: "Fried rice 25,000, iced tea 8K, parking 5,000", Time: u.now()}
			}
			u.slash.calcMore = true
			set("/calc ceil((25000 + 8000 + 5000) ÷ 3)")
		case "slashrun":
			set("/kick ")
			if sp := u.slashQuery(); sp != nil {
				u.pickSlash(sp, 0)
			}
			u.sendComposer()
			for _, s := range []string{"/link ", "/add +62 812 5550 0199", "/lockdown on", "/afk lunch, back at 2"} {
				u.applyEvents()
				set(s)
				u.sendComposer()
			}
			u.applyEvents()
		case "scheduled", "schedpanel":
			// Scheduled messages: their notes in the chat, and (schedpanel)
			// the panel View opens.
			if c := u.selected; c != nil {
				at := u.now().Truncate(time.Minute).Add(2 * time.Hour)
				_ = u.backend.Schedule(c.ID, model.Draft{Text: "Don't forget the demo"}, "", at)
				_ = u.backend.Schedule(c.ID, model.Draft{Text: "Demo in 10 minutes!", ViewOnce: true}, "", at.Add(22*time.Hour))
				if name == "schedpanel" {
					u.openScheduledPanel(c.ID)
					u.msgInfo.anim.snap(true)
				}
			}
			set("/afk lunch, back at 2")
			u.sendComposer()
			u.applyEvents()
			// The AFK bar says what its note would.
			delete(u.slash.notes, u.selected.ID)
			u.msgsVer++
		case "ghost":
			u.grayCmds["ghost"] = true // a gray command, off by default
			set("/ghost ")
			u.sendComposer()
		}
	case "mention", "mentioned", "privatemention":
		// The mention picker (privatemention: with -ochat a private chat, and
		// its extra feature on), or a draft with picked mentions.
		u.extendedMentions = u.extendedMentions || name == "privatemention"
		ed := &u.conv.composer
		ed.SetText("Hi @")
		ed.SetCaret(4, 4)
		u.requestFocus(ed)
		if name == "mentioned" {
			u.pickMention(0)
			ed.Insert("and ")
			ed.SetText(ed.Text() + "@")
			ed.SetCaret(ed.Len(), ed.Len())
			if ms := u.mentionQuery(); ms != nil {
				u.pickMention(len(ms.members) - 1)
			}
			ed.Insert("see you soon")
		}
	case "formatting":
		// The composer drawing WhatsApp's formatting as it's typed.
		ed := &u.conv.composer
		ed.SetText("~test~ *bold* _italic_ `code`\n> test\n- test\n- test\n1. test\n2. ~_test_~")
		ed.SetCaret(ed.Len(), ed.Len())
		u.requestFocus(ed)
	case "shortcode":
		// The emoji shortcode picker (shortcode.go).
		ed := &u.conv.composer
		ed.SetText("Look :mo")
		ed.SetCaret(ed.Len(), ed.Len())
		u.requestFocus(ed)
	case "listwide", "listnarrow", "listhidden":
		// The list column dragged wide or narrow, or hidden.
		switch name {
		case "listwide":
			u.split.w = 800
		case "listnarrow":
			u.split.w = listMinW
		default:
			u.split.hidden = true
			u.split.anim.snap(false)
		}
	case "gallery", "gallerydocs", "gallerylinks", "galleryselect", "gallerysort":
		// The Media panel: every chat's media, docs or links, and its sort
		// menu.
		u.openGallery("", "")
		if name == "gallerysort" {
			u.ctx = ctxMenu{kind: ctxGallerySort, at: u.mouse}
		}
		switch name {
		case "gallerydocs":
			u.gallery.tab = model.GalleryDocs
			u.loadGallery()
		case "gallerylinks":
			u.gallery.tab = model.GalleryLinks
			u.loadGallery()
		}
		u.applyEvents()
		if name == "galleryselect" {
			u.gallery.selecting = true
			u.gallery.picked = u.gallery.list.msgs[:min(2, len(u.gallery.list.msgs))]
		}
		u.gallery.anim.snap(true)
	case "starredall":
		// The ⋮ menu's Starred messages, from every chat; the demo stars
		// none, so star the last messages in and out first.
		for _, m := range []*model.Message{lastIn, lastOut, img} {
			if m != nil {
				u.backend.Star(m, true)
			}
		}
		u.openStarred()
		u.applyEvents()
		u.newChat.snap()
	case "autoalbum":
		// Five photos in a row from one sender: WhatsApp Web's grid.
		if img != nil {
			for i := range 5 {
				m := *img
				m.ID, m.Text, m.Album, m.Quote, m.Reactions = "auto"+itoa(i), "", "", nil, nil
				m.Time = u.now().Add(time.Duration(i) * time.Second)
				u.msgs = append(u.msgs, &m)
			}
			u.msgsVer++
		}
	case "composelink":
		// Formatting and a link typed in the composer.
		u.conv.composer.SetText("Pesan uji: *tebal* _miring_ ~coret~ `kode` https://github.com")
		u.conv.sendAnim.snap(true)
		// A fetched preview, with a picture drawn here.
		pic := image.NewRGBA(image.Rect(0, 0, 300, 200))
		for y := range 200 {
			for x := range 300 {
				pic.Set(x, y, color.NRGBA{R: uint8(40 + x/3), G: uint8(120 + y/3), B: 200, A: 255})
			}
		}
		var jb bytes.Buffer
		_ = jpeg.Encode(&jb, pic, nil)
		l := &u.conv.link
		l.url, l.since = "https://github.com", u.now()
		l.got = &linkResult{url: l.url, prev: &linkpreview.Preview{Title: "GitHub · Change is constant. GitHub keeps you ahead. · GitHub",
			Description: "Join the world's most widely adopted, AI-powered developer platform where millions of developers, businesses, and the largest open source community build software that advances humanity.",
			Image:       jb.Bytes()}}
		l.anim.snap(true)
	case "starredempty":
		u.openStarred()
		u.applyEvents()
		u.newChat.starred = galleryList{} // as if nothing were starred
		u.newChat.snap()
	case "convmenu":
		u.openConvMenu() // the open chat's ⋮ menu
	case "left":
		// A group you're no longer a member of, with its ⋮ menu.
		u.backend.LeaveGroup(u.selected.ID)
		u.applyEvents()
		u.openConvMenu()
	case "accent":
		u.setAccent("Red") // the App theme color Red
	case "palette":
		// The App theme page with the Catppuccin palette.
		u.setScheme("catppuccin")
		u.ShowPage("apptheme")
	case "theme", "themebubble", "themewall", "themecolor", "themeall":
		// The Chat theme panel's pages, the chat in Pearl Indigo.
		u.openChatTheme(u.selected)
		u.setChatTheme(u.selected.ID, schemeIndex("Pearl-Indigo"))
		u.themeUI.page = map[string]string{"themebubble": "bubble", "themewall": "wall", "themecolor": "color", "themeall": "all"}[name]
	case "encryption":
		u.openEncryption(u.selected, u.selected.Name)
		u.applyEvents()
	case "addmember":
		u.openAddMembers(u.selected)
	case "invitelink":
		u.openInviteLink(u.selected.ID)
		u.applyEvents()
	case "descmore", "statusmore", "statuscaption", "statuswhole":
		// Long texts cut with "Read more": a group's description, a text
		// status, a caption, and the caption shown whole.
		long := "A place for anime fans to meet.\nDiscuss shows, favorite characters and recommendations." +
			strings.Repeat("\n\nBe kind, mark your spoilers and keep the stickers to a minimum while an episode is airing.", 9)
		if name == "descmore" {
			u.openInfo(u.selected.ID)
			u.info.data.About = long
			u.info.anim.snap(true)
			break
		}
		for _, t := range u.statuses {
			if t.ID == "rina" && len(t.Updates) > 0 {
				up := *t.Updates[0]
				up.Text = long
				if name == "statusmore" {
					up.Media, up.Thumb, up.Background = model.MediaNone, nil, 0xff6e257e
				}
				v := &u.status.viewer
				v.show(&model.StatusThread{ID: t.ID, Name: t.Name, Updates: []*model.StatusUpdate{&up}})
				v.paused = true
				v.anim.snap(true)
				if name == "statuswhole" {
					v.wholeText(&up)
					v.moreAnim.snap(true)
				}
			}
		}
	case "groupname", "groupdesc", "groupphoto":
		// A group's info being edited (groupedit.go).
		u.openInfo(u.selected.ID)
		u.info.anim.snap(true)
		info := u.backend.Info(u.selected.ID)
		switch name {
		case "groupname":
			u.startGroupEdit(u.selected, info, editGroupName)
		case "groupdesc":
			u.startGroupEdit(u.selected, info, editGroupDesc)
		default:
			u.ctx = ctxMenu{kind: ctxInfoPhoto, chatID: u.selected.ID, at: u.mouse}
		}
	case "call", "callvideo", "callring", "callgroup", "callmenu", "callcams":
		// Calls (call.go): a voice call you're in, a video call ringing, a
		// group call (open a group), and the header's call card.
		switch name {
		case "callmenu":
			u.openCallPicker()
			u.callPicker.anim.snap(true)
		case "callring":
			u.callEvent(model.LiveCall{ID: "demo", ChatID: u.selected.ID, People: []model.CallPerson{{ID: u.selected.ID}},
				Incoming: true, Video: true, State: model.CallRinging})
		default:
			// The demo's AnswerCall answers the call for the other side.
			u.backend.StartCall(u.selected.ID, name != "call")
			u.backend.AnswerCall()
			u.applyEvents()
			u.call.c.Since = u.now().Add(-83 * time.Second)
			if name == "callcams" {
				// The camera button's menu, with made-up cameras.
				u.call.cams = []string{"Integrated Camera", "OBS Virtual Camera"}
				u.ctx = ctxMenu{kind: ctxCallCamera, at: u.mouse}
			}
		}
		u.applyEvents()
		u.call.anim.snap(u.call.on)
	case "picview":
		// The open chat's picture, shown big.
		kind := avatarPerson
		if u.selected.IsGroup {
			kind = avatarGroup
		}
		u.openPicView(u.selected.ID, u.selected.Name, kind, image.Rectangle{})
		u.picView.anim.snap(true)
	case "channelinfo":
		// A channel's info panel (-ochat techdaily@newsletter).
		u.openInfo(u.selected.ID)
		u.info.anim.snap(true)
		u.applyEvents()
	case "communitylist", "communitynew", "communityhome":
		// The Communities page, New community over it, and a community's
		// home.
		u.setPage(pageCommunities)
		if name == "communityhome" && len(u.communities) > 0 {
			u.openCommunityHome(u.communities[0].ID)
		}
		if name == "communitynew" {
			u.openNewCommunity()
			u.newChat.snap()
		}
	case "channelnew", "channeladd":
		// Create channel, and the Channels page's ⊕ menu.
		u.setPage(pageChannels)
		if name == "channelnew" {
			u.openChannelForm()
			u.newChat.chanName.SetText("Morning notes")
			u.newChat.snap()
		} else {
			u.ctx = ctxMenu{kind: ctxChannelAdd, at: u.mouse}
		}
	case "groupreactions":
		// Group reactions, of a group with its own (-ochat work).
		if c := u.chatByID(u.selected.ID); c != nil {
			c.Reactions = []string{"🇮🇱", "😡", "🥹", "😭", "⁉️", "🥺"}
		}
		u.openInfo(u.selected.ID)
		u.info.anim.snap(true)
		u.openInfoSub(infoReactions)
		u.applyEvents()
	case "groupreactionpick":
		// Group reactions with its second being picked again (-ochat work).
		u.openInfo(u.selected.ID)
		u.info.anim.snap(true)
		u.openInfoSub(infoReactions)
		u.info.reactions = reactionEdit{draft: []string{"🔥", "❤️", "😂", "😮", "😢", "🙏"}, slot: 1}
		u.openPicker(pickGroupReaction, nil)
		u.picker.anim.snap(true)
		u.applyEvents()
	case "perms", "starred", "changes", "chatgallery", "timer", "restricted", "admins", "members", "chatdocs", "chatlinks":
		// The info panel's pages; chatdocs and chatlinks open the media
		// page on its Docs or Links tab.
		u.openInfo(u.selected.ID)
		u.info.anim.snap(true)
		switch name {
		case "chatdocs", "chatlinks":
			u.openInfoSub("chatgallery")
			u.applyEvents()
			u.info.gallery.tab = model.GalleryDocs
			if name == "chatlinks" {
				u.info.gallery.tab = model.GalleryLinks
			}
			u.loadInfoGallery()
		default:
			u.openInfoSub(name)
		}
		u.applyEvents()
	case "transcripts", "transcriptwhy", "transcriptlang", "transcriptinfo", "transcriptsettings":
		// A voice message's transcript in each of its states (-ochat work),
		// why there may be none, a chat's language and the settings.
		u.demoTranscripts()
		switch name {
		case "transcriptwhy":
			u.openTranscriptWhy(u.selected.ID)
			u.dialog.anim.snap(true)
		case "transcriptlang":
			u.openInfo(u.selected.ID)
			u.info.anim.snap(true)
			u.openInfoSub(infoTranscripts)
			u.applyEvents()
		case "transcriptinfo":
			u.openInfo(u.selected.ID)
			u.info.anim.snap(true)
			u.applyEvents()
		case "transcriptsettings":
			u.ShowPage("transcripts")
		}
	case "statusreshare":
		// The Reshare button, on an update whose poster allows it. Opened
		// after the page is chosen: setPage closes the viewer.
		u.setPage(pageStatus)
		for _, t := range u.statuses {
			if t.ID == "rina" {
				u.status.viewer.show(t)
				u.status.viewer.paused = true
				u.status.viewer.anim.snap(true)
			}
		}
	case "membertag", "membertagtyped", "membertaginfo":
		// Your member tag in a group (-ochat work): its dialog, empty or with
		// a tag typed, and the member list with the tags.
		switch name {
		case "membertaginfo":
			u.openInfo(u.selected.ID)
			u.info.anim.snap(true)
			u.info.list.Position = layout.Position{First: 5} // the members
			u.applyEvents()
		default:
			u.openMemberTag(u.selected.ID, "")
			if name == "membertagtyped" {
				u.memberTag.ed.SetText("test")
			}
			u.dialog.anim.snap(true)
		}
	case "translated", "translate", "translatepick", "translateinfo", "translatesettings":
		u.demoTranslations()
		switch name {
		case "translate", "translatepick":
			u.openTranslateDialog(u.selected.ID, nil)
			if name == "translatepick" {
				u.dialog.translate.picking = "from"
			}
			u.dialog.anim.snap(true)
		case "translateinfo":
			u.openInfo(u.selected.ID)
			u.info.anim.snap(true)
			u.applyEvents()
		case "translatesettings":
			u.ShowPage("translations")
		}
	case "mentions", "custommention", "newmention", "custompick", "mentionpeople":
		// Custom mentions: a group's page, one being edited, a new one, the
		// mention picker offering them, and a message's mention clicked.
		u.demoCustomMentions()
		switch name {
		case "mentions":
			u.openInfo(u.selected.ID)
			u.info.anim.snap(true)
			u.openInfoSub(infoMentions)
		case "custommention":
			u.openCustomMention(u.selected.ID, &u.customMentionsOf(u.selected.ID)[0])
			u.dialog.anim.snap(true)
			u.dialog.bar.snap(true)
		case "newmention":
			u.openCustomMention(u.selected.ID, nil)
			u.dialog.listName.SetText("admin")
			u.dialog.anim.snap(true)
		case "mentionpeople":
			chat := u.selected.ID
			var refs []mentionRef
			for _, cm := range u.customMentionsOf(chat) {
				refs = append(refs, mentionRef{name: cm.Name, jid: mentionCustomID, people: cm.Members})
			}
			m := u.backend.Send(chat, u.draftWith("@Tim frontend and @Tim backend, standup in 5", refs, chat))
			u.applyEvents()
			u.openMention(m, "@Tim frontend")
			u.info.anim.snap(true)
		case "custompick":
			ed := &u.conv.composer
			ed.SetText("Hi @t")
			ed.SetCaret(ed.Len(), ed.Len())
			u.requestFocus(ed)
		}
	}
}
