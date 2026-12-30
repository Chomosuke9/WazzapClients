package ui

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
)

// freezable forwards to addr until frozen: then it reads and writes nothing,
// as a computer that fell asleep.
func freezable(t *testing.T, addr string) (url string, frozen *atomic.Bool) {
	t.Helper()
	frozen = new(atomic.Bool)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	pump := func(dst, src net.Conn) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			for frozen.Load() {
				time.Sleep(5 * time.Millisecond)
			}
			if n > 0 {
				if _, err := dst.Write(buf[:n]); err != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		dst.Close()
		src.Close()
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				up, err := net.Dial("tcp", addr)
				if err != nil {
					c.Close()
					return
				}
				go pump(up, c)
				pump(c, up)
			}()
		}
	}()
	return "http://" + ln.Addr().String(), frozen
}

// Another computer asks for an account while A is switching to it.
func TestUseWhileSwitching(t *testing.T) {
	bt := newBgTest(t, accounts.Off)
	h := bt.h
	gate := make(chan struct{})
	open := h.o.Open
	h.o.Open = func(dir string) (model.Backend, error) {
		b, err := open(dir)
		<-gate
		return b, err
	}
	h.switchAccount(workDir)
	c := remoteControl{h}
	c.Use(workDir, true)
	h.bgTick()
	time.Sleep(50 * time.Millisecond)
	n := bt.workOpens()
	close(gate)
	h.settle()
	if n > 1 || h.bg[workDir] != nil {
		t.Errorf("the account was opened %d times at once; still in the background too: %v", n, h.bg[workDir] != nil)
	}
}

// The same, in the dialog.
func TestSelfDialog(t *testing.T) {
	far := newFarHost(t)
	r := reach(far)
	st := newSlashTest(t, "rina")
	far.in(func() {
		st.u.host = far.h
		st.u.backend.SetPref(prefRemoteToken, r.Token)
		st.u.openConnect()
		st.u.connect.addr.SetText(r.URL + "/#" + r.Token)
		st.u.startConnect()
	})
	if st.u.connect.err == "" {
		t.Error("this computer's own code is taken")
	}
}

// B sleeps a while longer than A waits for it; a message comes meanwhile.
func TestMissedNotify(t *testing.T) {
	far := newFarHost(t)
	h, _, _ := joinFar(t, far, 0)
	h.notifyOK, h.notes.enabled = true, true
	h.focused = false
	time.Sleep(200 * time.Millisecond)
	h.settle()
	t.Logf("before: %+v late %v", h.notes.chats["rina"], h.notes.late)
	// B's stream ends and A forgets where it was (as a minute later).
	far.in(func() {
		far.h.stopRemote()
		far.h.me().Receive("rina", "Rina", "while you slept")
	})
	time.Sleep(50 * time.Millisecond)
	far.in(func() { far.h.applyRemote() })
	until(t, h, "chat", func() bool {
		for _, c := range h.b.Chats() {
			if c.ID == "rina" && c.Last != nil && c.Last.Text == "while you slept" {
				return true
			}
		}
		return false
	})
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		h.settle()
	}
	t.Logf("after: %+v", h.notes.chats["rina"])
	if n := len(h.notes.pending); n > 1 {
		t.Errorf("%d notify", n)
	}
	if len(h.notes.pending) == 0 && len(h.notes.shown) == 0 {
		t.Errorf("unread on the badge: %d; nothing notified", h.notes.unread)
	}
}

// Switching away from an account whose computer stopped answering.
func TestSwitchAwayFrozen(t *testing.T) {
	far := newFarHost(t)
	r := reach(far)
	c, err := client.Look(t.Context(), r.URL, r.Token)
	if err != nil {
		t.Fatal(err)
	}
	url, frozen := freezable(t, strings.TrimPrefix(r.URL, "http://"))
	r.URL = url
	h := newAccountsHost(t)
	h.useElsewhere(r, c.Accounts[0])
	until(t, h, "connection", func() bool { return h.conn.State == model.StateOnline && len(h.b.Chats()) > 0 })
	h.b.Account()
	h.b.Avatar(h.conn.MeID) // as the window shows it
	ds, _ := os.ReadDir(filepath.Join(h.o.Accounts.Path("accounts/2"), "avatars"))
	t.Logf("%d pictures kept; account %q, me %q", len(ds), h.b.Account().ID, h.conn.MeID)
	frozen.Store(true)
	begin := time.Now()
	h.switchAccount("")
	call := time.Since(begin)
	h.settle()
	frozen.Store(false)
	t.Logf("the click held the UI goroutine %v; the switch took %v; active %q", call, time.Since(begin), h.o.Accounts.Active)
	if time.Since(begin) > 2*time.Second {
		t.Errorf("too long")
	}
}

// An account is let go of while it's being opened.
func TestForgetWhileSwitching(t *testing.T) {
	far := newFarHost(t)
	h, _, _ := joinFar(t, far, 0)
	l := h.o.Accounts
	h.switchAccount("")
	until(t, h, "switch back", func() bool { return l.Active == "" })
	h.switchAccount("accounts/2")
	h.logoutAccount("accounts/2")
	defer func() {
		if e := recover(); e != nil {
			t.Errorf("panicked: %v", e)
		}
	}()
	h.settle()
	t.Logf("active %q, accounts %+v", l.Active, l.Accounts)
	if l.Current() == nil {
		t.Error("the open account isn't on the list")
	}
	h.switchAccount("")
	h.settle()
}

// The account on A is another one now, under the same Dir.
func TestOtherAccountSameDir(t *testing.T) {
	far := newFarHost(t)
	h, _, _ := joinFar(t, far, 1)
	l := h.o.Accounts
	far.in(func() { far.h.stopRemote() })
	until(t, h, "offline", func() bool { return h.conn.State == model.StateOffline })
	h.b.Send("rina", model.Draft{Text: "from my work account"})
	// A: Work logs out, and another number is linked, in accounts/2 again.
	var other interface {
		Messages(string, int) []*model.Message
	}
	far.in(func() {
		o := otherAccount()
		other = o
		(remoteControl{far.h}).Use(workDir, false) // a minute later
		far.h.stopBg(workDir)
		_ = far.l.Remove(workDir)
		dir, _ := far.l.Add()
		a := far.l.Find(dir)
		a.ID, a.Name, a.Phone = "15559999@s.whatsapp.net", "Somebody Else", "+1 555 9999"
		open := far.h.o.Open
		far.h.o.Open = func(d string) (model.Backend, error) {
			if d == far.workDir {
				return o, nil
			}
			return open(d)
		}
		far.h.applyRemote()
	})
	until(t, h, "connection", func() bool { return h.conn.State == model.StateOnline || h.conn.State == model.StateError })
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		h.settle()
	}
	far.in(func() {
		for _, m := range other.Messages("rina", 5) {
			if m.Text == "from my work account" {
				t.Errorf("the message went out from another account (%s); B's row is now %q", "Somebody Else", l.Current().Name)
			}
		}
	})
}

func otherAccount() *mock.Backend {
	return mock.NewAccount("Somebody Else", "+1 555 9999", "15559999@s.whatsapp.net")
}

func (h *host) me() *mock.Backend {
	_, a := withAuto(h.b)
	return a.Backend.(*mock.Backend)
}

// An account is disconnected while it's being opened, and another one added
// at once: it gets another directory, and the first one's backend isn't
// taken for it.
func TestForgetThenAdd(t *testing.T) {
	far := newFarHost(t)
	h, r, a := joinFar(t, far, 0)
	l := h.o.Accounts
	h.switchAccount("")
	until(t, h, "switch back", func() bool { return l.Active == "" })
	other := filepath.Join(l.Path(""), "accounts", "9")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	h.switchAccount("accounts/2")
	h.logoutAccount("accounts/2")
	for _, x := range h.accountRows() {
		if x.Dir == "accounts/2" {
			t.Error("it's still in the switcher")
		}
	}
	h.useElsewhere(r, a) // the same one, connected again
	until(t, h, "connection", func() bool { return l.Active == "accounts/3" && h.conn.State == model.StateOnline })
	if l.Find("accounts/2") != nil {
		t.Error("the one disconnected is still on the list")
	}
	if _, err := os.Stat(l.Path("accounts/2")); err == nil {
		t.Error("what it kept is still there")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("another account's files are gone")
	}
}

// The other computer's token is typed anew while the account opens with the
// old one.
func TestNewTokenWhileOpening(t *testing.T) {
	far := newFarHost(t)
	h, r, a := joinFar(t, far, 1)
	l := h.o.Accounts
	h.switchAccount("")
	until(t, h, "switch back", func() bool { return l.Active == "" })
	h.awaitClosed("accounts/2")
	l.Find("accounts/2").Remote.Token = "old"
	h.switchAccount("accounts/2")
	h.useElsewhere(r, a)
	until(t, h, "connection", func() bool { return l.Active == "accounts/2" && h.conn.State == model.StateOnline })
}
