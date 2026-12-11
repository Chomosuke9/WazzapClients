package wa

import "testing"

// TestReactHolds checks that a sticker reaction taken out to make room
// comes back only if nothing took it back (or showed it was never sent)
// while it was held.
func TestReactHolds(t *testing.T) {
	var h reactHolds
	h.hold("c/a")
	if !h.release("c/a") {
		t.Error("a held reaction doesn't come back")
	}
	if h.release("c/a") {
		t.Error("a released reaction came back twice")
	}
	h.hold("c/b")
	h.takenBack("c/b")
	if h.release("c/b") {
		t.Error("a reaction taken back while held came back")
	}
	h.takenBack("c/x") // not held: nothing to note
	if h.release("c/x") {
		t.Error("a reaction never held came back")
	}
}
