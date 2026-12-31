package client

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote"
)

// via puts a proxy before the other computer: gate sees each request and
// reports whether it's done with it.
func (h *there) via(t *testing.T, dir string, gate func(w http.ResponseWriter, r *http.Request) bool) *here {
	u, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(h.port))
	p := httputil.NewSingleHostReverseProxy(u)
	p.FlushInterval = -1
	p.ErrorLog = nil
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !gate(w, r) {
			p.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	b, err := Open(dir, Config{URL: s.URL, Token: token, Computer: "Desk"})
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

func away(w http.ResponseWriter) bool {
	if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
		c.Close()
	}
	return true
}

func (h *there) has(chat, id string) (m *model.Message) {
	h.in(func() {
		if ms := h.b.MessagesFrom(chat, id, 1); len(ms) > 0 {
			cp := *ms[0]
			m = &cp
		}
	})
	return m
}

func eventually(t *testing.T, what string, d time.Duration, f func() bool) bool {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return true
		}
	}
	t.Errorf("never: %s", what)
	return false
}

// A document given by a relative symlink is lost.
func TestSymlink(t *testing.T) {
	fast(t)
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "2026.pdf"), []byte("report"), 0o600)
	_ = os.Symlink("2026.pdf", filepath.Join(dir, "current.pdf"))
	m := c.SendFile("rina", model.Attachment{Path: filepath.Join(dir, "current.pdf"), Media: model.MediaDocument}, model.Draft{})
	if m == nil {
		t.Fatal("not taken")
	}
	c.until("the document", func(e model.Event) bool {
		if n, ok := e.(model.NoticeEvent); ok {
			t.Log("notice:", n.Text)
		}
		x, ok := e.(model.MessageEvent)
		if ok && x.Msg.ID == m.ID && x.Msg.Receipt == model.Failed {
			t.Error("the message failed")
		}
		return ok && x.Msg.ID == m.ID
	})
}

// What's sent is what the file was when it was sent, and the copy in the
// chat stays that.
func TestInPlace(t *testing.T) {
	fast(t)
	h := newThere(t)
	var off atomic.Bool
	off.Store(true)
	var body []byte
	var mu sync.Mutex
	dir := t.TempDir()
	c := h.via(t, dir, func(w http.ResponseWriter, r *http.Request) bool {
		if off.Load() {
			return away(w)
		}
		if r.Method == http.MethodPut {
			mu.Lock()
			body, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			mu.Unlock()
		}
		return false
	})
	defer c.Close()
	src := filepath.Join(filepath.Dir(dir), "wazzap-test-notes.txt") // the same disk
	defer os.Remove(src)
	_ = os.WriteFile(src, []byte("first"), 0o600)
	m := c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaDocument}, model.Draft{})
	_ = os.WriteFile(src, []byte("another thing"), 0o600) // edited in place
	off.Store(false)
	c.online()
	c.message(m.ID)
	mu.Lock()
	defer mu.Unlock()
	if string(body) != "first" {
		t.Errorf("sent %q", body)
	}
	if got, _ := os.ReadFile(c.media.localPath(m)); string(got) != "first" {
		t.Errorf("the chat's copy is %q", got)
	}
}

// Sending a file twice under one ID (a script's messageId) empties the
// user's own file.
func TestTruncates(t *testing.T) {
	fast(t)
	h := newThere(t)
	dir := t.TempDir()
	c := h.client(t, dir)
	defer c.Close()
	c.online()
	src := filepath.Join(filepath.Dir(dir), "wazzap-test-mine.txt")
	defer os.Remove(src)
	_ = os.WriteFile(src, []byte("precious"), 0o600)
	for range 2 {
		c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaDocument}, model.Draft{ID: "SAMEID"})
	}
	if got, _ := os.ReadFile(src); string(got) != "precious" {
		t.Errorf("the user's file is %q now", got)
	}
}

// A file deleted before it got there isn't sent.
func TestDeleteWaiting(t *testing.T) {
	fast(t)
	h := newThere(t)
	var off atomic.Bool
	off.Store(true)
	c := h.via(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) bool { return off.Load() && away(w) })
	defer c.Close()
	src := filepath.Join(t.TempDir(), "wrong.txt")
	_ = os.WriteFile(src, []byte("wrong"), 0o600)
	m := c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaDocument}, model.Draft{})
	if len(c.Transfers()) == 0 {
		t.Error("nothing shows it's waiting, so there's no way to cancel it")
	}
	c.Delete(m, true)
	off.Store(false)
	c.online()
	time.Sleep(time.Second)
	if x := h.has("rina", m.ID); x != nil && x.Kind != model.KindDeleted {
		t.Errorf("it was sent: %q", x.FileName)
	}
}

// WhenSent waits for a file that isn't even there yet.
func TestWhenSent(t *testing.T) {
	fast(t)
	h := newThere(t)
	hold := make(chan struct{})
	c := h.via(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut {
			<-hold
		}
		return false
	})
	defer c.Close()
	c.online()
	src := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(src, []byte("a"), 0o600)
	m := c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaDocument}, model.Draft{})
	went := make(chan error, 1)
	c.WhenSent("rina", m.ID, func(err error) { went <- err })
	select {
	case err := <-went:
		if h.has("rina", m.ID) == nil {
			t.Errorf("it says %v, and the file is still on this computer", err)
		}
	case <-time.After(1500 * time.Millisecond):
	}
	close(hold)
	// The server goes on with a request while it closes: its folder went
	// while the file was put in it.
	eventually(t, "sent", 5*time.Second, func() bool { return h.has("rina", m.ID) != nil })
	eventually(t, "its file deleted there", 3*time.Second, func() bool {
		ds, _ := filepath.Glob(filepath.Join(h.files, "*"))
		return len(ds) == 0
	})
}

// Canceling a download says nothing.
func TestCancelNotice(t *testing.T) {
	fast(t)
	video := filepath.Join(t.TempDir(), "clip.mp4")
	_ = os.WriteFile(video, make([]byte, 8<<20), 0o600)
	t.Setenv("WAZZAP_DEMO_VIDEO", video)
	h := newThere(t)
	c := h.via(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/files" {
			w.Header().Set("Content-Length", "8388608")
			for range 200 {
				if _, err := w.Write(make([]byte, 32<<10)); err != nil {
					return true
				}
				_ = http.NewResponseController(w).Flush()
				time.Sleep(2 * time.Millisecond)
			}
			return true
		}
		return false
	})
	defer c.Close()
	c.online()
	bad := 0
	for i := range 20 {
		m := &model.Message{ID: fmt.Sprint("v", i), ChatID: "rina", Media: model.MediaVideo}
		c.MediaFile(m)
		c.until("progress", func(e model.Event) bool {
			x, ok := e.(model.TransferEvent)
			return ok && x.MsgID == m.ID && x.Done > 0
		})
		c.CancelTransfer("rina", m.ID)
		c.until("end", func(e model.Event) bool {
			if n, ok := e.(model.NoticeEvent); ok {
				if bad == 0 {
					t.Log("notice:", n.Text)
				}
				bad++
			}
			x, ok := e.(model.TransferEvent)
			return ok && x.MsgID == m.ID && x.End
		})
	}
	if bad > 0 {
		t.Errorf("%d of 20 cancels showed an error", bad)
	}
	ps, _ := filepath.Glob(filepath.Join(c.dir, "media", "*.part"))
	if len(ps) > 0 {
		t.Errorf("left %v", ps)
	}
}

// A file that can't be opened doesn't hold up the others for ever.
func TestUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads all")
	}
	fast(t)
	h := newThere(t)
	dir := t.TempDir()
	c := h.client(t, dir)
	defer c.Close()
	src := filepath.Join(filepath.Dir(dir), "wazzap-test-locked.bin")
	f, _ := os.Create(src)
	_ = f.Truncate(bigCopy + 1) // not copied
	f.Close()
	defer os.Remove(src)
	c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaDocument}, model.Draft{})
	_ = os.Chmod(src, 0)
	next := filepath.Join(t.TempDir(), "next.txt")
	_ = os.WriteFile(next, []byte("n"), 0o600)
	m := c.SendFile("rina", model.Attachment{Path: next, Media: model.MediaDocument}, model.Draft{})
	eventually(t, "the next file there", 4*time.Second, func() bool { return h.has("rina", m.ID) != nil })
}

// The other computer's app starts again between a file's arrival and the
// call that sends it.
func TestRestart(t *testing.T) {
	fast(t)
	files := t.TempDir()
	h := newThere(t)
	restart := func() {
		h.s.Close()
		s := remote.Start(remote.Options{Port: h.port, Hosts: []string{"localhost"}, Token: token, Version: "test",
			Do: h.call, Host: h, Control: control{h}, Dir: files})
		h.in(func() { h.s = s })
		eventually(t, "listening", 5*time.Second, func() bool { return len(s.Status().Addrs) > 0 })
	}
	restart()
	var off atomic.Bool
	calls := make(chan struct{}, 100)
	c := h.via(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) bool {
		if off.Load() && strings.HasSuffix(r.URL.Path, "/SendFile") {
			calls <- struct{}{}
			return away(w)
		}
		return false
	})
	defer c.Close()
	c.online()
	off.Store(true)
	src := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(src, []byte("hello"), 0o600)
	m := c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaDocument}, model.Draft{})
	<-calls
	restart()
	off.Store(false)
	if !eventually(t, "sent", 5*time.Second, func() bool { return h.has("rina", m.ID) != nil }) {
		return
	}
	if x := h.has("rina", m.ID); x.FileSize != 5 {
		t.Errorf("its file was gone: %+v", x)
	}
	eventually(t, "its file deleted there", 3*time.Second, func() bool {
		ds, _ := filepath.Glob(filepath.Join(files, "remote-files", "*"))
		return len(ds) == 0
	})
}

// An upload cut halfway goes again, once, and a big one isn't read whole.
func TestCut(t *testing.T) {
	fast(t)
	h := newThere(t)
	var puts atomic.Int32
	c := h.via(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut && puts.Add(1) == 1 {
			_, _ = io.CopyN(io.Discard, r.Body, 50<<20)
			return away(w)
		}
		return false
	})
	defer c.Close()
	c.online()
	src := filepath.Join(t.TempDir(), "big.mp4")
	f, _ := os.Create(src)
	_ = f.Truncate(400 << 20)
	f.Close()
	var top atomic.Uint64
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				var s runtime.MemStats
				runtime.ReadMemStats(&s)
				top.Store(max(top.Load(), s.HeapInuse))
			}
		}
	}()
	m := c.SendFile("rina", model.Attachment{Path: src, Media: model.MediaVideo}, model.Draft{})
	eventually(t, "sent", 20*time.Second, func() bool { return h.has("rina", m.ID) != nil })
	close(stop)
	if x := h.has("rina", m.ID); x == nil || x.FileSize != 400<<20 || puts.Load() != 2 {
		t.Errorf("%+v, %d puts", x, puts.Load())
	}
	t.Logf("heap at most %d MB", top.Load()>>20)
	if top.Load() > 60<<20 {
		t.Error("too much memory")
	}
}

// A download cut halfway goes on where it stopped, and one file asked for
// twice comes once.
func TestCutDown(t *testing.T) {
	fast(t)
	video := filepath.Join(t.TempDir(), "clip.mp4")
	_ = os.WriteFile(video, bytes.Repeat([]byte("ab"), 2<<20), 0o600)
	t.Setenv("WAZZAP_DEMO_VIDEO", video)
	h := newThere(t)
	var gets atomic.Int32
	c := h.via(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/files" && gets.Add(1) == 1 {
			st, _ := os.Stat(video)
			w.Header().Set("Last-Modified", st.ModTime().UTC().Format(http.TimeFormat))
			w.Header().Set("Content-Length", strconv.Itoa(4<<20))
			_, _ = w.Write(bytes.Repeat([]byte("ab"), 1<<19))
			_ = http.NewResponseController(w).Flush()
			return away(w)
		}
		return false
	})
	defer c.Close()
	c.online()
	m := &model.Message{ID: "v", ChatID: "rina", Media: model.MediaVideo}
	end := func() (failed bool) {
		c.until("the end", func(e model.Event) bool {
			x, ok := e.(model.MediaEvent)
			failed = ok && x.Failed
			return ok
		})
		return failed
	}
	c.MediaFile(m)
	c.MediaFile(m)
	if end() || gets.Load() != 2 {
		t.Fatalf("it didn't go on: %d gets", gets.Load())
	}
	got, _ := os.ReadFile(c.MediaFile(m))
	if want, _ := os.ReadFile(video); !bytes.Equal(got, want) {
		t.Errorf("%d bytes came, not the %d of the file", len(got), len(want))
	}
	if ps, _ := filepath.Glob(filepath.Join(c.dir, "media", "*")); len(ps) != 1 {
		t.Errorf("left %v", ps)
	}
}

// The other computer replaces a video's file with its HD copy.
func TestHDVideo(t *testing.T) {
	fast(t)
	video := filepath.Join(t.TempDir(), "clip.mp4")
	_ = os.WriteFile(video, []byte("small"), 0o600)
	t.Setenv("WAZZAP_DEMO_VIDEO", video)
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()
	m := &model.Message{ID: "v", ChatID: "rina", Media: model.MediaVideo}
	c.MediaFile(m)
	c.until("the video", func(e model.Event) bool { _, ok := e.(model.MediaEvent); return ok })
	_ = os.WriteFile(video, []byte("in high definition"), 0o600)
	// What wa's dropSmallerMedia says.
	h.in(func() { h.s.AccountEvent("", h.b, model.MediaEvent{ChatID: "rina", MsgID: "v"}) })
	c.until("the event", func(e model.Event) bool { _, ok := e.(model.MediaEvent); return ok })
	c.MediaFile(m)
	c.until("the HD one", func(e model.Event) bool { _, ok := e.(model.MediaEvent); return ok })
	if data, _ := os.ReadFile(c.MediaFile(m)); string(data) == "small" {
		t.Error("the small one is still what plays")
	}
}
