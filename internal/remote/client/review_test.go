package client

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// A scheduled message that may have been sent isn't said to be taken back:
// "Send now" would send it a second time.
func TestUnscheduleLate(t *testing.T) {
	fast(t)
	w := waitResult
	waitResult = 100 * time.Millisecond
	t.Cleanup(func() { waitResult = w })
	h := newThere(t)
	c, _ := h.gatedClient(t, t.TempDir())
	defer c.Close()
	c.online()
	release := h.block()
	defer release()
	if c.Unschedule("rina", "sent-already") {
		t.Error("taken back, though nothing answered")
	}
	if !c.sees(time.Second, func(e model.Event) bool { _, ok := e.(model.NoticeEvent); return ok }) {
		t.Error("nothing says so")
	}
}

// An account is linked while the stream is open, which drops right after, and
// another one takes its place: what was queued for the first doesn't go out
// from that one.
func TestLinkedThenReplaced(t *testing.T) {
	fast(t)
	h := newThere(t)
	h.in(func() { h.id, h.conn = "", model.ConnEvent{State: model.StateQR, QR: "x"} })
	var cut, replaced atomic.Bool
	c := h.via(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/v1/rpc/") && !replaced.Load() {
			return away(w) // no call is answered: only the stream tells
		}
		return cut.Load() && away(w)
	})
	defer c.Close()
	state := func(s model.ConnState) {
		t.Helper()
		c.until("its state", func(e model.Event) bool { x, ok := e.(model.ConnEvent); return ok && x.State == s })
	}
	state(model.StateQR)
	h.in(func() {
		h.id, h.conn = "first@lid", model.ConnEvent{State: model.StateConnecting}
		h.s.AccountEvent("", h.b, h.conn)
	})
	state(model.StateConnecting)
	cut.Store(true)
	c.lost()
	state(model.StateOffline)
	m := c.Send("rina", model.Draft{Text: "from the first account"})
	if m == nil {
		t.Fatal("not sent")
	}
	h.in(func() { h.id, h.conn = "second@lid", model.ConnEvent{State: model.StateOnline} })
	replaced.Store(true)
	cut.Store(false)
	c.wakeRun()
	state(model.StateError)
	time.Sleep(200 * time.Millisecond)
	if h.has("rina", m.ID) != nil {
		t.Error("the message went out from the other account")
	}
	if id := c.Account().ID; id != "first@lid" {
		t.Errorf("it's the account %q", id)
	}
}

// A call that arrives just after another account was linked in the place of
// the one it's for isn't done.
func TestCallForOther(t *testing.T) {
	h := newThere(t)
	h.in(func() { h.id = "second@lid" })
	send := func(account, id string) int {
		t.Helper()
		data, _ := wire.Args("rina", model.Draft{ID: id, Text: "hello"})
		r, _ := http.NewRequestWithContext(t.Context(), "POST", "http://127.0.0.1:"+strconv.Itoa(h.port)+"/v1/rpc/Send?account=&id=job-"+id, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set(wire.ClientHeader, "X")
		r.Header.Set(wire.AccountHeader, account)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := send("first@lid", "AB20"); code != http.StatusServiceUnavailable || h.has("rina", "AB20") != nil {
		t.Errorf("sent from another account: %d", code)
	}
	if code := send("second@lid", "AB21"); code != 200 || h.has("rina", "AB21") == nil {
		t.Errorf("its own call: %d", code)
	}
}

// The same without the connection dropping.
func TestReplacedInStream(t *testing.T) {
	fast(t)
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()
	h.in(func() {
		h.id = "second@lid"
		h.s.AccountEvent("", h.b, model.ConnEvent{State: model.StateOnline, Me: "Somebody"})
	})
	c.until("the error", func(e model.Event) bool { x, ok := e.(model.ConnEvent); return ok && x.State == model.StateError })
}

// A preference's echo of before it changed here again doesn't undo that.
func TestPrefEcho(t *testing.T) {
	b, err := Open(t.TempDir(), Config{URL: "http://127.0.0.1:1", Token: token})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.SetPref(model.PrefGhost, "off")
	b.line(wire.Line{Pref: &wire.Pref{Key: model.PrefGhost, Value: "on"}})
	if v := b.Pref(model.PrefGhost); v != "off" {
		t.Errorf("it's %q again", v)
	}
}

// A big answer that can't be written is still an answer, and one whose file
// was swept is asked for again.
func TestBigAnswer(t *testing.T) {
	b := &Backend{dir: t.TempDir()}
	c := &b.cache
	c.b, c.m = b, map[string]*entry{}
	big := bytes.Repeat([]byte("x"), bigAnswer+1)
	e := c.entry("Page", "rina", nil, []byte(`["last"]`))
	c.hold(e, big)
	e.known, e.fresh, e.at = true, true, time.Now()
	if err := os.MkdirAll(filepath.Join(b.dir, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := keepAnswer(e.path(b), big); err != nil {
		t.Fatal(err)
	}
	if e = c.entry("Page", "rina", nil, []byte(`["last"]`)); !c.isFresh(e) || len(c.answer(e)) != len(big) {
		t.Fatal("it isn't read from its file")
	}
	sweep(filepath.Join(b.dir, "cache"), 0)
	if e = c.entry("Page", "rina", nil, []byte(`["last"]`)); e.known || c.isFresh(e) {
		t.Error("it still counts as here once its file is gone")
	}
}

func TestBigAnswerFullDisk(t *testing.T) {
	fast(t)
	h := newThere(t)
	dir := t.TempDir()
	// Nothing can be written to its folder.
	if err := os.Mkdir(filepath.Join(dir, "cache"), 0o500); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("long ", bigAnswer/4)
	h.in(func() { h.b.Receive("rina", "Rina", text) })
	c := h.client(t, dir)
	defer c.Close()
	c.online()
	for range 3 {
		if ms := c.Messages("rina", 5); len(ms) > 0 && ms[len(ms)-1].Text == text {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Error("the messages came, but don't show")
}

// The video is replaced by another one just as long.
func TestSameLength(t *testing.T) {
	fast(t)
	video := filepath.Join(t.TempDir(), "clip.mp4")
	_ = os.WriteFile(video, []byte("old"), 0o600)
	t.Setenv("WAZZAP_DEMO_VIDEO", video)
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()
	m := &model.Message{ID: "v", ChatID: "rina", Media: model.MediaVideo}
	media := func(e model.Event) bool { _, ok := e.(model.MediaEvent); return ok }
	c.MediaFile(m)
	c.until("the video", media)
	_ = os.WriteFile(video, []byte("new"), 0o600)
	h.in(func() { h.s.AccountEvent("", h.b, model.MediaEvent{ChatID: "rina", MsgID: "v"}) })
	c.until("the event", media)
	c.MediaFile(m)
	c.until("the new one", media)
	if data, _ := os.ReadFile(c.MediaFile(m)); string(data) != "new" {
		t.Errorf("%q still plays", data)
	}
}

// Another file comes to the other computer while the one before is on its
// way here: it's got after that.
func TestReplacedMeanwhile(t *testing.T) {
	x := &media{waits: map[string][]chan bool{}, renew: map[string]bool{}, fetches: map[string]*fetch{"rina/v": {}}}
	x.b = &Backend{dir: t.TempDir()}
	w := x.await("rina", "v")
	x.arrived(model.MediaEvent{ChatID: "rina", MsgID: "v"})
	if <-w; x.renew["rina/v"] {
		t.Error("what the fetch waited for counts as another file")
	}
	if !x.arrived(model.MediaEvent{ChatID: "rina", MsgID: "v"}) || !x.renew["rina/v"] {
		t.Error("the replacement is forgotten")
	}
}

// One of a call's files waited there so long that it's gone.
func TestFileKeptThere(t *testing.T) {
	fast(t)
	h := newThere(t)
	var puts atomic.Int32
	c := h.via(t, t.TempDir(), func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut {
			puts.Add(1)
		}
		return false
	})
	defer c.Close()
	c.online()
	file := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(file, []byte("a"), 0o600)
	x := &post{Files: []postFile{{Path: file, there: "/fresh", at: time.Now()}, {Path: file, there: "/gone", at: time.Now().Add(-25 * time.Hour)}}}
	if err := x.bring(c.Backend); err != nil {
		t.Fatal(err)
	}
	if x.Files[0].there != "/fresh" || x.Files[1].there == "/gone" || puts.Load() != 1 {
		t.Errorf("%d went again: %q and %q", puts.Load(), x.Files[0].there, x.Files[1].there)
	}
}

// A call that waits long there, over a connection that says nothing any
// more, is asked again on the next one, as the same call.
func TestSlowlyDeadConnection(t *testing.T) {
	fast(t)
	h := newThere(t)
	var n atomic.Int32
	asked := make(chan string, 10)
	c := h.via(t, t.TempDir(), func(_ http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/WhenSent") {
			return false
		}
		asked <- r.URL.Query().Get("id")
		if n.Add(1) > 1 {
			return false
		}
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done() // no answer, ever
		return true
	})
	defer c.Close()
	c.online()
	done := make(chan error, 1)
	c.WhenSent("rina", "nothing", func(err error) { done <- err })
	first := <-asked
	c.lost() // as its stream's silence does
	select {
	case second := <-asked:
		if second != first {
			t.Error("it's another call")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it still waits on the dead connection")
	}
	<-done
}

// What marks an account as in a window elsewhere may come once its client
// has left.
func TestLateFront(t *testing.T) {
	h := newThere(t)
	h.open(t, "X")()
	time.Sleep(200 * time.Millisecond)
	h.rpc(t, "SetBackground", "", false)
	h.in(func() {
		if h.front {
			t.Error("it's in the window of a client that left")
		}
	})
}

// Messages sent while WhatsApp reconnects wait for it.
func TestSendOffline(t *testing.T) {
	h := newThere(t)
	defer h.open(t, "X")()
	h.in(func() { h.conn = model.ConnEvent{State: model.StateOffline} })
	d := model.Draft{ID: "AB13", Text: "in a tunnel"}
	if code, out := h.rpc(t, "Send", "job-1", "rina", d); code != http.StatusServiceUnavailable {
		t.Errorf("sent while offline: %d %.80s", code, out)
	}
	h.in(func() { h.conn.State = model.StateOnline })
	if code, _ := h.rpc(t, "Send", "job-1", "rina", d); code != 200 {
		t.Errorf("once connected: %d", code)
	}
}

// The file of the calls kept doesn't grow for as long as the server runs.
func TestCallsTrimmed(t *testing.T) {
	h := newThere(t)
	h.dir = t.TempDir()
	h.s.Close()
	h.serve()
	for i := range 600 {
		if code, out := h.rpc(t, "NewAlbum", "job-"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+time.Now().Format("150405.000000000"), "rina", 2, 0); code != 200 {
			t.Fatalf("%d %s", code, out)
		}
	}
	files, _ := filepath.Glob(filepath.Join(h.dir, "remote-calls*"))
	if len(files) != 1 {
		t.Fatalf("the files: %q", files)
	}
	data, _ := os.ReadFile(files[0])
	if n := bytes.Count(data, []byte("\n")); n > 520 || n < 128 {
		t.Errorf("%d calls are kept", n)
	}
}

// The token changes between a stream's check and its start.
func TestStreamOldToken(t *testing.T) {
	h := newThere(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	release := h.block()
	got := make(chan int, 1)
	go func() {
		res := h.req(ctx, t, "GET", "/v1/stream?account=&cursor=", "X", nil)
		defer res.Body.Close()
		got <- res.StatusCode
	}()
	time.Sleep(200 * time.Millisecond) // it's past the check, and waits
	h.s.SetToken("another")
	release()
	if code := <-got; code != http.StatusUnauthorized {
		t.Errorf("it began with the old token: %d", code)
	}
}

func TestQuoteViewOnce(t *testing.T) {
	q := model.QuoteOf(&model.Message{ID: "x", Kind: model.KindViewOnce, Text: "secret"})
	if q.Text != "" || !q.ViewOnce {
		t.Errorf("the reply shows %+v", q)
	}
}
