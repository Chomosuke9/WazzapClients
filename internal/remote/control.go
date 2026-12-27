package remote

import (
	"compress/gzip"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	filesKept = 6 * time.Hour
	// calledKept is how many answers are kept for calls sent again.
	calledKept = 256
)

// control is the server's part for other computers.
type control struct {
	mu     sync.Mutex
	hubs   map[string]*hub // by account
	called map[string]*called
	order  []string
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
	mux.HandleFunc("POST /v1/rpc/{method}", s.auth(s.rpc))
	mux.HandleFunc("GET /v1/stream", s.auth(s.stream))
	mux.HandleFunc("PUT /v1/files", s.auth(s.putFile))
	mux.HandleFunc("GET /v1/files", s.auth(s.getFile))
}

// AccountEvent passes on an event of an account's backend to the computers
// that use it. Call it on the UI goroutine.
func (s *Server) AccountEvent(dir string, b model.Backend, e model.Event) {
	if h := s.hub(dir); h != nil {
		h.event(b, e)
	}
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

func (s *Server) accounts(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	c := wire.Computer{Proto: wire.Proto, Name: host, Version: s.o.Version}
	if err := s.do(func() { c.Accounts = s.o.Control.Accounts() }); err != nil {
		fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	answer(w, r, http.StatusOK, c)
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
	whenAsync = []string{"Chats", "Messages", "MessagesBefore", "MessagesFrom", "Lists", "Statuses", "Channels", "SuggestedChannels",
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
			if c.code == http.StatusServiceUnavailable {
				// It wasn't done: asking again does it.
				ctl.mu.Lock()
				delete(ctl.called, key)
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
	if err := s.do(func() {
		if h := s.hub(c.dir); h != nil {
			h.asked = time.Now()
		}
		c.b, _ = s.o.Control.Account(c.dir)
	}); err != nil {
		return undone(err)
	}
	if c.b == nil {
		return failure(http.StatusServiceUnavailable, errNotRunning)
	}
	if own := calls[name]; own != nil {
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
		if h := c.s.hub(c.dir); h != nil {
			c.s.front(c.dir, h, c.r.Header.Get(wire.ClientHeader), !on)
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
		if !slices.ContainsFunc(s.o.Control.Accounts(), func(a wire.Account) bool { return a.Dir == dir }) {
			return
		}
		h = s.join(dir)
		s.o.Control.Use(dir, true)
		var b model.Backend
		b, hello = s.o.Control.Account(dir)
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
	go func() {
		select {
		case <-s.stop:
			cancel()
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
		ls, next, ok := h.next(ctx, cursor, pulse)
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

// canceled is a context that doesn't wait.
var canceled = func() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}()

// join adds a stream to an account's hub, making it for the first.
func (s *Server) join(dir string) *hub {
	s.ctl.mu.Lock()
	defer s.ctl.mu.Unlock()
	h := s.ctl.hubs[dir]
	if h == nil {
		h = newHub()
		s.ctl.hubs[dir] = h
	}
	h.streams++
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
	_ = s.do(func() { s.front(dir, h, client, false) })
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

// sweep deletes the files put here a while ago, or all of them.
func (s *Server) sweep(all bool) {
	ds, _ := os.ReadDir(s.files())
	for _, d := range ds {
		if i, err := d.Info(); all || err == nil && time.Since(i.ModTime()) > filesKept {
			_ = os.RemoveAll(filepath.Join(s.files(), d.Name()))
		}
	}
}

func (s *Server) putFile(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // answer sets it
	s.sweep(false)
	name := filepath.Base(filepath.Clean("/" + strings.ReplaceAll(r.URL.Query().Get("name"), `\`, "/")))
	if name == "/" || name == "." || name == string(filepath.Separator) {
		name = "file"
	}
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
