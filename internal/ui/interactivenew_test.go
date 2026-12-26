package ui

import (
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestInteractiveSends lays out the builder for each type of message, in a
// big and a small window, and sends it with the send button.
func TestInteractiveSends(t *testing.T) {
	for _, size := range []image.Point{{X: 1300, Y: 860}, {X: 700, Y: 420}} {
		for i, typ := range model.IxTypes {
			u := New(mock.New())
			u.Start(func() {})
			u.SelectID("rina")
			now := testNow()
			var ops op.Ops
			var r input.Router
			frame := func() {
				ops.Reset()
				u.Layout(layout.Context{Ops: &ops, Now: now, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
					Constraints: layout.Exact(size)})
				r.Frame(&ops)
				now = now.Add(time.Second)
			}
			frame()
			u.openInteractive()
			frame()
			u.btn("ix:type:" + itoa(i)).Click()
			frame()
			ix := &u.dialog.ix
			if ix.typ != typ {
				t.Fatalf("%s: the builder makes a %s", typ.Label(), ix.typ.Label())
			}
			if typ != model.IxTypeLocation {
				u.btn("ix:send").Click()
				frame()
				if !u.dialog.isOpen() {
					t.Fatalf("%s: an empty one was sent", typ.Label())
				}
			}
			fill := func(bs []*ixButtonState, id string) {
				bs[0].label.SetText("Yes")
				bs[0].id.SetText(id)
			}
			ix.body.SetText("Hello there")
			fill(ix.buttons, "yes")
			ix.offer.SetText("Sale")
			ix.offerCode.SetText("HEMAT")
			ix.list.label.SetText("Menu")
			ix.list.sections[0].rows[0].title.SetText("Rice")
			ix.list.sections[0].rows[0].id.SetText("rice")
			for j, c := range ix.cards {
				c.file = "card.jpg"
				c.body.SetText("Card")
				fill(c.buttons, "c"+itoa(j))
			}
			if ps := ix.draft().Problems(); !ix.draft().Ready() {
				t.Fatalf("%s: not ready: %+v", typ.Label(), ps)
			}
			frame()
			u.btn("ix:send").Click()
			frame()
			frame()
			if u.dialog.isOpen() {
				t.Fatalf("%s: the dialog stayed open", typ.Label())
			}
			m := u.msgs[len(u.msgs)-1]
			ok := m.Text == "Hello there" && (len(m.Buttons) > 0 || m.Offer != nil)
			switch typ {
			case model.IxTypeLocation:
				ok = m.LocationRequest
			case model.IxTypeOffer:
				ok = ok && m.Offer.Code == "HEMAT"
				u.btn("offer:" + m.ID).Click()
				frame()
				if u.toastMsg.text != "Code copied" {
					t.Errorf("clicking the offer: %q", u.toastMsg.text)
				}
			case model.IxTypeCarousel:
				ok = len(m.Cards) == 2 && m.Cards[1].Buttons[0].Value == "c1"
			}
			if !ok || !m.FromMe {
				t.Errorf("%s: sent %+v", typ.Label(), m)
			}
		}
	}
}

// TestInteractiveEmoji opens the emoji picker from the builder and clicks
// an emoji. The picker used to be drawn under the dialog, which took its
// clicks. Esc closes the picker first, and only then the dialog.
func TestInteractiveEmoji(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	now := testNow()
	var ops op.Ops
	var r input.Router
	frame := func() {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Now: now, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1300, 860))})
		r.Frame(&ops)
		now = now.Add(time.Second)
	}
	frame()
	u.openInteractive()
	frame()
	open := func() {
		t.Helper()
		u.btn("ix:emoji:body").Click()
		for range 3 {
			frame()
		}
		if !u.picker.open || !u.dialog.isOpen() {
			t.Fatal("the picker didn't open over the dialog")
		}
	}
	open()
	for y := float32(300); y < 600 && u.picker.open; y += 20 {
		p := f32.Pt(650, y)
		r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p})
		frame()
		frame()
	}
	if got := u.dialog.ix.body.Text(); got == "" || u.picker.open || !u.dialog.isOpen() {
		t.Fatalf("after clicking an emoji: text %q, picker open %v, dialog open %v", got, u.picker.open, u.dialog.isOpen())
	}
	open()
	u.escape()
	if u.picker.open || !u.dialog.isOpen() {
		t.Error("Esc didn't close the picker alone")
	}
}

// TestInteractiveExtra turns the builder on in Settings: only then does the
// attach menu offer it, and it stays on.
func TestInteractiveExtra(t *testing.T) {
	b := mock.New()
	offers := func(u *UI) bool {
		return slices.ContainsFunc(u.attachMenuItems(&model.Chat{ID: "rina"}), func(m menuItem) bool { return m.key == "interactive" })
	}
	u := New(b)
	if offers(u) {
		t.Error("the attach menu offers it though it's off")
	}
	u.ShowPage(extraMessages)
	settingRowByKey(t, u, prefInteractive).run()
	if !offers(u) || !offers(New(b)) {
		t.Error("turned on, the attach menu doesn't offer it")
	}
	u.settings.stale = true // as a click on the row does
	settingRowByKey(t, u, prefInteractive).run()
	if offers(u) || offers(New(b)) {
		t.Error("turned off, the attach menu still offers it")
	}
}

// TestInteractivePicked moves a card, takes it out and changes a header's
// kind (and back) while a file is being picked: the file goes to the card it
// was picked for, or nowhere, and the preview shows a new picture under a
// new ID.
func TestInteractivePicked(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	files := make(chan string)
	old := openFiles
	defer func() { openFiles = old }()
	openFiles = func(string, bool, ...filepick.Filter) ([]string, error) { return []string{<-files}, nil }
	u.openInteractive()
	st.frame()
	ix := &u.dialog.ix
	click := func(key string) {
		u.btn(key).Click()
		st.frame()
	}
	// pick asks for a file with the button key, does then, and has it come.
	pick := func(key, path string, then func()) {
		t.Helper()
		click(key)
		if !ix.picking {
			t.Fatalf("%s doesn't pick a file", key)
		}
		then()
		files <- path
		for i := 0; ix.picking; i++ {
			if i == 1000 {
				t.Fatal("the file never came")
			}
			time.Sleep(time.Millisecond)
			st.frame()
		}
	}
	kind := func(k model.IxHeaderKind) string { return "ix:hk:" + itoa(slices.Index(model.IxHeaderKinds, k)) }

	click(kind(model.IxHeaderImage))
	pick("ix:file", "a.jpg", func() {
		click(kind(model.IxHeaderVideo))
		click(kind(model.IxHeaderImage))
	})
	if ix.file != "" {
		t.Fatalf("the header changed and back has %q", ix.file)
	}
	pick("ix:file", "a.jpg", func() {})
	if ix.file != "a.jpg" {
		t.Fatalf("the header has %q", ix.file)
	}

	click("ix:type:" + itoa(slices.Index(model.IxTypes, model.IxTypeCarousel)))
	a, b := ix.cards[0], ix.cards[1]
	pick("ix:c:0:file", "a.jpg", func() { click("ix:c:0:right") })
	if ix.cards[1] != a || a.file != "a.jpg" || b.file != "" {
		t.Fatalf("moved: a has %q, b %q", a.file, b.file)
	}
	was := a.pic
	pick("ix:c:1:file", "b.jpg", func() {})
	if a.file != "b.jpg" || a.pic == was {
		t.Fatalf("a has %q, as picture %d after %d", a.file, a.pic, was)
	}
	pick("ix:c:1:file", "c.jpg", func() {
		click("ix:c:1:hk:1")
		click("ix:c:1:hk:0")
	})
	if a.file != "" {
		t.Fatalf("the card changed and back has %q", a.file)
	}
	pick("ix:c:1:file", "c.jpg", func() { click("ix:c:1:del") })
	if a.file != "" || b.file != "" || len(ix.cards) != 1 {
		t.Fatalf("taken out: a has %q, b %q, %d cards", a.file, b.file, len(ix.cards))
	}
}
