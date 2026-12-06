package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestForwardedFromChannel: a message forwarded from a channel offers
// View channel, which opens the channel.
func TestForwardedFromChannel(t *testing.T) {
	st := newSlashTest(t, "family")
	u := st.u
	st.settle()
	var m *model.Message
	for _, x := range u.msgs {
		if x.FromChannel != nil {
			m = x
		}
	}
	if m == nil {
		t.Fatal("no message forwarded from a channel")
	}
	bs := cardButtons(m)
	i := slices.IndexFunc(bs, func(b model.Button) bool { return b.Kind == buttonChannel })
	if i < 0 {
		t.Fatalf("buttons %v, want View channel", bs)
	}
	u.pressCardButton(m, bs[i])
	st.settle()
	if u.selected == nil || u.selected.ID != "techdaily@newsletter" || u.page != pageChannels {
		t.Fatalf("View channel opened %v on page %d, want the channel", u.selected, u.page)
	}
	// In the channel itself a post names no channel to view.
	if cardButtons(&model.Message{ChatID: "techdaily@newsletter", Forwarded: true, FromChannel: m.FromChannel, Text: "x"}) != nil {
		t.Error("a channel's own post offers View channel")
	}
}

// TestShareChannelPostToStatus: forwarding a channel's post offers My
// status, and sending to it posts the post with its channel, besides
// forwarding it to the chats picked, which then name the channel.
func TestShareChannelPostToStatus(t *testing.T) {
	// The card is drawn with Gio's headless renderer, which needs a GPU.
	if !headlessWorks() {
		t.Skip("no headless GPU renderer")
	}
	st := newSlashTest(t, "techdaily@newsletter")
	u := st.u
	st.settle()
	var post *model.Message
	for _, m := range u.msgs {
		if m.Media == model.MediaNone && m.Text != "" && m.Kind == model.KindText {
			post = m
		}
	}
	if post == nil {
		t.Fatal("no text post")
	}
	u.openForward([]*model.Message{post})
	st.settle()
	rows := u.forwardRows(&u.dialog)
	if !slices.ContainsFunc(rows, func(r fwdRow) bool { return r.id == statusRowID }) {
		t.Fatal("no My status row for a channel's post")
	}
	u.dialog.picked = []string{statusRowID, "rina"}
	st.settle()
	st.focusTag(u.btn("fwd:send"))
	st.enter()
	st.settle()
	var shared *model.StatusUpdate
	for _, th := range st.b.Statuses() {
		if th.Mine {
			shared = th.Last()
		}
	}
	// It's a picture of the post's card, which says where the card is.
	if shared == nil || shared.Channel == nil || shared.Channel.ID != "techdaily@newsletter" || shared.Media != model.MediaImage ||
		len(shared.Thumb) == 0 || shared.CardArea[0] <= 0 || shared.CardArea[2] >= 1 || shared.CardArea[1] >= shared.CardArea[3] {
		t.Fatalf("status %+v, want a picture of the post's card", shared)
	}
	// Its card in the viewer opens the channel.
	st.u.applyEvents()
	for _, th := range u.statuses {
		if th.Mine {
			u.ShowStatus(slices.Index(u.statuses, th))
			u.status.viewer.index = len(th.Updates) - 1
		}
	}
	u.status.viewer.paused = true
	// The picture decodes in the background.
	for range 100 {
		st.frame()
		time.Sleep(5 * time.Millisecond)
	}
	st.focusTag(&u.status.viewer.card)
	st.enter()
	st.settle()
	if u.status.viewer.isOpen() || u.selected == nil || u.selected.ID != "techdaily@newsletter" {
		t.Fatalf("the card opened %v (viewer open: %v), want the channel", u.selected, u.status.viewer.isOpen())
	}
	msgs := st.b.Messages("rina", 1)
	if len(msgs) == 0 || msgs[0].FromChannel == nil || msgs[0].FromChannel.Name != "Tech Daily" {
		t.Fatalf("forward to rina %+v, want it to name Tech Daily", msgs)
	}
	// Stickers and GIFs go too, as on phones.
	if !statusShareable([]*model.Message{{ChatID: "techdaily@newsletter", Kind: model.KindText, Media: model.MediaSticker}}) ||
		!statusShareable([]*model.Message{{ChatID: "techdaily@newsletter", Kind: model.KindText, Media: model.MediaGIF}}) {
		t.Error("a sticker or GIF post can't go to status")
	}
	// A chat's own message isn't shared to status.
	if statusShareable([]*model.Message{{ChatID: "rina", Text: "hi"}}) {
		t.Error("a chat's message offers My status")
	}
}

// TestChannelAttach: files dropped on your own channel open the send view,
// its photos and videos only; a channel you only follow takes none.
func TestChannelAttach(t *testing.T) {
	st := newSlashTest(t, "wazzapnews@newsletter")
	u := st.u
	st.settle()
	if !u.ownsChannel("wazzapnews@newsletter") {
		t.Fatal("the demo's own channel isn't yours")
	}
	dir := t.TempDir()
	pic, doc := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.txt")
	_ = os.WriteFile(pic, demoPNG(t), 0o600)
	_ = os.WriteFile(doc, []byte("x"), 0o600)
	u.attachPaths([]string{pic, doc})
	st.settle()
	if len(u.attach.files) != 1 || u.attach.files[0].Path != pic || u.attach.chatID != "wazzapnews@newsletter" {
		t.Fatalf("send view holds %v for %q, want the photo alone", u.attach.files, u.attach.chatID)
	}
	if !slices.ContainsFunc(u.attachMenuItems(&model.Chat{ID: "wazzapnews@newsletter"}), func(m menuItem) bool { return m.key == "photos" }) {
		t.Error("no Photos & videos in a channel's attach menu")
	}

	st = newSlashTest(t, "techdaily@newsletter")
	u = st.u
	st.settle()
	u.attachPaths([]string{pic})
	st.settle()
	if len(u.attach.files) != 0 {
		t.Fatal("a followed channel took a file")
	}
}

func demoPNG(t *testing.T) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestShareStickerToStatus: an animated sticker post not downloaded yet
// is shared to status once it is, its first frame on the card.
func TestShareStickerToStatus(t *testing.T) {
	// The card is drawn with Gio's headless renderer, which needs a GPU.
	if !headlessWorks() {
		t.Skip("no headless GPU renderer")
	}
	anim := animatedWebP(t, color.NRGBA{R: 0xd0, A: 0xff}, color.NRGBA{B: 0xd0, A: 0xff})
	st := newSlashTest(t, "techdaily@newsletter")
	u := st.u
	st.settle()
	if p := decodeCardPic(anim); p == nil || p.size != image.Pt(512, 512) {
		t.Fatalf("animated sticker decoded as %+v", p)
	}
	post := &model.Message{ID: "stk", ChatID: "techdaily@newsletter", Kind: model.KindSticker, Media: model.MediaSticker}
	fb := &fakeMedia{Backend: u.backend}
	u.backend = fb
	u.shareToStatus(post, model.QualityHD)
	if len(u.statusShares) != 1 {
		t.Fatal("a sticker not downloaded yet was shared at once")
	}
	fb.data = anim
	u.shareDownloaded(model.MediaEvent{ChatID: post.ChatID, MsgID: post.ID})
	if len(u.statusShares) != 0 {
		t.Fatal("still waiting after the download")
	}
	st.settle()
	var shared *model.StatusUpdate
	for _, th := range st.b.Statuses() {
		if th.Mine {
			shared = th.Last()
		}
	}
	if shared == nil || shared.Channel == nil || len(shared.Thumb) == 0 {
		t.Fatalf("status %+v, want the sticker's card", shared)
	}
	// An animated sticker plays over a card drawn without it.
	if sh := fb.share; sh == nil || sh.Base == "" || sh.Media[2] <= sh.Media[0] {
		t.Fatalf("share %+v, want a bare card and where the sticker plays", sh)
	}
}

// fakeMedia is a backend whose MediaData has data, or nothing yet.
type fakeMedia struct {
	model.Backend
	data  []byte
	share *model.StatusShare // the last share posted
}

func (f *fakeMedia) PostStatus(p model.StatusPost) {
	if p.Share != nil {
		cp := *p.Share
		f.share = &cp
	}
	f.Backend.PostStatus(p)
}

func (f *fakeMedia) MediaData(chatID, msgID string) []byte {
	if msgID == "stk" {
		return f.data
	}
	return f.Backend.MediaData(chatID, msgID)
}
