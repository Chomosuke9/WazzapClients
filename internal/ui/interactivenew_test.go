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
			u.btn("ix:send").Click()
			frame()
			if !u.dialog.isOpen() {
				t.Fatalf("%s: an empty one was sent", typ.Label())
			}
			fill := func(bs []*ixButtonState, id string) {
				bs[0].label.SetText("Yes")
				bs[0].id.SetText(id)
			}
			ix.body.SetText("Hello there")
			fill(ix.buttons, "yes")
			ix.offer.SetText("Sale")
			ix.offerCode.SetText("HEMAT")
			ix.ask.button.SetText("Open")
			ix.ask.steps[0].label.SetText("Which one?")
			for j, o := range ix.ask.steps[0].options {
				o.title.SetText("Option " + itoa(j+1))
			}
			ix.pay.total.SetText("49.90")
			ix.pay.currency.SetText("usd")
			ix.pay.methods[0].url.SetText("https://example.com/pay")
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
			case model.IxTypeForm:
				ok = ok && m.Buttons[0].Label == "Open" && m.Buttons[0].Value == "form_message"
			case model.IxTypePayment:
				ok = ok && m.Payment != nil && m.Payment.Total == "$49.90"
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

// TestInteractiveParts clicks through what a form and a payment are made of:
// steps, options and what they ask, items and ways to pay.
func TestInteractiveParts(t *testing.T) {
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
	click := func(keys ...string) {
		for _, k := range keys {
			u.btn(k).Click()
			frame()
			frame()
		}
	}
	frame()
	u.openInteractive()
	frame()
	ix := &u.dialog.ix
	click("ix:type:" + itoa(slices.Index(model.IxTypes, model.IxTypeForm)))
	ix.ask.steps[0].label.SetText("Dish?")
	ix.ask.steps[0].options[0].title.SetText("Noodles")
	click("ix:addstep", "ix:f:1:k:2", "ix:f:1:addfield", "ix:f:1:l:1:need") // a step of texts
	ix.ask.steps[1].label.SetText("Where to?")
	ix.ask.steps[1].fields[1].label.SetText("Address")
	click("ix:f:0:k:1", "ix:f:0:addopt", "ix:f:0:o:0:on", "ix:f:0:o:0:more", "ix:f:0:o:0:q:0:addopt") // pills, the first asking more
	ix.ask.steps[0].options[0].follow[0].label.SetText("How hot?")
	click("ix:f:0:own", "ix:f:1:up", "ix:f:0:l:0:del")
	f := ix.draft().Form
	if len(f.Steps) != 2 || f.Steps[0].Kind != model.IxStepText || len(f.Steps[0].Fields) != 1 || !f.Steps[0].Fields[0].Required || f.Steps[0].Fields[0].Label != "Address" {
		t.Fatalf("the step of texts is %+v", f.Steps)
	}
	s := f.Steps[1]
	if s.Kind != model.IxStepPills || len(s.Options) != 3 || !s.Options[0].Default || !s.Custom || len(s.Options[0].Follow) != 1 || s.Options[0].Follow[0].Label != "How hot?" || len(s.Options[0].Follow[0].Options) != 3 {
		t.Fatalf("the pills are %+v", s)
	}
	click("ix:f:1:o:0:q:0:del", "ix:f:1:o:0:del", "ix:f:0:del")
	if f = ix.draft().Form; len(f.Steps) != 1 || len(f.Steps[0].Options) != 2 {
		t.Fatalf("after deleting: %+v", f.Steps)
	}

	click("ix:type:"+itoa(slices.Index(model.IxTypes, model.IxTypePayment)), "ix:additem", "ix:additem", "ix:it:0:del", "ix:addway", "ix:w:1:k:1", "ix:w:1:a:1", "ix:w:1:n:2")
	p := ix.draft().Payment
	if len(p.Methods) != 2 || p.Methods[1].Kind != model.IxMethodKinds[1] || p.Methods[1].Account != model.IxAccounts[1].Name || p.Methods[1].NumberKind != model.IxNumbers[2].Name {
		t.Fatalf("the ways to pay are %+v", p.Methods)
	}
	if n := len(ix.pay.items); n != 1 {
		t.Fatalf("%d items", n)
	}
	click("ix:w:0:del", "ix:pk:3", "ix:st:2")
	if p = ix.draft().Payment; p.Kind != model.IxPayKinds[3] || p.Status != model.IxStatuses[2].Name {
		t.Fatalf("the update is %+v", p)
	}
}
