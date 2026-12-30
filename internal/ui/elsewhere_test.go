package ui

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
)

// farHost runs a host on a goroutine of its own, as another computer's app
// would.
type farHost struct {
	*bgTest
	do chan func()
}

func newFarHost(t *testing.T) *farHost {
	t.Helper()
	f := &farHost{bgTest: newBgTest(t, accounts.Off), do: make(chan func())}
	h := f.h
	h.o.RemoteDir = t.TempDir()
	h.b.SetPref(prefRemotePort, strconv.Itoa(freePort(t)))
	setExtra(h.b, prefRemote, true)
	h.applyRemote()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-quit:
				return
			case x := <-f.do:
				x()
			case x := <-h.remoteCalls:
				x()
			case <-h.wake:
				h.poll(false)
				h.pollBackground()
			case r := <-h.reqs:
				h.handle(r)
			case o := <-h.bgOpen:
				h.bgOpened(o)
			case o := <-h.switched:
				h.switchOpened(o)
			case <-h.bgDue:
				h.bgTick()
			}
		}
	}()
	t.Cleanup(func() {
		f.in(h.stopRemote)
		close(quit)
		<-done
	})
	return f
}

// in runs x on the far host's goroutine.
func (f *farHost) in(x func()) {
	done := make(chan struct{})
	f.do <- func() { defer close(done); x() }
	<-done
}

// until settles h until ok, or fails.
func until(t *testing.T, h *host, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		h.settle()
		select {
		case <-h.bgDue:
			h.bgTick()
		default:
		}
		if ok() {
			return
		}
	}
	t.Fatalf("no %s", what)
}

func TestAccountElsewhere(t *testing.T) {
	far := newFarHost(t)
	var at, token string
	far.in(func() {
		at, token = "http://127.0.0.1:"+strconv.Itoa(far.h.remoteCfg.port), far.h.b.Pref(prefRemoteToken)
	})
	c, err := client.Look(t.Context(), at, token)
	if err != nil || len(c.Accounts) != 2 || !c.Accounts[0].Open || c.Accounts[1].Name != "Work" {
		t.Fatalf("the accounts there: %+v, %v", c, err)
	}

	h := newAccountsHost(t)
	l := h.o.Accounts
	h.useElsewhere(accounts.Remote{URL: at, Token: token, Dir: c.Accounts[1].Dir, Computer: "Desk"}, c.Accounts[1])
	until(t, h, "connection", func() bool { return h.conn.State == model.StateOnline && len(h.b.Chats()) > 0 })
	if l.Active != "accounts/2" || l.Current().Name != "Work" || l.Current().Remote == nil {
		t.Fatalf("open: %+v", l.Current())
	}
	if _, own := botsOf(h.b).(*bot.Backend); own {
		t.Error("its bots run here too")
	}
	// It runs there although its mode is off, and shows as online.
	far.in(func() {
		if bg := far.h.bg[workDir]; bg == nil || bg.b == nil {
			t.Error("the account isn't running there")
		} else if far.work.Background() {
			t.Error("it doesn't show as online")
		}
		if len((remoteControl{far.h}).Accounts()) != 2 {
			t.Error("accounts are missing there")
		}
	})

	// A message there comes here, and one from here goes out there.
	far.in(func() { far.work.Receive("rina", "Rina", "from there") })
	until(t, h, "message", func() bool { ms := h.b.Messages("rina", 1); return len(ms) == 1 && ms[0].Text == "from there" })
	m := h.b.Send("rina", model.Draft{Text: "from here"})
	until(t, h, "sent message", func() bool {
		sent := false
		far.in(func() {
			ms := far.work.Messages("rina", 1)
			sent = len(ms) == 1 && ms[0].Text == "from here" && ms[0].ID == m.ID
		})
		return sent
	})
	// Read here, read there.
	h.markRead("rina")
	until(t, h, "reading", func() bool {
		read := false
		far.in(func() {
			for _, c := range far.work.Chats() {
				read = read || c.ID == "rina" && c.Unread == 0
			}
		})
		return read
	})

	// Ghost mode and AFK are the account's.
	b, a := withAuto(h.b)
	b.SetPref(model.PrefGhost, "on")
	a.SetAway("lunch")
	until(t, h, "away", func() bool {
		on := false
		far.in(func() {
			_, w := withAuto(far.h.bg[workDir].b)
			on = w.Ghost() && w.Away() != nil && w.Away().Reason == "lunch"
		})
		return on
	})
	if !a.Ghost() || a.Away() == nil || a.Away().Reason != "lunch" {
		t.Errorf("here: ghost %v, away %+v", a.Ghost(), a.Away())
	}
	b.SetPref(model.PrefGhost, "off")
	// Only the computer it's linked on answers for it.
	until(t, h, "end of ghost mode", func() bool {
		on := true
		far.in(func() { on = far.work.Pref(model.PrefGhost) == "on" })
		return !on
	})
	answers := func(ms []*model.Message) (n int) {
		for _, m := range ms {
			if m.FromMe && strings.Contains(m.Text, "lunch") {
				n++
			}
		}
		return n
	}
	far.in(func() { far.work.Receive("budi", "Budi", "Are you there?") })
	until(t, h, "answer while away", func() bool { return answers(h.b.Messages("budi", 10)) > 0 })
	time.Sleep(100 * time.Millisecond)
	h.settle()
	far.in(func() {
		if n := answers(far.work.Messages("budi", 10)); n != 1 {
			t.Errorf("answered %d times", n)
		}
	})

	// In the background here it notifies.
	h.notifyOK = true
	h.switchAccount("")
	until(t, h, "switch back", func() bool { return l.Active == "" })
	h.setBackgroundMode("accounts/2", accounts.Always)
	until(t, h, "background connection", func() bool {
		bg := h.bg["accounts/2"]
		return bg != nil && bg.conn.State == model.StateOnline
	})
	for _, r := range h.accountRows() {
		if r.Dir == "accounts/2" && len(r.checks()) != 0 {
			t.Error("it offers to check now and then")
		}
	}

	// Letting go of it here leaves it there.
	dir := l.Path("accounts/2")
	h.logoutAccount("accounts/2")
	h.settle()
	if len(l.Accounts) != 1 {
		t.Errorf("it's still here: %+v", l.Accounts)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("its data is still here: %v", err)
	}
	far.in(func() {
		if far.l.Find(workDir) == nil || !far.l.Find(workDir).Linked() {
			t.Error("it's gone there")
		}
	})
}

// TestDisconnectOnly checks that letting go of the only account, another
// computer's, leaves a new one to link.
func TestDisconnectOnly(t *testing.T) {
	far := newFarHost(t)
	var r accounts.Remote
	far.in(func() {
		r = accounts.Remote{URL: "http://127.0.0.1:" + strconv.Itoa(far.h.remoteCfg.port), Token: far.h.b.Pref(prefRemoteToken), Computer: "Desk"}
	})
	c, err := client.Look(t.Context(), r.URL, r.Token)
	if err != nil {
		t.Fatal(err)
	}
	h := newAccountsHost(t)
	h.useElsewhere(r, c.Accounts[0])
	until(t, h, "connection", func() bool { return h.conn.State == model.StateOnline })
	l := h.o.Accounts
	if err := l.Remove(""); err != nil {
		t.Fatal(err)
	}
	old := l.Active
	h.logout()
	until(t, h, "another account", func() bool { return l.Active != old })
	if len(l.Accounts) != 1 || l.Current().Remote != nil {
		t.Errorf("accounts %+v", l.Accounts)
	}
}

func TestParseAddress(t *testing.T) {
	for in, want := range map[string][2]string{
		"100.64.0.1":                      {"http://100.64.0.1:8642"},
		" http://100.64.0.1:9000/ ":       {"http://100.64.0.1:9000"},
		"http://100.64.0.1:8642/#abc-_1":  {"http://100.64.0.1:8642", "abc-_1"},
		"desk.tail1234.ts.net:8642":       {"http://desk.tail1234.ts.net:8642"},
		"https://desk.example.com/wazzap": {"https://desk.example.com/wazzap"},
		"http://[fd7a::1]":                {"http://[fd7a::1]:8642"},
	} {
		at, token, err := parseAddress(in)
		if err != nil || at != want[0] || token != want[1] {
			t.Errorf("%q: %q %q %v, want %q", in, at, token, err, want)
		}
	}
	for _, in := range []string{"", "#x", "ftp://a", "http://"} {
		if at, _, err := parseAddress(in); err == nil {
			t.Errorf("%q: %q", in, at)
		}
	}
	if at, token, _ := parseAddress(connectCode("http://100.64.0.1:8642", "tok")); at != "http://100.64.0.1:8642" || token != "tok" {
		t.Errorf("a connection code: %q %q", at, token)
	}
	if !strings.Contains(connectCode("a", "b"), "#") {
		t.Error("a code without its token")
	}
}
