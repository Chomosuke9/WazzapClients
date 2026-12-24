package ui

import (
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The taskbar button's badge follows the unread chats, a new window's too.
func TestBadgeFollowsUnread(t *testing.T) {
	old := setBadge
	defer func() { setBadge = old }()
	var text string
	var shown bool
	setBadge = func(_ uintptr, s string, draw func(int) *image.RGBA) { text, shown = s, draw != nil }

	h := newHost(mock.New(), Options{})
	chat := func(id string, unread int) {
		h.notes.event(model.ChatEvent{Chat: &model.Chat{ID: id, Name: id, Unread: unread}})
	}
	h.notes.setChats(nil)
	chat("ana@lid", 3)
	if !shown || text != "1 unread chat" {
		t.Fatalf("one unread chat: %v %q", shown, text)
	}
	chat("bob@lid", -1) // marked as unread
	if !shown || text != "2 unread chats" {
		t.Fatalf("two unread chats: %v %q", shown, text)
	}
	shown = false
	h.showBadge() // as a new window does
	if !shown {
		t.Fatal("a new window got no badge")
	}
	chat("ana@lid", 0)
	chat("bob@lid", 0)
	if shown {
		t.Fatal("the badge stayed with nothing unread")
	}
}

// The count stays inside the badge at every size and length.
func TestBadgeIcon(t *testing.T) {
	sheet := image.NewRGBA(image.Rect(0, 0, 200, 150))
	for y, px := range []int{16, 24, 32} {
		for x, n := range []int{1, 8, 12, 99, 100} {
			img := badgeIcon(px, n)
			white := 0
			for i := 0; i < len(img.Pix); i += 4 {
				p := image.Pt(i/4%px, i/4/px)
				if img.Pix[i+1] < 200 {
					continue
				}
				white++
				if d := p.Mul(2).Add(image.Pt(1-px, 1-px)); d.X*d.X+d.Y*d.Y > px*px {
					t.Errorf("%d at %d px: ink outside the disc at %v", n, px, p)
				}
			}
			if white == 0 {
				t.Errorf("%d at %d px: no text", n, px)
			}
			for i := range px * px {
				sheet.Set(x*40+i%px, y*50+i/px, img.At(i%px, i/px))
			}
		}
	}
	if p := os.Getenv("WAZZAP_BADGES"); p != "" { // to look at them
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, sheet)
	}
}
