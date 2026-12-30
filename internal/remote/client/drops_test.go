package client

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// gate is the network: down refuses every request, and after holds the
// answers of a method back.
type gate struct {
	http.RoundTripper
	mu    sync.Mutex
	down  bool
	fail  func(path string) bool
	after func(path string)
}

func (g *gate) RoundTrip(r *http.Request) (*http.Response, error) {
	g.mu.Lock()
	down, fail, after := g.down, g.fail, g.after
	g.mu.Unlock()
	if down || fail != nil && fail(r.URL.Path) {
		return nil, errors.New("no network")
	}
	res, err := g.RoundTripper.RoundTrip(r)
	if after != nil {
		after(r.URL.Path)
	}
	return res, err
}

func (g *gate) set(f func()) { g.mu.Lock(); f(); g.mu.Unlock() }

func gated(c *here) *gate {
	g := &gate{RoundTripper: c.hc.Transport}
	c.hc.Transport = g
	return g
}

func (h *there) gatedClient(t *testing.T, dir string) (*here, *gate) {
	b, err := Open(dir, Config{URL: "http://127.0.0.1:" + strconv.Itoa(h.port), Token: token, Computer: "Desk"})
	if err != nil {
		t.Fatal(err)
	}
	c := &here{Backend: b, t: t, wake: make(chan struct{}, 1)}
	g := gated(c)
	b.Start(func() {
		select {
		case c.wake <- struct{}{}:
		default:
		}
	})
	return c, g
}

// block holds the other computer's goroutine.
func (h *there) block() (release func()) {
	ch, in := make(chan struct{}), make(chan struct{})
	h.do <- func() { close(in); <-ch }
	<-in
	return sync.OnceFunc(func() { close(ch) })
}

func (c *here) offline() {
	c.t.Helper()
	c.until("lost connection", func(e model.Event) bool {
		x, ok := e.(model.ConnEvent)
		return ok && x.State == model.StateOffline
	})
}

// sees reports whether an event f accepts comes within d.
func (c *here) sees(d time.Duration, f func(e model.Event) bool) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		evs := append(c.got, c.Poll()...)
		c.got = nil
		for i, e := range evs {
			if f(e) {
				c.got = evs[i+1:]
				return true
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func within(t *testing.T, d time.Duration, what string, f func()) bool {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
		return true
	case <-time.After(d):
		t.Errorf("%s hangs", what)
		return false
	}
}

// Quitting while a file to schedule waits for its call hangs for good.
func TestCloseScheduleFile(t *testing.T) {
	fast(t)
	h := newThere(t)
	c, _ := h.gatedClient(t, t.TempDir())
	c.online()
	src := filepath.Join(t.TempDir(), "a.jpg")
	_ = os.WriteFile(src, []byte("x"), 0o600)
	release := h.block()
	defer release()
	if err := c.ScheduleFile("rina", model.Attachment{Path: src, Media: model.MediaImage}, model.Draft{}, "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		c.queue.mu.Lock()
		n := slices.ContainsFunc(c.queue.jobs, func(j *job) bool { return j.Method == "ScheduleFile" })
		c.queue.mu.Unlock()
		if n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	within(t, 5*time.Second, "Close", c.Close)
}

// A message scheduled while the other computer is slow or away, that it
// refuses then, is gone without a word.
func TestScheduleRefusedLate(t *testing.T) {
	fast(t)
	w := waitResult
	waitResult = 100 * time.Millisecond
	t.Cleanup(func() { waitResult = w })
	h := newThere(t)
	c, _ := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	release := h.block()
	// 5 minutes ahead: as if it had been in time when it was asked for.
	if err := c.Schedule("rina", model.Draft{Text: "happy birthday"}, "", time.Now().Add(5*time.Minute)); err != nil {
		t.Skip("it says so at once: ", err)
	}
	release()
	c.queue.settled(t.Context())
	h.in(func() {
		for _, s := range h.b.Scheduled("rina") {
			if s.Draft.Text == "happy birthday" {
				t.Skip("taken")
			}
		}
	})
	if !c.sees(time.Second, func(e model.Event) bool { _, ok := e.(model.NoticeEvent); return ok }) {
		t.Error("the refused message is lost and nothing says so")
	}
}

// SendSnippet and SendPayload say they failed when the answer is late, and
// the message goes anyway.
func TestLateSnippet(t *testing.T) {
	fast(t)
	w := waitResult
	waitResult = 100 * time.Millisecond
	t.Cleanup(func() { waitResult = w })
	h := newThere(t)
	c, _ := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	s, err := c.SaveSnippet(model.Snippet{Name: "greeting", Body: "snippet sent"})
	if err != nil {
		t.Fatal(err)
	}
	release := h.block()
	_, err = c.SendSnippet("rina", s.ID, nil, nil)
	release()
	c.queue.settled(t.Context())
	n := 0
	h.in(func() {
		for _, m := range h.b.Messages("rina", 1000) {
			if m.Text == "snippet sent" {
				n++
			}
		}
	})
	if err != nil && n == 1 {
		t.Errorf("it said %q, and sent the message", err)
	}
}

// reload holds b.mu and wants x.mu; fetch and media.run the other way.
func TestDeadlock(t *testing.T) {
	fast(t)
	h := newThere(t)
	c, _ := h.gatedClient(t, t.TempDir())
	c.online()
	ok := within(t, 20*time.Second, "the window", func() {
		var wg sync.WaitGroup
		wg.Go(func() {
			for range 300 {
				c.mu.Lock()
				for i := range 200 {
					c.transfers["x/"+strconv.Itoa(i)] = model.Transfer{}
				}
				c.mu.Unlock()
				c.reload()
			}
		})
		wg.Go(func() {
			for i := range 3000 {
				c.MediaFile(&model.Message{ID: "d" + strconv.Itoa(i%50), ChatID: "rina", Media: model.MediaDocument, FileName: "x.pdf"})
				time.Sleep(50 * time.Microsecond)
			}
		})
		wg.Wait()
	})
	if ok {
		c.Close()
	}
}

func pinned(e model.Event, id string) (was, ok bool) {
	x, ok := e.(model.ChatsEvent)
	for _, ch := range x.Chats {
		if ch.ID == id {
			return ch.Pinned, true
		}
	}
	return false, false
}

// The chats are read again, and the connection drops: the window gets the
// list of the last whole read, older than what it shows.
func TestOldChats(t *testing.T) {
	fast(t)
	h := newThere(t)
	c, g := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	c.until("chats", func(e model.Event) bool { _, ok := e.(model.ChatsEvent); return ok })
	var on bool
	h.in(func() {
		for _, x := range h.b.Chats() {
			if x.ID == "rina" {
				on = !x.Pinned
			}
		}
		h.b.SetPinned("rina", on)
	})
	c.until("chat", func(e model.Event) bool {
		x, ok := e.(model.ChatEvent)
		return ok && x.Chat.ID == "rina" && x.Chat.Pinned == on
	})
	g.set(func() { g.fail = func(p string) bool { return strings.HasSuffix(p, "/Chats") } })
	c.line(wire.Line{Chats: true})
	if c.sees(time.Second, func(e model.Event) bool { was, ok := pinned(e, "rina"); return ok && was != on }) {
		t.Error("the chat list went back to an older state")
	}
}

// A chat changes while the chats are on their way.
func TestLateChats(t *testing.T) {
	fast(t)
	h := newThere(t)
	c, g := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	c.until("chats", func(e model.Event) bool { _, ok := e.(model.ChatsEvent); return ok })
	time.Sleep(100 * time.Millisecond)
	c.Poll()
	hold, asked := make(chan struct{}), make(chan struct{}, 9)
	g.set(func() {
		g.after = func(p string) {
			if strings.HasSuffix(p, "/Chats") {
				asked <- struct{}{}
				<-hold
			}
		}
	})
	c.line(wire.Line{Chats: true})
	<-asked
	var on bool
	h.in(func() {
		for _, x := range h.b.Chats() {
			if x.ID == "rina" {
				on = !x.Pinned
			}
		}
		h.b.SetPinned("rina", on)
	})
	c.until("chat", func(e model.Event) bool {
		x, ok := e.(model.ChatEvent)
		return ok && x.Chat.ID == "rina" && x.Chat.Pinned == on
	})
	close(hold)
	last := on
	c.sees(2*time.Second, func(e model.Event) bool {
		if was, ok := pinned(e, "rina"); ok {
			last = was
		}
		return false
	})
	if last != on {
		t.Error("the list ends on a state older than the chat's event")
	}
}

// A chat opened first while the connection is lost for a moment stays
// empty when it's back.
func TestOpenedAway(t *testing.T) {
	fast(t)
	h := newThere(t)
	c, g := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	g.set(func() { g.down = true })
	c.lost()
	c.offline()
	if n := len(c.Messages("rina", 101)); n != 0 {
		t.Fatalf("%d messages", n)
	}
	g.set(func() { g.down = false })
	c.online()
	if !c.sees(3*time.Second, func(e model.Event) bool { x, ok := e.(model.MessagesEvent); return ok && x.ChatID == "rina" }) {
		t.Error("back online, nothing has the window read the open chat")
	}
}

// The window reads the open chat again with one message more than last
// time: without the network it goes blank.
func TestBlank(t *testing.T) {
	fast(t)
	h := newThere(t)
	c, g := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	if len(c.Messages("rina", 101)) == 0 {
		t.Fatal("no messages")
	}
	g.set(func() { g.down = true })
	c.lost()
	c.offline()
	if len(c.Messages("rina", 102)) == 0 {
		t.Error("the open chat is blank")
	}
}

// proxy is a network whose connections can go silent, as after sleep or a
// change of network, while new ones work.
type proxy struct {
	l  net.Listener
	mu sync.Mutex
	cs []*link
	to string
}

type link struct {
	a, b   net.Conn
	frozen chan struct{}
}

func newProxy(t *testing.T, port int) *proxy {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{l: l, to: "127.0.0.1:" + strconv.Itoa(port)}
	go func() {
		for {
			a, err := l.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", p.to)
			if err != nil {
				a.Close()
				continue
			}
			k := &link{a, b, make(chan struct{})}
			p.mu.Lock()
			p.cs = append(p.cs, k)
			p.mu.Unlock()
			cp := func(dst, src net.Conn) {
				buf := make([]byte, 32<<10)
				for {
					n, err := src.Read(buf)
					select {
					case <-k.frozen:
						return // nobody hears of it
					default:
					}
					if err != nil {
						dst.Close()
						return
					}
					if _, err := dst.Write(buf[:n]); err != nil {
						src.Close()
						return
					}
				}
			}
			go cp(a, b)
			go cp(b, a)
		}
	}()
	t.Cleanup(func() { l.Close(); p.kill() })
	return p
}

func (p *proxy) freeze() []*link {
	p.mu.Lock()
	defer p.mu.Unlock()
	cs := p.cs
	p.cs = nil
	for _, k := range cs {
		close(k.frozen)
	}
	return cs
}

func (p *proxy) kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, k := range p.cs {
		k.a.Close()
		k.b.Close()
	}
}

// The connections die silently. The stream comes back, but what was under
// way holds the queue and the reads for minutes.
func TestDeadConnections(t *testing.T) {
	fast(t)
	q := quietMax
	quietMax = 12 * time.Second // more than the server's pulse
	t.Cleanup(func() { quietMax = q })
	h := newThere(t)
	p := newProxy(t, h.port)
	b, err := Open(t.TempDir(), Config{URL: "http://" + p.l.Addr().String(), Token: token, Computer: "Desk"})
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
	defer c.Close()
	c.online()
	time.Sleep(200 * time.Millisecond)
	old := p.freeze()
	began := time.Now()
	m := c.Send("rina", model.Draft{Text: "after sleep"})
	for !c.sees(100*time.Millisecond, func(e model.Event) bool {
		x, ok := e.(model.ConnEvent)
		return ok && x.State == model.StateOnline
	}) {
		if time.Since(began) > 40*time.Second {
			t.Fatal("it doesn't come back in 40 s")
		}
	}
	back := time.Since(began)
	time.Sleep(3 * time.Second)
	n := 0
	h.in(func() {
		for _, x := range h.b.Messages("rina", 1000) {
			if x.ID == m.ID {
				n++
			}
		}
	})
	if n != 1 {
		t.Errorf("online again after %v, and 3 s later the message hasn't gone", back.Round(time.Second))
	}
	// The other computer finds out about its old stream only now.
	for _, k := range old {
		k.a.Close()
		k.b.Close()
	}
	time.Sleep(500 * time.Millisecond)
	h.in(func() {
		if !h.front {
			t.Error("the old stream's end took the account out of this window there")
		}
	})
}

// An export whose connection drops is cut short, and says it's done.
func TestExportCut(t *testing.T) {
	fast(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	h := newThere(t)
	h.in(func() {
		for i := range 1300 {
			h.b.Receive("rina", "Rina", "line "+strconv.Itoa(i))
		}
	})
	c, g := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	var pages atomic.Int32
	g.set(func() {
		g.fail = func(p string) bool {
			if strings.HasSuffix(p, "/Page") {
				pages.Add(1)
			}
			return pages.Load() > 1 && strings.HasSuffix(p, "/Page")
		}
	})
	c.ExportChat("rina", time.Time{}, time.Time{})
	var said string
	c.sees(5*time.Second, func(e model.Event) bool {
		x, ok := e.(model.NoticeEvent)
		if ok {
			said = x.Text
		}
		return ok
	})
	if strings.HasPrefix(said, "Chat exported") {
		fs, _ := filepath.Glob(filepath.Join(home, "Downloads", "*"))
		data, _ := os.ReadFile(fs[0])
		if !strings.Contains(string(data), "line 1299") {
			t.Errorf("%q, with %d lines of over 1300", said, strings.Count(string(data), "\n"))
		}
	}
}

// Votes that come late bring back the message as it was when asked.
func TestOldMessage(t *testing.T) {
	fast(t)
	wn := waitNew
	waitNew = 20 * time.Millisecond
	t.Cleanup(func() { waitNew = wn })
	h := newThere(t)
	c, g := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	hold, asked := make(chan struct{}), make(chan struct{}, 9)
	g.set(func() {
		g.after = func(p string) {
			if strings.HasSuffix(p, "/Votes") {
				asked <- struct{}{}
				<-hold
			}
		}
	})
	var m model.Message
	h.in(func() { m = *h.b.SendPoll("rina", model.Poll{Question: "Where?", Options: []string{"a", "b"}}) })
	c.message(m.ID)
	c.Votes(&m)
	<-asked
	h.in(func() { h.b.VotePoll(&m, []int{1}) })
	c.until("vote", func(e model.Event) bool {
		x, ok := e.(model.MessageEvent)
		return ok && x.Msg.ID == m.ID && x.Msg.Poll != nil && x.Msg.Poll.Options[1].Votes == 1
	})
	close(hold)
	if c.sees(2*time.Second, func(e model.Event) bool {
		x, ok := e.(model.MessageEvent)
		return ok && x.Msg.ID == m.ID && x.Msg.Poll.Options[1].Votes == 0
	}) {
		t.Error("the poll went back to no votes")
	}
}

// Send reads its job's error while the queue may write it (-race), and
// WhenSent says a file went that is still being copied over.
func TestRaceSend(t *testing.T) {
	fast(t)
	waitSend = 5 * time.Millisecond
	h := newThere(t)
	c, _ := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	for i := range 300 {
		c.Send("rina", model.Draft{Text: "m" + strconv.Itoa(i)})
		h.in(func() { time.Sleep(time.Duration(i%8) * time.Millisecond) })
	}
}

// A theme's photo set for everyone is a file of the other computer.
func TestThemePhoto(t *testing.T) {
	fast(t)
	h := newThere(t)
	dir := t.TempDir()
	c := h.client(t, dir)
	defer c.Close()
	c.online()
	src := filepath.Join(t.TempDir(), "wall.jpg")
	_ = os.WriteFile(src, []byte("photo"), 0o600)
	h.in(func() {
		h.b.SetSharedTheme("rina", model.SharedTheme{Wall: model.SharedWall{Kind: model.WallPhoto, Photo: src}})
	})
	for range 100 {
		if s := c.SharedTheme("rina"); s != nil && strings.HasPrefix(s.Wall.Photo, dir) {
			if data, _ := os.ReadFile(s.Wall.Photo); string(data) == "photo" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("the photo is named by the other computer's path: %+v", c.SharedTheme("rina"))
}

var _ = io.EOF
var _ = mock.New

// The window changes its message while the late answer about it copies it.
func TestRaceAbout(t *testing.T) {
	fast(t)
	wn := waitNew
	waitNew = 5 * time.Millisecond
	t.Cleanup(func() { waitNew = wn })
	h := newThere(t)
	c, g := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	g.set(func() {
		g.after = func(p string) {
			if strings.HasSuffix(p, "/Votes") {
				time.Sleep(30 * time.Millisecond)
			}
		}
	})
	m := c.Send("rina", model.Draft{Text: "x"})
	c.Votes(m)
	for range 100 {
		m.Receipt++ // as applyReceipt does
		time.Sleep(time.Millisecond)
	}
}

// A status with a photo, posted while the other computer is away, is gone
// once the app quits.
func TestPostAwayQuit(t *testing.T) {
	fast(t)
	h := newThere(t)
	dir := t.TempDir()
	c, g := h.gatedClient(t, dir)
	c.online()
	g.set(func() { g.down = true })
	c.lost()
	c.offline()
	src := filepath.Join(t.TempDir(), "photo.jpg")
	_ = os.WriteFile(src, []byte("photo"), 0o600)
	c.PostStatus(model.StatusPost{Text: "sunset", File: &model.Attachment{Path: src, Media: model.MediaImage}})
	time.Sleep(100 * time.Millisecond)
	c.Close()
	for _, e := range c.Poll() {
		if x, ok := e.(model.NoticeEvent); ok {
			t.Logf("said after the window is gone: %q", x.Text)
		}
	}
	if !exists(filepath.Join(dir, "posts.json")) {
		t.Error("nothing keeps the status that was posted")
	}
}
