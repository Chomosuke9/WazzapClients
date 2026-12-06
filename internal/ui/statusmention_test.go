package ui

import (
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The demo's status mention opens the status it names, and the viewer's
// "Mentioned privately" leads back to it.
func TestStatusMentionOpensStatus(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("work")
	var m *model.Message
	for _, x := range u.msgs {
		if x.StatusMention != nil {
			m = x
		}
	}
	if m == nil || !m.StatusMention.Found || !m.StatusMention.Group {
		t.Fatalf("no status mention in work: %+v", m)
	}
	if got := mediaLabel(m); got != "This group was mentioned." {
		t.Errorf("preview %q", got)
	}
	u.openMentionedStatus(m)
	v := &u.status.viewer
	if !v.isOpen() {
		t.Fatal("viewer not open")
	}
	up := v.thread.Updates[v.index]
	if up.ID != m.StatusMention.StatusID || up.MentionChat != "work" || up.MentionMsg != m.ID {
		t.Fatalf("opened %+v", up)
	}
	u.openStatusMention(up)
	if v.isOpen() || u.selected == nil || u.selected.ID != "work" {
		t.Fatalf("mention didn't lead back to the chat (open %v, chat %v)", v.isOpen(), u.selected)
	}
}

// The viewer's heart likes the update shown, and takes the like back.
func TestStatusLike(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	for _, th := range u.statuses {
		if !th.Mine && !th.Group {
			u.status.viewer.show(th)
			break
		}
	}
	v := &u.status.viewer
	up := v.thread.Updates[v.index]
	u.toggleStatusLike()
	if !up.Liked {
		t.Fatal("not liked")
	}
	u.toggleStatusLike()
	if up.Liked {
		t.Fatal("like not taken back")
	}
}

// Reshare shares an update its poster allows to your own status, after
// asking, and isn't offered on one they don't.
func TestStatusReshare(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.setPage(pageStatus)
	v := &u.status.viewer
	v.show(u.statusThread("rina"))
	before := len(u.myStatus().Updates)
	shared := 0
	for i, up := range v.thread.Updates {
		v.index = i
		u.confirmReshare()
		if u.dialog.isOpen() != up.Reshare {
			t.Fatalf("%s (reshare %v): asked %v", up.ID, up.Reshare, u.dialog.isOpen())
		}
		if !up.Reshare {
			continue
		}
		song := up.Song
		u.dialog.buttons[0].run()
		u.closeDialog()
		u.applyEvents()
		ups := u.myStatus().Updates
		if len(ups) != before+1 {
			t.Fatalf("my status has %d updates, want %d", len(ups), before+1)
		}
		if got := ups[len(ups)-1]; got.Song == nil || got.Song.Title != song.Title || got.Reshare {
			t.Errorf("reshared as %+v", got)
		}
		before++
		shared++
	}
	if shared == 0 {
		t.Error("nothing was reshared")
	}
}
