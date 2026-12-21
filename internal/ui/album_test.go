package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestAlbumRows checks an album's pictures share one list row, captioned
// ones too and whatever comes in between, which a reply, another album or
// another sender takes a picture out of, and that a lone picture of an
// album is an ordinary row.
func TestAlbumRows(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	at := testNow()
	pic := func(id, album string) *model.Message {
		return &model.Message{ID: id, ChatID: "rina", Kind: model.KindImage, Media: model.MediaImage, Time: at, Album: album}
	}
	captioned := pic("a4", "A")
	captioned.Text = "look"
	reply := pic("a6", "A")
	reply.Quote = &model.Quote{Text: "hi"}
	mine := pic("a8", "A")
	mine.FromMe = true
	text := &model.Message{ID: "t1", ChatID: "rina", Text: "in between", Time: at}
	u.msgs = []*model.Message{
		pic("a1", "A"), pic("a2", "A"), pic("a3", "A"), captioned, pic("a5", "A"), reply, pic("a7", "A"),
		mine, pic("b1", "B"), text, pic("b2", "B"), pic("c1", "C"), pic("x1", ""), pic("x2", ""),
	}
	u.msgsVer++
	var got [][]string
	for _, r := range u.rows(u.selected) {
		if r.kind != rowMessage {
			continue
		}
		ids := []string{r.msg.ID}
		if r.group != nil {
			if !r.album {
				t.Errorf("row of %s groups pictures as stickers", r.msg.ID)
			}
			ids = nil
			for _, m := range r.group {
				ids = append(ids, m.ID)
			}
		}
		got = append(got, ids)
	}
	want := [][]string{{"a1", "a2", "a3", "a4", "a5"}, {"a6", "a7"}, {"a8"}, {"b1", "b2"}, {"t1"}, {"c1"}, {"x1"}, {"x2"}}
	if len(got) != len(want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	for i := range want {
		if len(got[i]) != len(want[i]) || got[i][0] != want[i][0] {
			t.Errorf("row %d = %v, want %v", i, got[i], want[i])
		}
	}
}

// TestAlbumTiles checks the grid's tiles fit its width, don't overlap, and
// that it shows at most four.
func TestAlbumTiles(t *testing.T) {
	const w, gap = 330, 3
	for n := 1; n <= 7; n++ {
		tiles := albumTiles(n, w, gap)
		if want := min(n, 4); len(tiles) != want {
			t.Errorf("%d pictures: %d tiles, want %d", n, len(tiles), want)
		}
		for i, a := range tiles {
			if a.Empty() || !a.In(image.Rect(0, 0, w, 2*w)) {
				t.Errorf("%d pictures: tile %d is %v", n, i, a)
			}
			for _, b := range tiles[i+1:] {
				if a.Overlaps(b) {
					t.Errorf("%d pictures: tiles %v and %v overlap", n, a, b)
				}
			}
		}
	}
}

// TestSendAlbum checks photos sent together go in one album, and a
// document sent with them doesn't.
func TestSendAlbum(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("rina")
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"a.png", "b.png"} {
		img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
		img.SetNRGBA(1, 1, color.NRGBA{R: 0xff, A: 0xff})
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, img)
		f.Close()
		paths = append(paths, p)
	}
	doc := filepath.Join(dir, "notes.txt")
	os.WriteFile(doc, []byte("hello"), 0o600)
	u.attachPaths(append(paths, doc))
	if len(u.attach.files) != 3 {
		t.Fatalf("attachPaths added %d files, want 3", len(u.attach.files))
	}
	old := map[*model.Message]bool{}
	for _, m := range u.msgs {
		old[m] = true
	}
	u.sendComposer()
	for i := 0; i < 100 && len(u.attach.outbox) > 0; i++ {
		u.flushOutbox()
		time.Sleep(5 * time.Millisecond)
	}
	var sent []*model.Message
	for _, m := range u.msgs {
		if !old[m] {
			sent = append(sent, m)
		}
	}
	if len(sent) != 3 {
		t.Fatalf("sent %d messages, want 3", len(sent))
	}
	if sent[0].Album == "" || sent[1].Album != sent[0].Album {
		t.Errorf("the photos went in albums %q and %q", sent[0].Album, sent[1].Album)
	}
	if sent[2].Album != "" {
		t.Errorf("the document went in album %q", sent[2].Album)
	}
}

// TestReplyAlbum checks a picture's menu replies to its whole album, and
// that the reply quotes the album.
func TestReplyAlbum(t *testing.T) {
	ft := newFloatTest("family")
	var ms []*model.Message
	for _, r := range ft.rows(ft.selected) {
		if r.album {
			ms = r.group
		}
	}
	if len(ms) < 2 {
		t.Fatal("no album")
	}
	pick := func(key string) *model.Message {
		for _, it := range ft.messageMenuItems(ft.selected, ms[1]) {
			if it.key == key {
				it.run()
				return ft.conv.reply
			}
		}
		t.Fatalf("no %s in the menu", key)
		return nil
	}
	r := pick("reply")
	if r.Album != ms[0].Album || r.Whole == nil || r.Whole.Photos != len(ms) {
		t.Fatalf("replies to %+v", r)
	}
	ft.frames(5)
	ft.conv.composer.SetText("lovely")
	ft.sendComposer()
	q := ft.msgs[len(ft.msgs)-1].Quote
	if q == nil || !q.Album || q.ID != ms[0].Album || q.Text != "5 photos" {
		t.Errorf("the reply quotes %+v", q)
	}
	if ft.quotedMessage(q) != ms[0] {
		t.Error("the quote isn't found")
	}

	// A double click beside the album replies to it too.
	ft.conv.reply = nil
	ft.jumpTo(ms[0].ID)
	ft.frames(10)
	for y := 120; y < 640 && ft.conv.reply == nil; y += 40 {
		p := f32.Pt(1040, float32(y))
		for range 2 {
			ft.r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p},
				pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: p, Buttons: pointer.ButtonPrimary, Time: time.Duration(y) * time.Second},
				pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p, Time: time.Duration(y) * time.Second})
			ft.frames(1)
		}
		if ft.conv.reply != nil && ft.conv.reply.Whole == nil {
			ft.conv.reply = nil // another message
		}
	}
	if ft.conv.reply == nil {
		t.Error("a double click didn't reply to the album")
	}
}

// TestAlbumMenu checks an album's menu, from any of its pictures, acts on
// all of it: reacting and pinning target the whole album, starring and
// forwarding take every picture.
func TestAlbumMenu(t *testing.T) {
	ft := newFloatTest("family")
	var ms []*model.Message
	for _, r := range ft.rows(ft.selected) {
		if r.album {
			ms = r.group
		}
	}
	if len(ms) < 2 {
		t.Fatal("no album")
	}
	items := map[string]menuItem{}
	for _, it := range ft.messageMenuItems(ft.selected, ms[2]) {
		items[it.key] = it
	}
	for _, k := range []string{"reply", "react", "save", "forward", "pin", "star", "delete"} {
		if _, ok := items[k]; !ok {
			t.Errorf("no %s in the album's menu", k)
		}
	}
	if _, ok := items["replyone"]; ok {
		t.Error("the album's menu replies to one picture")
	}
	items["react"].run()
	if tg := ft.picker.target; tg == nil || tg.Whole == nil || tg.Album != ms[0].Album {
		t.Errorf("reacts to %+v", tg)
	}
	if tg := ft.reactTarget(ms[3]); tg.Whole == nil || tg.Whole.Photos != len(ms) {
		t.Errorf("the reaction bar reacts to %+v", tg)
	}
	ft.closePicker()
	items["forward"].run()
	if !ft.conv.selecting || len(ft.pickedMessages()) != len(ms) {
		t.Errorf("Forward picks %d of %d pictures", len(ft.pickedMessages()), len(ms))
	}
	ft.endSelect()
	items["star"].run()
	ft.frames(3)
	for _, m := range ft.msgs {
		if m.Album == ms[0].Album && !m.Starred {
			t.Errorf("picture %s isn't starred", m.ID)
		}
	}
}

// TestReplyKeptDeleted checks a message kept after its sender deleted it
// can still be replied to.
func TestReplyKeptDeleted(t *testing.T) {
	ft := newFloatTest("budi")
	var kept *model.Message
	for _, m := range ft.msgs {
		if !m.Revoked.IsZero() && m.Kind != model.KindDeleted {
			kept = m
		}
	}
	if kept == nil {
		t.Fatal("no kept deleted message")
	}
	for _, it := range ft.messageMenuItems(ft.selected, kept) {
		if it.key == "reply" {
			it.run()
		}
	}
	if ft.conv.reply != kept {
		t.Fatalf("replies to %+v", ft.conv.reply)
	}
	ft.frames(5)
	ft.conv.composer.SetText("why delete it?")
	ft.sendComposer()
	if q := ft.msgs[len(ft.msgs)-1].Quote; q == nil || q.ID != kept.ID {
		t.Errorf("the reply quotes %+v", q)
	}
}
