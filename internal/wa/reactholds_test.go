package wa

import "testing"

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
