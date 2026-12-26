package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

// TestRailTip rests the pointer on the rail's buttons: a button's name
// shows after a moment, the next one's at once, and none after a click or
// once the pointer left.
func TestRailTip(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	tip := &u.rail.tip
	move := func(p image.Point) {
		st.r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(p.X), float32(p.Y))})
		st.frame()
		st.frame()
	}
	// Buttons by where they are: down the rail until one is hovered.
	find := func(hovered func() bool) image.Point {
		t.Helper()
		for y := 5; y < 800; y += 10 {
			p := image.Pt(34, y)
			if move(p); hovered() {
				return p
			}
		}
		t.Fatal("no such button on the rail")
		return image.Point{}
	}
	away := image.Pt(600, 400)
	calls, status := find(u.rail.calls.Hovered), find(u.rail.status.Hovered)
	showing := func() bool { return tip.c != nil && !tip.pressed && !st.now.Before(tip.at) }

	move(away)
	st.now = st.now.Add(time.Second)
	if move(calls); tip.c != &u.rail.calls || showing() {
		t.Fatalf("shown at once: %+v", tip)
	}
	st.now = st.now.Add(tipDelay)
	if st.frame(); !showing() {
		t.Fatal("not shown after resting")
	}
	if move(status); tip.c != &u.rail.status || !showing() {
		t.Error("the next button's name waited")
	}
	st.r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(float32(status.X), float32(status.Y))},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(float32(status.X), float32(status.Y))})
	st.frame()
	st.now = st.now.Add(time.Second)
	if st.frame(); showing() || u.page != pageStatus {
		t.Errorf("shown after a click (page %v)", u.page)
	}
	if move(away); tip.c != nil {
		t.Error("kept after the pointer left")
	}
}
