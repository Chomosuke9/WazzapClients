package ui

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
)

// frameViewer draws a UI's frames, all at one time.
type frameViewer struct {
	u   *UI
	win *headless.Window
	at  time.Time
	img *image.RGBA
}

func (v *frameViewer) draw(t *testing.T) *image.RGBA {
	t.Helper()
	var ops op.Ops
	size := v.img.Rect.Size()
	v.u.Layout(layout.Context{Ops: &ops, Now: v.at, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(size)})
	if err := v.win.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	if err := v.win.Screenshot(v.img); err != nil {
		t.Fatal(err)
	}
	return v.img
}

// differ counts the pixels that aren't the same, and says where they are.
func differ(a, b *image.RGBA) (n int, where image.Rectangle) {
	for y := range a.Rect.Dy() {
		for x := range a.Rect.Dx() {
			p, q := a.RGBAAt(x, y), b.RGBAAt(x, y)
			if off(p.R, q.R) || off(p.G, q.G) || off(p.B, q.B) {
				n++
				where = where.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return n, where
}

func off(a, b uint8) bool { return max(a, b)-min(a, b) > 8 }

// TestSameView draws the demo's chats and pages twice, straight from the
// demo backend and from another computer's through the server and the
// client, which have to look the same.
//
// WAZZAP_SAMEVIEW=<folder> keeps the views that don't, side by side.
func TestSameView(t *testing.T) {
	if !headlessWorks() {
		t.Skip("no GPU to draw with")
	}
	at := testNow()
	clock, now := mock.Clock, timeNow
	mock.Clock, timeNow = func() time.Time { return at }, func() time.Time { return at }
	t.Cleanup(func() { mock.Clock, timeNow = clock, now }) // once far has stopped
	far := newFarHost(t)

	var c client.Config
	far.in(func() {
		c = client.Config{URL: "http://127.0.0.1:" + strconv.Itoa(far.h.remoteCfg.port), Token: far.h.b.Pref(prefRemoteToken), Computer: "Desk"}
	})
	there, err := client.Open(t.TempDir(), c)
	if err != nil {
		t.Fatal(err)
	}
	direct := mock.New()
	size := image.Rect(0, 0, 1200, 800)
	view := func(u *UI) *frameViewer {
		win, err := headless.NewWindow(size.Dx(), size.Dy())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(win.Release)
		u.Start(func() {})
		return &frameViewer{u: u, win: win, at: at, img: image.NewRGBA(size)}
	}
	for k, v := range map[string]string{prefAnimations: "off", prefAutoplay: "never"} {
		direct.SetPref(k, v)
		there.SetPref(k, v)
	}
	here, over := view(New(direct)), view(New(there))
	t.Cleanup(there.Close)

	for end := time.Now().Add(6 * time.Second); len(over.u.chats) < len(here.u.chats) || len(here.u.chats) == 0; time.Sleep(10 * time.Millisecond) {
		here.draw(t)
		over.draw(t)
		if time.Now().After(end) {
			t.Fatalf("%d chats over the connection, %d directly", len(over.u.chats), len(here.u.chats))
		}
	}

	chat := func(id string) func(u *UI) { return func(u *UI) { u.ShowPage("chats"); u.SelectID(id) } }
	info := func(id string) func(u *UI) {
		return func(u *UI) { u.ShowPage("chats"); u.SelectID(id); u.ShowInfo(0, 0) }
	}
	page := func(name string) func(u *UI) { return func(u *UI) { u.ShowPage(name) } }
	views := []struct {
		name string
		show func(u *UI)
	}{
		{"chat rina", chat("rina")}, {"chat family", chat("family")}, {"chat work", chat("work")},
		{"chat design", chat("design")}, {"chat clara", chat("clara")}, {"chat announcements", chat("work-ann")},
		{"chat mom", chat("mom")}, {"info rina", info("rina")}, {"info work", info("work")},
		{"archived", page("archived")}, {"status", page("status")}, {"channels", page("channels")},
		{"communities", page("communities")}, {"privacy", page("privacy")}, {"profile", page("profile")},
		{"storage", page("storage")}, {"blocked", page("blocked")}, {"snippets", page("snippets")},
		{"chat settings", page("chatsettings")}, {"media", func(u *UI) { u.ShowPage("chats"); u.openGallery("", "") }},
		{"message info", func(u *UI) {
			u.ShowPage("chats")
			u.SelectID("work")
			for _, m := range u.msgs {
				if m.FromMe {
					u.openMsgInfo(m)
					return
				}
			}
		}},
		{"votes", func(u *UI) {
			u.ShowPage("chats")
			u.SelectID("design")
			for _, m := range u.msgs {
				if m.Poll != nil {
					u.openVotes(m)
					return
				}
			}
		}},
		{"viewed by", func(u *UI) { u.ShowOverlay("statusviews", 600, 300) }},
	}
	for _, v := range views {
		v.show(here.u)
		v.show(over.u)
		var n int
		var where image.Rectangle
		// Lists settle, pictures decode and answers come over a few frames.
		for i, end := 0, time.Now().Add(6*time.Second); i < 4 || n > 0 && time.Now().Before(end); i++ {
			if i > 0 {
				time.Sleep(30 * time.Millisecond)
			}
			n, where = differ(here.draw(t), over.draw(t))
		}
		if n == 0 {
			continue
		}
		t.Errorf("%s: %d pixels differ, in %v", v.name, n, where)
		if dir := os.Getenv("WAZZAP_SAMEVIEW"); dir != "" {
			both := image.NewRGBA(image.Rect(0, 0, size.Dx(), 2*size.Dy()))
			draw.Draw(both, size, here.img, image.Point{}, draw.Src)
			draw.Draw(both, size.Add(image.Pt(0, size.Dy())), over.img, image.Point{}, draw.Src)
			for _, o := range []image.Point{{}, {Y: size.Dy()}} {
				r := where.Inset(-3).Add(o)
				red := image.NewUniform(color.RGBA{R: 255, A: 255})
				draw.Draw(both, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+2), red, image.Point{}, draw.Src)
				draw.Draw(both, image.Rect(r.Min.X, r.Max.Y-2, r.Max.X, r.Max.Y), red, image.Point{}, draw.Src)
			}
			f, err := os.Create(filepath.Join(dir, v.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(f, both)
			f.Close()
		}
	}
}
