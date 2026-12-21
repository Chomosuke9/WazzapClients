package ui

import (
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// openInfoTab opens a chat's Media, links and docs page on a tab and lets
// its first page arrive.
func openInfoTab(it *infoTest, tab model.GalleryKind) []*model.Message {
	u := it.u
	u.openInfoSub("chatgallery")
	u.info.gallery.tab = tab
	u.loadInfoGallery()
	for range 20 {
		u.applyEvents()
		it.frame()
	}
	return u.info.gallery.list.msgs
}

// A click on a document's message goes to it in the chat; only a click on
// its card opens the file.
func TestInfoDocClicks(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	msgs := openInfoTab(it, model.GalleryDocs)
	if len(msgs) == 0 {
		t.Fatal("no documents")
	}
	m := msgs[0]
	it.click("info:gal:m:" + galleryKey(m))
	if u.conv.flash != m.ID {
		t.Errorf("the message click flashed %q, not %q", u.conv.flash, m.ID)
	}
	if u.files.busy[fileKey(m)] {
		t.Error("the message click opened the file")
	}
	it.click("info:doc:" + galleryKey(m))
	if !u.files.busy[fileKey(m)] && u.fileReady(m) == false {
		t.Error("the card click didn't open the file")
	}
}

// Links read newest first, and the checkbox picks a message instead of
// going to it.
func TestInfoLinksNewestFirst(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	msgs := openInfoTab(it, model.GalleryLinks)
	if u.info.gallery.oldest {
		t.Fatal("links are asked for oldest first")
	}
	for i := 1; i < len(msgs); i++ {
		if msgs[i].Time.After(msgs[i-1].Time) {
			t.Fatalf("link %d is newer than the one before", i)
		}
	}
	if len(msgs) == 0 {
		t.Fatal("no links")
	}
	m := msgs[0]
	u.conv.flash = ""
	it.click("info:gal:m:" + galleryKey(m) + ":chk")
	g := &u.info.gallery
	if !g.selecting || g.pickedAt(m) < 0 {
		t.Fatalf("the checkbox picked nothing (selecting %v)", g.selecting)
	}
	if u.conv.flash != "" {
		t.Error("the checkbox went to the message")
	}
	it.click("info:gal:m:" + galleryKey(m))
	if g.selecting || g.pickedAt(m) >= 0 {
		t.Error("a click on a picked message didn't unpick it")
	}
}
