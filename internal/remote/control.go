package remote

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// WazzapClients on another computer uses this one's accounts through the
// same server and token as the watch, as if they were its own: its
// model.Backend (package client) is this one's over the network.
//
//	GET  /v1/accounts                       this computer and its accounts
//	POST /v1/accounts/mode?account=<dir>&mode=<n>, /logout?account=<dir>, /add
//	                                        changes them, and answers like the above
//	POST /v1/rpc/<method>?account=<dir>&id=<n>  calls a method of the account's Backend
//	GET  /v1/stream?account=<dir>&cursor=<c>    its events, a line each, as they come
//	PUT  /v1/files?name=<name>              puts a file here, for a call to name its path
//	GET  /v1/files?path=<path>              reads one that a call named
//
// Whoever has the token has the accounts, wholly: there's nothing a call
// is refused. See package wire for what goes over.

// Control is the app as the computers that use its accounts see it. Its
// methods are called inside Options.Do only, on the UI goroutine. Accounts
// are named by their Dir (package accounts).
type Control interface {
	// Accounts lists the accounts, the open one first.
	Accounts() []wire.Account
	// Account is the backend of an account, nil while it isn't running,
	// and what it's at.
	Account(dir string) (model.Backend, wire.Hello)
	// Use says that some computer uses an account, or that none does any
	// more: it runs meanwhile, whatever its background mode.
	Use(dir string, on bool)
	// Front says whether some computer has it in its window: it shows as
	// online then, as when it's open here.
	Front(dir string, on bool)
	// Sent and Read are Host's, for any account.
	Sent(dir string, m *model.Message)
	Read(dir, chatID string)
	// Changed says that a preference of it changed from elsewhere.
	Changed(dir, key string)
	// SetMode sets an account's Background (wire.Account).
	SetMode(dir string, mode int)
	// Logout unlinks an account from WhatsApp here, and takes it off the
	// list if there are others.
	Logout(dir string)
	// Add adds an account, not linked yet, and opens it, for the other
	// computer to link. It returns its Dir.
	Add() (dir string, err error)
	// Update is where the update of the app here stands, once it began what
	// was asked: to "check" for a newer release, to "install" the one found
	// and restart, to "restart" into one that is in place, or to update
	// by itself from now on ("auto") or not ("manual"). "" only asks.
	Update(what string) wire.Update
}

const (
	// pulse is how often a stream says it's alive.
	pulse = 10 * time.Second
	// useGrace is how long an account stays in use once its last stream
	// ended: a computer that lost its connection comes back.
	useGrace = time.Minute
	// bodyMax is the largest call, without its files.
	bodyMax = 64 << 20
	// filesKept is how long a file put here stays.
	filesKept = 24 * time.Hour
	// calledKept is how many answers are kept for calls sent again.
	calledKept = 256
)

// control is the server's part for other computers.
type control struct {
	mu     sync.Mutex
	hubs   map[string]*hub // by account
	called map[string]*called
	order  []string
	kept   int // the calls in callsFile
}

// called is a call and its answer, for the client asking again when the
// answer didn't reach it.
type called struct {
	done chan struct{}
	code int
	body []byte
}

func (s *Server) controlRoutes(mux *http.ServeMux) {
	s.ctl.hubs, s.ctl.called = map[string]*hub{}, map[string]*called{}
	mux.HandleFunc("GET /v1/accounts", s.auth(s.accounts))
	mux.HandleFunc("POST /v1/accounts/{what}", s.auth(s.manage))
	mux.HandleFunc("GET /v1/update", s.auth(s.update))
	mux.HandleFunc("POST /v1/update/{what}", s.auth(s.update))
	mux.HandleFunc("POST /v1/rpc/{method}", s.auth(s.rpc))
	mux.HandleFunc("GET /v1/stream", s.auth(s.stream))
	mux.HandleFunc("GET /v1/here", s.auth(s.here))
	mux.HandleFunc("PUT /v1/files", s.auth(s.putFile))
	mux.HandleFunc("GET /v1/files", s.auth(s.getFile))
}

// AccountEvent passes on an event of an account's backend to the computers
// that use it. Call it on the UI goroutine.
func (s *Server) AccountEvent(dir string, b model.Backend, e model.Event) {
	if h := s.hub(dir); h != nil {
		id := ""
		if c, ok := e.(model.ConnEvent); ok && c.State.LoggedIn() {
			id = s.accountID(dir)
		}
		h.event(b, e, id)
	}
}

// accountID is an account's own JID, "" while it isn't linked. Call it on the
// UI goroutine.
func (s *Server) accountID(dir string) string {
	for _, a := range s.o.Control.Accounts() {
		if a.Dir == dir {
			return a.ID
		}
	}
	return ""
}

// AccountOpened says that an account's backend was opened anew. Call it on
// the UI goroutine.
func (s *Server) AccountOpened(dir string) {
	if h := s.hub(dir); h != nil {
		h.restart()
	}
}

// errPanicked is of a call that broke here.
var errPanicked = errors.New("the app there couldn't do that")

// do runs f on the UI goroutine and waits for it. Unlike Options.Do, f
// doesn't run any more once it returned an error: a call that's asked again
// then isn't done twice.
func (s *Server) do(f func()) error {
	var mu sync.Mutex
	var over, ran, done bool
	err := s.o.Do(func() {
		mu.Lock()
		defer mu.Unlock()
		if over {
			return
		}
		ran = true
		f()
		done = true
	})
	if err == nil {
		return nil
	}
	mu.Lock() // f may be running still
	defer mu.Unlock()
	over = true
	switch {
	case done:
		return nil
	case ran:
		return errPanicked
	}
	return errBusy
}

// undone is the answer of a call whose do failed.
func undone(err error) (int, []byte) {
	if errors.Is(err, errPanicked) {
		return failure(http.StatusInternalServerError, err)
	}
	return failure(http.StatusServiceUnavailable, err)
}

func (s *Server) hub(dir string) *hub {
	s.ctl.mu.Lock()
	defer s.ctl.mu.Unlock()
	return s.ctl.hubs[dir]
}

func (s *Server) accounts(w http.ResponseWriter, r *http.Request) { s.answerAccounts(w, r, "") }

func (s *Server) answerAccounts(w http.ResponseWriter, r *http.Request, added string) {
	host, _ := os.Hostname()
	c := wire.Computer{Proto: wire.Proto, Name: host, Version: s.o.Version, Added: added}
	if err := s.do(func() { c.Accounts = s.o.Control.Accounts() }); err != nil {
		fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	answer(w, r, http.StatusOK, c)
}

// manage changes the accounts here.
func (s *Server) manage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dir, added := q.Get("account"), ""
	var f func() error
	switch r.PathValue("what") {
	case "mode":
		m, err := strconv.Atoi(q.Get("mode"))
		if err != nil {
			fail(w, http.StatusBadRequest, "that isn't a mode")
			return
		}
		f = func() error { s.o.Control.SetMode(dir, m); return nil }
	case "logout":
		f = func() error { s.o.Control.Logout(dir); return nil }
	case "add":
		f = func() (err error) { added, err = s.o.Control.Add(); return err }
	default:
		fail(w, http.StatusNotFound, "the version there can't do that")
		return
	}
	var bad error
	if err := s.do(func() { bad = f() }); err != nil {
		fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if bad != nil {
		fail(w, http.StatusBadRequest, bad.Error())
		return
	}
	// It opens there first: until then it isn't one of the accounts.
	for end := time.Now().Add(10 * time.Second); r.PathValue("what") == "add" && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		there := false
		if s.do(func() {
			there = slices.ContainsFunc(s.o.Control.Accounts(), func(a wire.Account) bool { return a.Dir == added })
		}) == nil && there {
			break
		}
	}
	s.answerAccounts(w, r, added)
}

// answer writes v as package wire does.
func answer(w http.ResponseWriter, r *http.Request, code int, v any) {
	data, err := wire.Marshal(v)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	send(w, r, code, data)
}

// send writes a JSON answer, compressed when it's worth it.
func send(w http.ResponseWriter, r *http.Request, code int, data []byte) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	if len(data) < 1<<10 || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.WriteHeader(code)
		_, _ = w.Write(data)
		return
	}
	h.Set("Content-Encoding", "gzip")
	w.WriteHeader(code)
	z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	_, _ = z.Write(data)
	_ = z.Close()
}

// method is a method of model.Backend that can be called from elsewhere.
type method struct {
	index int // of the interface's
	in    []reflect.Type
}

var backendType = reflect.TypeFor[model.Backend]()

// methods are those called as they are, by name. The others either belong
// to the app here (Start, Poll, Close) or need a way of their own (calls).
var methods = func() map[string]method {
	ms := map[string]method{}
next:
	for i := range backendType.NumMethod() {
		m := backendType.Method(i)
		if _, own := calls[m.Name]; own || m.Name == "Start" || m.Name == "Poll" || m.Name == "Close" {
			continue
		}
		x := method{index: i}
		for j := range m.Type.NumIn() {
			t := m.Type.In(j)
			if k := t.Kind(); k == reflect.Func || k == reflect.Chan || k == reflect.Interface {
				continue next
			}
			x.in = append(x.in, t)
		}
		ms[m.Name] = x
	}
	return ms
}()

// anywhere are the methods that don't need the UI goroutine, since the app
// calls them from others itself, so they don't hold up its window: those
// that are safe with any backend, and with whenAsync those that only read,
// safe with one whose pages are (Backend.PagesAsync).
var (
	anywhere = []string{"Avatar", "AvatarKnown", "MediaData", "ProfilePhoto", "CheckLockCode",
		"Snippets", "Snippet", "SaveSnippet", "SaveMessageSnippet", "DeleteSnippet", "MessagePayload", "ExportMessagePayload"}
	whenAsync = []string{"Chats", "Messages", "MessagesBefore", "MessagesFrom", "FirstUnread", "UnreadMentions", "Lists", "Statuses", "Channels", "SuggestedChannels",
		"Communities", "Transfers"}
)

// call is a call under way.
type call struct {
	s    *Server
	r    *http.Request
	dir  string
	b    model.Backend
	args []jsontext.Value
}

// calls are the methods that need a way of their own. They run off the UI
// goroutine.
var calls map[string]func(c *call) ([]any, error)

// ownCalls are those that aren't of model.Backend (bots.go).
var ownCalls = map[string]func(c *call) ([]any, error){}

func init() {
	calls = map[string]func(c *call) ([]any, error){
		"WhenSent":      (*call).whenSent,
		"SendWhisper":   (*call).whisper,
		"ScriptCall":    (*call).script,
		"PairPhone":     (*call).pairPhone,
		"SetBackground": (*call).setBackground,
		"Open":          (*call).open,
		"Page":          (*call).page,
	}
	for name := range calls {
		delete(methods, name)
	}
}

// sends are the calls that send or make something, which must neither be
// done twice nor before the account is connected, when they'd fail.
var sends = []string{"Send", "SendFile", "SendSticker", "SendNewSticker", "SendContacts", "SendInteractive", "SendPoll", "SendEvent",
	"PressButton", "SendSnippet", "SendPayload", "SendWhisper", "Forward", "SendReply", "Schedule", "ScheduleFile", "PostStatus",
	"ReshareStatus", "NewAlbum", "CreateGroup", "CreateChannel", "CreateList", "ManageGroup", "React", "ReactSticker", "AddPollOption", "VotePoll", "Edit", "Delete"}

// holdMax is the longest those wait for an account that isn't connected to
// WhatsApp, which it mostly is again soon. After it they fail, as they do
// here: the client's other calls wait behind them, and this computer may have
// no network.
const holdMax = 30 * time.Second

// keptCall is the answer of one of sends in the file that keeps the last
// of them: a client asks again after the app here restarted too.
type keptCall struct {
	Key  string
	Body jsontext.Value
}

func (s *Server) callsFile() string { return filepath.Join(filepath.Dir(s.files()), "remote-calls") }

func (s *Server) keepCall(key string, body []byte) {
	data, err := wire.Marshal(keptCall{key, body})
	if err != nil {
		return
	}
	s.ctl.mu.Lock()
	defer s.ctl.mu.Unlock()
	f, err := os.OpenFile(s.callsFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(data, '\n'))
	_ = f.Close()
	if s.ctl.kept++; s.ctl.kept > 2*calledKept {
		s.trimCalls()
	}
}

// trimCalls writes the file of the calls kept anew without the oldest, and
// returns the others.
func (s *Server) trimCalls() [][]byte {
	data, err := os.ReadFile(s.callsFile())
	if err != nil {
		return nil
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	lines = lines[max(0, len(lines)-calledKept/2):]
	s.ctl.kept = len(lines)
	part := s.callsFile() + ".new"
	if os.WriteFile(part, append(bytes.Join(lines, []byte("\n")), '\n'), 0o600) != nil || os.Rename(part, s.callsFile()) != nil {
		_ = os.Remove(part)
	}
	return lines
}

// loadCalls reads the calls kept.
func (s *Server) loadCalls() {
	lines := s.trimCalls()
	done := make(chan struct{})
	close(done)
	for _, l := range lines {
		var k keptCall
		if wire.Unmarshal(l, &k) == nil && s.ctl.called[k.Key] == nil {
			s.ctl.called[k.Key] = &called{done: done, code: http.StatusOK, body: k.Body}
			s.ctl.order = append(s.ctl.order, k.Key)
		}
	}
}

// errNotRunning is of an account whose backend isn't open (yet).
var errNotRunning = errors.New("the account is still opening there")

func (s *Server) rpc(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(5 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(time.Hour)) // send sets it again
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bodyMax))
	if err != nil {
		fail(w, http.StatusBadRequest, "couldn't read the call: "+err.Error())
		return
	}
	// A call that's done once only has an ID: asked again, since its answer
	// didn't arrive, it gets the answer it had.
	key := r.URL.Query().Get("id")
	if key == "" {
		code, data := s.run(r, body)
		send(w, r, code, data)
		return
	}
	key = r.Header.Get(wire.ClientHeader) + "/" + key
	ctl := &s.ctl
	ctl.mu.Lock()
	c := ctl.called[key]
	first := c == nil
	if first {
		c = &called{done: make(chan struct{})}
		ctl.called[key] = c
		ctl.order = append(ctl.order, key)
		if len(ctl.order) > calledKept {
			delete(ctl.called, ctl.order[0])
			ctl.order = ctl.order[1:]
		}
	}
	ctl.mu.Unlock()
	if first {
		// It goes on when the client is lost, which asks again.
		r := r.WithContext(context.WithoutCancel(r.Context()))
		go func() {
			defer close(c.done)
			defer func() {
				if e := recover(); e != nil {
					log.Printf("remote call %s panicked: %v", r.PathValue("method"), e)
					c.code, c.body = failure(http.StatusInternalServerError, errPanicked)
				}
			}()
			c.code, c.body = s.run(r, body)
			if c.code == http.StatusOK && slices.Contains(sends, r.PathValue("method")) {
				s.keepCall(key, c.body)
			}
			if c.code == http.StatusServiceUnavailable {
				// It wasn't done: asking again does it.
				ctl.mu.Lock()
				delete(ctl.called, key)
				if i := slices.Index(ctl.order, key); i >= 0 {
					ctl.order = slices.Delete(ctl.order, i, i+1)
				}
				ctl.mu.Unlock()
			}
		}()
	}
	select {
	case <-c.done:
		send(w, r, c.code, c.body)
	case <-r.Context().Done():
	}
}

// errOther is of a call for an account that isn't the one here any more.
var errOther = errors.New("another account is linked there now")

// failure is the answer of a call that wasn't done.
func failure(code int, err error) (int, []byte) {
	data, _ := wire.Marshal(map[string]string{"error": err.Error()})
	return code, data
}

// run does a call and returns its answer.
func (s *Server) run(r *http.Request, body []byte) (int, []byte) {
	name := r.PathValue("method")
	c := &call{s: s, r: r, dir: r.URL.Query().Get("account")}
	if err := wire.Unmarshal(body, &c.args); err != nil {
		return failure(http.StatusBadRequest, err)
	}
	early, other := false, false
	if err := s.do(func() {
		is, want := s.accountID(c.dir), r.Header.Get(wire.AccountHeader)
		if other = is != "" && want != "" && is != want; other {
			return
		}
		h := s.hub(c.dir)
		if h != nil && name != "BotState" { // which is asked all the time
			h.asked = time.Now()
		}
		var at wire.Hello
		c.b, at = s.o.Control.Account(c.dir)
		if at.Conn.State != model.StateConnecting && at.Conn.State != model.StateOffline {
			if h != nil {
				h.held = time.Time{}
			}
		} else if h != nil && r.URL.Query().Get("id") != "" && slices.Contains(sends, name) {
			if h.held.IsZero() {
				h.held = time.Now()
			}
			early = time.Since(h.held) < holdMax
		}
	}); err != nil {
		return undone(err)
	}
	if other {
		// Not done, and not to be: the client's stream tells it too.
		return failure(http.StatusServiceUnavailable, errOther)
	}
	if c.b == nil {
		return failure(http.StatusServiceUnavailable, errNotRunning)
	}
	if early {
		// WhatsApp would take nothing yet: the client's queue asks again.
		return failure(http.StatusServiceUnavailable, errNotRunning)
	}
	own := calls[name]
	if own == nil {
		own = ownCalls[name]
	}
	if own != nil {
		out, err := own(c)
		if errors.Is(err, errBusy) || errors.Is(err, errPanicked) {
			return undone(err)
		}
		if err != nil {
			return failure(http.StatusBadRequest, err)
		}
		data, err := wire.Marshal(out)
		if err != nil {
			return failure(http.StatusInternalServerError, err)
		}
		return http.StatusOK, data
	}
	m, ok := methods[name]
	if !ok {
		return failure(http.StatusNotFound, fmt.Errorf("the version there has no %s", name))
	}
	in := make([]reflect.Value, len(m.in))
	for i, t := range m.in {
		p := reflect.New(t)
		if i < len(c.args) {
			if err := wire.Unmarshal(c.args[i], p.Interface()); err != nil {
				return failure(http.StatusBadRequest, fmt.Errorf("%s: %w", name, err))
			}
		}
		in[i] = p.Elem()
	}
	var data []byte
	var err error
	do := func(b model.Backend) {
		if m := sentAlready(b, name, in); m != nil {
			data, err = wire.Marshal([]any{m})
			return
		}
		f := reflect.ValueOf(&b).Elem().Method(m.index)
		var res []reflect.Value
		if f.Type().IsVariadic() {
			res = f.CallSlice(in)
		} else {
			res = f.Call(in)
		}
		out := make([]any, len(res))
		for i, v := range res {
			out[i] = v.Interface()
			if v.Type() == reflect.TypeFor[error]() {
				e, _ := out[i].(error)
				out[i] = wire.ErrorText(e)
			}
		}
		// Here: what it returned may be the backend's own, which only this
		// goroutine may read.
		data, err = wire.Marshal(out)
	}
	if slices.Contains(anywhere, name) || slices.Contains(whenAsync, name) && c.b.PagesAsync() {
		do(c.b)
	} else if e := s.do(func() {
		// Its backend may be another by now.
		if c.b, _ = s.o.Control.Account(c.dir); c.b == nil {
			err = errNotRunning
			return
		}
		do(c.b)
		c.after(name, in, data)
	}); e != nil {
		return undone(e)
	}
	switch {
	case errors.Is(err, errNotRunning):
		return failure(http.StatusServiceUnavailable, err)
	case err != nil:
		return failure(http.StatusInternalServerError, err)
	}
	return http.StatusOK, data
}

// sentAlready is the message a Send or SendFile is to send, if it was sent
// before: a client that quit before it got the answer asks again.
func sentAlready(b model.Backend, name string, in []reflect.Value) *model.Message {
	if name != "Send" && name != "SendFile" {
		return nil
	}
	chat, d := in[0].String(), in[len(in)-1].Interface().(model.Draft)
	if d.ID == "" {
		return nil
	}
	if ms := b.MessagesFrom(chat, d.ID, 1); len(ms) > 0 && ms[0].ID == d.ID {
		return ms[0]
	}
	return nil
}

// page reads some of a chat's messages with what the app here made of
// them, their transcripts and translations, which are asked for one by one
// otherwise: the newest ("last"), or those before or from a message
// ("before", "from").
func (c *call) page() ([]any, error) {
	var which, chat, id string
	var limit int
	if err := errors.Join(c.arg(0, &which), c.arg(1, &chat), c.arg(2, &id), c.arg(3, &limit)); err != nil {
		return nil, err
	}
	var data jsontext.Value
	var err error
	read := func() {
		var ms []*model.Message
		switch which {
		case "before":
			ms = c.b.MessagesBefore(chat, id, limit)
		case "from":
			ms = c.b.MessagesFrom(chat, id, limit)
		default:
			ms = c.b.Messages(chat, limit)
		}
		said, texts := map[string]*model.Transcript{}, map[string]*model.Translation{}
		for _, m := range ms {
			if m.Media == model.MediaVoice {
				if t := c.b.Transcript(chat, m.ID); t != nil {
					said[m.ID] = t
				}
			}
			if m.Text != "" {
				if t := c.b.Translation(chat, m.ID); t != nil {
					texts[m.ID] = t
				}
			}
		}
		data, err = wire.Marshal([]any{ms, said, texts})
	}
	if c.b.PagesAsync() {
		read()
	} else if e := c.s.do(read); e != nil {
		return nil, e
	}
	return []any{data}, err
}

// after tells the app here what a call did, on the UI goroutine.
func (c *call) after(name string, in []reflect.Value, data []byte) {
	ctl := c.s.o.Control
	switch name {
	case "Send", "SendFile", "SendSticker", "SendNewSticker", "SendContacts", "SendInteractive", "SendPoll", "SendEvent", "PressButton",
		"SendSnippet":
		var m *model.Message
		if wire.Results(data, &m) == nil && m != nil {
			ctl.Sent(c.dir, m)
			if name == "SendFile" {
				c.dropFile(m, in[1].Interface().(model.Attachment).Path)
			}
		}
	case "SendPayload":
		var m *model.Message
		var shown bool
		if wire.Results(data, &m, &shown) == nil && m != nil && shown {
			ctl.Sent(c.dir, m)
		}
	case "SetPref":
		ctl.Changed(c.dir, in[0].String())
		if h := c.s.hub(c.dir); h != nil {
			h.sharePrefs(c.b)
		}
	}
}

// dropFile deletes a file put here once the message it went with is sent.
func (c *call) dropFile(m *model.Message, path string) {
	dir := filepath.Dir(path)
	if filepath.Dir(dir) != c.s.files() {
		return
	}
	c.b.WhenSent(m.ChatID, m.ID, func(error) { _ = os.RemoveAll(dir) })
}

// arg reads an argument.
func (c *call) arg(i int, p any) error {
	if i >= len(c.args) {
		return errors.New("an argument is missing")
	}
	return wire.Unmarshal(c.args[i], p)
}

func (c *call) whenSent() ([]any, error) {
	var chat, id string
	if err := errors.Join(c.arg(0, &chat), c.arg(1, &id)); err != nil {
		return nil, err
	}
	went := make(chan error, 1)
	if err := c.s.do(func() { c.b.WhenSent(chat, id, func(err error) { went <- err }) }); err != nil {
		return nil, err
	}
	select {
	case err := <-went:
		return []any{wire.ErrorText(err)}, nil
	case <-c.r.Context().Done():
		return nil, c.r.Context().Err()
	}
}

func (c *call) whisper() ([]any, error) {
	var w model.Whisper
	if err := c.arg(0, &w); err != nil {
		return nil, err
	}
	var done <-chan error
	if err := c.s.do(func() { done = c.b.SendWhisper(w) }); err != nil {
		return nil, err
	}
	return []any{wire.ErrorText(<-done)}, nil
}

func (c *call) script() ([]any, error) {
	var name string
	if err := c.arg(0, &name); err != nil {
		return nil, err
	}
	if len(c.args) < 2 {
		return nil, errors.New("an argument is missing")
	}
	v, err := wire.UnmarshalAny(c.args[1])
	if err != nil {
		return nil, err
	}
	args, _ := v.([]any)
	if name == "listen" {
		if err := c.s.do(func() {
			if h := c.s.hub(c.dir); h != nil {
				h.script = true
			}
		}); err != nil {
			return nil, err
		}
	}
	res, err := c.b.ScriptCall(c.r.Context(), name, args)
	out, bad := wire.MarshalAny(res)
	if bad != nil {
		return nil, bad
	}
	return []any{out, wire.ErrorText(err)}, nil
}

func (c *call) pairPhone() ([]any, error) {
	var phone string
	if err := c.arg(0, &phone); err != nil {
		return nil, err
	}
	p, ok := c.b.(model.PhonePairer)
	if !ok {
		return nil, errors.New("this account can't link with a phone number")
	}
	code, err := p.PairPhone(phone)
	return []any{code, wire.ErrorText(err)}, nil
}

// setBackground says whether the client has the account in its window.
func (c *call) setBackground() ([]any, error) {
	var on bool
	if err := c.arg(0, &on); err != nil {
		return nil, err
	}
	return []any{}, c.s.do(func() {
		h, client := c.s.hub(c.dir), c.r.Header.Get(wire.ClientHeader)
		if h == nil {
			return
		}
		c.s.ctl.mu.Lock()
		there := h.clients[client] > 0
		c.s.ctl.mu.Unlock()
		if on || there { // else it left before this came
			c.s.front(c.dir, h, client, !on)
		}
	})
}

// front notes whether a client has an account in its window. It runs on
// the UI goroutine.
func (s *Server) front(dir string, h *hub, client string, on bool) {
	was := len(h.fronts) > 0
	if on {
		h.fronts[client] = true
	} else {
		delete(h.fronts, client)
	}
	if now := len(h.fronts) > 0; now != was {
		s.o.Control.Front(dir, now)
	}
}

func (c *call) open() ([]any, error) {
	var chat string
	if err := c.arg(0, &chat); err != nil {
		return nil, err
	}
	return []any{}, c.s.do(func() { c.s.o.Control.Read(c.dir, chat) })
}

// stream sends an account's events as they come.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	dir, cursor := r.URL.Query().Get("account"), r.URL.Query().Get("cursor")
	client := r.Header.Get(wire.ClientHeader)
	var h *hub
	var hello wire.Hello
	enter := func() {
		as := s.o.Control.Accounts()
		at := slices.IndexFunc(as, func(a wire.Account) bool { return a.Dir == dir })
		if at < 0 {
			return
		}
		h = s.join(dir, client)
		s.o.Control.Use(dir, true)
		var b model.Backend
		b, hello = s.o.Control.Account(dir)
		hello.ID = as[at].ID
		h.sharePrefs(b)
		hello.Proto, hello.Prefs = wire.Proto, h.prefs
		if _, _, ok := h.next(canceled, cursor, 0); ok {
			hello.Cursor = cursor
		} else {
			hello.Cursor, hello.Reset = h.cursor(), true
		}
	}
	var first []byte
	if err := s.do(func() {
		if enter(); h != nil {
			first, _ = wire.Marshal(wire.Line{Hello: &hello})
		}
	}); err != nil {
		if h != nil {
			s.leave(dir, h, client)
		}
		fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if h == nil {
		fail(w, http.StatusNotFound, "that account isn't on this computer any more")
		return
	}
	defer s.leave(dir, h, client)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	s.mu.Lock()
	retoken, token := s.retoken, s.token
	s.mu.Unlock()
	if got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
		fail(w, http.StatusUnauthorized, "that isn't the token any more") // it changed since auth
		return
	}
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-retoken:
			cancel() // it comes back with the new one, or is told
		case <-ctx.Done():
		}
	}()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	write := func(data []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(2 * pulse))
		_, err := w.Write(append(data, '\n'))
		return err == nil
	}
	if !write(first) || rc.Flush() != nil {
		return
	}
	cursor = hello.Cursor
	for ctx.Err() == nil {
		if s.silent(client) {
			return
		}
		ls, next, ok := h.next(ctx, cursor, min(pulse, silentMax))
		if !ok {
			return // it comes back, and is told to read everything again
		}
		if len(ls) == 0 {
			gone := false
			if err := s.do(func() {
				b, _ := s.o.Control.Account(dir)
				h.sharePrefs(b)
				gone = !slices.ContainsFunc(s.o.Control.Accounts(), func(a wire.Account) bool { return a.Dir == dir })
			}); gone && err == nil {
				return
			}
			if !write([]byte("{}")) {
				return
			}
		}
		for _, l := range ls {
			data, err := wire.Marshal(l)
			if err == nil && !write(data) {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
		cursor = next
	}
}

// silentMax is how long a client with a stream may ask for nothing: it says
// it's here more often than that (client's stay). What a stream writes goes
// into the socket for minutes after the other end fell asleep, and the
// account would show as online all that time. Tests shorten it.
var silentMax = 45 * time.Second

func (s *Server) silent(client string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return client != "" && time.Since(s.heard[client]) > silentMax
}

// here is a client with a stream saying it's still there, which auth notes.
func (s *Server) here(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }

// canceled is a context that doesn't wait.
var canceled = func() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}()

// join adds a stream to an account's hub, making it for the first.
func (s *Server) join(dir, client string) *hub {
	s.ctl.mu.Lock()
	defer s.ctl.mu.Unlock()
	h := s.ctl.hubs[dir]
	if h == nil {
		h = newHub()
		s.ctl.hubs[dir] = h
	}
	h.streams++
	h.clients[client]++
	if h.idle != nil {
		h.idle.Stop()
		h.idle = nil
	}
	return h
}

// leave takes a stream off its hub. After its last one the account isn't
// in use any more, once the client had time to come back.
func (s *Server) leave(dir string, h *hub, client string) {
	select {
	case <-s.stop:
		return // the app closes, or starts another server
	default:
	}
	s.ctl.mu.Lock()
	h.clients[client]--
	last := h.clients[client] <= 0
	if last {
		delete(h.clients, client)
	}
	s.ctl.mu.Unlock()
	if last { // else it has another already, begun before this one's end showed
		_ = s.do(func() {
			s.ctl.mu.Lock()
			back := h.clients[client] > 0
			s.ctl.mu.Unlock()
			if !back {
				s.front(dir, h, client, false)
			}
		})
	}
	s.ctl.mu.Lock()
	defer s.ctl.mu.Unlock()
	if h.streams--; h.streams > 0 {
		return
	}
	h.idle = time.AfterFunc(useGrace, func() {
		_ = s.do(func() {
			s.ctl.mu.Lock()
			over := h.streams == 0 && s.ctl.hubs[dir] == h
			if over {
				delete(s.ctl.hubs, dir)
			}
			s.ctl.mu.Unlock()
			if over {
				s.o.Control.Use(dir, false)
			}
		})
	})
}

// files is where the files put here are, each in a folder of its own, so
// it keeps its name.
func (s *Server) files() string {
	dir := s.o.Dir
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "remote-files")
}

// sweep deletes the files put here a while ago. The newer ones stay when
// the server starts: a client's call that names one may be on its way.
func (s *Server) sweep() {
	ds, _ := os.ReadDir(s.files())
	for _, d := range ds {
		if i, err := d.Info(); err == nil && time.Since(i.ModTime()) > filesKept {
			_ = os.RemoveAll(filepath.Join(s.files(), d.Name()))
		}
	}
}

// fileName makes the name a file had on the other computer one it can have
// here: Windows allows fewer than Linux, and Linux fewer bytes.
func fileName(name string, windows bool) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if windows {
		name = strings.TrimRight(strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune(`<>:"|?*`, r) {
				return '_'
			}
			return r
		}, name), ". ")
		if stem, _, _ := strings.Cut(name, "."); !filepath.IsLocal(stem) {
			name = "_" + name // CON, NUL...
		}
	}
	if ext := filepath.Ext(name); len(name) > 240 && len(ext) < 40 {
		name = strings.ToValidUTF8(name[:240-len(ext)], "") + ext
	}
	if strings.Trim(name, "._") == "" {
		return "file"
	}
	return name
}

func (s *Server) putFile(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // answer sets it
	s.sweep()
	name := fileName(r.URL.Query().Get("name"), runtime.GOOS == "windows")
	path, err := func() (string, error) {
		if err := os.MkdirAll(s.files(), 0o700); err != nil {
			return "", err
		}
		dir, err := os.MkdirTemp(s.files(), "")
		if err != nil {
			return "", err
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, err = io.Copy(f, &steady{r: r.Body, more: func() { _ = rc.SetReadDeadline(time.Now().Add(time.Minute)) }})
			if e := f.Close(); err == nil {
				err = e
			}
		}
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
		return f.Name(), nil
	}()
	if err != nil {
		fail(w, http.StatusInternalServerError, "couldn't keep the file: "+err.Error())
		return
	}
	answer(w, r, http.StatusCreated, []any{path})
}

// steady is a body that may take as long as it likes while it moves.
type steady struct {
	r    io.Reader
	more func()
}

func (s *steady) Read(p []byte) (int, error) {
	s.more()
	return s.r.Read(p)
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusNotFound, "the file isn't there")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		fail(w, http.StatusNotFound, "that isn't a file")
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(6 * time.Hour))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
