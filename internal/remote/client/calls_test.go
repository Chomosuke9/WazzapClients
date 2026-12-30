package client

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

func (h *there) req(ctx context.Context, t *testing.T, method, path, client string, body []byte) *http.Response {
	t.Helper()
	r, _ := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:"+strconv.Itoa(h.port)+path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set(wire.ClientHeader, client)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (h *there) rpc(t *testing.T, method, id string, args ...any) (int, string) {
	t.Helper()
	data, _ := wire.Args(args...)
	res := h.req(t.Context(), t, "POST", "/v1/rpc/"+method+"?account=&id="+id, "X", data)
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

func (h *there) open(t *testing.T, client string) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	res := h.req(ctx, t, "GET", "/v1/stream?account=&cursor=", client, nil)
	r := bufio.NewReader(res.Body)
	if _, err := r.ReadBytes('\n'); err != nil {
		t.Fatal(err)
	}
	go io.Copy(io.Discard, r)
	return func() { cancel(); res.Body.Close() }
}

// The stream a network change left behind ends after the client's new one
// began: the account mustn't stop showing as online.
func TestLateLeave(t *testing.T) {
	h := newThere(t)
	old := h.open(t, "X")
	h.rpc(t, "SetBackground", "", false)
	defer h.open(t, "X")() // the client reconnects...
	h.rpc(t, "SetBackground", "", false)
	old() // ...and only now the server notices the old one is gone
	time.Sleep(300 * time.Millisecond)
	h.in(func() {
		if !h.front {
			t.Error("the account isn't in front any more, though its client is still there with it in its window")
		}
	})
}

// A poll whose answer was lost is sent again after the server restarted.
func TestRepeatAfterRestart(t *testing.T) {
	h := newThere(t)
	h.dir = t.TempDir()
	h.s.Close()
	http.DefaultClient.CloseIdleConnections()
	h.serve()
	polls := func() (n int) {
		h.in(func() {
			for _, m := range h.b.Messages("rina", 50) {
				if m.Poll != nil && m.Text == "Where?" {
					n++
				}
			}
		})
		return n
	}
	p := model.Poll{Question: "Where?", Options: []string{"a", "b"}}
	h.rpc(t, "SendPoll", "job-1", "rina", p)
	h.rpc(t, "SendPoll", "job-1", "rina", p)
	if n := polls(); n != 1 {
		t.Fatalf("%d polls before the restart", n)
	}
	h.s.Close()
	http.DefaultClient.CloseIdleConnections()
	h.serve()
	h.rpc(t, "SendPoll", "job-1", "rina", p)
	if n := polls(); n != 1 {
		t.Errorf("%d polls after the restart", n)
	}
}

// One message with a date or a place JSON can't say hides its whole chat.
func TestOddValues(t *testing.T) {
	for name, m := range map[string]*model.Message{
		"event in year 57000":       {ID: "odd", ChatID: "rina", Text: "Party", Time: time.Now(), Event: &model.EventInfo{Name: "Party", Start: time.Unix(1766000000000, 0)}},
		"poll ending in year 57000": {ID: "odd", ChatID: "rina", Text: "Poll", Time: time.Now(), Poll: &model.PollState{End: time.UnixMilli(1766000000000000)}},
		"NaN place":                 {ID: "odd", ChatID: "rina", Time: time.Now(), Location: &model.Location{Lat: math.NaN()}},
	} {
		if _, err := wire.Marshal([]any{[]*model.Message{m}}); err != nil {
			t.Errorf("%s: the page isn't written: %v", name, err)
		}
		if _, ok := wire.EncodeEvent(model.MessageEvent{Msg: m}); !ok {
			t.Errorf("%s: its event is dropped", name)
		}
	}
}

// 256 answers that it couldn't be done yet push out the calls that were.
func TestForgotten(t *testing.T) {
	h := newThere(t)
	count := func() (n int) {
		h.in(func() {
			for _, m := range h.b.Messages("rina", 50) {
				if m.Poll != nil {
					n++
				}
			}
		})
		return n
	}
	before := count()
	p := model.Poll{Question: "Where?", Options: []string{"a", "b"}}
	var away bool
	accountGone = func() bool { return away }
	defer func() { accountGone = nil }()
	h.in(func() { away = true })
	for range 256 {
		if code, _ := h.rpc(t, "SendPoll", "job-1", "rina", p); code != 503 {
			t.Fatal(code)
		}
	}
	h.in(func() { away = false })
	h.rpc(t, "SendPoll", "job-1", "rina", p)
	h.rpc(t, "SendPoll", "job-1", "rina", p) // its answer was lost
	if n := count() - before; n != 1 {
		t.Errorf("sent %d times", n)
	}
}

// A file put here for a call that waits is deleted when the server restarts.
func TestSweptFile(t *testing.T) {
	h := newThere(t)
	dir := t.TempDir()
	h.dir = dir
	h.s.Close()
	http.DefaultClient.CloseIdleConnections()
	h.serve()
	res := h.req(t.Context(), t, "PUT", "/v1/files?name=a.txt", "X", []byte("hello"))
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	var path string
	if err := wire.Results(data, &path); err != nil {
		t.Fatal(err)
	}
	h.s.Close() // "Every network" is turned on, or the app updated itself
	http.DefaultClient.CloseIdleConnections()
	h.serve()
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}

// A call that waited here for the account goes out before WhatsApp is
// connected, which fails it.
func TestTooEarly(t *testing.T) {
	h := newThere(t)
	defer h.open(t, "X")()
	h.in(func() { h.conn = model.ConnEvent{State: model.StateConnecting} })
	code, out := h.rpc(t, "Send", "job-1", "rina", model.Draft{ID: "AB12", Text: "typed on the train"})
	if code == 200 {
		t.Errorf("sent while the account was still connecting: %.80s", out)
	}
	h.in(func() { h.conn.State = model.StateOnline })
	if code, _ := h.rpc(t, "Send", "job-1", "rina", model.Draft{ID: "AB12", Text: "typed on the train"}); code != 200 {
		t.Errorf("once connected: %d", code)
	}
}

// A script's events are asked for again once the other computer's server is
// another one, which knows nothing of them.
func TestListenAgain(t *testing.T) {
	h := newThere(t)
	c := h.client(t, t.TempDir())
	defer c.Close()
	c.online()
	if _, err := c.ScriptCall(t.Context(), "listen", []any{"messages.upsert"}); err != nil {
		t.Log(err) // the demo gives no script events
	}
	h.s.Close()
	c.until("loss", func(e model.Event) bool { x, ok := e.(model.ConnEvent); return ok && x.State == model.StateOffline })
	h.serve()
	c.until("connection", func(e model.Event) bool { x, ok := e.(model.ConnEvent); return ok && x.State == model.StateOnline })
	for range 100 {
		h.in(func() {
			h.s.AccountEvent("", h.b, model.ScriptEvent{Name: "messages.upsert", Value: func() any { return "x" }})
		})
		time.Sleep(20 * time.Millisecond)
		for _, e := range c.Poll() {
			if x, ok := e.(model.ScriptEvent); ok && x.Name == "messages.upsert" {
				return
			}
		}
	}
	t.Error("the script hears nothing any more")
}
