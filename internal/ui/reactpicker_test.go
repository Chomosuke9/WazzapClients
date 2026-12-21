package ui

import (
	"testing"
)

// TestReactionPickerUnderBar checks that the reaction bar's "+" keeps the
// bar and opens the picker under it, as WhatsApp Web does, with its search
// focused, and that the bar's emojis there react and close it.
func TestReactionPickerUnderBar(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	target := u.msgs[len(u.msgs)-1]
	for _, m := range u.msgs {
		if !m.FromMe && canReact(m.ChatID, m) {
			target = m
		}
	}
	u.mouse.X, u.mouse.Y = 700, 400
	u.openMessageMenu(target)
	for range 30 {
		st.frame()
	}
	u.btn("react:more").Click()
	for range 30 {
		st.frame()
	}
	e := &u.picker
	if !e.open || e.mode != pickReaction || !e.fromBar {
		t.Fatalf("after +: picker open %v, mode %v, under the bar %v", e.open, e.mode, e.fromBar)
	}
	if u.ctx.kind != ctxNone && !u.ctx.barMoved {
		t.Error("the closing menu still draws the bar")
	}
	if !st.r.Source().Focused(&e.search) {
		t.Error("the picker's search isn't focused")
	}
	u.btn("preact:1").Click()
	for range 30 {
		st.frame()
	}
	u.applyEvents()
	if e.open {
		t.Error("reacting from the bar left the picker open")
	}
	for _, m := range u.msgs {
		if m.ID == target.ID && m.MyReaction == "" {
			t.Error("the bar's first emoji didn't react")
		}
	}

	// Opened from elsewhere (a menu's React), it has no bar.
	u.openPicker(pickReaction, target)
	if e.fromBar {
		t.Error("a picker opened without the bar thinks it's under it")
	}
	for range 30 {
		st.frame()
	}
	if !st.r.Source().Focused(&e.search) {
		t.Error("the search of a picker opened from a menu isn't focused")
	}
}
