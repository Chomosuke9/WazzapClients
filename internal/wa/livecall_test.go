package wa

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestCallsInstall checks that meowcaller could take over the client's
// call handlers (it reaches into hypermeow's client for them, and says
// so only in the log when it can't), and that calls that can't be
// placed say why.
func TestCallsInstall(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if b.caller == nil {
		t.Fatal("no call client")
	}
	if err := b.caller.HookError(); err != nil {
		t.Errorf("meowcaller couldn't hook the client: %v", err)
	}
	b.StartCall("12345-678@g.us", false)
	b.StartCall("628123456789@s.whatsapp.net", true) // not linked
	notices := 0
	for _, ev := range b.Poll() {
		switch ev.(type) {
		case model.NoticeEvent:
			notices++
		case model.CallEvent:
			t.Errorf("a call started: %+v", ev)
		}
	}
	if notices != 2 {
		t.Errorf("%d notices, want 2", notices)
	}
	b.EndCall() // no call: nothing happens
	b.Close()
	log, err := os.ReadFile(filepath.Join(dir, "wazzap.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "raw call adapter") {
		t.Errorf("meowcaller couldn't hook the client:\n%s", log)
	}
}

// TestLiveCallCards checks that a call this computer took part in is stored
// as what came of it here, and one left ringing isn't stored by its end.
func TestLiveCallCards(t *testing.T) {
	b := testBackend(t)
	const chat = "111111111111@lid"
	began := b.now().Add(-time.Minute)
	for _, c := range []struct {
		id                 string
		incoming, connects bool
		answered, declined bool
		stored             bool
		want               model.CallOutcome
	}{
		{id: "IN", incoming: true, connects: true, answered: true, stored: true, want: model.CallAnswered},
		{id: "NO", incoming: true, declined: true, stored: true, want: model.CallDeclined},
		{id: "OUT", connects: true, stored: true, want: model.CallAnswered},
		{id: "UNANSWERED", stored: true, want: model.CallMissed},
		{id: "ELSEWHERE", incoming: true},
	} {
		lc := &callSession{b: b, began: began, answered: c.answered, declined: c.declined}
		lc.info = model.LiveCall{ID: c.id, ChatID: chat, Incoming: c.incoming, Video: true}
		if c.connects {
			lc.info.Since = b.now().Add(-15 * time.Second)
		}
		lc.finish("")
		m, ok := b.store.message(b.ctx, chat, c.id)
		if ok != c.stored {
			t.Errorf("%s: stored %v, want %v", c.id, ok, c.stored)
			continue
		}
		if !ok {
			continue
		}
		if m.Call == nil || m.Call.Outcome != c.want || !m.Call.Video || m.Call.Group || m.FromMe == c.incoming {
			t.Errorf("%s: came as %+v, from me %v", c.id, m.Call, m.FromMe)
		} else if c.connects && (m.Call.Secs < 14 || m.Call.Secs > 17) {
			t.Errorf("%s: lasted %d seconds", c.id, m.Call.Secs)
		}
	}
}
