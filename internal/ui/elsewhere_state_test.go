package ui

import (
	"strconv"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// reach is far's address and token.
func reach(far *farHost) (r accounts.Remote) {
	far.in(func() {
		r = accounts.Remote{URL: "http://127.0.0.1:" + strconv.Itoa(far.h.remoteCfg.port), Token: far.h.b.Pref(prefRemoteToken), Computer: "Desk"}
	})
	return r
}

// joinFar connects a new host to far's account i.
func joinFar(t *testing.T, far *farHost, i int) (*host, accounts.Remote, wire.Account) {
	t.Helper()
	r := reach(far)
	c, err := client.Look(t.Context(), r.URL, r.Token)
	if err != nil {
		t.Fatal(err)
	}
	h := newAccountsHost(t)
	a := c.Accounts[i]
	r.Dir = a.Dir
	h.useElsewhere(r, a)
	until(t, h, "connection", func() bool { return h.conn.State == model.StateOnline && len(h.b.Chats()) > 0 })
	return h, r, a
}

// A restarts: its server is up before its account's first state arrived.
func TestStartingRemovesAccount(t *testing.T) {
	far := newFarHost(t)
	h, _, _ := joinFar(t, far, 0)
	l := h.o.Accounts
	h.switchAccount("")
	until(t, h, "switch back", func() bool { return l.Active == "" })
	h.setBackgroundMode("accounts/2", accounts.Always)
	until(t, h, "background", func() bool {
		bg := h.bg["accounts/2"]
		return bg != nil && bg.conn.State == model.StateOnline
	})
	// As newHost leaves it until the first poll.
	far.in(func() {
		far.h.stopRemote()
		far.h.conn = model.ConnEvent{}
		far.h.applyRemote()
	})
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		h.settle()
		if l.Find("accounts/2") == nil {
			t.Fatal("the account was taken off the list and its data deleted")
		}
	}
}

// A makes a new token while B is connected.
func TestNewToken(t *testing.T) {
	far := newFarHost(t)
	h, _, _ := joinFar(t, far, 0)
	far.in(func() {
		far.h.b.SetPref(prefRemoteToken, "another")
		far.h.applyRemote()
	})
	m := h.b.Send("rina", model.Draft{Text: "lost?"})
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		h.settle()
	}
	ms := h.b.Messages("rina", 1)
	t.Logf("sent %v, state %v, last %v receipt %v", m.ID, h.conn.State, ms[0].ID, ms[0].Receipt)
	if h.conn.State != model.StateError {
		t.Errorf("state %v %q: it still says it's connected", h.conn.State, h.conn.Err)
	}
}

// B uses an account A keeps quiet ("Only while open").
func TestQuietAccountNotifies(t *testing.T) {
	far := newFarHost(t)
	joinFar(t, far, 1)
	far.in(func() { far.work.Receive("rina", "Rina", "hey") })
	time.Sleep(300 * time.Millisecond)
	far.in(func() {
		for _, n := range far.flush() {
			t.Errorf("A shows a notification of an account set to Only while open: %q %q", n.Title, n.Body)
		}
	})
}

// What the account has turned on at A shows in B's window.
func TestSharedSwitches(t *testing.T) {
	far := newFarHost(t)
	far.in(func() {
		far.h.b.SetPref("cmd_whisper", "on")
		far.h.b.SetPref(model.PrefKeepDeleted, "on")
	})
	r := reach(far)
	c, err := client.Look(t.Context(), r.URL, r.Token)
	if err != nil {
		t.Fatal(err)
	}
	b, err := client.Open(t.TempDir(), client.Config{URL: r.URL, Token: r.Token, Dir: c.Accounts[0].Dir, Computer: "Desk"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	u := New(b)
	u.Start(func() {})
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && u.conn.State != model.StateOnline; time.Sleep(10 * time.Millisecond) {
		u.applyEvents()
	}
	u.applyEvents()
	if b.Pref("cmd_whisper") != "on" {
		t.Fatal("not here yet")
	}
	if !u.grayCmds["whisper"] || !u.keepDeleted {
		t.Errorf("whisper offered %v, keep deleted shown as %v; both are on", u.grayCmds["whisper"], u.keepDeleted)
	}
}
