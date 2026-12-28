package ui

import (
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The app starts with another computer's account open, and that one is off.
func TestStartAway(t *testing.T) {
	far := newFarHost(t)
	h, _, _ := joinFar(t, far, 0)
	l := h.o.Accounts
	h.b.Close()
	far.in(func() { far.h.stopRemote() })

	// The next start, as main and Run do it.
	b, err := OpenAccount(l, l.Active, nil)
	if err != nil {
		t.Fatal(err)
	}
	h2 := newHost(b, Options{Accounts: l, Open: h.o.Open})
	h2.notes.setChats(h2.b.Chats())
	h2.b.Start(h2.poke)
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		h2.settle()
	}
	defer h2.b.Close()
	if !h2.conn.State.LoggedIn() {
		t.Errorf("state %v after 4 s: the login screen shows, though %d chats are kept here", h2.conn.State, len(h2.b.Chats()))
	}
}

// The Connect to another computer dialog from the keyboard.
func TestConnectKeys(t *testing.T) {
	for _, login := range []bool{false, true} {
		st := newSlashTest(t, "rina")
		if login {
			st.u.conn = model.ConnEvent{State: model.StateQR, QR: "x"}
		}
		st.u.openConnect()
		for range 30 {
			st.frame()
		}
		if !st.r.Source().Focused(&st.u.connect.addr) {
			t.Errorf("login screen %v: nothing is focused as it opens: typing or Ctrl+V does nothing", login)
		}
		st.press(key.NameEscape)
		if st.u.dialog.isOpen() {
			t.Errorf("login screen %v: Esc doesn't close it", login)
		}
	}
}

// TestPastedAddress reads what people paste, mail's line breaks included.
func TestPastedAddress(t *testing.T) {
	for in, want := range map[string]string{
		" http://100.64.0.1:8642/#abcdefgh ijkl ": "http://100.64.0.1:8642 abcdefghijkl",
		"HTTP://Desk:8642/":                       "http://Desk:8642 ",
		"fd7a::1":                                 "http://[fd7a::1]:8642 ",
		"[fd7a::1]":                               "http://[fd7a::1]:8642 ",
		"http://100.64.0.1 :8642\n":               "http://100.64.0.1:8642 ",
		"http://100.64.0.1:8642/login":            "http://100.64.0.1:8642 ",
		"https://desk/#t":                         "https://desk t",
		"ftp://desk":                              "",
		"":                                        "",
	} {
		at, token, err := parseAddress(in)
		if got := at + " " + token; err == nil && got != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q, %v; want %q", in, got, err, want)
		}
	}
}

// Ghost mode and AFK end on A while B is away from it.
func TestPrefTurnedOffAway(t *testing.T) {
	far := newFarHost(t)
	far.in(func() { far.h.b.SetPref(model.PrefGhost, "on") })
	h, _, _ := joinFar(t, far, 0)
	until(t, h, "ghost mode", func() bool { _, a := withAuto(h.b); return a.Ghost() })
	far.in(func() { far.h.stopRemote(); far.h.b.SetPref(model.PrefGhost, "") })
	until(t, h, "offline", func() bool { return h.conn.State == model.StateOffline })
	far.in(func() { far.h.applyRemote() })
	until(t, h, "connection", func() bool { return h.conn.State == model.StateOnline })
	h.settle()
	if _, a := withAuto(h.b); a.Ghost() {
		t.Error("it still says ghost mode is on, which was turned off there")
	}
}
