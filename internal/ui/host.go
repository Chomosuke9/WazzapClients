package ui

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	"image/png"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/desktop"
	"github.com/chomosuke9/wazzapclients/internal/emojiset"
	"github.com/chomosuke9/wazzapclients/internal/memtrim"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/notify"
	"github.com/chomosuke9/wazzapclients/internal/remote"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
	"github.com/chomosuke9/wazzapclients/internal/transcribe"
	"github.com/chomosuke9/wazzapclients/internal/translate"
	"github.com/chomosuke9/wazzapclients/internal/ui/icon"
	"github.com/chomosuke9/wazzapclients/internal/update"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

const (
	appName = "WazzapClients"
	// appID identifies the app to Windows' notification center.
	appID = "WazzapClients.Desktop"
)

// Options configure Run.
type Options struct {
	// Window holds the options of every window Run opens.
	Window []app.Option
	// Hidden starts the app in the background, without a window, as when
	// it starts at login. It's ignored where the app can't run in the
	// background (no tray icon).
	Hidden bool
	// Relaunch are the arguments that start this instance again with the
	// same data, for starting at login and for notification clicks while
	// the app isn't running. nil means it can't be started again (demo
	// data).
	Relaunch []string
	// Link is a WhatsApp link (whatsapp://…) to open once the account is
	// online: Windows started the app to open it (applink.go).
	Link string
	// NotifyDir keeps the pictures notifications show.
	NotifyDir string
	// EmojiDir keeps the emoji pictures that download (the animated and
	// 3D emoji styles). "" doesn't download any: every style draws 2D.
	EmojiDir string
	// TranscriptDir keeps what transcribes voice messages, once it
	// downloads (transcripts.go). "" transcribes none.
	TranscriptDir string
	// TranslateDir keeps what translates messages, once it downloads
	// (translations.go). "" translates none.
	TranslateDir string
	// WallpaperDir keeps the photos chosen as chat wallpapers.
	WallpaperDir string
	// BotDir keeps the files of the user's bots, a folder each.
	BotDir string
	// RemoteDir keeps the files other computers send with this one's
	// accounts, until they're sent (control.go).
	RemoteDir string
	// Accounts lists the accounts linked on this computer, and Open opens
	// the backend of one's data directory; the backend given to Run is
	// the open one's. With nil Accounts there is only that backend.
	Accounts *accounts.List
	Open     func(dir string) (model.Backend, error)
	// Version is the release this build is ("v1.2.3"), or "" for a
	// development build, which doesn't update itself.
	Version string
	// KlipyKey is the build's KLIPY app key for GIF search (gifs.go), or
	// "" when users must enter their own.
	KlipyKey string
	// StallLog is the file that gets what held the UI goroutine whenever
	// something does for seconds (stall.go), or "" for none.
	StallLog string
	// Headless, when set, runs the app without a window, tray icon or
	// notifications, as a server for the watch app (headless.go).
	Headless *Headless
}

// Run runs the app until it quits. It opens a window and, while a tray
// icon is up, closing the window doesn't quit: the window is destroyed,
// which frees everything it drew with, and the connection and
// notifications go on in the background until the tray icon, a
// notification or a second launch opens a new window.
//
// The goroutine calling Run is the UI goroutine for good: it handles the
// window's events, the backends' and the requests from the tray and from
// notifications. A helper goroutine waits for each window event and hands
// it over (see openWindow), so requests are served even while a window is
// open but minimized, when Gio draws no frames.
//
// The accounts that aren't open run in the background as their modes say
// (background.go), whether a window is open or not.
func Run(b model.Backend, o Options) (err error) {
	if o.EmojiDir != "" {
		emojiStore = emojiset.New(o.EmojiDir)
		// The 2D font, or its download; windows load it when it arrives
		// (refreshEmoji).
		if p := emojiStore.FontPath(); p != "" && LoadEmojiFont(p) != nil {
			os.Remove(p) // broken: downloaded again next time
		}
	}
	if o.TranscriptDir != "" && transcribe.Supported() {
		speech = transcribe.New(o.TranscriptDir)
	}
	if o.TranslateDir != "" && translate.Supported() {
		translator = translate.New(o.TranslateDir)
	}
	wallpaperDir, botDir = o.WallpaperDir, o.BotDir
	klipyAppKey, klipyAgent = o.KlipyKey, "WazzapClients/"+cmp.Or(o.Version, "dev")
	h := newHost(b, o)
	h.upd.h = h
	if exe, err := os.Executable(); err == nil {
		h.upd.exe = exe
	}
	defer func() { // the last one: everything is closed by then
		if h.again && err == nil {
			err = update.Restart(h.upd.exe, o.Relaunch)
		}
	}()
	var quit <-chan os.Signal // the headless mode's Ctrl+C
	if o.Headless != nil {
		// No window, tray icon or notifications: the watch's server.
		quit = h.startHeadless()
	} else {
		defer h.startDesktop()()
	}
	defer h.closeAll()
	h.notes.setChats(h.b.Chats())
	if (!o.Hidden || !h.tray) && o.Headless == nil {
		h.openWindow()
	}
	h.b.Start(h.poke)
	h.startBackground()
	h.startAuto()
	h.applyRemote()
	defer h.stopRemote()
	if h.headless != nil {
		h.headless.started()
	}
	stall := newStallWatch(o.StallLog)
	for {
		select {
		case <-quit:
			h.headless.say("Quitting.")
			return nil
		case e := <-h.events:
			stall.begin(fmt.Sprintf("window event %T", e))
			closed, err := h.windowEvent(e)
			stall.end()
			h.ack <- struct{}{}
			if closed {
				h.closeWindow()
				if err != nil {
					return err
				}
				if h.quitting || !h.background() || h.updateReady() {
					return nil
				}
			}
		case <-h.wake:
			stall.begin("backend events")
			h.poll(true)
			h.pollBackground()
			stall.end()
		case r := <-h.reqs:
			stall.begin(fmt.Sprintf("request %d", r.kind))
			quit := h.handle(r)
			stall.end()
			if quit {
				return nil
			}
		case f := <-h.remoteCalls:
			stall.begin("smartwatch request")
			f()
			stall.end()
		case <-h.notesDue:
			stall.begin("notifications")
			h.flushNotes()
			stall.end()
		case opened := <-h.bgOpen:
			stall.begin("background account opened")
			h.bgOpened(opened)
			stall.end()
		case opened := <-h.switched:
			stall.begin("account switched to opened")
			h.switchOpened(opened)
			stall.end()
		case <-h.bgDue:
			stall.begin("background accounts' tick")
			h.bgTick()
			stall.end()
		}
	}
}

// startDesktop starts notifications and the tray icon, and returns what
// stops them.
func (h *host) startDesktop() (stop func()) {
	o := h.o
	var stops []func()
	var cmd []string
	if exe, err := os.Executable(); err == nil && o.Relaunch != nil {
		cmd = append([]string{exe}, o.Relaunch...)
	}
	if err := notify.Init(notify.Options{
		AppID:   appID,
		Name:    appName,
		Icon:    encodePNG(appIcon(256)),
		Dir:     o.NotifyDir,
		Command: cmd,
		Activate: func(a notify.Activation) {
			if a.Token != "" {
				app.SetActivationToken(a.Token)
			}
			h.request(request{kind: reqActivate, act: a})
		},
	}); err == nil {
		h.notifyOK = true
		h.notes.enabled = true
		stops = append(stops, notify.Close)
	}
	setTooltip = desktop.SetTooltip
	tray := desktop.Tray{
		Name: appName,
		Icon: icon.Tray,
		Open: func() { h.request(request{kind: reqShow}) },
		Quit: func() { h.request(request{kind: reqQuit}) },
		Link: func(link string) { h.request(request{kind: reqLink, link: link}) },
		// For the window's next raise (show), which the request after it asks for.
		Activation: app.SetActivationToken,
	}
	if o.Hidden {
		// Started at login, perhaps before the panel that shows the icon.
		tray.Wait = 5 * time.Second
	}
	if err := desktop.TrayStart(tray); err == nil {
		h.tray = true
		stops = append(stops, desktop.TrayStop)
	}
	return func() {
		for i := len(stops) - 1; i >= 0; i-- {
			stops[i]()
		}
	}
}

// newHost makes the host of b, the open account's backend.
func newHost(b model.Backend, o Options) *host {
	b, _ = withAuto(b)
	loadPerf(b)
	h := &host{
		b:        b,
		o:        o,
		link:     o.Link,
		wake:     make(chan struct{}, 1),
		reqs:     make(chan request, 16),
		drafts:   make(map[string]*chatDraft),
		bg:       make(map[string]*bgAccount),
		sending:  make(map[string]bool),
		bgOpen:   make(chan bgOpened, 8),
		switched: make(chan switchOpened, 1),
		bgDue:    make(chan struct{}, 1),
		closing:  make(map[string]chan struct{}),
		notesDue: make(chan struct{}, 1),
	}
	h.remoteCalls = make(chan func(), 8)
	dir := ""
	if o.Accounts != nil {
		dir = o.Accounts.Active
	}
	h.notes = h.newNotifier(b, dir)
	h.openNotes(h.notes)
	h.linkedConn()
	h.loadWindow()
	h.run = strconv.FormatInt(time.Now().UnixNano(), 36)
	return h
}

// linkedConn is the open account's state until its backend tells it: its
// chats show right away, not the login screen, which would stay for one of
// another computer that is off.
func (h *host) linkedConn() {
	if h.o.Accounts == nil {
		return
	}
	if cur := h.o.Accounts.Current(); cur != nil && cur.Linked() {
		h.conn = model.ConnEvent{State: model.StateConnecting, Me: cur.Name, MeID: cur.ID}
	}
}

// closeAll closes every account's backend as the app quits, together.
func (h *host) closeAll() {
	h.saveWindow()
	var wg sync.WaitGroup
	stop := func(b model.Backend) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Close()
		}()
	}
	stop(h.b)
	if s := h.switching; s != nil && !s.waitBg {
		// The account being switched to: its backend, once open, or the
		// one taken from the background.
		if o := <-h.switched; o.b != nil {
			stop(o.b)
		}
		h.switching = nil
	}
	for _, bg := range h.bg {
		if bg.b != nil {
			stop(bg.b)
		}
	}
	for _, c := range h.closing {
		<-c
	}
	wg.Wait()
}

// setTooltip sets the tray icon's tooltip, once there is one (Run).
var setTooltip = func(string) {}

// host is the app outside its window: the backend, the notifier, the tray
// icon, and the window while one is open.
type host struct {
	b     model.Backend
	o     Options
	notes *notifier
	// notifyOK is set once notifications work (notify.Init).
	notifyOK bool
	tray     bool          // a tray icon is up: the app can run without a window
	wake     chan struct{} // the backend queued events
	reqs     chan request

	// The open window, or nil.
	win     *app.Window
	u       *UI
	events  chan event.Event // the window's events, see openWindow
	ack     chan struct{}    // an event was handled
	ops     op.Ops
	clock   frameClock
	focused bool
	hwnd    uintptr // the window's handle on Windows, once known
	unread  int     // every account's unread chats, on the taskbar button (showBadge)
	// Files dragged over the window (see desktop.EnableDrop): dragging is
	// set while a drag with files is over it, and drops gets the paths.
	dragging atomic.Bool
	drops    chan []string
	idle     *time.Timer // memory trims, see idleTrim
	away     *time.Timer
	bgTrim   *time.Timer // the trim while there is no window

	run   string // this run of the app, for other computers (wire.Update)
	again bool   // Run starts the app again once it ended: an update

	// The size the next window opens at.
	size      image.Point // in dp; zero for the default
	maximized bool
	windowed  bool // the window is neither maximized nor minimized

	queue    []model.Event         // backend events for u
	conn     model.ConnEvent       // the latest state, for new windows
	sync     model.SyncEvent       // the history sync's progress, while it goes on
	catchUp  model.CatchUpEvent    // the missed messages' progress
	call     model.LiveCall        // the call there is (its chat set), for new windows
	openChat string                // chat to open in the next window
	link     string                // a WhatsApp link to open once online
	drafts   map[string]*chatDraft // the chats' drafts, kept across windows
	quitting bool

	// leaving is set while the open account logs out to switch to
	// another one (see logout): once it's logged out, the app opens
	// leaveTo.
	leaving bool
	leaveTo string
	// notice is shown in the next UI (a toast after switching accounts).
	notice string
	upd    updater
	// later are a background account's notification actions (Reply, Mark
	// as read) that wait for it to come online, once it opened for them.
	later []notify.Activation
	// openWin opens a window for show; nil opens a real one (tests
	// replace it).
	openWin func()

	// switching is the switch to another account under way, whose
	// backend comes through switched (switchAccount).
	switching *acctSwitch
	switched  chan switchOpened
	seed      *uiSeed // what the next newUI's UI shows first, read already

	// The accounts that run in the background (background.go), by Dir.
	bg       map[string]*bgAccount
	bgOpen   chan bgOpened // their backends, opened on goroutines
	bgDue    chan struct{} // bgTimer fired
	bgTimer  *time.Timer
	closing  map[string]chan struct{} // backends closing, by account Dir
	notesDue chan struct{}            // notesTimer fired: notifications are due
	// notesTimer fires when the notifiers' pending messages are due.
	notesTimer *time.Timer
	lock       *appLock  // App lock, for every window's UI
	flows      *flowKept // the flow being made, for every window's UI

	// remote serves the watch app while Smartwatch access is on (remote.go),
	// started with remoteCfg; its requests run here, from remoteCalls.
	remote      *remote.Server
	remoteCfg   remoteConfig
	remoteCalls chan func()
	// inUse are the accounts, by Dir, that other computers use, and
	// inFront those one of them has in its window (control.go).
	inUse, inFront map[string]bool
	// usedUp are those in use only until what they send went.
	usedUp map[string]bool
	// sending are the open account's messages that are on their way: the
	// account isn't closed before they went if another computer sent them
	// and it goes to the background.
	sending map[string]bool
	// forget are the accounts of other computers, by Dir, that leave the
	// list once their backends have opened (forgetElsewhere).
	forget map[string]bool
	// headless is set in the headless mode (headless.go).
	headless *headlessHost
}

type request struct {
	kind reqKind
	act  notify.Activation
	dir  string // the account of reqSwitch
	link string // reqLink's, or "" for the one waiting in host.link
}

type reqKind int

const (
	reqShow       reqKind = iota // bring the window up (tray icon, second launch)
	reqQuit                      // the tray menu's Quit
	reqActivate                  // a notification or one of its buttons
	reqSwitch                    // open another account
	reqAddAccount                // link a new account
	reqRedraw                    // an update moved on: show it
	reqRestart                   // an update is in place: start it and quit
	reqAutoUpdate                // time for an automatic update check
	reqLink                      // a second launch was to open a WhatsApp link
	reqConsole                   // a line typed in the headless mode's terminal (link)
	reqSwitchNote                // a switch is taking a while: say so
)

// request queues r for the UI goroutine. It's called from other
// goroutines and never blocks: a flood of clicks drops the extra ones.
func (h *host) request(r request) {
	select {
	case h.reqs <- r:
	default:
	}
}

// poke is the backend's notify function.
func (h *host) poke() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// background reports whether closing the window leaves the app running:
// for the open account, if it's logged in, and for the accounts in the
// background.
func (h *host) background() bool {
	return h.tray && (h.conn.State.LoggedIn() || len(h.bg) > 0) && prefOn(h.b, prefBackground)
}

// poll drains the backend's events: the notifier sees them all, and the
// window's UI gets them on its next frame.
func (h *host) poll(invalidate bool) {
	evs := h.b.Poll()
	online := false
	for _, ev := range evs {
		switch e := ev.(type) {
		case model.ConnEvent:
			me, meID := h.conn.Me, h.conn.MeID
			h.conn = e
			if e.Me == "" {
				h.conn.Me = me
			}
			if e.MeID == "" {
				h.conn.MeID = meID
			}
			if h.headless != nil {
				h.headless.conn(e)
			} else if h.win == nil && (e.State == model.StateQR || e.State == model.StateError) {
				// Linking again, or a problem: only the window can show it.
				h.show()
			}
			h.accountState(e)
			online = e.State == model.StateOnline
		case model.AccountEvent:
			h.noteAccount(nil)
		case model.CallEvent:
			h.call = e.Call
			if e.Call.State == model.CallEnded {
				h.call = model.LiveCall{}
			} else if h.win == nil && h.headless == nil && e.Call.State == model.CallRinging {
				h.show() // only the window can answer it
			}
		case model.SyncEvent:
			h.sync = e
			if e.Done {
				h.sync = model.SyncEvent{}
			}
		case model.CatchUpEvent:
			h.catchUp = e
		}
		noteSending(h.sending, ev)
		h.notes.event(ev)
		if h.remote != nil {
			h.remote.Event(ev)
			h.tellRemote(h.openDir(), h.b, ev)
		}
	}
	if online && len(h.later) > 0 {
		h.actLater()
	}
	if online && h.link != "" {
		// Not now: poll may run inside the UI's applyEvents.
		h.request(request{kind: reqLink})
	}
	switch {
	case len(evs) == 0:
	case h.u != nil:
		h.queue = append(h.queue, evs...)
		if invalidate {
			h.win.Invalidate()
		}
	default:
		h.quietTrim()
	}
}

// quietTrim trims memory once the backends have been quiet a while, while
// there is no window to do it (idleTrim).
func (h *host) quietTrim() {
	switch {
	case h.u != nil:
	case perf.trimAfter == 0:
		if h.bgTrim != nil {
			h.bgTrim.Stop()
		}
	case h.bgTrim == nil:
		h.bgTrim = time.AfterFunc(perf.trimAfter, memtrim.Trim)
	default:
		// Without a window, trim once the backend has been quiet a while.
		h.bgTrim.Reset(perf.trimAfter)
	}
}

// uiEvents is Poll for the window's UI.
func (h *host) uiEvents() []model.Event {
	h.poll(false)
	ev := h.queue
	h.queue = nil
	return ev
}

// handle serves a request. It reports whether the app should quit now.
func (h *host) handle(r request) bool {
	switch r.kind {
	case reqShow:
		h.show()
	case reqQuit:
		if h.win == nil {
			return true
		}
		h.quitting = true
		h.win.Perform(system.ActionClose)
	case reqActivate:
		h.route(r.act)
	case reqSwitch:
		h.switchAccount(r.dir)
	case reqAddAccount:
		h.addAccount()
	case reqRedraw:
		if h.u != nil {
			h.u.settings.stale = true
			h.win.Invalidate()
		}
		return h.updateReady()
	case reqAutoUpdate:
		h.autoUpdate()
	case reqLink:
		// Without a link it's poll's: the open account came online.
		if r.link != "" {
			h.link = r.link
		}
		if h.link != "" {
			h.show()
		}
	case reqRestart:
		return h.restart()
	case reqConsole:
		h.headless.line(r.link)
	case reqSwitchNote:
		h.switchNote()
	}
	return false
}

// route takes a notification's activation to its account. A background
// account's (or a closed one's) opens first, and its Reply or Mark as
// read waits until it's online.
func (h *host) route(a notify.Activation) {
	orig := a
	dir, chat, ok := splitNoteID(a.ID)
	a.ID = chat
	if l := h.o.Accounts; ok && l != nil && dir != l.Active {
		if acct := l.Find(dir); acct == nil || !acct.Linked() {
			return // gone since
		}
		// It opens on a goroutine (or fails to): switchedTo acts once
		// it's open.
		h.switchAccount(dir)
		if s := h.switching; s != nil {
			s.acts = append(s.acts, orig)
		}
		return
	}
	h.activate(a)
}

// switchedTo acts on a notification's activation that waited for a switch
// to its account, now open: a Reply or Mark as read waits until it's
// online. One of another account is routed again.
func (h *host) switchedTo(a notify.Activation) {
	dir, chat, ok := splitNoteID(a.ID)
	if l := h.o.Accounts; !ok || l == nil || dir != l.Active {
		h.route(a)
		return
	}
	a.ID = chat
	if a.Action != notify.Open && h.conn.State != model.StateOnline {
		h.later = append(h.later, a)
		return
	}
	h.activate(a)
}

// actLater acts on the notification actions that waited for the open
// account to come online.
func (h *host) actLater() {
	later := h.later
	h.later = nil
	for _, a := range later {
		h.activate(a)
	}
}

// activate acts on a notification of the open account.
func (h *host) activate(a notify.Activation) {
	switch a.Action {
	case notify.Reply:
		if txt := strings.TrimSpace(a.Text); txt != "" {
			if m := h.b.Send(a.ID, model.Draft{Text: txt}); m != nil && h.u != nil {
				h.u.upsertMessage(m)
			}
			h.markRead(a.ID)
			return
		}
		fallthrough // Reply with nothing typed opens the chat
	case notify.Open:
		h.openChat = a.ID
		h.show()
	case notify.MarkRead:
		h.markRead(a.ID)
	}
}

// markRead marks a chat read from a notification.
func (h *host) markRead(id string) {
	h.b.Open(id)
	h.notes.read(id)
	if h.u != nil {
		if c := h.u.chatByID(id); c != nil {
			c.Unread = 0
		}
		h.win.Invalidate()
	}
}

// show brings the window up, opening one if there is none, and opens
// openChat in it.
func (h *host) show() {
	if h.headless != nil {
		h.headless.say("A window was asked for, but this instance runs headless.")
		return
	}
	if h.win == nil {
		if h.openWin != nil {
			h.openWin()
			return
		}
		h.openWindow()
		return
	}
	// Perform waits for the window thread, and raising a window that isn't
	// in front makes that thread deliver focus and size events, which wait
	// for this goroutine: both would hang. Only within a frame (deco's
	// buttons) is it safe to wait, since Gio delivers those events re-entrantly.
	go h.win.Perform(system.ActionRaise)
	if h.openChat != "" {
		h.u.openFromNotification(h.openChat)
		h.openChat = ""
	}
	h.openLink()
	h.win.Invalidate()
}

// openLink opens the WhatsApp link waiting in h.link, once there is a
// window and the open account is online: until then the link's number or
// group can't be looked up.
func (h *host) openLink() {
	if h.link == "" || h.u == nil || h.conn.State != model.StateOnline {
		return
	}
	link := h.link
	h.link = ""
	h.u.openOutsideLink(link)
	h.win.Invalidate()
}

func (h *host) openWindow() {
	w := new(app.Window)
	opts := h.o.Window
	if h.size != (image.Point{}) {
		opts = append(opts[:len(opts):len(opts)], app.Size(unit.Dp(h.size.X), unit.Dp(h.size.Y)))
	}
	if h.maximized {
		opts = append(opts[:len(opts):len(opts)], app.Maximized.Option())
	}
	w.Option(opts...)
	h.win = w
	h.newUI()
	h.focused = true
	events, ack := make(chan event.Event), make(chan struct{})
	h.events, h.ack = events, ack
	go func() {
		for {
			e := w.Event()
			events <- e
			<-ack // Gio wants each event handled before the next
			if _, ok := e.(app.DestroyEvent); ok {
				return
			}
		}
	}()
	// Once nothing has been drawn for a while, give memory back (see
	// memtrim). Every frame pushes the trim back. Leaving the window trims
	// sooner, even while something on screen still animates.
	h.idle = time.AfterFunc(idleTrim, memtrim.Trim)
	resetTimer(h.idle, perf.trimAfter)
	h.away = time.AfterFunc(awayTrim, memtrim.Trim)
	h.away.Stop()
}

// newUI makes the open window's UI, for the open account.
func (h *host) newUI() {
	u := New(hostBackend{Backend: h.b, h: h})
	u.window, u.host = h.win, h
	u.seed, h.seed = h.seed, nil
	// App lock outlives the window and the account (applock.go).
	if h.lock == nil {
		h.lock = u.lock
	}
	u.lock = h.lock
	// So does the flow being made (flowpanel.go).
	if h.flows == nil {
		h.flows = u.flows
	}
	u.flows = h.flows
	u.drafts = h.drafts
	h.u = u
	u.accounts = h.accountRows()
	// The window may be there already (another account opened in it).
	u.deco.Maximized = h.maximized
	u.away = h.win != nil && h.events != nil && !h.focused
	u.idle = desktop.IdleTime
	// A new UI starts from the stored chats and the current state.
	h.queue = append(h.queue[:0], h.conn)
	if h.sync.Stage != model.SyncNone && h.conn.State.LoggedIn() {
		h.queue = append(h.queue, h.sync)
	}
	if h.catchUp.Done < h.catchUp.Total {
		h.queue = append(h.queue, h.catchUp)
	}
	if h.call.ChatID != "" {
		h.queue = append(h.queue, model.CallEvent{Call: h.call})
	}
	if h.notice != "" {
		h.queue = append(h.queue, model.NoticeEvent{Text: h.notice})
		h.notice = ""
	}
	u.Start(h.win.Invalidate)
	if h.openChat != "" {
		u.openFromNotification(h.openChat)
		h.openChat = ""
	}
	h.openLink()
}

// windowEvent handles an event of the open window. It reports whether
// the window is gone.
func (h *host) windowEvent(e event.Event) (closed bool, err error) {
	u := h.u
	switch e := e.(type) {
	case app.DestroyEvent:
		u.stopOutgoingTyping()
		return true, e.Err
	case app.ConfigEvent:
		u.deco.Maximized = e.Config.Mode == app.Maximized
		if f := e.Config.Focused && e.Config.Mode != app.Minimized; f != h.focused {
			h.focused = f
			u.away = !f
			u.fps.pause()
			if f {
				// Back from Windows' settings, maybe: links may open here now.
				u.linkBar.checked = false
			}
			if !f {
				u.stopOutgoingTyping()
			}
			if f {
				u.applyTheme()
				u.readClock()
				h.away.Stop()
			} else {
				resetTimer(h.away, awayAfter())
			}
		}
		switch e.Config.Mode {
		case app.Windowed:
			// On Windows a minimized window says it's this, at the size it
			// had before: it stays what it was.
			if h.windowed = !desktop.Minimized(h.hwnd); h.windowed {
				h.maximized = false
			}
		case app.Maximized:
			h.maximized, h.windowed = true, false
		default:
			h.windowed = false
		}
		if !e.Config.Focused {
			h.saveWindow() // now, as the system may end the app without a word
		}
	case app.FrameEvent:
		if s := e.Metric.PxPerDp; h.windowed && s > 0 {
			// Of the frame, whose size and scale belong together: on another
			// monitor the window has its new size before its new scale.
			h.size = image.Pt(int(float32(e.Size.X)/s+.5), int(float32(e.Size.Y)/s+.5))
		}
		gtx := app.NewContext(&h.ops, e)
		gtx.Now = h.clock.next(gtx.Now)
		u.Layout(gtx)
		e.Frame(gtx.Ops)
		resetTimer(h.idle, perf.trimAfter)
	default:
		if hwnd := windowHandle(e); hwnd != 0 && hwnd != h.hwnd {
			h.hwnd = hwnd
			desktop.SetWindowIcon(hwnd, appIcon)
			h.enableDrop(hwnd)
			h.showBadge() // after enableDrop, which it needs
		}
	}
	return false, nil
}

// enableDrop lets files be dropped on the window. The handler runs on
// the window's thread, so it only queues the files and asks for a frame.
func (h *host) enableDrop(hwnd uintptr) {
	if h.drops == nil {
		h.drops = make(chan []string, 8)
	}
	win, drops := h.win, h.drops
	redraw := func() { go win.Invalidate() }
	desktop.EnableDrop(hwnd, desktop.DropHandler{
		Over: func(on bool) {
			h.dragging.Store(on)
			redraw()
		},
		Drop: func(paths []string) {
			select {
			case drops <- paths:
			default:
			}
			redraw()
		},
	})
}

// closeWindow lets go of a destroyed window and what only it used.
func (h *host) closeWindow() {
	h.idle.Stop()
	h.away.Stop()
	h.saveWindow()
	h.windowed = false
	h.u.stashDraft() // the open chat's composer, for the next window
	h.u.shutdown()
	h.win, h.u, h.events, h.ack, h.queue = nil, nil, nil, nil, nil
	h.hwnd = 0
	h.dragging.Store(false)
	h.ops = op.Ops{}
	h.focused = false
	dropCaches()
	memtrim.Trim()
}

// withAuto returns b with the user's bots (package bot), and with
// scheduled messages and AFK replies (package auto), which the host's backend has already: they go on without a
// window.
func withAuto(b model.Backend) (model.Backend, *auto.Backend) {
	now := func() time.Time { return timeNow() }
	switch x := b.(type) {
	case nil:
		return nil, nil
	case *bot.Backend:
		return x, x.Backend
	case *auto.Backend:
		return x, x
	case hostBackend:
		switch a := x.Backend.(type) {
		case *bot.Backend:
			return x, a.Backend
		case *auto.Backend:
			return x, a
		}
	case *client.Backend:
		// Its computer runs the bots and answers for it.
		a := auto.Follow(x, now)
		return a, a
	}
	// A logout wipes the account's data, but not the app's preferences,
	// nor the bots, which are the user's work: they're only turned off.
	if k, ok := b.(model.PrefKeeper); ok {
		k.KeepPrefs(append(slices.Clone(appPrefs), bot.PrefBots))
	}
	a := auto.Wrap(b, now)
	return bot.Wrap(a, botFolder(), now), a
}

// botsOf is the bots of a backend withAuto gave, those of another computer's
// account included, or nil.
func botsOf(b model.Backend) bot.Control {
	if hb, ok := b.(hostBackend); ok {
		b = hb.Backend
	}
	if x, ok := b.(*bot.Backend); ok {
		return x
	}
	if c := clientOf(b); c != nil {
		return c.Bots()
	}
	return nil
}

// hostBackend is the backend as a window's UI sees it: the host started
// it already, and its events come through the host.
type hostBackend struct {
	model.Backend
	h *host
}

func (hb hostBackend) Start(func())        {}
func (hb hostBackend) Poll() []model.Event { return hb.h.uiEvents() }

// openFromNotification opens a chat on the Chats page.
func (u *UI) openFromNotification(id string) {
	u.applyEvents()
	if isChannelID(id) {
		u.openChannel(id)
		return
	}
	c := u.chatByID(id)
	if c == nil {
		return
	}
	u.setPage(pageChats)
	u.sidebar.showArchived = c.Archived
	u.open(c)
}

// shutdown stops what plays in a window that is going away.
func (u *UI) shutdown() {
	usercmd.StopCommands()
	u.stopVoice()
	u.discardRecording()
	u.hideViewer()
	u.status.viewer.close()
	u.players.stopAll()
	u.stopResting()
}

// dropCaches empties the package's caches of what windows drew.
func dropCaches() {
	glyphs = map[glyphKey]*glyphRec{}
	previews.m = nil
	richBlocks.m = nil
	mdParsed.m, mdTexts.m, codeSpans.m = nil, nil, nil
	readMoreCuts.m, lineCuts.m = nil, nil
	icon.FlushCache()
	dropShapes()
}

// appIcon draws the app's icon (the executable's own comes from cmd/winres).
func appIcon(px int) *image.RGBA { return icon.App(px) }

func encodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}
