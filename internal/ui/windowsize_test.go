package ui

import (
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/mock"
)

func TestParseWindow(t *testing.T) {
	for _, c := range []struct {
		s    string
		size image.Point
		max  bool
	}{
		{"", image.Point{}, false},
		{"900x640", image.Pt(900, 640), false},
		{"900x640 max", image.Pt(900, 640), true},
		{"0x0 max", image.Point{}, true},
		{"junk", image.Point{}, false},
		{"900", image.Point{}, false},
		{"-900x640", image.Point{}, false},
		{"99999999x640", image.Point{}, false},
	} {
		if size, m := parseWindow(c.s); size != c.size || m != c.max {
			t.Errorf("parseWindow(%q) = %v, %v; want %v, %v", c.s, size, m, c.size, c.max)
		}
	}
}

// TestWindowSizeKept resizes and maximizes a window, and checks what the
// next start would open with.
func TestWindowSizeKept(t *testing.T) {
	if !slices.Contains(appPrefs, prefWindow) {
		t.Error("the window's size isn't an app preference")
	}
	b := mock.New()
	h := newHost(b, Options{})
	h.win = new(app.Window)
	h.newUI()
	var r input.Router
	event := func(mode app.WindowMode, focused bool, w, ht int, scale float32) {
		t.Helper()
		sz := image.Pt(w, ht)
		h.windowEvent(app.ConfigEvent{Config: app.Config{Size: sz, Mode: mode, Focused: focused}})
		h.windowEvent(app.FrameEvent{Now: testNow(), Size: sz, Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale},
			Source: r.Source(), Frame: func(*op.Ops) {}})
	}
	restart := func(size image.Point, maximized bool) {
		t.Helper()
		if n := newHost(b, Options{}); n.size != size || n.maximized != maximized {
			t.Errorf("the next start opens %v, maximized %v; want %v, %v", n.size, n.maximized, size, maximized)
		}
	}
	h.idle, h.away = time.NewTimer(time.Hour), time.NewTimer(time.Hour)
	event(app.Windowed, true, 1350, 960, 1.5)
	restart(image.Point{}, false) // not written while it's being resized
	event(app.Windowed, false, 1350, 960, 1.5)
	restart(image.Pt(900, 640), false)

	// Another monitor: its size comes before its scale.
	event(app.Windowed, true, 900, 640, 1)
	event(app.Windowed, false, 900, 640, 1)
	restart(image.Pt(900, 640), false)

	// Maximized, it remembers the size to go back to; minimized, both.
	event(app.Maximized, true, 1920, 1040, 1)
	event(app.Minimized, false, 1920, 1040, 1)
	restart(image.Pt(900, 640), true)

	event(app.Windowed, true, 1000, 700, 1)
	h.saveWindow()
	restart(image.Pt(1000, 700), false)
}

// TestGalleryColumns: a narrow Media panel has five columns, as WhatsApp
// Web's, and a wide one tiles of about 190dp.
func TestGalleryColumns(t *testing.T) {
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}}
	for w, want := range map[unit.Dp]int{300: 2, 480: 4, 736: 5, 950: 5, 1140: 6, 1520: 8} {
		if got := galleryColumns(gtx, gtx.Dp(w)); got != want {
			t.Errorf("%v wide has %d columns, want %d", w, got, want)
		}
	}
}
