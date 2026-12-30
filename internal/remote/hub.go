package remote

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// hub hands what an account's backend reports to the computers that use
// it (control.go), each event whole, unlike the watch's (events.go). There
// is one per account used from elsewhere, from its first stream until a
// while after its last: nothing is written for an account nobody uses.
type hub struct {
	mu    sync.Mutex
	epoch string
	seq   int         // the last line's number
	buf   []wire.Line // the lines up to seq, oldest first
	size  int         // the bytes of their events
	// changed is closed, and made anew, when a line comes.
	changed chan struct{}
	streams int            // open now
	clients map[string]int // their clients: one that reconnects has two for a while
	held    time.Time      // since when calls wait for the account to connect
	idle    *time.Timer    // ends the hub, while none is

	// On the UI goroutine only:
	prefs  map[string]string // the shared preferences, as last told
	mine   []string          // your latest messages told
	script bool              // a client listens to script events
	fronts map[string]bool   // the clients with the account in their window
	asked  time.Time         // when a client last called
}

// noticeFor is how long after a client's call the account's notices are
// its too: they answer it ("Couldn't block the contact."), or else what
// was done in this computer's window.
const noticeFor = 30 * time.Second

// How much a hub keeps for a client that lost its stream for a while. One
// that missed more reads everything again.
const (
	hubLines = 4000
	hubBytes = 8 << 20
)

func newHub() *hub {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return &hub{epoch: hex.EncodeToString(b[:]), changed: make(chan struct{}), prefs: map[string]string{}, fronts: map[string]bool{}, clients: map[string]int{}}
}

// add queues a line and wakes the streams.
func (h *hub) add(l wire.Line) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	h.buf = append(h.buf, l)
	h.size += len(l.Event)
	drop := 0
	for len(h.buf)-drop > hubLines || h.size > hubBytes && len(h.buf)-drop > 1 {
		h.size -= len(h.buf[drop].Event)
		drop++
	}
	if drop > 0 {
		h.buf = slices.Delete(h.buf, 0, drop)
	}
	close(h.changed)
	h.changed = make(chan struct{})
}

// restart makes every client read everything again: the account's backend
// is another one now.
func (h *hub) restart() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.epoch += "."
	h.buf, h.size = nil, 0
	close(h.changed)
	h.changed = make(chan struct{})
}

func (h *hub) cursor() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.at(h.seq)
}

func (h *hub) at(n int) string { return h.epoch + "-" + strconv.Itoa(n) }

// next returns the lines after a cursor, waiting for one until the wait is
// over. ok is false when lines after it are gone.
func (h *hub) next(ctx context.Context, cursor string, wait time.Duration) (ls []wire.Line, next string, ok bool) {
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		h.mu.Lock()
		epoch, s, found := strings.Cut(cursor, "-")
		n, err := strconv.Atoi(s)
		oldest := h.seq - len(h.buf) // the last one before buf
		if !found || err != nil || epoch != h.epoch || n > h.seq || n < oldest {
			h.mu.Unlock()
			return nil, "", false
		}
		if n < h.seq {
			ls = slices.Clone(h.buf[n-oldest:])
			for i := range ls {
				ls[i].Cursor = h.at(n + 1 + i)
			}
			next = h.at(h.seq)
			h.mu.Unlock()
			return ls, next, true
		}
		changed := h.changed
		h.mu.Unlock()
		select {
		case <-changed:
		case <-t.C:
			return nil, cursor, true
		case <-ctx.Done():
			return nil, cursor, true
		}
	}
}

// event passes on an event of b, the account's backend. Call it on the UI
// goroutine.
func (h *hub) event(b model.Backend, e model.Event, id string) {
	switch e := e.(type) {
	case model.ScriptEvent:
		if !h.script {
			return
		}
	case model.NoticeEvent:
		if time.Since(h.asked) > noticeFor {
			return
		}
	case model.MessageEvent:
		if e.Msg == nil {
			return
		}
		if e.Msg.FromMe {
			h.tell(e.Msg.ID)
		}
	case model.ChatEvent:
		if e.Chat == nil {
			return
		}
		// A message sent in this computer's window (or by a bot) comes as
		// its chat's last one alone: the window shows it by itself. The
		// other computer needs the message.
		if m := e.Chat.Last; m != nil && m.FromMe && h.tell(m.ID) {
			if ms := b.MessagesFrom(e.Chat.ID, m.ID, 1); len(ms) > 0 && ms[0].ID == m.ID {
				m = ms[0]
			}
			if l, ok := wire.EncodeEvent(model.MessageEvent{Msg: m}); ok {
				h.add(l)
			}
		}
	}
	if l, ok := wire.EncodeEvent(e); ok {
		l.ID = id
		h.add(l)
	}
	h.sharePrefs(b)
}

// tell notes that a message of yours is told of, and reports whether it
// wasn't.
func (h *hub) tell(id string) bool {
	if slices.Contains(h.mine, id) {
		return false
	}
	if len(h.mine) >= 256 {
		h.mine = slices.Delete(h.mine, 0, 128)
	}
	h.mine = append(h.mine, id)
	return true
}

// sharePrefs tells the shared preferences that changed since the last
// time: nothing says when one does. Call it on the UI goroutine.
func (h *hub) sharePrefs(b model.Backend) {
	if b == nil {
		return
	}
	for _, k := range wire.SharedPrefs {
		if v := b.Pref(k); v != h.prefs[k] {
			h.prefs[k] = v
			h.add(wire.Line{Pref: &wire.Pref{Key: k, Value: v}})
		}
	}
}
