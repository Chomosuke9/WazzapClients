package client

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"image"
	"image/jpeg"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// there is the other computer: a demo account, its app's goroutine and
// server.
type there struct {
	id          string // the account's
	t           *testing.T
	b           *mock.Backend
	s           *remote.Server
	port        int
	do          chan func()
	wake        chan struct{}
	quit        chan struct{}
	wg          sync.WaitGroup
	conn        model.ConnEvent
	used, front bool
	sent        []string
	dir         string // the server's, or a new one
	files       string // where the running one keeps what clients put there
}

// accountGone has the account not run for now, while it's set and says so.
var accountGone func() bool

const token = "secret"

func newThere(t *testing.T) *there {
	h := &there{t: t, id: "me@lid", b: mock.New(), port: freePort(t), do: make(chan func()), wake: make(chan struct{}, 1), quit: make(chan struct{})}
	h.wg.Go(h.run)
	h.in(func() { h.b.Start(h.poke) })
	h.serve()
	t.Cleanup(func() {
		h.s.Close()
		close(h.quit)
		h.wg.Wait()
	})
	return h
}

// freePort is a port nobody listens on, below those that connections get:
// one of these could take it while the server restarts.
func freePort(t *testing.T) int {
	for range 100 {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(20000+rand.IntN(10000)))
		if err == nil {
			defer l.Close()
			return l.Addr().(*net.TCPAddr).Port
		}
	}
	t.Fatal("no free port")
	return 0
}

func (h *there) poke() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *there) serve() {
	dir := cmp.Or(h.dir, h.t.TempDir())
	h.files = filepath.Join(dir, "remote-files")
	s := remote.Start(remote.Options{Port: h.port, Hosts: []string{"localhost"}, Token: token, Version: "test",
		Do: h.call, Host: h, Control: control{h}, Dir: dir})
	h.in(func() { h.s = s })
	for range 100 {
		if len(h.s.Status().Addrs) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.t.Fatalf("the server didn't start: %+v", h.s.Status())
}

func (h *there) run() {
	for {
		select {
		case f := <-h.do:
			f()
		case <-h.wake:
		case <-h.quit:
			return
		}
		for _, e := range h.b.Poll() {
			if c, ok := e.(model.ConnEvent); ok {
				h.conn = c
			}
			if h.s != nil {
				h.s.AccountEvent("", h.b, e)
			}
		}
	}
}

func (h *there) call(f func()) error {
	done := make(chan struct{})
	select {
	case h.do <- func() { defer close(done); f() }:
		<-done
		return nil
	case <-h.quit:
		return errors.New("closed")
	}
}

// in runs f on the other computer's goroutine.
func (h *there) in(f func()) {
	h.t.Helper()
	if err := h.call(f); err != nil {
		h.t.Fatal(err)
	}
}

func (h *there) Backend() model.Backend { return h.b }
func (h *there) Conn() model.ConnEvent  { return h.conn }
func (h *there) Sent(m *model.Message)  { h.sent = append(h.sent, m.ID) }
func (h *there) Read(id string)         { h.b.Open(id) }

type control struct{ h *there }

func (c control) Accounts() []wire.Account {
	return []wire.Account{{Name: "Me Myself", ID: c.h.id, Open: true}}
}
func (c control) Account(dir string) (model.Backend, wire.Hello) {
	if accountGone != nil && accountGone() {
		return nil, wire.Hello{}
	}
	return c.h.b, wire.Hello{Conn: c.h.conn}
}
func (c control) Use(dir string, on bool)           { c.h.used = on }
func (c control) Front(dir string, on bool)         { c.h.front = on }
func (c control) Sent(dir string, m *model.Message) { c.h.Sent(m) }
func (c control) Read(dir, id string)               { c.h.Read(id) }
func (c control) Changed(dir, key string)           {}
func (c control) SetMode(string, int)               {}
func (c control) Logout(string)                     {}
func (c control) Add() (string, error)              { return "", errors.New("no") }
func (c control) Update(what string) wire.Update    { return wire.Update{Run: "1", Step: what} }

// here is this computer's end, and the events it got.
type here struct {
	*Backend
	t    *testing.T
	wake chan struct{}
	got  []model.Event
}

func (h *there) client(t *testing.T, dir string) *here {
	b, err := Open(dir, Config{URL: "http://127.0.0.1:" + strconv.Itoa(h.port), Token: token, Computer: "Desk"})
	if err != nil {
		t.Fatal(err)
	}
	c := &here{Backend: b, t: t, wake: make(chan struct{}, 1)}
	b.Start(func() {
		select {
		case c.wake <- struct{}{}:
		default:
		}
	})
	return c
}

// until waits for an event f accepts.
func (c *here) until(what string, f func(e model.Event) bool) {
	c.t.Helper()
	end := time.After(10 * time.Second)
	for {
		for len(c.got) > 0 {
			e := c.got[0]
			c.got = c.got[1:]
			if f(e) {
				return
			}
		}
		if c.got = c.Poll(); len(c.got) > 0 {
			continue
		}
		select {
		case <-c.wake:
		case <-end:
			c.t.Fatalf("no %s", what)
		}
	}
}

func (c *here) online() {
	c.t.Helper()
	c.until("connection", func(e model.Event) bool {
		x, ok := e.(model.ConnEvent)
		return ok && x.State == model.StateOnline
	})
}

func (c *here) message(id string) (m *model.Message) {
	c.t.Helper()
	c.until("message "+id, func(e model.Event) bool {
		x, ok := e.(model.MessageEvent)
		if ok && x.Msg.ID == id {
			m = x.Msg
		}
		return m != nil
	})
	return m
}

func fast(t *testing.T) {
	a, b, c := retryMin, retryMax, waitSend
	retryMin, retryMax, waitSend = 20*time.Millisecond, 100*time.Millisecond, 2*time.Second
	t.Cleanup(func() { retryMin, retryMax, waitSend = a, b, c })
}

func text(t *testing.T, v any) string {
	t.Helper()
	data, err := wire.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	c := jsontext.Value(data)
	_ = c.Canonicalize(jsontext.AllowInvalidUTF8(true)) // maps have no order
	return string(c)
}

// TestSame checks that what the window reads is the same through the
// other computer as from the account itself.
func TestSame(t *testing.T) {
	fast(t)
	now := time.Now()
	mock.Clock = func() time.Time { return now }
	t.Cleanup(func() { mock.Clock = time.Now })
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()
	var chats []*model.Chat
	c.until("chats", func(e model.Event) bool {
		x, ok := e.(model.ChatsEvent)
		chats = x.Chats
		return ok
	})
	if len(chats) < 10 {
		t.Fatalf("%d chats", len(chats))
	}
	type read struct {
		name string
		f    func(b model.Backend) any
	}
	reads := []read{
		{"Chats", func(b model.Backend) any { return b.Chats() }},
		{"Lists", func(b model.Backend) any { return b.Lists() }},
		{"Statuses", func(b model.Backend) any { return b.Statuses() }},
		{"StatusPrivacy", func(b model.Backend) any { return b.StatusPrivacy() }},
		{"Channels", func(b model.Backend) any { return b.Channels() }},
		{"SuggestedChannels", func(b model.Backend) any { return b.SuggestedChannels() }},
		{"Communities", func(b model.Backend) any { return b.Communities() }},
		{"Contacts", func(b model.Backend) any { return b.Contacts() }},
		{"Account", func(b model.Backend) any { return b.Account() }},
		{"ChatLock", func(b model.Backend) any { return b.ChatLock() }},
		{"Stickers", func(b model.Backend) any { return b.Stickers(model.StickersRecent) }},
		{"StickerPacks", func(b model.Backend) any { return b.StickerPacks() }},
	}
	for _, x := range chats {
		id := x.ID
		reads = append(reads,
			read{"Messages of " + id, func(b model.Backend) any { return b.Messages(id, 101) }},
			read{"Info of " + id, func(b model.Backend) any { return b.Info(id) }},
			read{"PinnedMessages of " + id, func(b model.Backend) any { return b.PinnedMessages(id) }},
			read{"Avatar of " + id, func(b model.Backend) any { return b.Avatar(id) }},
			read{"SharedTheme of " + id, func(b model.Backend) any { return b.SharedTheme(id) }},
			read{"FirstUnread of " + id, func(b model.Backend) any { return []any{b.FirstUnread(id, 3), b.UnreadMentions(id, "me@lid", 50)} }},
			read{"messages about messages of " + id, func(b model.Backend) any {
				ms := b.Messages(id, 101)
				if len(ms) == 0 {
					return nil
				}
				m := ms[len(ms)-1]
				s, refs := b.EditText(m)
				return []any{b.MessagesBefore(id, m.ID, 5), b.MessagesFrom(id, ms[0].ID, 5), b.Votes(m), b.Replies(m), b.Reactors(m), b.MessageInfo(m), s, refs}
			}},
		)
	}
	for _, r := range reads {
		var want string
		h.in(func() { want = text(t, r.f(h.b)) })
		if got := text(t, r.f(c)); got != want {
			t.Errorf("%s:\n%.600s\nnot\n%.600s", r.name, got, want)
		}
	}
}

func TestSend(t *testing.T) {
	fast(t)
	h := newThere(t)
	dir := t.TempDir()
	c := h.client(t, dir)
	c.online()
	c.until("chats", func(e model.Event) bool { _, ok := e.(model.ChatsEvent); return ok })
	m := c.Send("rina", model.Draft{Text: "from afar"})
	if m == nil || m.Text != "from afar" || !m.FromMe {
		t.Fatalf("sent %+v", m)
	}
	c.message(m.ID)
	count := func(id string) (n int) {
		h.in(func() {
			for _, x := range h.b.Messages("rina", 1000) {
				if x.ID == id {
					n++
				}
			}
		})
		return n
	}
	if n := count(m.ID); n != 1 {
		t.Fatalf("it's there %d times", n)
	}
	h.in(func() {
		if !slices.Contains(h.sent, m.ID) {
			t.Error("the window there wasn't told")
		}
	})

	// A message that arrives there arrives here, as new.
	h.in(func() { h.b.Receive("rina", "Rina", "hello") })
	c.until("new message", func(e model.Event) bool {
		x, ok := e.(model.MessageEvent)
		return ok && x.New && x.Msg.Text == "hello"
	})

	// Without the other computer a message waits, over a restart too.
	h.s.Close()
	c.until("lost connection", func(e model.Event) bool {
		x, ok := e.(model.ConnEvent)
		return ok && x.State == model.StateOffline
	})
	late := c.Send("rina", model.Draft{Text: "for later"})
	if late == nil || late.Receipt != model.Pending {
		t.Fatalf("while away: %+v", late)
	}
	if ms := c.Messages("rina", 200); len(ms) == 0 || ms[len(ms)-1].ID != late.ID {
		t.Error("it doesn't show in the chat")
	}
	c.Close()
	c = h.client(t, dir)
	defer c.Close()
	if ms := c.Messages("rina", 200); len(ms) == 0 || ms[len(ms)-1].ID != late.ID {
		t.Error("it doesn't show after a restart")
	}
	if chats := c.Chats(); len(chats) == 0 {
		t.Error("no chats without the other computer")
	}
	h.serve()
	c.online()
	c.message(late.ID)
	if n := count(late.ID); n != 1 {
		t.Fatalf("it's there %d times", n)
	}
}

// TestTwice checks that a call asked again isn't done again.
func TestTwice(t *testing.T) {
	fast(t)
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()
	args, _ := wire.Args("rina", model.Poll{Question: "Twice?", Options: []string{"a", "b"}})
	var out [2]string
	for i := range out {
		data, err := c.call(t.Context(), "SendPoll", "same", args)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = string(data)
	}
	if out[0] != out[1] {
		t.Error("the answers differ")
	}
	n := 0
	h.in(func() {
		for _, m := range h.b.Messages("rina", 1000) {
			if m.Text == "Twice?" && m.Poll != nil {
				n++
			}
		}
	})
	if n != 1 {
		t.Errorf("%d polls", n)
	}
}

func TestFiles(t *testing.T) {
	fast(t)
	// The demo's videos are this file.
	video := filepath.Join(t.TempDir(), "clip.mp4")
	data := bytes.Repeat([]byte("0123456789abcdef"), 100<<10)
	if err := os.WriteFile(video, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WAZZAP_DEMO_VIDEO", video)
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()

	m := &model.Message{ID: "v", ChatID: "rina", Media: model.MediaVideo}
	if c.HasMediaFile(m) || c.MediaFile(m) != "" {
		t.Fatal("the video is here already")
	}
	moved := false
	c.until("video", func(e model.Event) bool {
		if x, ok := e.(model.TransferEvent); ok && x.MsgID == "v" && x.Total == int64(len(data)) {
			moved = true
		}
		x, ok := e.(model.MediaEvent)
		if ok && x.Failed {
			t.Fatal("it failed")
		}
		return ok && x.MsgID == "v"
	})
	path := c.MediaFile(m)
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) || filepath.Ext(path) != ".mp4" {
		t.Errorf("%s has %d bytes, not %d", path, len(got), len(data))
	}
	if !moved {
		t.Error("nothing said how far it got")
	}

	// One that can't be had says so.
	doc := &model.Message{ID: "d", ChatID: "rina", Media: model.MediaDocument, FileName: "x.pdf"}
	c.MediaFile(doc)
	c.until("failure", func(e model.Event) bool {
		x, ok := e.(model.MediaEvent)
		return ok && x.MsgID == "d" && x.Failed
	})

	// Sending: the file may go once SendFile returns.
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil)
	src := filepath.Join(t.TempDir(), "photo.jpg")
	_ = os.WriteFile(src, buf.Bytes(), 0o600)
	pic := c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaImage}, model.Draft{Text: "look"})
	_ = os.Remove(src)
	if pic == nil || pic.Text != "look" || len(pic.Thumb) == 0 {
		t.Fatalf("photo %+v", pic)
	}
	if len(c.MediaData("rina", pic.ID)) == 0 {
		t.Error("the photo sent isn't here")
	}
	src = filepath.Join(t.TempDir(), "notes.txt")
	_ = os.WriteFile(src, []byte("notes"), 0o600)
	file := c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaDocument}, model.Draft{})
	_ = os.Remove(src)
	got := c.message(pic.ID)
	if got.FileName != "photo.jpg" || got.FileSize == 0 {
		t.Errorf("the photo there is %+v", got)
	}
	if got = c.message(file.ID); got.FileName != "notes.txt" || got.FileSize != 5 {
		t.Errorf("the document there is %+v", got)
	}
	if p := c.MediaFile(file); p == "" {
		t.Error("the document sent isn't here")
	}
}

func TestPrefs(t *testing.T) {
	fast(t)
	h := newThere(t)
	h.in(func() { h.b.SetPref(model.PrefKeepDeleted, "on"); h.b.SetPref("theme", "dark") })
	dir := t.TempDir()
	c := h.client(t, dir)
	c.online()
	if c.Pref(model.PrefKeepDeleted) != "on" || c.Pref("theme") != "" {
		t.Errorf("shared %q, own %q", c.Pref(model.PrefKeepDeleted), c.Pref("theme"))
	}
	c.SetPref(model.PrefGhost, "on")
	c.SetPref("theme", "light")
	c.queue.settled(t.Context())
	h.in(func() {
		if h.b.Pref(model.PrefGhost) != "on" || h.b.Pref("theme") != "dark" {
			t.Errorf("there: ghost %q, theme %q", h.b.Pref(model.PrefGhost), h.b.Pref("theme"))
		}
	})
	c.Close()
	c = h.client(t, dir)
	defer c.Close()
	if c.Pref("theme") != "light" {
		t.Error("its own preference is gone")
	}
}

// TestRefused checks what a wrong token shows, and that the account stops
// being in use once nobody has it.
func TestRefused(t *testing.T) {
	fast(t)
	h := newThere(t)
	if _, err := Look(t.Context(), "http://127.0.0.1:"+strconv.Itoa(h.port), "wrong"); err == nil {
		t.Error("a wrong token was taken")
	}
	x, err := Look(t.Context(), "http://127.0.0.1:"+strconv.Itoa(h.port)+"/", token)
	if err != nil || len(x.Accounts) != 1 {
		t.Fatalf("looked: %+v, %v", x, err)
	}
	c := h.client(t, t.TempDir())
	c.online()
	time.Sleep(50 * time.Millisecond)
	h.in(func() {
		if !h.used || !h.front {
			t.Errorf("used %v, in front %v", h.used, h.front)
		}
	})
	h.s.SetToken("another")
	c.lost()
	c.until("refusal", func(e model.Event) bool {
		x, ok := e.(model.ConnEvent)
		return ok && x.State == model.StateError && x.Err != ""
	})
	c.Close()
}
