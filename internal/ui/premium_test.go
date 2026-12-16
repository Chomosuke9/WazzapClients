package ui

import (
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The sticker picker has its premium button only with the extra feature,
// and remembers what it's set to.
func TestPremiumButton(t *testing.T) {
	ft := newFloatTest("rina")
	u := ft.UI
	u.picker.composerTab = tabSticker
	u.openPicker(pickComposer, nil)
	click := func() {
		u.btn("stpremium").Click()
		ft.frames(2)
	}
	ft.frames(5)
	click()
	if u.sendPremium || ft.b.Pref(model.PrefSendPremium) != "" {
		t.Error("the button works without the extra feature")
	}
	u.premiumStickers = true
	ft.frames(2) // the click above reaches the button now it's drawn
	for range 2 {
		was := u.sendPremium
		click()
		want := map[bool]string{true: "on", false: "off"}[!was]
		if u.sendPremium == was || ft.b.Pref(model.PrefSendPremium) != want {
			t.Errorf("from %v: %v, pref %q", was, u.sendPremium, ft.b.Pref(model.PrefSendPremium))
		}
	}
	if !u.picker.open {
		t.Error("the button closed the picker")
	}
	on := u.sendPremium
	if u2 := New(ft.b); u2.sendPremium != on {
		t.Error("not remembered")
	}
}

// With more sticker tabs than fit, the wheel scrolls them both ways, and
// opening the picker shows the one open.
func TestStickerTabsScroll(t *testing.T) {
	for _, premium := range []bool{false, true} {
		ft := newFloatTest("rina")
		u := ft.UI
		u.premiumStickers = premium
		e := &u.picker
		e.composerTab = tabSticker
		for i := range 12 {
			e.packs = append(e.packs, &model.StickerPack{ID: "p" + itoa(i), Name: "Pack", Added: true})
		}
		e.packsOK = true
		u.openPicker(pickComposer, nil)
		u.openStickerSet(0)
		ft.frames(6)
		if e.tabScroll != 0 {
			t.Fatalf("premium %v: the first tab opens scrolled %d px", premium, e.tabScroll)
		}
		// The tabs are somewhere in the panel: find them.
		var at f32.Point
		for y := 0; y < 700 && e.tabScroll == 0; y += 20 {
			at = f32.Pt(500, float32(y))
			ft.r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, 60)})
			ft.frames(1)
		}
		if e.tabScroll == 0 {
			t.Fatalf("premium %v: the wheel doesn't scroll the tabs", premium)
		}
		wheel := func(dy float32) {
			ft.r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, dy)})
			ft.frames(2)
		}
		wheel(5000)
		end := e.tabScroll
		wheel(5000)
		if e.tabScroll != end {
			t.Errorf("premium %v: scrolled past the end, %d then %d", premium, end, e.tabScroll)
		}
		wheel(-5000)
		if e.tabScroll != 0 {
			t.Errorf("premium %v: back at %d px", premium, e.tabScroll)
		}
		// The last pack's tab, off the edge, is brought into view.
		u.openStickerSet(model.StickerSet(len(stickerSets) + 11))
		ft.frames(2)
		if e.tabScroll == 0 {
			t.Errorf("premium %v: the open tab is out of view", premium)
		}
	}
}
