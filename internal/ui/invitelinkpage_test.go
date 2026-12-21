package ui

import (
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/mock"
)

// Invite to group via link is a page of the info panel, as in WhatsApp,
// with Reset link asking first.
func TestInviteLinkPage(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.SelectID("work")
	u.openInviteLink("work")
	u.applyEvents()
	if !u.info.open || u.info.chatID != "work" || u.info.sub != infoLink {
		t.Fatalf("info open %v on %q, page %q", u.info.open, u.info.chatID, u.info.sub)
	}
	if infoSubTitle(infoLink) != "Invite to group via link" {
		t.Error("title")
	}
	u.confirmResetLink("work")
	if !u.dialog.isOpen() || u.dialog.title != "Reset this link?" {
		t.Errorf("reset asks %q", u.dialog.title)
	}
}
