package ui

import (
	"strconv"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
)

// Smartwatch access turned off while another computer uses an account
// that is Off in the background: the account goes back to Off.
func TestStopRemote(t *testing.T) {
	far := newFarHost(t)
	var c client.Config
	far.in(func() {
		c = client.Config{URL: "http://127.0.0.1:" + strconv.Itoa(far.h.remoteCfg.port), Token: far.h.b.Pref(prefRemoteToken), Dir: workDir}
	})
	b, err := client.Open(t.TempDir(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.Start(func() {})
	ok := func() (x bool) {
		far.in(func() { bg := far.h.bg[workDir]; x = bg != nil && bg.b != nil && !far.work.Background() })
		return
	}
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never ran in front there")
		}
	}
	far.in(func() {
		setExtra(far.h.b, prefRemote, false)
		far.h.applyRemote()
	})
	time.Sleep(500 * time.Millisecond)
	far.in(func() {
		h := far.h
		if h.remote != nil {
			t.Fatal("still on")
		}
		if h.bg[workDir] != nil || !far.work.Closed() {
			t.Errorf("Work, whose mode is Off, still runs with Smartwatch access off (shows as online: %v); in use %v, in front %v",
				!far.work.Background(), h.inUse, h.inFront)
		}
	})
}

// The last computer leaves while a message it sent is still going.
func TestLeaveWhileSending(t *testing.T) {
	bt := newBgTest(t, accounts.Off)
	h := bt.h
	remoteControl{h}.Use(workDir, true)
	h.settle()
	bt.tick()
	bg := h.bg[workDir]
	if bg == nil || bg.b == nil {
		t.Fatal("Work doesn't run")
	}
	m := &model.Message{ID: "video", ChatID: "rina", FromMe: true, Receipt: model.Pending, Time: testNow()}
	// What wa's SendFile reports.
	h.bgEvents(bg, []model.Event{model.ChatEvent{Chat: &model.Chat{ID: "rina", Last: m}}})
	remoteControl{h}.Use(workDir, false)
	h.awaitClosed(workDir)
	if bt.work.Closed() {
		t.Error("the account closed while the message was on its way")
	}
	if bg = h.bg[workDir]; bg == nil {
		return
	}
	h.bgEvents(bg, []model.Event{model.ReceiptEvent{ChatID: "rina", IDs: []string{"video"}, Receipt: model.Sent}})
	h.awaitClosed(workDir)
	if !bt.work.Closed() {
		t.Error("it goes on once the message went")
	}
}

// What another computer joined or made mustn't move this window.
func TestOthersAnswers(t *testing.T) {
	b := mock.New()
	u := New(b)
	u.Start(func() {})
	u.applyEvents()
	at := func() string {
		if u.selected == nil {
			return ""
		}
		return u.selected.ID
	}
	was := at()
	u.inviteJoined(model.JoinedEvent{Code: "abc", ChatID: "work"}) // its answer comes to every window of the account
	if at() != was {
		t.Errorf("the window went from %q to %q", was, at())
	}
}

// The account another computer sends from goes to the background, and that
// computer leaves, while the message is on its way.
func TestLeaveWhileSendingOpen(t *testing.T) {
	bt := newBgTest(t, accounts.Off)
	h := bt.h
	h.switchAccount(workDir)
	h.settle()
	remoteControl{h}.Use(workDir, true)
	m := &model.Message{ID: "video", ChatID: "rina", FromMe: true, Receipt: model.Pending, Time: testNow()}
	noteSending(h.sending, model.ChatEvent{Chat: &model.Chat{ID: "rina", Last: m}})
	h.switchAccount("")
	h.settle()
	if h.bg[workDir] == nil || !h.bg[workDir].sending["video"] {
		t.Fatal("the message on its way is forgotten")
	}
	remoteControl{h}.Use(workDir, false)
	h.awaitClosed(workDir)
	if bt.work.Closed() {
		t.Error("the account closed while the message was on its way")
	}
}
