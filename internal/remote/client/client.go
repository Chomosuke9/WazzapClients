// Package client is a model.Backend for a WhatsApp account that is linked
// on another computer: it uses that computer's WazzapClients through its
// server (package remote), which the smartwatch app uses too. The window
// shows the account as one of this computer's, but the other one stays
// connected to WhatsApp, keeps the messages, and runs the account's bots
// and AFK replies.
//
// The window's goroutine must not wait for the network, and calls a
// Backend as if it answered at once. So:
//
//   - What only does something goes into a queue (queue.go), which sends
//     the calls in order and again after a lost connection. A message sent
//     shows at once, under an ID made here.
//   - What reads something is answered from a copy (cache.go), which the
//     events of the other computer mark as old. A read waits a moment for
//     a new copy, and else gives the old one; the event that says the data
//     changed follows once it's here.
//   - Files go over as files (media.go) and are kept here.
//   - The preferences are this computer's, but for those that say what the
//     account does (wire.SharedPrefs).
package client

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// Config is where an account is.
type Config struct {
	URL, Token string
	// Dir is the account's there, and Computer that computer's name.
	Dir, Computer string
	// ID is the account's own JID, "" while it isn't known: another one
	// may take its Dir.
	ID string
}

// Timings; tests shorten them.
var (
	retryMin = time.Second
	retryMax = 5 * time.Second
	// quietMax is how long a stream may say nothing: it says it's alive
	// every 10 seconds.
	quietMax = 25 * time.Second
	// callMax is the longest a call that's queued may take.
	callMax = 2 * time.Minute
)

// Backend implements model.Backend.
type Backend struct {
	cfg Config
	dir string // keeps what this package keeps
	id  string // this client's, for the other computer
	hc  *http.Client
	ctx context.Context
	end context.CancelFunc
	wg  sync.WaitGroup

	mu     sync.Mutex
	events []model.Event
	notify func()
	conn   model.ConnEvent
	up     bool // the stream is open
	// stop ends the stream under way, to open another, and nudge the wait
	// for the next.
	stop context.CancelFunc
	// live ends with the stream: what's asked again after a lost connection
	// doesn't wait on the dead one.
	live  context.Context
	nudge chan struct{}
	// mute is set while nothing comes from the other computer that was
	// asked for: the connection may be dead without a word.
	mute       atomic.Bool
	background bool
	missed     map[string]bool  // chats a page of couldn't be read
	listens    []jsontext.Value // the script events listened to
	transfers  map[string]model.Transfer
	telling    map[string]*telling // see once
	marks      marks

	prefs prefs
	cache cache
	queue queue
	media media
	posts posts
	bots  Bots
}

// Open opens the account c names, whose copy is kept in dir. It doesn't
// connect: Start does.
func Open(dir string, c Config) (*Backend, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" {
		return nil, errors.New("The other computer's address isn't valid.")
	}
	for _, d := range []string{dir, filepath.Join(dir, "cache"), filepath.Join(dir, "media"), filepath.Join(dir, "avatars"), filepath.Join(dir, "outgoing")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	b := &Backend{cfg: c, dir: dir, hc: httpClient(), nudge: make(chan struct{}, 1), missed: map[string]bool{},
		transfers: map[string]model.Transfer{}, telling: map[string]*telling{}}
	b.conn = model.ConnEvent{State: model.StateConnecting}
	b.ctx, b.end = context.WithCancel(context.Background())
	b.live = b.ctx
	if b.id, err = clientID(dir); err != nil {
		return nil, err
	}
	b.prefs.open(filepath.Join(dir, "prefs.json"))
	b.cache.open(b)
	b.posts.open(b)
	b.media.open(b)
	b.queue.open(b)
	b.bots.open(b)
	return b, nil
}

func httpClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 15 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		MaxConnsPerHost:     32,
		IdleConnTimeout:     60 * time.Second,
	}}
}

// clientID is this client's ID, made once: the other computer knows by it
// that a call it gets again is the same one.
func clientID(dir string) (string, error) {
	path := filepath.Join(dir, "client")
	if b, err := os.ReadFile(path); err == nil && len(b) >= 16 {
		return string(b), nil
	}
	id := randomID()
	return id, os.WriteFile(path, []byte(id), 0o600)
}

func randomID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// callError is an answer of the other computer that isn't one to a call.
type callError struct {
	code int
	msg  string
}

func (e *callError) Error() string { return e.msg }

// passing reports whether a call that failed is worth doing again as it
// is: the other computer wasn't reached, or was busy.
func passing(err error) bool {
	var e *callError
	if errors.As(err, new(badFile)) {
		return false
	}
	return err != nil && (!errors.As(err, &e) || e.code == http.StatusServiceUnavailable || e.code == http.StatusUnauthorized ||
		e.code == http.StatusBadGateway || e.code == http.StatusGatewayTimeout) // of a proxy in between
}

func (c Config) request(ctx context.Context, method, path string, q url.Values, body io.Reader) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path+"?"+q.Encode(), body)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+c.Token)
	return r, nil
}

// config is where the account is now.
func (b *Backend) config() Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// Reconnect reaches the account another way: its computer has another
// address or token now.
func (b *Backend) Reconnect(c Config) {
	b.mu.Lock()
	b.cfg = c
	b.mu.Unlock()
	b.lost()
	b.wakeRun()
}

// Moved is Reconnect, unless c is where the account is already.
func (b *Backend) Moved(c Config) {
	if c.ID == "" {
		c.ID = b.config().ID
	}
	if c != b.config() {
		b.Reconnect(c)
	}
}

// send sends a request and returns its answer, if it's a good one.
func (b *Backend) send(ctx context.Context, method, path string, q url.Values, body io.Reader, size int64) (*http.Response, error) {
	r, err := b.request(ctx, method, path, q, body)
	if err != nil {
		return nil, err
	}
	if size > 0 {
		r.ContentLength = size
	}
	return checked(b.hc.Do(r))
}

// request makes a request about the account.
func (b *Backend) request(ctx context.Context, method, path string, q url.Values, body io.Reader) (*http.Request, error) {
	c := b.config()
	q.Set("account", c.Dir)
	r, err := c.request(ctx, method, path, q, body)
	if err != nil {
		return nil, err
	}
	r.Header.Set(wire.ClientHeader, b.id)
	if c.ID != "" {
		r.Header.Set(wire.AccountHeader, c.ID)
	}
	return r, nil
}

func checked(res *http.Response, err error) (*http.Response, error) {
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	var e struct{ Error string }
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if json.Unmarshal(data, &e) != nil || e.Error == "" {
		e.Error = "it answered " + res.Status
	}
	return nil, &callError{res.StatusCode, e.Error}
}

// call calls a method of the account's Backend there and returns its
// results. id names a call to do only once.
func (b *Backend) call(ctx context.Context, method, id string, args []byte) ([]byte, error) {
	q := url.Values{}
	if id != "" {
		q.Set("id", id)
	}
	res, err := b.send(ctx, http.MethodPost, "/v1/rpc/"+method, q, bytes.NewReader(args), int64(len(args)))
	if err != nil {
		var e *callError
		if !errors.As(err, &e) && ctx.Err() == nil {
			b.lost() // see whether the stream is still there
		}
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err == nil {
		b.mute.Store(false)
	}
	return data, err
}

// now calls a method and reads its results into out, waiting for it.
func (b *Backend) now(ctx context.Context, method string, args []any, out ...any) error {
	if !b.connected() {
		return errAway
	}
	data, err := wire.Args(args...)
	if err != nil {
		return err
	}
	if data, err = b.call(ctx, method, "", data); err != nil {
		return err
	}
	return wire.Results(data, out...)
}

// errAway is of a call while the other computer isn't reached.
var errAway = errors.New("The other computer isn't connected.")

// Reached reports whether the other computer is there.
func (b *Backend) Reached() bool { return b.connected() }

func (b *Backend) connected() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.up
}

// Computer names the other computer.
func (b *Backend) Computer() string {
	if c := b.config(); c.Computer != "" {
		return c.Computer
	}
	return "the other computer"
}

// Look asks a computer for its accounts.
func Look(ctx context.Context, address, token string) (*wire.Computer, error) {
	return accounts(ctx, address, token, http.MethodGet, "/v1/accounts", url.Values{})
}

// Manage changes a computer's accounts, and returns them: "mode" sets how
// the one with dir runs in the background there (wire.Account), "logout"
// unlinks it, and "add" adds one to link.
func Manage(ctx context.Context, address, token, what, dir string, mode int) (*wire.Computer, error) {
	return accounts(ctx, address, token, http.MethodPost, "/v1/accounts/"+what, url.Values{"account": {dir}, "mode": {strconv.Itoa(mode)}})
}

func accounts(ctx context.Context, address, token, method, path string, q url.Values) (*wire.Computer, error) {
	out := new(wire.Computer)
	if err := askComputer(ctx, address, token, method, path, q, out); err != nil {
		return nil, err
	}
	switch out.Proto {
	case 0:
		return nil, errNotOurs
	case wire.Proto:
		return out, nil
	}
	return nil, errOtherVersion
}

// Update asks a computer where the update of its app stands, once it began
// what (remote.Control.Update), "" for nothing.
func Update(ctx context.Context, address, token, what string) (*wire.Update, error) {
	method, path := http.MethodGet, "/v1/update"
	if what != "" {
		method, path = http.MethodPost, path+"/"+what
	}
	out := new(wire.Update)
	if err := askComputer(ctx, address, token, method, path, url.Values{}, out); err != nil {
		return nil, err
	}
	if out.Run == "" {
		return nil, errNotOurs
	}
	return out, nil
}

// askComputer asks a computer for something that isn't about one account,
// and reads its answer into out. Its errors are the user's to read.
func askComputer(ctx context.Context, address, token, method, path string, q url.Values, out any) error {
	c := Config{URL: address, Token: token}
	r, err := c.request(ctx, method, path, q, nil)
	if err != nil {
		return errors.New("That address isn't valid.")
	}
	hc := httpClient()
	defer hc.CloseIdleConnections()
	res, err := checked(hc.Do(r))
	var e *callError
	switch {
	case errors.As(err, &e) && e.code == http.StatusUnauthorized:
		return errors.New("The other computer didn't take that token.")
	case errors.As(err, &e) && (e.code == http.StatusNotFound || e.code == http.StatusMethodNotAllowed):
		return errors.New("The WazzapClients there is too old for this. Update it first.")
	case errors.As(err, &e):
		return fmt.Errorf("The other computer said: %s", e.msg)
	case err != nil:
		return errors.New("Couldn't reach the other computer. Check the address, and that its Smartwatch access is on.")
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil || wire.Unmarshal(data, out) != nil {
		return errNotOurs
	}
	return nil
}

var errNotOurs = errors.New("Something else than WazzapClients answered there.")

var errOtherVersion = errors.New("The two computers' versions of WazzapClients don't fit each other. Update both.")

// errOtherAccount is of another account linked in the place of this one.
var errOtherAccount = errors.New("another account is there")

// Start implements model.Backend.
func (b *Backend) Start(notify func()) {
	b.mu.Lock()
	b.notify = notify
	waiting := len(b.events) > 0
	b.mu.Unlock()
	if waiting {
		notify()
	}
	b.goWork(b.run)
	b.goWork(b.queue.run)
	b.goWork(b.queue.keep)
	b.goWork(b.media.run)
	b.goWork(b.posts.run)
	b.goWork(b.stay)
	b.goWork(b.bots.run)
	b.goWork(func() { b.prefs.run(b.ctx.Done()) })
}

// goWork runs f, which ends with b.ctx, on a goroutine Close waits for. It
// reports whether it does: not once it's closed.
func (b *Backend) goWork(f func()) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx.Err() != nil {
		return false
	}
	b.wg.Go(f)
	return true
}

// Poll implements model.Backend.
func (b *Backend) Poll() []model.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	evs := b.events
	b.events = nil
	return evs
}

func (b *Backend) emit(evs ...model.Event) {
	b.mu.Lock()
	b.events = append(b.events, evs...)
	f := b.notify
	b.mu.Unlock()
	if f != nil {
		f()
	}
}

func (b *Backend) notice(text string) { b.emit(model.NoticeEvent{Text: text}) }

// setConn tells the state of the connection: the account's with WhatsApp
// there, or this one's with the other computer.
func (b *Backend) setConn(e model.ConnEvent) {
	b.mu.Lock()
	if e.Me == "" {
		e.Me = b.conn.Me
	}
	if e.MeID == "" {
		e.MeID = b.conn.MeID
	}
	same := e == b.conn
	b.conn = e
	b.mu.Unlock()
	if !same {
		b.emit(e)
	}
}

// Close implements model.Backend.
func (b *Backend) Close() {
	b.mu.Lock() // goWork starts nothing after this
	b.end()
	b.mu.Unlock()
	b.wg.Wait()
	b.queue.save()
	b.prefs.save()
	b.hc.CloseIdleConnections()
}

// Retry implements model.Backend: the login screen's, for linking the
// account there, and to reach that computer now.
func (b *Backend) Retry() {
	if b.connected() {
		b.do("Retry")
		return
	}
	b.wakeRun()
}

func (b *Backend) wakeRun() {
	select {
	case b.nudge <- struct{}{}:
	default:
	}
}

// Logout implements model.Backend. The account stays linked on the other
// computer: only this one lets go of it.
func (b *Backend) Logout() {
	b.mu.Lock()
	b.end()
	b.mu.Unlock()
	b.setConn(model.ConnEvent{State: model.StateQRExpired})
}

// SetBackground implements model.Backgrounder.
func (b *Backend) SetBackground(on bool) {
	b.mu.Lock()
	changed := b.background != on
	b.background = on
	b.mu.Unlock()
	if changed {
		b.goWork(b.tellFront)
	}
}

// tellFront tells whether the account is in this computer's window: it
// shows as online then.
func (b *Backend) tellFront() {
	ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
	defer cancel()
	b.mu.Lock()
	on := b.background
	b.mu.Unlock()
	_ = b.now(ctx, "SetBackground", []any{on})
}

// PairPhone implements model.PhonePairer.
func (b *Backend) PairPhone(phone string) (code string, err error) {
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Minute)
	defer cancel()
	var failed error
	if err := b.now(ctx, "PairPhone", []any{phone}, &code, &failed); err != nil {
		return "", err
	}
	return code, failed
}

// lost ends the stream, which opens again if it can: something says the
// other computer is gone.
func (b *Backend) lost() {
	b.mu.Lock()
	stop := b.stop
	b.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// run keeps a stream of the account's events open.
func (b *Backend) run() {
	cursor, wait := "", retryMin
	for b.ctx.Err() == nil {
		began := time.Now()
		err := b.stream(&cursor)
		b.mu.Lock()
		b.up, b.stop = false, nil
		b.mu.Unlock()
		if b.ctx.Err() != nil {
			return
		}
		b.queue.save() // what was on its way when the connection dropped
		// The others may be as dead, and the next stream would take one.
		b.hc.CloseIdleConnections()
		var e *callError
		state := model.ConnEvent{State: model.StateOffline}
		switch {
		case errors.Is(err, errOtherVersion):
			state = model.ConnEvent{State: model.StateError, Err: err.Error()}
		case errors.As(err, &e) && e.code == http.StatusUnauthorized:
			state = model.ConnEvent{State: model.StateError, Err: "Its token on " + b.Computer() + " changed. Connect to that computer again with the new one."}
		case errors.As(err, &e) && e.code == http.StatusNotFound, errors.Is(err, errOtherAccount):
			state = model.ConnEvent{State: model.StateError, Err: "This account isn't on " + b.Computer() + " any more."}
		}
		b.setConn(state)
		if time.Since(began) > retryMax {
			wait = retryMin // it had worked
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-b.nudge:
		case <-b.ctx.Done():
		}
		t.Stop()
		wait = min(wait*2, retryMax)
	}
}

// stayEach is how often this computer says it's still there while a stream is
// open. The other one takes it for gone after three times that.
const stayEach = 15 * time.Second

func (b *Backend) stay() {
	t := time.NewTicker(stayEach)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-b.ctx.Done():
			return
		}
		if !b.connected() {
			continue
		}
		ctx, cancel := b.living(stayEach)
		if res, err := b.send(ctx, http.MethodGet, "/v1/here", url.Values{}, nil, 0); err == nil {
			res.Body.Close()
		}
		cancel()
	}
}

// stream reads events until the stream ends. cursor is where it goes on.
func (b *Backend) stream(cursor *string) error {
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	b.mu.Lock()
	b.stop, b.live = cancel, ctx
	b.mu.Unlock()
	quiet := time.AfterFunc(quietMax, cancel)
	defer quiet.Stop()
	res, err := b.send(ctx, http.MethodGet, "/v1/stream", url.Values{"cursor": {*cursor}}, nil, 0)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	r := bufio.NewReaderSize(res.Body, 64<<10)
	for {
		data, err := r.ReadBytes('\n')
		if err != nil {
			return err
		}
		quiet.Reset(quietMax)
		var l wire.Line
		if err := wire.Unmarshal(data, &l); err != nil {
			return err
		}
		if l.Hello != nil {
			if l.Hello.Proto != wire.Proto {
				return errOtherVersion
			}
			if !b.itsID(l.Hello.ID) {
				return errOtherAccount
			}
			b.hello(l.Hello)
			*cursor = l.Hello.Cursor
			continue
		}
		if !b.itsID(l.ID) { // before the event: linked, it's known which one it is
			return errOtherAccount
		}
		b.line(l)
		if l.Cursor != "" {
			*cursor = l.Cursor
		}
	}
}

// itsID takes in which account the other computer has in this one's place, ""
// when it doesn't say, and reports whether it's still the same one. The first
// one linked is.
func (b *Backend) itsID(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cfg.ID == "" {
		b.cfg.ID = id
	}
	return id == "" || id == b.cfg.ID
}

// sharedPrefs takes in the preferences the other computer has.
func (b *Backend) sharedPrefs(m map[string]string) {
	changed := false
	for k, v := range m {
		changed = changed || b.prefs.get(k) != v
		b.prefs.set(k, v)
	}
	if changed {
		b.emit(model.PrefsEvent{})
	}
}

// hello begins a stream.
func (b *Backend) hello(h *wire.Hello) {
	ps := make(map[string]string, len(wire.SharedPrefs))
	for _, k := range wire.SharedPrefs {
		if !b.queue.setting(k) { // else it changed here meanwhile
			ps[k] = h.Prefs[k] // one left out isn't set there (any more)
		}
	}
	b.sharedPrefs(ps)
	b.mu.Lock()
	b.up = true
	bg := b.background
	missed := b.missed
	b.missed = map[string]bool{}
	b.mu.Unlock()
	if h.Reset {
		// Before the state: what's read from here on is new.
		b.cache.stale(nil)
	}
	if !bg {
		b.goWork(b.tellFront)
		b.bots.touch()
		b.ahead("", "Account", "ChatLock", "Lists", "Statuses", "Channels", "Communities", "Contacts")
	}
	b.setConn(h.Conn)
	b.emit(h.Sync, h.CatchUp)
	b.queue.wake()
	b.media.wake()
	b.posts.wake()
	b.bots.kick()
	if h.Reset {
		b.goWork(b.listen)
		b.goWork(b.reload)
		return
	}
	b.askOwed()
	for id := range missed {
		b.emit(model.MessagesEvent{ChatID: id}, model.OlderEvent{ChatID: id})
	}
}

// living is a context that ends with the stream open now, or after d.
func (b *Backend) living(d time.Duration) (context.Context, context.CancelFunc) {
	b.mu.Lock()
	ctx := b.live
	b.mu.Unlock()
	return context.WithTimeout(ctx, d)
}

// reload has the window read again all it shows.
func (b *Backend) reload() {
	var ts []model.Transfer
	ctx, cancel := context.WithTimeout(b.ctx, callMax)
	defer cancel()
	if b.now(ctx, "Transfers", nil, &ts) == nil {
		// Not with b.mu held: the media take theirs first.
		busy := b.media.moving()
		b.mu.Lock()
		for k := range b.transfers {
			if !busy[k] {
				delete(b.transfers, k)
			}
		}
		for _, t := range ts {
			b.transfers[t.ChatID+"/"+t.MsgID] = t
		}
		b.mu.Unlock()
	}
	b.tellChats()
	for _, e := range []model.Event{model.AccountEvent{}, model.ListsEvent{}, model.StatusEvent{}, model.ChannelsEvent{},
		model.CommunitiesEvent{}, model.ChatLockEvent{}, model.StickersEvent{}} {
		b.announce(e)
	}
	for _, chat := range b.cache.chats("Page") {
		b.announce(model.MessagesEvent{ChatID: chat})
	}
	for _, chat := range b.cache.chats("Info") {
		b.announce(model.InfoEvent{ChatID: chat})
	}
	for _, chat := range b.cache.chats("SharedTheme") {
		b.announce(model.ChatThemeEvent{ChatID: chat})
		break // it's read again for every chat
	}
	for _, chat := range b.cache.chats("Scheduled") {
		b.announce(model.ScheduledEvent{ChatID: chat})
	}
}

// line takes in a line of the stream.
func (b *Backend) line(l wire.Line) {
	switch {
	case l.Pref != nil:
		if b.queue.setting(l.Pref.Key) {
			return // of before it changed here
		}
		b.sharedPrefs(map[string]string{l.Pref.Key: l.Pref.Value})
		return
	case l.Chats:
		b.tellChats()
		return
	case l.Type == "":
		return
	}
	ev, err := wire.DecodeEvent(l)
	if err != nil || ev == nil {
		return // of a version that knows more
	}
	switch e := ev.(type) {
	case model.ConnEvent:
		if e.State == model.StateOnline {
			// Asked while WhatsApp wasn't connected there, an info is what
			// was kept: the next one asked for is fetched.
			b.cache.stale([]string{"Info"})
		}
		b.setConn(e)
		return
	case model.MessageEvent:
		if e.Msg == nil {
			return
		}
		b.queue.arrived(e.Msg.ID)
		b.cache.staleChat("Page", e.Msg.ChatID)
		b.cache.changed(*e.Msg)
	case model.ReceiptEvent:
		b.cache.staleChat("Page", e.ChatID)
		b.cache.receipts(e)
	case model.DeletedEvent:
		b.cache.staleChat("Page", e.ChatID)
	case model.LabelEvent:
		b.cache.staleChat("Info", e.ChatID)
	case model.ChatEvent:
		if e.Chat == nil {
			return
		}
		b.cache.stale([]string{"Chats"})
		b.cache.staleChat("Page", e.Chat.ID)
		if !e.Chat.IsGroup {
			b.cache.staleChat("Info", e.Chat.ID) // its timer
		}
	case model.AvatarEvent:
		b.media.dropAvatar(e.ID)
	case model.BotsEvent:
		b.bots.kick() // told once they're here
		return
	case model.TransferEvent:
		if e.End && b.media.moving()[e.ChatID+"/"+e.MsgID] {
			return // the other computer has it; it's on its way here
		}
		b.transfer(e)
		return
	case model.MediaEvent:
		if b.media.arrived(e) {
			return // it's on its way here still
		}
	default:
		if len(announced(ev)) > 0 {
			b.announce(ev)
			return
		}
	}
	b.emit(ev)
}

// transfer keeps and tells how far a file has got.
func (b *Backend) transfer(e model.TransferEvent) {
	k := e.ChatID + "/" + e.MsgID
	b.mu.Lock()
	if e.End {
		delete(b.transfers, k)
	} else {
		b.transfers[k] = e.Transfer
	}
	b.mu.Unlock()
	b.emit(e)
}

// Transfers implements model.Backend.
func (b *Backend) Transfers() []model.Transfer {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]model.Transfer, 0, len(b.transfers))
	for _, t := range b.transfers {
		out = append(out, t)
	}
	slices.SortFunc(out, func(x, y model.Transfer) int { return strings.Compare(x.MsgID, y.MsgID) })
	return out
}
