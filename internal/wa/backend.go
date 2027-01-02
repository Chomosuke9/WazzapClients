// Package wa is the WhatsApp backend, built on hypermeow
// (github.com/polymorfa/hypermeow, a whatsmeow fork).
package wa

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/appstate"
	"github.com/polymorfa/hypermeow/proto/waCompanionReg"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waHistorySync"
	"github.com/polymorfa/hypermeow/proto/waSyncAction"
	"github.com/polymorfa/hypermeow/proto/waWa6"
	"github.com/polymorfa/hypermeow/proto/waWeb"
	"github.com/polymorfa/hypermeow/store"
	"github.com/polymorfa/hypermeow/store/sqlstore"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	waLog "github.com/polymorfa/hypermeow/util/log"
	"github.com/purpshell/meowcaller"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite" // pure-Go SQLite driver, registers "sqlite"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Backend implements model.Backend on top of a hypermeow client.
type Backend struct {
	sendMu       sync.Mutex // serialize outgoing Signal encryption, including whispers
	snippetMu    sync.Mutex // snippet saves/cleanup, never held by the UI
	snippetUseMu sync.Mutex // short reservation of media while a send is queued
	snippetRefs  map[string]int
	clock        func() time.Time
	dataDir      string
	ctx          context.Context
	cancel       context.CancelFunc
	log          waLog.Logger
	logf         *os.File

	db    *sql.DB
	store msgStore
	// prefs holds the preferences read so far (Pref). The UI reads some
	// every frame (app lock, link previews), and each read was a query on
	// the UI goroutine: about a second a minute while scrolling.
	prefMu    sync.Mutex
	prefs     map[string]string
	container *sqlstore.Container

	server *server // server.json's; nil is WhatsApp (server.go)
	cliMu  sync.Mutex
	cli    *whatsmeow.Client
	calls  calls // the calls ringing (calls.go)
	debug  bool  // -debug: protocol and call logs

	callMu sync.Mutex
	caller *meowcaller.Client // the client's calls (livecall.go)
	live   *callSession       // the call there is, or nil
	typing outgoingTyping

	pairMu     sync.Mutex
	pairCancel context.CancelFunc // stops the running pair's QR loop
	pairing    *pairAttempt       // the running pair, for PairPhone (paircode.go)
	codeMu     sync.Mutex
	codeCancel context.CancelFunc // stops the last PairPhone
	codeOne    sync.Mutex         // held by the PairPhone that asks

	mu     sync.Mutex
	events []model.Event
	notify func()

	names   nameCache
	bots    botNames        // AI bots' names (bots.go)
	history historyProgress // the history sync's (syncprogress.go)
	catchUp catchUp         // the missed messages' (catchup.go)

	receiptQueue receiptQueue // the grouped receipts' (receipts.go)
	asked        askedMsgs    // waiting messages asked of the phone (waiting.go)
	// schedKick wakes runScheduled (schedule.go).
	schedKick chan struct{}

	avatars   *fetcher
	downloads *fetcher
	rmr       reuploads // media retry requests waiting for the phone (reupload.go)
	// keptTried are the chat messages whose failed media was looked for
	// among the stickers kept here this run (queueKeptSticker).
	keptMu    sync.Mutex
	keptTried map[string]uint64 // the keptGen each was looked for at, plus one
	// keptGen counts the synced and pack stickers' files that arrived: a
	// chat sticker looked for among them before is looked for again.
	keptGen atomic.Uint64
	// reactHolds are your sticker reactions waiting to come back if the
	// one that replaced them fails (stickerreact.go).
	reactHolds reactHolds
	// packFetch, set by tests, downloads a sticker pack's zip in place of
	// the client (unzipPack).
	packFetch  func(context.Context, *waE2E.StickerPackMessage) ([]byte, error)
	reactLocks sync.Map  // chat and message → *sync.Mutex, one send at a time (ReactSticker)
	sameForAll sync.Map  // IDs of messages every device gets alike (interactivepatch.go)
	transfers  transfers // files uploading and downloading (transfer.go)
	out        outgoing  // messages on their way (outgoing.go)
	playing    sync.Map  // files being downloaded for OpenMedia and MediaFile, by path
	albums     sync.Map  // album ID → chan closed once the album message is sent (album.go)

	subMu     sync.Mutex
	subtitles map[string]string // group JID → participant list

	labelMu sync.Mutex
	labels  map[string]map[string]memberLabel // group JID → member → label (labels.go)
	// labelGen counts wipes (under labelMu): a tag sent before one isn't kept.
	labelGen uint64
	// wipes counts wipes of the account's data, for work begun before one
	// that ends after it (a sticker's upload): it goes no further. A wipe
	// holds acctMu; such work's last writes hold it shared (sameAccount),
	// so they come wholly before a wipe or are dropped after it.
	wipes  atomic.Uint64
	acctMu sync.RWMutex

	infoMu      sync.Mutex
	infoFetched map[string]bool // info panels refreshed this session
	// infoGen counts each chat's info fetches, and infoStored is the
	// latest that stored its answer: an answer older than a stored one is
	// dropped, though one whose later fetch failed is still kept.
	infoGen, infoStored map[string]uint64
	// chanMu guards the channels whose older posts are being fetched
	// (olderBusy), and those whose first post is here (olderDone).
	chanMu               sync.Mutex
	olderBusy, olderDone map[string]bool
	// liveGen counts the chats opened: a channel's live updates stop being
	// renewed once another chat opens (liveUpdates).
	liveGen atomic.Int64
	abouts  aboutCache // contacts' about texts (about.go)

	themeMu      sync.Mutex // guards the chats' shared themes (chattheme.go)
	statusPriv   statusPrivacy
	searchMu     sync.Mutex
	searchCancel context.CancelFunc // the running SearchMessages of a chat
	searchAll    context.CancelFunc // and of every chat (the chat list's)

	galleryMu     sync.Mutex
	galleryCancel context.CancelFunc // the running Gallery
	summaryMu     sync.Mutex
	summaryCancel context.CancelFunc // the running MediaSummary

	accountMu      sync.Mutex  // guards the cached account details
	accountFetched atomic.Bool // account details refreshed this session
	scripting      atomic.Bool // scripts listen for what happens (scriptevents.go)
	scriptNodes    atomic.Bool // and for every stanza

	// serverSkew is how many seconds the server's clock is ahead of ours,
	// learned from send acks (sendAsyncPrep).
	serverSkew atomic.Int64

	// background is set while the account isn't the open one
	// (SetBackground).
	background atomic.Bool
	// keepPrefs are the preferences a logout keeps (KeepPrefs).
	keepPrefs atomic.Pointer[[]string]
	// work is what runs after each connect (see handle); Close waits for
	// it, since it reads the database. workMu guards closed, so nothing
	// starts once Close waits.
	workMu sync.Mutex
	work   sync.WaitGroup
	closed bool
}

func (b *Backend) now() time.Time {
	if b.clock != nil {
		return b.clock()
	}
	return time.Now()
}

// sendTime is the time to give a message you send: the server's clock, as
// far as known, so it sorts among the messages others send at the same time.
func (b *Backend) sendTime() time.Time {
	return b.now().Add(time.Duration(b.serverSkew.Load()) * time.Second)
}

var (
	_ model.Backend      = (*Backend)(nil)
	_ model.Backgrounder = (*Backend)(nil)
)

// osInfo says, once for every backend of the process, how this client
// shows up under "Linked devices" on the phone.
var osInfo sync.Once

// Open opens (or creates) the session database in dataDir.
func Open(dataDir string, debug bool) (*Backend, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	srv, err := loadServer(dataDir)
	if err != nil {
		return nil, err
	}
	logPath := filepath.Join(dataDir, "wazzap.log")
	if st, err := os.Stat(logPath); err == nil && st.Size() > 4<<20 {
		_ = os.Truncate(logPath, 0)
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	b := &Backend{
		dataDir:     dataDir,
		server:      srv,
		log:         newLogger(logf, debug),
		debug:       debug,
		logf:        logf,
		avatars:     newFetcher(),
		downloads:   newFetcher(),
		schedKick:   make(chan struct{}, 1),
		subtitles:   make(map[string]string),
		infoFetched: make(map[string]bool),
		olderBusy:   make(map[string]bool),
		olderDone:   make(map[string]bool),
	}
	b.ctx, b.cancel = context.WithCancel(context.Background())
	b.typing.wake = make(chan struct{}, 1)

	dsn := "file:" + filepath.ToSlash(filepath.Join(dataDir, "wazzap.db")) +
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)"
	b.db, err = sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	b.container = sqlstore.NewWithDB(b.db, "sqlite", b.log.Sub("DB"))
	if err := b.container.Upgrade(b.ctx); err != nil {
		b.db.Close()
		return nil, fmt.Errorf("upgrade session database: %w", err)
	}
	b.store = msgStore{db: b.db, hdAuto: b.hdAuto}
	if err := b.store.init(b.ctx); err != nil {
		b.db.Close()
		return nil, fmt.Errorf("init message store: %w", err)
	}
	if err := b.foldCopies(b.ctx); err != nil {
		b.log.Warnf("fold message copies: %v", err) // tried again next time
	}

	osInfo.Do(func() {
		store.SetOSInfo("WazzapClients", [3]uint32{0, 1, 0}) // linkProps adds the computer's
		store.DeviceProps.PlatformType = waCompanionReg.DeviceProps_DESKTOP.Enum()
	})

	// Create the client now (without connecting) so stored chats can be
	// shown, with names, before the connection is up.
	device, err := b.container.GetFirstDevice(b.ctx)
	if err != nil {
		b.db.Close()
		return nil, fmt.Errorf("open session: %w", err)
	}
	if err := b.sameServer(device); err != nil {
		b.db.Close()
		b.logf.Close()
		return nil, err
	}
	b.useDevice(device)
	return b, nil
}

func (b *Backend) client() *whatsmeow.Client {
	b.cliMu.Lock()
	defer b.cliMu.Unlock()
	return b.cli
}

func (b *Backend) emit(e model.Event) {
	if me, ok := e.(model.MediaEvent); ok && me.ChatID == stickerChat {
		b.keptChanged() // a sticker's file kept here came
	}
	b.mu.Lock()
	b.events = append(b.events, e)
	notify := b.notify
	b.mu.Unlock()
	if notify != nil {
		notify()
	}
}

func (b *Backend) Poll() []model.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	ev := b.events
	b.events = nil
	return ev
}

func (b *Backend) Start(notify func()) {
	b.mu.Lock()
	b.notify = notify
	b.mu.Unlock()
	b.dropPendingStatuses(b.ctx)
	go b.run()
	go b.watchSleep()
	go b.typing.run(b.ctx, b.sendTyping)
	// WhatsApp rate-limits profile picture queries, so space them out.
	go b.avatars.run(b.ctx, 250*time.Millisecond)
	go b.downloads.run(b.ctx, 50*time.Millisecond)
	b.goWork(b.runScheduled)
}

func (b *Backend) run() {
	switch {
	case b.client().Store.ID != nil:
		b.connect()
	case b.background.Load():
		b.emit(model.ConnEvent{State: model.StateQRExpired}) // see SetBackground
	default:
		b.pair()
	}
}

// SetBackground implements model.Backgrounder.
func (b *Backend) SetBackground(on bool) {
	if b.background.Swap(on) == on {
		return
	}
	if cli := b.client(); cli != nil && cli.IsConnected() {
		go b.sendPresence(cli)
	}
}

// KeepPrefs implements model.PrefKeeper.
func (b *Backend) KeepPrefs(keys []string) { b.keepPrefs.Store(&keys) }

// goWork runs f on a goroutine that Close waits for, unless the backend
// is closing.
func (b *Backend) goWork(f func()) {
	b.workMu.Lock()
	defer b.workMu.Unlock()
	if b.closed {
		return
	}
	b.work.Add(1)
	go func() {
		defer b.work.Done()
		f()
	}()
}

func (b *Backend) useDevice(device *store.Device) {
	cli := whatsmeow.NewClient(device, b.log.Sub("Client"))
	b.server.use(cli)
	cli.EnableAutoReconnect = true
	// A first connect that fails (started at login before the network is
	// up) retries like a lost connection, instead of staying offline.
	cli.InitialAutoReconnect = true
	// hypermeow waits 2 s longer after every failed try, without end: an
	// hour offline made the next try minutes away. Ten seconds at most.
	cli.AutoReconnectHook = func(error) bool {
		cli.AutoReconnectErrors = min(cli.AutoReconnectErrors, maxReconnectTries)
		return true
	}
	// Pins, mutes and archives only arrive through app state; the initial
	// full sync must emit them too.
	cli.EmitAppStateEventsOnFullSync = true
	cli.AddEventHandler(b.handle)
	cli.RawNodeHandler = b.rawNodes
	cli.PatchMessageForDevice = b.forDevice
	b.setupCalls(cli)
	b.cliMu.Lock()
	b.cli = cli
	b.cliMu.Unlock()
}

// maxReconnectTries caps hypermeow's wait between tries to connect
// again, 2 s for each failed one.
const maxReconnectTries = 5

func init() {
	// One keepalive ping without an answer (10 s) means the connection is
	// gone, as after the network changed: connect again then, instead of
	// after hypermeow's three minutes of them.
	whatsmeow.KeepAliveMaxFailTime = 15 * time.Second
}

// watchSleep reconnects when the computer wakes from sleep. The
// connection is dead by then, but nothing says so: the kernel keeps the
// socket for minutes, and hypermeow's keepalive timers run on the
// monotonic clock, which stood still, so it took three minutes awake to
// notice. A wall clock that jumped past a tick is the sign, on every OS.
func (b *Backend) watchSleep() {
	const tick = 5 * time.Second
	t := time.NewTicker(tick)
	defer t.Stop()
	last := time.Now().Round(0) // wall clock only
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now().Round(0)
		slept := now.Sub(last) > tick+20*time.Second
		last = now
		if !slept {
			continue
		}
		cli := b.client()
		if cli == nil || cli.Store.ID == nil {
			continue
		}
		b.log.Infof("woke from sleep: reconnecting")
		// The tries so far waited ever longer; start over.
		cli.AutoReconnectErrors = 0
		if cli.IsConnected() {
			cli.ResetConnection() // emits Disconnected and reconnects
		}
	}
}

func (b *Backend) fail(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	b.log.Errorf("%s", msg)
	b.emit(model.ConnEvent{State: model.StateError, Err: msg})
}

func (b *Backend) connect() {
	b.emit(model.ConnEvent{State: model.StateConnecting, Me: b.client().Store.PushName})
	if err := b.client().Connect(); err != nil {
		b.log.Warnf("connect: %v", err)
		b.emit(model.ConnEvent{State: model.StateOffline})
	}
}

// pair shows QR codes until the phone links this device, the codes run out,
// or a newer pair (Retry) takes over.
func (b *Backend) pair() {
	ctx, at, ch, ok := b.startPair()
	if !ok {
		return
	}
	defer b.endAttempt(at)
	for {
		var item whatsmeow.QRChannelItem
		select {
		case <-ctx.Done():
			return
		case item, ok = <-ch:
		}
		if !ok || ctx.Err() != nil {
			return
		}
		switch item.Event {
		case whatsmeow.QRChannelEventCode:
			b.emit(model.ConnEvent{State: model.StateQR, QR: item.Code})
			at.readyOnce.Do(func() { close(at.ready) })
		case whatsmeow.QRChannelSuccess.Event:
			b.emit(model.ConnEvent{State: model.StateConnecting})
			b.emit(model.SyncEvent{Stage: model.SyncChats})
		case whatsmeow.QRChannelTimeout.Event:
			b.emit(model.ConnEvent{State: model.StateQRExpired})
		case whatsmeow.QRChannelEventPasskeyRequest:
			at.cli.Disconnect()
			b.fail("Your phone asked for passkey verification, which WazzapClients doesn't support yet.")
		case whatsmeow.QRChannelEventError:
			b.fail("Linking failed: %v", item.Error)
		default:
			b.fail("Linking failed (%s).", item.Event)
		}
	}
}

// startPair stops the previous pair, if any, and connects a new client for
// linking. Each attempt gets a new client: the history sync choice goes out
// when the client connects, and a QR channel stopped mid-way leaves its
// event handler on its client.
func (b *Backend) startPair() (context.Context, *pairAttempt, <-chan whatsmeow.QRChannelItem, bool) {
	b.pairMu.Lock()
	defer b.pairMu.Unlock()
	if b.client().Store.ID != nil {
		return nil, nil, nil, false // linked meanwhile
	}
	if b.pairCancel != nil {
		b.pairCancel()
	}
	// PairPhone waits for pairMu, so it never asks on the client that goes.
	b.pairing = nil
	ctx, cancel := context.WithCancel(b.ctx)
	b.pairCancel = cancel

	if err := b.store.setMetaValue(b.ctx, serverKey, b.server.id()); err != nil {
		b.fail("Couldn't start linking: %v", err)
		return nil, nil, nil, false
	}

	b.client().Disconnect()
	b.useDevice(b.container.NewDevice())
	cli := b.client()
	useLinkProps(cli, b.linkProps())
	b.emit(model.ConnEvent{State: model.StateStarting})
	ch, err := cli.GetQRChannel(ctx)
	if err != nil {
		b.fail("Couldn't start linking: %v", err)
		return nil, nil, nil, false
	}
	if err := cli.Connect(); err != nil {
		b.fail("Couldn't connect to WhatsApp: %v", err)
		return nil, nil, nil, false
	}
	b.pairing = &pairAttempt{cli: cli, ready: make(chan struct{})}
	return ctx, b.pairing, ch, true
}

// allHistoryDays is the history limit sent for "full": WhatsApp wants a
// number of days, and leaving it out lets the phone pick (about a year).
const allHistoryDays = 20 * 365

// linkProps is what the phone is told of this device as it links: its name
// (linkedName), after the computer as it's called now, and how much chat
// history to send (model.PrefHistorySync). Without RequireFullSync the
// phone sends about three months; with it, FullSyncDaysLimit days.
//
// It's a copy: hypermeow's store.DeviceProps is every account's, and
// another one may be linking.
func (b *Backend) linkProps() *waCompanionReg.DeviceProps {
	if b.Pref(model.PrefHistorySync) == "" {
		// Store the default, so history that arrives later is cut the same way.
		b.SetPref(model.PrefHistorySync, strconv.Itoa(model.HistoryDefaultDays))
	}
	days, limited := b.historyDays()
	if !limited {
		days = allHistoryDays
	}
	host, _ := os.Hostname()
	props := proto.Clone(store.DeviceProps).(*waCompanionReg.DeviceProps)
	props.Os = proto.String(linkedName(host))
	props.RequireFullSync = proto.Bool(true)
	props.HistorySyncConfig.FullSyncDaysLimit = proto.Uint32(uint32(days))
	return props
}

// useLinkProps makes cli send props instead of store.DeviceProps when it
// connects to link. Once it's linked its payload carries none.
func useLinkProps(cli *whatsmeow.Client, props *waCompanionReg.DeviceProps) {
	raw, err := proto.Marshal(props)
	if err != nil {
		return // hypermeow's own, then
	}
	cli.GetClientPayload = func() *waWa6.ClientPayload {
		p := cli.Store.GetClientPayload()
		if d := p.DevicePairingData; d != nil {
			d.DeviceProps = raw
		}
		return p
	}
}

// historyDays is how many days of history this device keeps from history
// syncs (model.PrefHistorySync). limited is false for all of it, and for
// accounts linked before the choice existed.
func (b *Backend) historyDays() (days int, limited bool) {
	days, err := strconv.Atoi(b.Pref(model.PrefHistorySync))
	if err != nil || days <= 0 {
		return 0, false
	}
	return days, true
}

// Retry restarts linking after the QR codes expired (or with new codes,
// after the history choice changed), or reconnects an existing session
// after an error.
func (b *Backend) Retry() {
	go func() {
		if b.client().Store.ID == nil {
			b.pair()
			return
		}
		b.client().Disconnect()
		b.connect()
	}()
}

// Logout unlinks this device on the phone and starts linking again.
func (b *Backend) Logout() {
	go func() {
		cli := b.client()
		if cli.Store.ID == nil {
			return
		}
		if err := cli.Logout(b.ctx); err != nil {
			b.log.Warnf("logout: %v", err)
		}
		b.resetSession()
	}()
}

// Close disconnects and closes the database. What runs after a connect
// stops first: it would read the closed database as empty.
func (b *Backend) Close() {
	b.workMu.Lock()
	b.closed = true
	b.workMu.Unlock()
	b.endCalls()
	b.cancel()
	if cli := b.client(); cli != nil {
		cli.Disconnect()
	}
	b.work.Wait()
	b.db.Close()
	b.logf.Close()
}

// resetSession wipes local data after the phone unlinked this device and
// starts linking again.
func (b *Backend) resetSession() {
	b.client().Disconnect()
	b.endCatchUp(false)
	b.dropHistory()
	b.wipeData()
	b.names.clear()
	b.emit(model.ChatsEvent{})
	b.useDevice(b.container.NewDevice())
	if b.background.Load() {
		b.emit(model.ConnEvent{State: model.StateQRExpired}) // see SetBackground
		return
	}
	b.pair()
}

// wipeData deletes what the account stored, but not the history sync
// choice, which the login screen still shows, nor the app's preferences
// (KeepPrefs), which aren't the account's to lose: the theme went back
// to the default when an account was logged out.
// sameAccount runs fn, the end of work begun at the wipes count wipes,
// unless the account's data was wiped since, and reports whether it ran.
// No wipe runs meanwhile.
func (b *Backend) sameAccount(wipes uint64, fn func()) bool {
	b.acctMu.RLock()
	defer b.acctMu.RUnlock()
	if b.wipes.Load() != wipes {
		return false
	}
	fn()
	return true
}

func (b *Backend) wipeData() {
	b.acctMu.Lock()
	defer b.acctMu.Unlock()
	b.wipes.Add(1)
	keep := []string{"pref:" + model.PrefHistorySync}
	if app := b.keepPrefs.Load(); app != nil {
		for _, k := range *app {
			keep = append(keep, "pref:"+k)
		}
	}
	b.snippetMu.Lock()
	defer b.snippetMu.Unlock()
	// Under labelMu, so a member tag being saved goes before the wipe or
	// sees it (sendMemberLabel's generation).
	b.labelMu.Lock()
	defer b.labelMu.Unlock()
	b.labelGen++
	b.labels = nil // member tags (labels.go)
	// Through reactHolds, so sticker reactions held for a send under way
	// don't come back into the wiped store (stickerreact.go); under
	// prefMu with the preferences kept in memory, so no read between the
	// wipe and forgetting them keeps a wiped one.
	b.rmr.reset() // the phone's answers about the old account's media
	b.reactHolds.wipe(func() {
		b.prefMu.Lock()
		defer b.prefMu.Unlock()
		if err := b.store.wipe(b.ctx, keep...); err != nil {
			b.log.Errorf("wipe message store: %v", err)
		}
		clear(b.prefs)
	})
	b.cleanSnippetMedia()
	_ = os.RemoveAll(b.themeDir())
	// The account's media files go with its messages and stickers: a
	// file kept under a sticker's hash was found again by the next
	// account linked here, which never had it (keptSticker,
	// stickerUpload).
	b.removeMedia()
	b.keptMu.Lock()
	b.keptTried = nil
	b.keptMu.Unlock()
}

// removeMedia removes the account's media files. When that fails it
// moves the folder out of the way first, so nothing looks there again,
// and removes it from there.
func (b *Backend) removeMedia() {
	dir := filepath.Join(b.dataDir, "media")
	err := os.RemoveAll(dir)
	if err == nil {
		return
	}
	b.log.Warnf("remove the account's media: %v", err)
	aside := fmt.Sprintf("%s.old-%d", dir, b.now().UnixNano())
	if err := os.Rename(dir, aside); err != nil {
		b.log.Errorf("move the account's media aside: %v", err)
		return
	}
	if err := os.RemoveAll(aside); err != nil {
		b.log.Warnf("remove the account's old media: %v", err)
	}
}

func (b *Backend) Chats() []*model.Chat {
	raw, err := b.store.chats(b.ctx)
	if err != nil {
		b.log.Errorf("load chats: %v", err)
	}
	chats := make([]*model.Chat, len(raw))
	for i, rc := range raw {
		chats[i] = b.resolveChat(b.ctx, rc)
	}
	return chats
}

func (b *Backend) chat(jid string) *model.Chat {
	rc, ok := b.store.chat(b.ctx, jid)
	if !ok {
		return nil
	}
	return b.resolveChat(b.ctx, rc)
}

func (b *Backend) Messages(chatID string, limit int) []*model.Message {
	raw, err := b.store.messages(b.ctx, chatID, limit)
	if err == nil && len(raw) < limit {
		b.olderPosts(chatID) // a channel's earlier posts come from the server
	}
	return b.resolveMessages(chatID, raw, err)
}

func (b *Backend) MessagesBefore(chatID, id string, limit int) []*model.Message {
	raw, err := b.store.messagesBefore(b.ctx, chatID, id, limit)
	if err == nil && len(raw) < limit {
		b.olderPosts(chatID)
	}
	return b.resolveMessages(chatID, raw, err)
}

// PagesAsync implements model.Backend: the store and the name lookups are
// safe from any goroutine, as hypermeow's event handlers use them.
func (b *Backend) PagesAsync() bool { return true }

func (b *Backend) MessagesFrom(chatID, id string, limit int) []*model.Message {
	raw, err := b.store.messagesFrom(b.ctx, chatID, id, limit)
	return b.resolveMessages(chatID, raw, err)
}

// MessageAt implements model.Backend.
func (b *Backend) MessageAt(chatID string, at time.Time) (string, time.Time) {
	return b.store.messageAt(b.ctx, chatID, at.Unix())
}

func (b *Backend) SearchMessages(chatID, query string, limit int) {
	ctx, cancel := context.WithCancel(b.ctx)
	running := &b.searchCancel
	if chatID == "" {
		running = &b.searchAll
	}
	b.searchMu.Lock()
	if *running != nil {
		(*running)()
	}
	*running = cancel
	b.searchMu.Unlock()
	go func() {
		defer cancel()
		var msgs []*model.Message
		if key := model.SearchKey(query); key != "" && chatID == "" {
			raw, err := b.store.searchAllMessages(ctx, key, limit)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				b.log.Errorf("search messages: %v", err)
			}
			for _, r := range raw {
				msgs = append(msgs, b.resolve(b.ctx, r, strings.HasSuffix(r.ChatID, "@"+types.GroupServer)))
			}
		} else if key != "" {
			raw, err := b.store.searchMessages(ctx, chatID, key, limit)
			if ctx.Err() != nil {
				return
			}
			msgs = b.resolveMessages(chatID, raw, err)
		}
		if ctx.Err() == nil {
			b.emit(model.SearchEvent{ChatID: chatID, Query: query, Msgs: msgs})
		}
	}()
}

func (b *Backend) PinnedMessages(chatID string) []*model.Message {
	raw, err := b.store.pinnedMessages(b.ctx, chatID)
	return b.resolveMessages(chatID, raw, err)
}

// historyPin reads that history sync says w, message id, is pinned (or no
// longer).
func historyPin(w *waWeb.WebMessageInfo, id string) (parsed, bool) {
	pin := w.GetPinInChat()
	typ, ms := pin.GetType(), pin.GetSenderTimestampMS()
	secs := pin.GetMessageAddOnContextInfo().GetMessageAddOnDurationInSecs()
	for _, a := range w.GetMessageAddOns() {
		if a.GetMessageAddOnType() != waWeb.MessageAddOn_PIN_IN_CHAT || a.GetSenderTimestampMS() < ms {
			continue
		}
		ms, secs = a.GetSenderTimestampMS(), a.GetAddOnContextInfo().GetMessageAddOnDurationInSecs()
		typ = waWeb.PinInChat_PIN_FOR_ALL
		if a.GetMessageAddOn().GetPinInChatMessage().GetType() == waE2E.PinInChatMessage_UNPIN_FOR_ALL {
			typ = waWeb.PinInChat_UNPIN_FOR_ALL
		}
	}
	p := parsed{target: id}
	switch typ {
	case waWeb.PinInChat_PIN_FOR_ALL:
		p.pin = 1
	case waWeb.PinInChat_UNPIN_FOR_ALL:
		p.pin = -1
	default:
		return p, false
	}
	p.setPinTime(ms, time.Unix(int64(w.GetMessageTimestamp()), 0), secs)
	return p, true
}

func (b *Backend) resolveMessages(chatID string, raw []rawMsg, err error) []*model.Message {
	if err != nil {
		b.log.Errorf("load messages for %s: %v", chatID, err)
	}
	isGroup := false
	if j, err := types.ParseJID(chatID); err == nil {
		isGroup = j.Server == types.GroupServer
	}
	msgs := make([]*model.Message, len(raw))
	for i, r := range raw {
		msgs[i] = b.resolve(b.ctx, r, isGroup)
	}
	return msgs
}

// Open marks a chat read and subscribes to the contact's presence.
func (b *Backend) Open(chatID string) {
	go func() {
		ctx := b.ctx
		jid, err := types.ParseJID(chatID)
		if err != nil {
			return
		}
		b.liveGen.Add(1)
		if isChannel(jid) {
			b.openChannel(ctx, jid)
			return
		}
		c := b.chat(chatID)
		if c == nil {
			return
		}
		cli := b.client()
		if !b.ghost() {
			b.markRead(cli, jid, c)
			if c.Unread != 0 {
				// For those who didn't open it: the watch, and another
				// computer using this account (internal/remote).
				b.emitChat(chatID)
			}
		}
		switch {
		case !cli.IsConnected():
		case c.IsGroup:
			b.subMu.Lock()
			sub, ok := b.subtitles[chatID]
			b.subMu.Unlock()
			if !ok {
				info, err := cli.GetGroupInfo(ctx, jid)
				if err != nil {
					b.log.Debugf("group info %s: %v", chatID, err)
					return
				}
				sub = b.groupSubtitle(ctx, info.Participants)
				_ = b.store.setMembers(ctx, info)
				b.subMu.Lock()
				b.subtitles[chatID] = sub
				b.subMu.Unlock()
			}
			b.emit(model.PresenceEvent{ChatID: chatID, Text: sub})
		default:
			if err := cli.SubscribePresence(ctx, jid); err != nil {
				b.log.Debugf("subscribe presence %s: %v", chatID, err)
			}
		}
	}()
}

// markRead marks a chat read: its unread messages get read receipts, and
// a chat marked as unread is marked read again on every device.
func (b *Backend) markRead(cli *whatsmeow.Client, jid types.JID, c *model.Chat) {
	ctx, chatID := b.ctx, c.ID
	if c.Unread < 0 && cli.IsConnected() {
		ts, key := b.lastKey(chatID)
		b.sendAppStateNow(cli, appstate.BuildMarkChatAsRead(jid, true, ts, key))
		_ = b.store.setField(ctx, chatID, "unread", 0)
	}
	if c.Unread > 0 {
		ids, senders, err := b.store.unreadIncoming(ctx, chatID, min(c.Unread, 100))
		if err == nil && cli.IsConnected() {
			bySender := map[string][]types.MessageID{}
			for i, id := range ids {
				bySender[senders[i]] = append(bySender[senders[i]], id)
			}
			for s, ids := range bySender {
				sender, _ := types.ParseJID(s)
				if err := cli.MarkRead(ctx, ids, time.Now(), jid, sender); err != nil {
					b.log.Warnf("mark read in %s: %v", chatID, err)
				}
			}
		}
		_ = b.store.setField(ctx, chatID, "unread", 0)
	}
}

// ghost reports whether ghost mode is on (model.PrefGhost): chats open
// without read receipts, and you show offline.
func (b *Backend) ghost() bool { return b.Pref(model.PrefGhost) == "on" }

// sendPresence tells WhatsApp you're online, or, in ghost mode or in the
// background, offline. Being "available" is what makes WhatsApp send
// typing notifications, so ghost mode doesn't get them; and it stops the
// phone from notifying, which a background account mustn't do.
func (b *Backend) sendPresence(cli *whatsmeow.Client) {
	p := types.PresenceAvailable
	if b.ghost() || b.background.Load() {
		p = types.PresenceUnavailable
	}
	if err := cli.SendPresence(b.ctx, p); err != nil {
		b.log.Debugf("send presence: %v", err)
	}
}

// MarkRead implements model.Backend. The chats are marked one after the
// other, so their patches don't race. Unlike opening a chat, it sends read
// receipts in ghost mode too: it's what "Mark as read" asks for.
func (b *Backend) MarkRead(chatIDs []string) {
	go func() {
		cli := b.client()
		for _, id := range chatIDs {
			jid, err := types.ParseJID(id)
			if err != nil || isChannel(jid) {
				continue
			}
			if c := b.chat(id); c != nil && c.Unread != 0 {
				b.markRead(cli, jid, c)
				b.emitChat(id)
			}
		}
	}()
}

func (b *Backend) emitChat(jid string) {
	if strings.HasSuffix(jid, "@"+types.NewsletterServer) {
		b.emit(model.ChannelsEvent{})
		return
	}
	if c := b.chat(jid); c != nil {
		b.emit(model.ChatEvent{Chat: c})
	}
}

func (b *Backend) emitAllChats() {
	b.emit(model.ChatsEvent{Chats: b.Chats()})
}

// handle runs on hypermeow's event goroutine.
func (b *Backend) handle(evt any) {
	ctx := b.ctx
	b.onAccountEvent(evt)
	b.scriptEvent(evt)
	switch e := evt.(type) {
	case *events.Connected:
		b.accountFetched.Store(false)
		cli := b.client()
		var meID string
		if cli.Store.ID != nil {
			meID = cli.Store.ID.ToNonAD().String()
		}
		b.emit(model.ConnEvent{State: model.StateOnline, Me: cli.Store.PushName, MeID: meID})
		b.goWork(func() {
			b.sendPresence(cli)
			b.resumeHistory()
			b.refreshGroupNames()
			b.resyncAppStateOnce()
			b.refreshChannels()
			b.fetchThemes(ctx)
			b.resumeWaiting(ctx)
		})
	case *events.OfflineSyncCompleted:
		b.endCatchUp(true)
		b.emit(model.CaughtUpEvent{})
	case *events.NewsletterJoin, *events.NewsletterLeave, *events.NewsletterMuteChange, *events.NewsletterLiveUpdate:
		b.onChannelEvent(evt)
	case *events.Disconnected, *events.KeepAliveTimeout:
		if _, ok := evt.(*events.Disconnected); ok {
			b.endCatchUp(false)
		}
		b.emit(model.ConnEvent{State: model.StateOffline})
	case *events.KeepAliveRestored:
		b.emit(model.ConnEvent{State: model.StateOnline})
	case *events.LoggedOut:
		go b.resetSession()
	case *events.StreamReplaced:
		b.fail("WhatsApp is open on another computer with this session.")
	case *events.TemporaryBan:
		b.fail("%s", e.String())
	case *events.ClientOutdated:
		b.fail("WhatsApp says this client is outdated. Update hypermeow and try again.")
	case *events.ConnectFailure:
		b.fail("Couldn't connect: %s", e.PermanentDisconnectDescription())
	case *events.PairSuccess:
		b.log.Infof("paired as %s (%s)", e.ID, e.Platform)

	case *events.HistorySync:
		b.onHistory(e)
	case *events.CallOffer, *events.CallOfferNotice, *events.CallAccept, *events.CallReject, *events.CallTerminate:
		b.onCall(e)
	case *events.Message:
		b.onMessage(e)
		b.caughtUpTo(e.Info.ID)
	case *events.UndecryptableMessage:
		b.onUndecryptable(e)
		b.caughtUpTo(e.Info.ID)
	case *events.MediaRetry:
		b.onMediaRetry(e)
	case *events.Receipt:
		b.onReceipt(e)

	case *events.ChatPresence:
		chat := b.canonical(ctx, e.Chat)
		// Who must not be empty: the UI reads an empty Typing as nobody.
		who, whoID := b.chatName(ctx, chat), ""
		if e.IsGroup {
			who = b.senderName(ctx, e.Sender, "")
			whoID = b.canonical(ctx, e.Sender.ToNonAD()).String()
		}
		b.emit(model.TypingEvent{ChatID: chat.String(), Who: who, WhoID: whoID, Typing: e.State == types.ChatPresenceComposing})
	case *events.Presence:
		ev := model.PresenceEvent{ChatID: b.canonical(ctx, e.From).String(), Text: "online"}
		if e.Unavailable {
			ev.Text, ev.LastSeen = "", e.LastSeen
		}
		b.emit(ev)

	case *events.Pin:
		var ts int64
		if e.Action.GetPinned() {
			ts = e.Timestamp.Unix()
		}
		b.updateChat(e.JID, "pinned", ts, e.FromFullSync)
	case *events.Mute:
		var until int64
		if e.Action.GetMuted() {
			until = e.Action.GetMuteEndTimestamp() / 1000 // milliseconds
			if e.Action.GetMuteEndTimestamp() < 0 {
				until = -1
			}
		}
		b.updateChat(e.JID, "muted_until", until, e.FromFullSync)
		var all int64
		if ts := e.Action.GetMuteEveryoneMentionEndTimestamp(); ts < 0 {
			all = -1
		} else if ts > 0 {
			all = ts / 1000 // milliseconds
		}
		b.updateChat(e.JID, "mute_all", all, e.FromFullSync)
	case *events.Archive:
		b.updateChat(e.JID, "archived", boolInt(e.Action.GetArchived()), e.FromFullSync)
	case *events.MarkChatAsRead:
		// A full sync holds the last of these for every chat ever read or
		// marked as unread, however long ago: a chat's unread count from
		// its history (or from receipts since) is newer.
		if e.FromFullSync {
			return
		}
		chat := b.canonical(ctx, e.JID).String()
		if e.Action.GetRead() {
			upTo := e.Action.GetMessageRange().GetLastMessageTimestamp()
			if err := b.store.readAfter(ctx, chat, upTo, true); err != nil {
				b.log.Warnf("mark %s read: %v", chat, err)
			}
			b.emitChat(chat)
		} else if c, ok := b.store.chat(ctx, chat); ok && c.Unread == 0 {
			b.updateChat(e.JID, "unread", -1, false)
		}
	case *events.Star:
		chat := b.canonical(ctx, e.ChatJID).String()
		_ = b.store.setMessageFlag(ctx, chat, e.MessageID, "starred", e.Action.GetStarred())
		if !e.FromFullSync {
			b.emitMessage(chat, e.MessageID)
		}
	case *events.DeleteForMe:
		chat := b.canonical(ctx, e.ChatJID).String()
		_ = b.store.deleteMessage(ctx, chat, e.MessageID)
		if !e.FromFullSync {
			b.emit(model.DeletedEvent{ChatID: chat, IDs: []string{e.MessageID}})
			b.emitChat(chat)
		}
	case *events.ClearChat:
		upTo, ok := clearedUpTo(e.Action.GetMessageRange(), e.Timestamp)
		if !ok {
			return
		}
		chat := b.canonical(ctx, e.JID).String()
		_ = b.store.clearChat(ctx, chat, upTo, true)
		if !e.FromFullSync {
			b.emit(model.DeletedEvent{ChatID: chat})
			b.emitChat(chat)
		}
	case *events.DeleteChat:
		upTo, ok := clearedUpTo(e.Action.GetMessageRange(), e.Timestamp)
		if !ok {
			return
		}
		_ = b.store.deleteChat(ctx, b.canonical(ctx, e.JID).String(), upTo)
		if !e.FromFullSync {
			b.emitAllChats()
		}
	case *events.LabelEdit:
		b.onLabelEdit(e.LabelID, e.Action)
	case *events.LabelAssociationChat:
		b.onLabelChat(e.JID, e.LabelID, e.Action.GetLabeled(), e.FromFullSync)
	case *events.AppState:
		if len(e.Index) > 0 && e.Index[0] == appstate.IndexFavorites && e.GetFavoritesAction() != nil {
			b.onFavorites(e.GetFavoritesAction())
		}
		if len(e.Index) > 0 && e.Index[0] == appstate.IndexStatusPrivacy {
			b.onStatusPrivacy(e.GetStatusPrivacy())
		}
		b.onStickerAppState(e)
		b.onChatLockAppState(e)
		b.onCallLogAppState(e)
	case *events.UserStatusMute:
		b.onStatusMute(e)

	case *events.Contact:
		b.names.clear()
		if !e.FromFullSync { // a full sync re-titles every chat when it completes
			b.retitle(e.JID)
		}
	case *events.LIDContact:
		b.names.clear()
		if !e.FromFullSync {
			b.retitle(e.JID)
		}
	case *events.PushName:
		b.names.clear()
		b.retitle(e.JID)
	case *events.BusinessName:
		b.names.clear()
		b.retitle(e.JID)
	case *events.AppStateSyncError:
		if errors.Is(e.Error, appstate.ErrMismatchingLTHash) {
			b.requestAppStateRecovery(e.Name)
		}
	case *events.AppStateSyncComplete:
		if e.Recovery {
			b.log.Infof("app state %s repaired by the phone (v%d)", e.Name, e.Version)
			_ = b.store.setMetaValue(ctx, appStateResyncKey+":"+string(e.Name), time.Now().Format(time.RFC3339))
		}
		// Contact names arrive through app state; re-title chats once they're in.
		b.names.clear()
		b.refreshChatNames()
	case *events.GroupInfo:
		for _, c := range e.UnknownChanges {
			if c.Tag == "group_reaction_settings" {
				list := reactionSettings(*c)
				b.updateChat(e.JID, "reactions", joinReactions(list), false)
				actor := types.EmptyJID
				if e.Sender != nil {
					actor = *e.Sender
				}
				b.reactionsSystem(ctx, e.JID, e.Timestamp, actor, list)
				continue
			}
			if c.Tag == shareModeTag {
				// Send message history changed: the info panel reads it.
				b.infoMu.Lock()
				delete(b.infoFetched, e.JID.String())
				b.infoMu.Unlock()
				b.emit(model.InfoEvent{ChatID: e.JID.String()})
				continue
			}
			// A new group setting: log it whole.
			b.log.Infof("group %s has an unknown change: %s", e.JID, c.String())
		}
		if len(e.Join) > 0 || len(e.Leave) > 0 {
			b.store.updateMembers(ctx, e.JID.String(), e.Join, e.Leave)
		}
		b.recordMemberChanges(ctx, e)
		if e.Ephemeral != nil {
			b.setTimer(ctx, e.JID.String(), groupTimer(*e.Ephemeral))
		}
		b.onGroupSystem(ctx, e)
		if e.Announce != nil || e.Locked != nil || e.Ephemeral != nil || e.MembershipApprovalMode != nil ||
			len(e.Join)+len(e.Leave)+len(e.Promote)+len(e.Demote) > 0 {
			// The info panel shows these: fetch it again when it's next asked for.
			b.infoMu.Lock()
			delete(b.infoFetched, e.JID.String())
			b.infoMu.Unlock()
			b.emit(model.InfoEvent{ChatID: e.JID.String()})
		}
		for _, j := range e.Leave {
			if b.isMe(j) {
				// A group you left isn't one you share with anyone, nor
				// one you can send to.
				b.store.clearMembers(ctx, e.JID.String())
				b.store.setLeft(ctx, e.JID.String(), true)
				b.emitChat(e.JID.String())
			}
		}
		for _, j := range e.Join {
			if b.isMe(j) {
				b.store.setLeft(ctx, e.JID.String(), false)
				b.emitChat(e.JID.String())
			}
		}
		if e.Name != nil {
			jid := e.JID.String()
			_ = b.store.setName(ctx, jid, e.Name.Name)
			b.emitChat(jid)
		}
		if e.Link != nil || e.Unlink != nil {
			b.onCommunityLink(ctx, e)
		}
	case *events.Picture:
		b.onPictureSystem(ctx, e)
	case *events.IdentityChange:
		b.onIdentitySystem(ctx, e)
	case *events.JoinedGroup:
		jid := e.JID.String()
		_ = b.store.ensureChat(ctx, b.db, jid, true, e.Name)
		// Joining a community joins its parent group and its announcements
		// too: without their place in it, both would list as plain groups.
		_ = b.store.setGroupShape(ctx, &e.GroupInfo)
		_ = b.store.setMembers(ctx, &e.GroupInfo)
		b.store.setLeft(ctx, jid, false)
		if e.IsParent {
			// A community's parent group isn't a chat.
			b.emitAllChats()
			b.emit(model.CommunitiesEvent{})
			return
		}
		_ = b.store.setField(ctx, jid, "last_ts", time.Now().Unix())
		b.onJoinedSystem(ctx, e)
		b.emitChat(jid)
		if !e.LinkedParentJID.IsEmpty() {
			b.emit(model.CommunitiesEvent{})
		}
	}
}

// updateChat stores one chat setting. During a full app state sync there are
// thousands of these, so they're applied quietly and the chat list is
// refreshed once when the sync completes. The chat may not be stored yet (a
// new link syncs app state before history); it's created, and stays out of
// the list until it has messages.
func (b *Backend) updateChat(j types.JID, field string, v any, quiet bool) {
	cj := b.canonical(b.ctx, j)
	if skipChat(cj) {
		return
	}
	jid := cj.String()
	if err := b.store.setField(b.ctx, jid, field, v); err != nil {
		b.log.Warnf("update %s of %s: %v", field, jid, err)
	}
	if !quiet && (isChannel(cj) || b.store.listed(b.ctx, jid)) {
		b.emitChat(jid)
	}
}

// clearedUpTo returns the time (unix seconds) up to which a clear or delete
// from another device removes messages: the last message it covered, or
// else when it happened. Messages after it stay, as on the phone. App state
// keeps these actions for good and a full sync replays them, so deleting
// everything would wipe a chat's newer messages on every resync.
func clearedUpTo(r *waSyncAction.SyncActionMessageRange, at time.Time) (int64, bool) {
	if ts := r.GetLastMessageTimestamp(); ts > 0 {
		return ts, true
	}
	if !at.IsZero() && at.Unix() > 0 {
		return at.Unix(), true
	}
	return 0, false
}

// appStateResyncKey marks resyncAppStateOnce as done, in wz_meta. v2 also
// picks up lists and favourites, which older versions ignored; v3 favourite
// stickers; v4 again, for the ones v3 dropped; v5 the pins, mutes and
// archives of chats whose history came after them, which were dropped; v6
// status privacy and hidden statuses (regular_high alone, after v5); v7
// locked chats and the chat lock's secret code (regular_low alone).
const appStateResyncKey = "appstate_resynced_v7"

// prevResyncKey is the resync before appStateResyncKey. Once it was done,
// only the collections in resyncAgain are fetched again.
const prevResyncKey = "appstate_resynced_v6"

var resyncAgain = []appstate.WAPatchName{appstate.WAPatchRegularLow}

// recoveryGap is how long to wait before asking the phone again to repair
// the same app state collection.
const recoveryGap = time.Hour

// requestAppStateRecovery asks the phone for a fresh copy of an app state
// collection whose sync data no longer verifies (an LTHash mismatch), as
// WhatsApp's own linked devices do. Until then the collection can't sync,
// and WhatsApp rejects every change sent to it. The copy arrives as an
// AppStateSyncComplete with Recovery set.
func (b *Backend) requestAppStateRecovery(name appstate.WAPatchName) {
	key := "appstate_recovery:" + string(name)
	if t, err := time.Parse(time.RFC3339, b.store.meta(b.ctx, key)); err == nil && time.Since(t) < recoveryGap {
		return
	}
	cli := b.client()
	if cli == nil {
		return
	}
	_ = b.store.setMetaValue(b.ctx, key, time.Now().Format(time.RFC3339))
	go func() {
		// hypermeow ignores the phone's copy unless it's newer than the
		// version this device has, but the hash can break at the phone's
		// version too (after a refused send it did, and the collection
		// stayed broken). Forget the broken state first; a sync before the
		// copy comes starts over from a snapshot.
		if err := cli.Store.AppState.DeleteAppStateVersion(b.ctx, string(name)); err != nil {
			b.log.Warnf("reset app state %s: %v", name, err)
		}
		if _, err := cli.SendPeerMessage(b.ctx, whatsmeow.BuildAppStateRecoveryRequest(name)); err != nil {
			b.log.Warnf("ask phone to repair app state %s: %v", name, err)
			return
		}
		b.log.Infof("asked the phone to repair app state %s", name)
	}()
}

// resyncAppStateOnce refetches all app state (pins, mutes, archives,
// contacts) once per session database. Sessions linked before app state
// events were enabled never received their pins and mutes.
func (b *Backend) resyncAppStateOnce() {
	key := appStateResyncKey
	// A meta read fails once the backend closes, which reads as "not
	// done yet".
	if b.ctx.Err() != nil || b.store.meta(b.ctx, key) != "" {
		return
	}
	cli := b.client()
	again := b.store.meta(b.ctx, prevResyncKey) != ""
	for _, name := range appstate.AllPatchNames {
		// Remember each patch that synced, so that one which keeps failing
		// doesn't refetch all the others on every connect.
		done := key + ":" + string(name)
		if again && !slices.Contains(resyncAgain, name) {
			continue
		}
		if b.ctx.Err() != nil {
			return
		}
		if b.store.meta(b.ctx, done) != "" {
			continue
		}
		if err := cli.FetchAppState(b.ctx, name, true, false); err != nil {
			b.log.Warnf("resync app state %s: %v", name, err)
			return
		}
		_ = b.store.setMetaValue(b.ctx, done, time.Now().Format(time.RFC3339))
	}
	_ = b.store.setMetaValue(b.ctx, key, time.Now().Format(time.RFC3339))
	b.names.clear()
	b.refreshChatNames()
}

func (b *Backend) onMessage(e *events.Message) {
	ctx := b.ctx
	b.logChatTheme(e)
	if isStatus(e.Info.Chat) || isGroupStatus(e) || b.isGroupStatusRevoke(e) {
		b.onStatus(e)
		return
	}
	if isChannel(e.Info.Chat) && b.onChannelMessage(e) {
		return
	}
	b.noteTimer(ctx, e)
	b.noteTheme(ctx, b.canonical(ctx, e.Info.Chat).String(), e)
	b.noteWaitingAnswer(ctx, e)
	p, ok := b.parse(ctx, e)
	if !ok || p.target != "" || p.msg.isCopy {
		// What came after "Waiting for this message" may show nothing of its own.
		b.dropWaiting(b.canonical(ctx, e.Info.Chat).String(), e.Info.ID)
	}
	if !ok {
		return
	}
	b.apply(&e.Info, p)
	if hb := e.Message.GetMessageHistoryBundle(); hb != nil {
		b.onHistoryBundle(e, hb)
	}
}

// dropWaiting removes the "Waiting for this message" placeholder of a
// message that came as something with nothing to show of its own.
func (b *Backend) dropWaiting(chat, id string) {
	r, err := b.db.ExecContext(b.ctx, `DELETE FROM wz_messages WHERE chat = ? AND id = ? AND kind = ?`,
		chat, id, int(model.KindWaiting))
	if err != nil {
		return
	}
	if n, _ := r.RowsAffected(); n > 0 {
		b.emit(model.DeletedEvent{ChatID: chat, IDs: []string{id}})
		b.emitChat(chat)
	}
}

// onUndecryptable stores a message that came without anything this device
// can read. A view once message is one: WhatsApp sends those only to the
// phone, and linked devices get a message with nothing in it. It shows as a
// view once message that opens on the phone, until a reply to it brings its
// media along (fillViewOnce). Any other is "Waiting for this message"
// (model.KindWaiting): hypermeow asks its sender's phone to send it again,
// and the message that comes then replaces the placeholder (putMessage).
// Its sender marks what isn't worth a placeholder (reactions, edits and
// the like) decrypt-fail="hide".
func (b *Backend) onUndecryptable(e *events.UndecryptableMessage) {
	b.noteLostRevoke(e)
	viewOnce := e.IsUnavailable && e.UnavailableType == events.UnavailableTypeViewOnce
	if isStatus(e.Info.Chat) || isChannel(e.Info.Chat) || e.Info.Edit != types.EditAttributeEmpty ||
		!viewOnce && e.DecryptFailMode == events.DecryptFailHide ||
		e.Info.MsgMetaInfo.ThreadMessageID != "" { // a reply to an announcement, which isn't in the chat
		return
	}
	ctx := b.ctx
	chat := b.canonical(ctx, e.Info.Chat)
	if _, ok := b.store.message(ctx, chat.String(), e.Info.ID); ok || skipChat(chat) {
		return // again: it may have its media, or have come, by now
	}
	if !viewOnce {
		var p parsed
		p.msg.Message = &model.Message{ID: e.Info.ID, ChatID: chat.String(), Kind: model.KindWaiting,
			FromMe: e.Info.IsFromMe, Time: e.Info.Timestamp, Receipt: model.Sent,
			Restricted: e.IsUnavailable && e.UnavailableType == unavailableSenderDrop}
		p.msg.senderJID = e.Info.Sender.ToNonAD().String()
		p.msg.senderPush = e.Info.PushName
		b.apply(&e.Info, p)
		return
	}
	media := model.MediaNone
	switch e.Info.MediaType {
	case "image":
		media = model.MediaImage
	case "video":
		media = model.MediaVideo
	case "ptt", "audio":
		media = model.MediaVoice
	}
	var p parsed
	p.msg.Message = &model.Message{ID: e.Info.ID, ChatID: chat.String(), Kind: model.KindViewOnce, Media: media,
		FromMe: e.Info.IsFromMe, Time: e.Info.Timestamp, Receipt: model.Sent}
	p.msg.senderJID = e.Info.Sender.ToNonAD().String()
	p.msg.senderPush = e.Info.PushName
	b.apply(&e.Info, p)
}

// apply stores a parsed message, or what it does to another one, and tells
// the UI.
func (b *Backend) apply(info *types.MessageInfo, p parsed) {
	ctx := b.ctx
	chat := p.msg.ChatID
	isNew, sharper := false, false
	switch {
	case p.revoke:
		b.revoke(ctx, chat, p)
		b.forgetLostRevoke(ctx, chat, info.ID)
	case p.edited:
		if err := b.store.editText(ctx, chat, p.target, p.edit, p.editTime, p.msg.rawPayload); err != nil {
			b.log.Warnf("edit %s in %s: %v", p.target, chat, err)
		}
	case p.pin != 0:
		if err := b.store.setPin(ctx, b.db, chat, b.albumTarget(ctx, chat, p.target), p.pin > 0, p.pinAt, p.pinUntil); err != nil {
			b.log.Warnf("pin %s in %s: %v", p.target, chat, err)
		}
		b.emitAllMessages(chat)
		if p.pin > 0 && info.ID != "" {
			// "Alice pinned a message", under the pin's own ID.
			b.putSystem(ctx, systemMsg(chat, info.ID, info.Timestamp, b.canonical(ctx, info.Sender), info.IsFromMe,
				waWeb.WebMessageInfo_PINNED_MESSAGE_IN_CHAT))
		}
		return
	case p.msg.Kind == model.KindSystem:
		b.putSystem(ctx, p.msg)
		return
	case p.keep != 0:
		p.target = b.albumTarget(ctx, chat, p.target)
		_ = b.store.setMessageFlag(ctx, chat, p.target, "kept", p.keep > 0)
	case p.vote != nil:
		if err := b.store.putVote(ctx, b.db, chat, p.target, *p.vote); err != nil {
			b.log.Warnf("vote on %s in %s: %v", p.target, chat, err)
		}
	case p.cancelReq:
		_ = b.store.setMessageFlag(ctx, chat, p.target, "opened", true)
	case p.added != nil:
		if err := b.store.putPollOption(ctx, b.db, chat, p.target, *p.added); err != nil {
			b.log.Warnf("option added to %s in %s: %v", p.target, chat, err)
		}
	case p.event != nil:
		if err := b.store.editEvent(ctx, chat, p.target, p.event, p.msg.rawPayload); err != nil {
			b.log.Warnf("edit event %s in %s: %v", p.target, chat, err)
		}
	case p.target != "":
		p.target = b.albumTarget(ctx, chat, p.target)
		if p.reaction != nil {
			_ = b.store.putReaction(ctx, b.db, chat, p.target, *p.reaction)
			if !info.IsFromMe && p.reaction.emoji != "" {
				b.noteReaction(ctx, chat, p.target, info, p.reaction.emoji)
			}
		}
		if p.sticker != nil {
			if err := b.store.putStickerReact(ctx, b.db, chat, p.target, *p.sticker); err != nil {
				b.log.Warnf("sticker reaction to %s in %s: %v", p.target, chat, err)
			}
		}
		if p.comment != nil {
			if err := b.store.putComment(ctx, b.db, chat, p.target, *p.comment); err != nil {
				b.log.Warnf("reply to %s in %s: %v", p.target, chat, err)
			} else {
				b.emitChat(chat) // its preview (Chat.Notice)
			}
		}
	default:
		name := ""
		chatJID, _ := types.ParseJID(chat)
		if !info.IsGroup && !isChannel(chatJID) {
			name = b.chatName(ctx, chatJID)
		}
		_, exists := b.store.chat(ctx, chat)
		// A message can come again (a retry); it counts and notifies once.
		// One that waited (KindWaiting) counts when it comes, not before.
		old, seen := b.store.message(ctx, chat, p.msg.ID)
		if seen && old.Kind == model.KindWaiting {
			seen = false
		}
		sharper = seen && p.msg.isCopy && !b.store.hasCopy(ctx, chat, p.msg.ID) && hdBlob(old.Media, p.msg.rawPayload) != nil
		if err := b.store.ensureChat(ctx, b.db, chat, info.IsGroup, name); err != nil {
			b.log.Errorf("store chat %s: %v", chat, err)
			return
		}
		if err := b.store.putMessage(ctx, b.db, p.msg); err != nil {
			b.log.Errorf("store message %s: %v", p.msg.ID, err)
			return
		}
		if !p.msg.FromMe {
			isNew = !seen && p.msg.Kind != model.KindWaiting && !p.quiet // counted once resolved, below
		} else if p.msg.Media == model.MediaSticker {
			if _, blob := rawMedia(p.msg.rawPayload); blob != nil {
				b.recentSticker(blob, p.msg.Time, "", "") // sent from another device
			}
		}
		if !exists && info.IsGroup {
			go b.fetchGroupName(chatJID)
		}
		if isChannel(chatJID) && info.ServerID != 0 {
			_ = b.store.putPost(ctx, chat, p.msg.ID, info.ServerID, nil)
		}
		if q := p.msg.quotedMedia; q != nil && b.store.fillViewOnce(ctx, chat, p.msg.quotedID, q) {
			b.emitMessage(chat, p.msg.quotedID)
		}
		p.target = p.msg.ID
	}
	if r, ok := b.store.message(ctx, chat, p.target); ok {
		m := b.resolve(ctx, r, info.IsGroup)
		if isNew {
			// A group shows "@" while an unread message is for you.
			_ = b.store.addUnread(ctx, chat, info.IsGroup && m.ForMe(""))
		}
		b.emit(model.MessageEvent{Msg: m, New: isNew})
		b.emitChat(chat)
		b.noteStatusReply(ctx, r)
		b.noteStatusMention(ctx, r)
		if isNew {
			b.autoDownload(m)
		}
		if sharper && !m.HDOffered {
			b.dropSmallerMedia(m)
		}
	} else if isNew {
		_ = b.store.addUnread(ctx, chat, false)
	}
}

// revoke applies a delete for everyone, by its sender or a group admin.
// With model.PrefKeepDeleted on, the message keeps its content and is only
// flagged, also when you deleted it (from another device; Delete does the
// same here).
func (b *Backend) revoke(ctx context.Context, chat string, p parsed) {
	if parent := b.reactHolds.drop(ctx, &b.store, chat, p.target); parent != "" {
		// A sticker reaction taken back (stickerreact.go).
		b.emitMessage(chat, parent)
		return
	}
	at := p.msg.Time
	if at.IsZero() {
		at = time.Now()
	}
	keep := b.Pref(model.PrefKeepDeleted) == "on"
	if parent := b.store.dropComment(ctx, chat, p.target, keep, at, p.revokedBy); parent != "" {
		b.emitMessage(chat, parent) // a reply to an announcement (comments.go)
		return
	}
	if keep {
		_ = b.store.markRevoked(ctx, chat, p.target, at, p.revokedBy)
		return
	}
	_ = b.store.markDeleted(ctx, chat, p.target, p.revokedBy)
}

// readElsewhere marks a chat read up to messages read on another device.
func (b *Backend) readElsewhere(chat string, ids []types.MessageID) {
	if err := b.store.readUpTo(b.ctx, chat, ids); err != nil {
		b.log.Warnf("mark %s read: %v", chat, err)
	}
	b.emitChat(chat)
}

func (b *Backend) onReceipt(e *events.Receipt) {
	ctx := b.ctx
	chat := b.canonical(ctx, e.Chat).String()
	var r model.Receipt
	// Statuses you saw on another device: your phone's read (or played)
	// receipt, or read-self with read receipts off. Group stories come in
	// their group, mixed with its messages.
	if statusSeenByMe(e) && (isStatus(e.Chat) || e.Chat.Server == types.GroupServer) {
		group := chat
		if isStatus(e.Chat) {
			group = ""
		}
		n := b.store.statusesSeen(ctx, group, e.MessageIDs)
		if n > 0 {
			b.emit(model.StatusEvent{})
		}
		if group == "" || n == int64(len(e.MessageIDs)) {
			return
		}
	} else if isStatus(e.Chat) {
		b.onStatusView(e) // someone viewed one of yours
		return
	}
	if e.Type == types.ReceiptTypePlayedSelf || e.IsFromMe && e.Type == types.ReceiptTypePlayed {
		b.openedElsewhere(chat, e.MessageIDs)
	}
	switch e.Type {
	case types.ReceiptTypeReadSelf:
		b.readElsewhere(chat, e.MessageIDs)
		return
	case types.ReceiptTypeDelivered:
		r = model.Delivered
	case types.ReceiptTypeRead, types.ReceiptTypePlayed:
		r = model.Read
	default:
		return
	}
	if e.IsFromMe {
		// Your other device got or read someone else's messages. With read
		// receipts off, reading them comes as ReadSelf instead.
		if r == model.Read {
			b.readElsewhere(chat, e.MessageIDs)
		}
		return
	}
	ids := make([]string, len(e.MessageIDs))
	for i, id := range e.MessageIDs {
		ids[i] = string(id)
	}
	// Who got or read them, for Message info.
	who := b.canonical(ctx, e.Sender).String()
	ts := e.Timestamp.Unix()
	for _, id := range ids {
		pr := personReceipt{chat: chat, id: id, who: who, delivered: ts}
		switch e.Type {
		case types.ReceiptTypeRead:
			pr.read = ts
		case types.ReceiptTypePlayed:
			pr.played = ts
		}
		if err := b.store.putReceipt(ctx, b.db, pr); err != nil {
			b.log.Warnf("store receipt: %v", err)
		}
	}
	b.setTicks(ctx, chat, ids, r, e.IsGroup)
}

// setTicks moves the ticks of your messages ids on after a receipt that
// says r. A group message's ticks wait for every member.
func (b *Backend) setTicks(ctx context.Context, chat string, ids []string, r model.Receipt, group bool) {
	byReceipt := map[model.Receipt][]string{}
	for _, id := range ids {
		rr := r
		if group {
			if g, ok := b.groupReceipt(ctx, chat, id); ok {
				rr = g
			}
		}
		byReceipt[rr] = append(byReceipt[rr], id)
	}
	for rr, ids := range byReceipt {
		if err := b.store.setReceipt(ctx, chat, ids, rr); err != nil {
			b.log.Warnf("store receipt: %v", err)
		}
		b.emit(model.ReceiptEvent{ChatID: chat, IDs: ids, Receipt: rr})
	}
}

// onHistory stores a history sync chunk. All device-store lookups (message
// parsing, names) happen before the write transaction starts: hypermeow may
// write to the same SQLite file while parsing, and doing that inside our
// transaction would deadlock until the busy timeout.
func (b *Backend) onHistory(e *events.HistorySync) {
	ctx := b.ctx
	cli := b.client()
	data := e.Data

	var convs []historyConv
	var statuses []storedStatus
	// Phones don't always keep to the limit linking asked for.
	var cutoff time.Time
	if days, ok := b.historyDays(); ok {
		cutoff = time.Now().AddDate(0, 0, -days)
	}
	for _, conv := range data.GetConversations() {
		raw, err := types.ParseJID(conv.GetID())
		if err != nil {
			continue
		}
		msgs := make([]*waWeb.WebMessageInfo, 0, len(conv.GetMessages()))
		for _, hm := range conv.GetMessages() {
			msgs = append(msgs, hm.GetMessage())
		}
		if isStatus(raw) {
			for _, w := range msgs {
				if evt, err := cli.ParseWebMessage(raw, w); err == nil {
					if st, ok := b.parseStatus(ctx, evt); ok && st.revoke == "" {
						statuses = append(statuses, st)
					}
				}
			}
			continue
		}
		jid := b.canonical(ctx, raw)
		if lid, err := types.ParseJID(conv.GetLidJID()); err == nil && lid.Server == types.HiddenUserServer {
			jid = lid
		}
		if skipChat(jid) {
			continue
		}
		cd := historyConv{jid: jid, isGroup: jid.Server == types.GroupServer}
		if conv.LimitSharing != nil {
			b.setLimitSharing(ctx, jid.String(), conv.GetLimitSharing(), conv.GetLimitSharingSettingTimestamp(), false)
		}
		for _, gp := range conv.GetParticipant() {
			// A changed tag goes to the member list and the loaded messages.
			if who, err := types.ParseJID(gp.GetUserJID()); err == nil && cd.isGroup &&
				b.setMemberLabel(ctx, jid.String(), who, gp.GetMemberLabel()) {
				b.emitLabel(jid.String(), who, gp.GetMemberLabel())
			}
		}
		if cd.isGroup || isChannel(jid) {
			cd.name = first(conv.GetName(), conv.GetDisplayName())
		} else {
			cd.name = b.chatName(ctx, jid)
		}
		mute := int64(conv.GetMuteEndTime())
		if conv.GetMuteEndTime() == ^uint64(0) {
			mute = -1
		} else if mute > 1e11 {
			mute /= 1000 // milliseconds
		}
		unread := int(conv.GetUnreadCount())
		if unread == 0 && conv.GetMarkedAsUnread() {
			unread = -1
		}
		cd.meta = &chatMeta{
			pinned:     int64(conv.GetPinned()),
			mutedUntil: mute,
			archived:   conv.GetArchived(),
			locked:     conv.GetLocked(),
			unread:     unread,
			mentioned:  conv.GetUnreadMentionCount() > 0,
			lastTS:     int64(max(conv.GetConversationTimestamp(), conv.GetLastMsgTimestamp())),
			ephemeral:  conv.GetEphemeralExpiration(),
		}
		statuses = append(statuses, b.historyMessages(ctx, cli, raw, &cd, msgs, cutoff)...)
		convs = append(convs, cd)
	}
	if !b.storeHistory(ctx, convs, statuses) {
		return
	}
	b.onRecentStickers(data.GetRecentStickers())
	for _, r := range data.GetCallLogRecords() {
		b.onCallRecord(r)
	}
	sounds := false
	for _, cd := range convs {
		for _, m := range cd.msgs {
			sounds = sounds || m.Sound
		}
	}
	if sounds || len(data.GetRecentStickers()) > 0 {
		// The favourites came before the messages that have their sounds.
		if err := b.store.soundsFromChats(ctx, nil); err != nil {
			b.log.Warnf("sounds of stickers: %v", err)
		}
	}
	if gs := data.GetGlobalSettings(); gs != nil && gs.DisappearingModeDuration != nil {
		_ = b.store.setMetaValue(ctx, defaultTimerKey, strconv.Itoa(int(gs.GetDisappearingModeDuration())))
	}
	b.log.Infof("history sync %s: %d conversations, progress %d%%",
		data.GetSyncType(), len(convs), data.GetProgress())
	if data.GetSyncType() == waHistorySync.HistorySync_PUSH_NAME {
		// hypermeow stores these push names; re-resolve titles once it has.
		time.AfterFunc(2*time.Second, func() {
			b.names.clear()
			b.refreshChatNames()
		})
		return
	}
	b.emitAllChats()
	if len(statuses) > 0 {
		b.emit(model.StatusEvent{})
	}

	b.noteHistory(data.GetSyncType(), int(data.GetProgress()))
}

// refreshChatNames re-resolves one-to-one chat titles from the contact store.
func (b *Backend) refreshChatNames() {
	ctx := b.ctx
	jids, err := b.store.chatJIDs(ctx, false)
	if err != nil {
		return
	}
	for _, s := range jids {
		j, err := types.ParseJID(s)
		if err != nil {
			continue
		}
		_ = b.store.setName(ctx, s, b.chatName(ctx, j))
	}
	b.emitAllChats()
}

// retitle stores a one-to-one chat's title again once j's saved, push or
// business name changed. Group senders are named as they're shown, but a
// chat's title is stored, and only a full app state sync redid them all.
func (b *Backend) retitle(j types.JID) {
	ctx := b.ctx
	j = j.ToNonAD()
	if j.Server != types.DefaultUserServer && j.Server != types.HiddenUserServer {
		return
	}
	ids := []types.JID{j, b.canonical(ctx, j)}
	if cli := b.client(); cli != nil {
		if alt, err := cli.Store.GetAltJID(ctx, j); err == nil && !alt.IsEmpty() {
			ids = append(ids, alt.ToNonAD())
		}
	}
	seen := map[types.JID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if b.store.rename(ctx, id.String(), b.chatName(ctx, id)) {
			b.emitChat(id.String())
		}
	}
}

func (b *Backend) refreshGroupNames() {
	groups, err := b.client().GetJoinedGroups(b.ctx)
	if err != nil {
		b.log.Warnf("get joined groups: %v", err)
		return
	}
	joined := make([]string, len(groups))
	for i, g := range groups {
		joined[i] = g.JID.String()
	}
	b.store.keepMembers(b.ctx, joined)
	for _, g := range groups {
		if err := b.store.setGroupShape(b.ctx, g); err != nil {
			b.log.Warnf("store group %s: %v", g.JID, err)
		}
		if err := b.store.setMembers(b.ctx, g); err != nil {
			b.log.Warnf("store members of %s: %v", g.JID, err)
		}
		if g.Name != "" {
			_ = b.store.setName(b.ctx, g.JID.String(), g.Name)
		}
		_ = b.store.setField(b.ctx, g.JID.String(), "ephemeral", int64(groupTimer(g.GroupEphemeral)))
	}
	b.markGeneralChats()
	b.emitAllChats()
	b.emit(model.CommunitiesEvent{})
}

func (b *Backend) fetchGroupName(j types.JID) {
	info, err := b.client().GetGroupInfo(b.ctx, j)
	if err != nil || info.Name == "" {
		return
	}
	_ = b.store.setName(b.ctx, j.String(), info.Name)
	b.emitChat(j.String())
}
