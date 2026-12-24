package wa

import (
	"errors"
	"testing"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/store"
	waLog "github.com/polymorfa/hypermeow/util/log"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// WhenSent answers once nothing about a message is on its way, with why
// something of it failed, and at once for one that is there already.
func TestOutgoing(t *testing.T) {
	var o outgoing
	var got []error
	note := func(err error) { got = append(got, err) }
	o.when("c", "m", note)
	if len(got) != 1 || got[0] != nil {
		t.Fatalf("one that isn't on its way: %v", got)
	}
	got = nil
	sent, edited := o.going("c", "m"), o.going("c", "m")
	o.when("c", "m", note)
	o.when("c", "other", note)
	if len(got) != 1 {
		t.Fatalf("answered early, or for another message: %v", got)
	}
	bad := errors.New("no")
	sent(bad)
	sent(nil) // counts once
	if len(got) != 1 {
		t.Fatal("answered with the edit on its way")
	}
	edited(nil)
	if len(got) != 2 || got[1] != bad {
		t.Fatalf("got %v", got)
	}
	// One that failed before it's asked about says so, once.
	o.going("c", "m")(bad)
	o.when("c", "m", note)
	o.when("c", "m", note)
	if len(got) != 4 || got[2] != bad || got[3] != nil {
		t.Fatalf("got %v", got)
	}
	// What's done next doesn't fail for what failed before.
	o.going("c", "m")(bad)
	o.going("c", "m")(nil)
	o.when("c", "m", note)
	if got[4] != nil || len(o.m) != 0 {
		t.Fatalf("got %v, %d kept", got, len(o.m))
	}
}

// What can't go says so: a message, and what's done to one offline.
func TestWhenSentFails(t *testing.T) {
	b := testBackend(t)
	b.cli = whatsmeow.NewClient(&store.Device{}, waLog.Noop) // unlinked: sends fail offline
	wait := func(what string, m *model.Message) {
		t.Helper()
		c := make(chan error, 1)
		b.WhenSent(m.ChatID, m.ID, func(err error) { c <- err })
		select {
		case err := <-c:
			if err == nil {
				t.Errorf("%s: no error", what)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: never answered", what)
		}
	}
	m, _, err := b.SendPayload("123@g.us", `{"conversation":"x"}`, model.PayloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wait("a message", m)
	if got, ok := b.store.message(b.ctx, m.ChatID, m.ID); !ok || got.Receipt != model.Failed {
		t.Errorf("it isn't marked failed: %+v", got)
	}
	b.cli = nil
	for what, f := range map[string]func(){
		"an edit":    func() { b.Edit(m, model.Draft{Text: "y"}) },
		"a reaction": func() { b.React(m, "👍") },
		"a delete":   func() { b.Delete(m, true) },
		"a pin":      func() { b.PinMessage(m, time.Hour) },
	} {
		f()
		wait(what, m)
	}
}
