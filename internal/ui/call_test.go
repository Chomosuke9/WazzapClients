package ui

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// click presses and releases the primary button at p.
func (st *slashTest) click(p image.Point) {
	at := f32.Pt(float32(p.X), float32(p.Y))
	st.r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at})
	st.r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
	st.frame()
	st.frame()
}

// TestCallScreen rings, answers with the Accept button, mutes and hangs
// up with the screen's own buttons, and checks that a group isn't called.
func TestCallScreen(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	st.b.Ring("rina", false)
	st.frame()
	if !u.call.on || u.call.c.State != model.CallRinging {
		t.Fatalf("no ringing call on screen: %+v", u.call.c)
	}
	// The bar is the window's last 91 px: while it rings, Decline and
	// Accept at its right end, 78 wide and 9 apart, 10 from the edge.
	y := 700 - 45
	st.click(image.Pt(1100-10-39, y))
	if u.call.c.State != model.CallActive {
		t.Fatalf("Accept didn't answer: %+v", u.call.c)
	}
	// Now camera and microphone on the left, 77 wide, and hang up on the
	// right.
	st.click(image.Pt(10+77+9+38, y))
	if !u.call.c.Muted {
		t.Fatal("the microphone button didn't mute")
	}
	st.click(image.Pt(10+38, y))
	if !u.call.c.Camera {
		t.Fatal("the camera button didn't turn the camera on")
	}
	// The arrow at the camera button's right end opens the cameras.
	st.click(image.Pt(10+77-14, y))
	if u.ctx.kind != ctxCallCamera || len(u.callCameraItems()) == 0 {
		t.Fatalf("the camera's arrow opened no menu: %+v", u.ctx)
	}
	u.ctx = ctxMenu{}
	st.frame()
	st.frame()
	if !u.call.c.Camera {
		t.Fatal("the camera's arrow turned the camera off")
	}
	st.click(image.Pt(1100-10-39, y))
	if !u.call.over || u.call.c.State != model.CallEnded {
		t.Fatalf("hang up didn't end the call: %+v", u.call.c)
	}
	// The screen says so for a moment, then goes.
	for range 300 {
		st.frame()
	}
	if u.call.on || u.call.anim.v != 0 {
		t.Fatal("the ended call stayed on screen")
	}

	// A group's call is with its members, each on a tile, you last.
	u.startCall(u.chatByID("work"), true)
	st.frame()
	if c := u.call.c; !u.call.on || !c.Group || len(c.People) < 2 {
		t.Fatalf("no group call: %+v", c)
	}
	if cols, rows := callGrid(6, image.Pt(1208, 600)); cols != 3 || rows != 2 {
		t.Errorf("6 tiles lay out %dx%d, want 3x2", cols, rows)
	}
	u.backend.EndCall()
	st.frame()
	if !u.call.over {
		t.Fatal("the group call didn't end")
	}
}
