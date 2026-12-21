package ui

import (
	"slices"
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The empty Chats pane's Send document asks which chat the files go to.
func TestHomeSendDocument(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.attach.results = make(chan pickResult, 1)
	u.attach.picking = true
	u.attach.results <- pickResult{files: []model.Attachment{{Path: "/tmp/a.pdf", Media: model.MediaDocument}}}
	u.updateAttach()
	d := &u.dialog
	if d.kind != dialogForward || len(d.sendFiles) != 1 || !d.pickOne() {
		t.Fatalf("picker %v, files %v", d.kind, d.sendFiles)
	}
}

// Add contact explains that contacts are managed on the phone.
func TestHomeAddContact(t *testing.T) {
	u := New(mock.New())
	u.openManageContacts()
	if u.dialog.title != "Manage contacts from web" || !u.dialog.stacked {
		t.Fatalf("dialog %q", u.dialog.title)
	}
}

// A form field's emoji button puts the emoji in that field.
func TestEmojiField(t *testing.T) {
	u := New(mock.New())
	u.openNewList(nil)
	u.openPicker(pickField, nil)
	u.picker.field = &u.newChat.listName
	u.pickEmoji("🏋")
	if got := u.newChat.listName.Text(); got != "🏋" || u.picker.open {
		t.Errorf("name %q, picker open %v", got, u.picker.open)
	}
}

// A community's row menu has no Mute or Lock chat and exits the community.
func TestCommunityRowMenu(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	if len(u.communities) == 0 {
		t.Skip("no demo community")
	}
	c := u.chatByID(u.communities[0].Announcements)
	if c == nil {
		t.Skip("the demo community's announcements aren't a chat")
	}
	var labels []string
	for _, it := range u.chatMenuItems(c) {
		labels = append(labels, it.label)
	}
	for _, l := range labels {
		if l == "Lock chat" || l == "Mute notifications" || l == "Exit group" {
			t.Errorf("community menu has %q: %q", l, labels)
		}
	}
	if !slices.Contains(labels, "Exit community") {
		t.Errorf("no Exit community: %q", labels)
	}
}
