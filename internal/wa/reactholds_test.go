package wa

import (
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestReactHolds checks that a sticker reaction taken out to make room
// comes back, with the payload it was last sent with, only if nothing
// took it back, showed it was never sent or wiped the account while it
// was held.
func TestReactHolds(t *testing.T) {
	var h reactHolds
	var back []stickerReact
	put := func(r stickerReact) { back = append(back, r) }
	release := func(key string) bool {
		t.Helper()
		n := len(back)
		h.release(key, put)
		return len(back) > n
	}

	h.hold("c/a")
	h.took("c/a", stickerReact{sid: "a", payload: []byte("before")})
	h.payload("c/a", []byte("sent"))
	if !release("c/a") || string(back[len(back)-1].payload) != "sent" {
		t.Errorf("a held reaction came back as %+v", back)
	}
	if release("c/a") {
		t.Error("a released reaction came back twice")
	}

	// Taken back after the hold, even before it was taken out.
	h.hold("c/b")
	h.takenBack("c/b")
	h.took("c/b", stickerReact{sid: "b"})
	if release("c/b") {
		t.Error("a reaction taken back while held came back")
	}

	h.takenBack("c/x") // not held: nothing to note
	if release("c/x") {
		t.Error("a reaction never held came back")
	}

	h.hold("c/d") // held, but not taken out (it was gone already)
	if release("c/d") {
		t.Error("a reaction that wasn't taken out came back")
	}

	h.hold("c/e")
	h.took("c/e", stickerReact{sid: "e"})
	h.dropAll()
	if release("c/e") {
		t.Error("a reaction came back after the account was wiped")
	}
}

// TestReactHoldsRevoke checks the interleavings of a delete for everyone
// with a sticker reaction held by ReactSticker, through the store: a hold
// is registered before its reaction is taken out, and put back under the
// holds' lock, so the delete either marks it or finds it again.
func TestReactHoldsRevoke(t *testing.T) {
	b := testBackend(t)
	const chat, parent = "g@g.us", "m1"
	r := stickerReact{sid: "s1", who: meVoter, ts: 1, payload: []byte("p")}
	present := func() bool {
		_, err := b.store.stickerReactPayload(b.ctx, chat, r.sid)
		return err == nil
	}
	revoke := func() {
		b.revoke(b.ctx, chat, parsed{target: r.sid, msg: storedMsg{Message: &model.Message{ChatID: chat, ID: "rv", Time: time.Unix(1_800_000_000, 0)}}})
	}
	key := chat + "/" + r.sid
	put := func(o stickerReact) { _ = b.store.putStickerReact(b.ctx, b.db, chat, parent, o) }
	take := func() {
		t.Helper()
		if err := b.store.putStickerReact(b.ctx, b.db, chat, parent, r); err != nil {
			t.Fatal(err)
		}
		b.reactHolds.hold(key)
		got, ok := b.store.takeStickerReact(b.ctx, chat, r.sid)
		if !ok {
			t.Fatal("not taken out")
		}
		b.reactHolds.took(key, got)
	}

	// The delete comes while it's out: it doesn't come back.
	take()
	revoke()
	b.reactHolds.release(key, put)
	if present() {
		t.Error("a reaction deleted while it was held came back")
	}

	// The delete comes after it's back: it goes.
	take()
	b.reactHolds.release(key, put)
	if !present() {
		t.Fatal("a held reaction didn't come back")
	}
	revoke()
	if present() {
		t.Error("a reaction deleted after it came back stayed")
	}
}
