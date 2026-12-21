package ui

import (
	"image"
	"image/color"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/chomosuke9/wazzapclients/internal/klipy"
	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The sticker tab searches KLIPY when GIF search is on, shows its results
// in place of the stickers, and has Create first among the recent ones.
func TestStickerSearch(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	var ops op.Ops
	var r input.Router
	now := testNow()
	frame := func() {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Now: now, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1100, 700))})
		r.Frame(&ops)
		now = now.Add(10 * time.Millisecond)
	}
	frame()
	u.gifs.on, u.gifs.userKey = true, "test"
	u.picker.composerTab = tabSticker
	u.openPicker(pickComposer, nil)
	for range 10 {
		frame()
	}
	if !u.stickerSearchOn() {
		t.Fatal("no search box with GIF search on")
	}
	if _, ok := u.clicks.m["stcreate"]; !ok {
		t.Error("no Create tile among the recent stickers")
	}
	// Results that came in for "cat" show while "cat" is typed.
	f := &u.stickerFind
	f.search.SetText("cat")
	f.typed, f.q, f.gen = "cat", "cat", 1
	if f.cancel != nil {
		f.cancel()
	}
	f.results = []klipy.GIF{{Slug: "cat-1", Preview: klipy.Media{URL: "not-a-link", W: 1, H: 1}}}
	for range 3 {
		frame()
	}
	if _, ok := u.clicks.m["kstk:cat-1"]; !ok {
		t.Error("the result isn't shown")
	}
}

// A poll's option dragged by its handle drops two places down.
func TestPollOptionDrag(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.openPoll()
	pl := &u.dialog.poll
	pl.options[0].SetText("a")
	pl.options[1].SetText("b")
	c := new(widget.Editor)
	c.SetText("c")
	pl.options = append(pl.options, c)
	pl.drag = packDrag{on: true, id: optKey(pl.options[0]), from: 0, dy: 2 * 64}
	u.dropPollOption(64)
	var got string
	for _, ed := range pl.options {
		got += ed.Text()
	}
	if got != "bca" || pl.drag.on {
		t.Errorf("order %q, dragging %v", got, pl.drag.on)
	}
}

// The event dialog reads a date written out, ISO or short, and either clock.
func TestEventDateForms(t *testing.T) {
	want := time.Date(2026, 12, 21, 20, 30, 0, 0, time.UTC)
	for _, c := range [][2]string{{"21 December 2026", "20:30"}, {"2026-12-21", "8:30 PM"}, {"December 21, 2026", "8:30pm"},
		{eventDate(want), "20.30"}} {
		var d, tm widget.Editor
		d.SetText(c[0])
		tm.SetText(c[1])
		if got, ok := parseLocal(&d, &tm, time.UTC); !ok || !got.Equal(want) {
			t.Errorf("%q %q: %v %v", c[0], c[1], got, ok)
		}
	}
	var d, tm widget.Editor
	d.SetText("someday")
	tm.SetText("20:30")
	if _, ok := parseLocal(&d, &tm, time.UTC); ok {
		t.Error("someday is a date")
	}
}

// Edit opens the Edit message window; closing it gives the draft back.
func TestEditModal(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	u.conv.composer.SetText("my draft")
	var own *model.Message
	for _, m := range u.msgs {
		if m.FromMe && m.Kind == model.KindText {
			own = m
		}
	}
	if own == nil {
		t.Skip("no message of yours")
	}
	u.startEdit(own)
	if u.dialog.kind != dialogEditMsg || u.conv.edit.msg != own {
		t.Fatalf("dialog %v, editing %v", u.dialog.kind, u.conv.edit.msg)
	}
	u.closeDialog()
	var ops op.Ops
	var r input.Router
	u.Layout(layout.Context{Ops: &ops, Now: testNow(), Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1100, 700))})
	if u.conv.edit.msg != nil || u.conv.composer.Text() != "my draft" {
		t.Errorf("after closing: editing %v, composer %q", u.conv.edit.msg, u.conv.composer.Text())
	}
}

// Redo puts back what undo took back, and a new change ends it.
func TestPhotoRedo(t *testing.T) {
	var e photoEdit
	e.push()
	e.rot = 1
	e.undo()
	if e.rot != 0 || len(e.redo) != 1 {
		t.Fatalf("undo: rot %d, redo %d", e.rot, len(e.redo))
	}
	e.redoLast()
	if e.rot != 1 || len(e.hist) != 1 {
		t.Errorf("redo: rot %d, hist %d", e.rot, len(e.hist))
	}
	e.undo()
	e.push()
	if len(e.redo) != 0 {
		t.Error("a new change kept the redo")
	}
}

// A tool in use gets Done in the send view's top bar.
func TestSendViewDone(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	u.addFiles(u.selected.ID, []*attachFile{{Attachment: model.Attachment{Path: "x.jpg", Media: model.MediaImage}}})
	u.attach.anim.snap(true)
	u.attach.ed.tool = toolDraw
	var ops op.Ops
	var r input.Router
	now := testNow()
	for range 3 {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Now: now, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1300, 700))})
		r.Frame(&ops)
		now = now.Add(20 * time.Millisecond)
	}
	if _, ok := u.clicks.m["sv:done"]; !ok {
		t.Error("no Done while drawing")
	}
	if _, ok := u.clicks.m["sv:redo"]; !ok {
		t.Error("no redo button")
	}
}

// The text tool's font and Background change the text being typed.
func TestTextToolChoices(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	u.addFiles(u.selected.ID, []*attachFile{{Attachment: model.Attachment{Path: "x.jpg", Media: model.MediaImage}}})
	f := u.attach.current()
	f.edit.marks = []mark{{kind: markText, text: "hi"}}
	u.attach.ed.typing, u.attach.ed.sel = 0, -1
	u.nextFont()
	u.toggleTextBg()
	if m := f.edit.marks[0]; m.font != 1 || !m.bg {
		t.Errorf("font %d, background %v", m.font, m.bg)
	}
	if contrastOn(markColors[0]) == contrastOn(color.NRGBA{A: 0xff}) {
		t.Error("the same text color on white and on black")
	}
}

// A chat's Docs and Links tabs list oldest first, as bubbles, and close
// with the line about older messages.
func TestInfoDocsBubbles(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("work")
	var ops op.Ops
	var r input.Router
	now := testNow()
	frame := func() {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Now: now, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1300, 800))})
		r.Frame(&ops)
		now = now.Add(10 * time.Millisecond)
	}
	frame()
	u.openInfo("work")
	u.info.anim.snap(true)
	u.openInfoSub("chatgallery")
	u.info.gallery.tab = model.GalleryDocs
	u.loadInfoGallery()
	for range 20 {
		u.applyEvents()
		frame()
	}
	l := u.info.gallery.list
	if !u.info.gallery.oldest || !l.q.Oldest {
		t.Fatal("docs aren't asked for oldest first")
	}
	if len(l.msgs) < 2 || l.msgs[0].Time.After(l.msgs[1].Time) {
		t.Fatalf("docs not oldest first: %d", len(l.msgs))
	}
	if _, ok := u.clicks.m["info:gal:m:"+galleryKey(l.msgs[0])]; !ok {
		t.Error("no bubble for the first document")
	}
}

// The Media panel's sort menu filters by who sent and sorts by size.
func TestGallerySortMenu(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	u.openGallery("", "")
	var labels []string
	for _, it := range u.gallerySortItems() {
		labels = append(labels, it.label)
	}
	want := []string{"Sent by", "All", "You", "Others", "", "Sort by", "Newest", "Oldest", "Largest"}
	if len(labels) != len(want) {
		t.Fatalf("items %q", labels)
	}
	for _, it := range u.gallerySortItems() {
		if it.key == "from-you" {
			it.run()
		}
	}
	if q := u.gallery.list.q; q.From != model.GalleryMine {
		t.Errorf("asked for %+v", q)
	}
	for _, it := range u.gallerySortItems() {
		if it.key == "largest" {
			it.run()
		}
	}
	if q := u.gallery.list.q; !q.Largest || q.From != model.GalleryMine {
		t.Errorf("asked for %+v", q)
	}
	u.applyEvents()
	ms := u.gallery.list.msgs
	for i := 1; i < len(ms); i++ {
		if ms[i].FileSize > ms[i-1].FileSize || !ms[i].FromMe {
			t.Errorf("not yours, biggest first at %d", i)
		}
	}
}

// The Docs and Links tabs are tables whose rows have a ⌄ menu.
func TestGalleryTableMenu(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	u.openGallery("", "")
	u.gallery.tab = model.GalleryLinks
	u.loadGallery()
	u.applyEvents()
	if len(u.gallery.list.msgs) == 0 {
		t.Skip("no links in the mock")
	}
	m := u.gallery.list.msgs[0]
	var got []string
	for _, it := range u.galleryItemMenu(galleryKey(m)) {
		got = append(got, it.label)
	}
	if len(got) < 3 || got[0] != "Go to message" || got[1] != "Copy link" || got[2] != "Forward" {
		t.Errorf("menu %q", got)
	}
	if h := linkHost("https://www.example.com/a?b"); h != "example.com" {
		t.Errorf("host %q", h)
	}
}
