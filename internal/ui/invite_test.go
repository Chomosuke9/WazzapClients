package ui

import (
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestInviteJoin checks the invite dialog with the demo groups: joining an
// open group opens its chat, and asking to join one that needs an admin's
// approval only closes the dialog.
func TestInviteJoin(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()

	u.openInvite("DemoInviteReunion")
	u.applyEvents()
	in := &u.dialog.invite
	if in.group == nil || !in.group.Approval {
		t.Fatalf("reunion: group %+v, err %q; want one that needs approval", in.group, in.err)
	}
	u.backend.JoinGroup(in.code)
	u.applyEvents()
	if u.dialog.isOpen() {
		t.Error("reunion: the dialog stayed open after the request")
	}
	if u.chatByID("reunion@g.us") != nil {
		t.Error("reunion: joined without an admin's approval")
	}

	u.openInvite("DemoInviteFutsal")
	u.applyEvents()
	if g := u.dialog.invite.group; g == nil || g.Approval || g.Member {
		t.Fatalf("futsal: group %+v; want one to join", g)
	}
	u.backend.JoinGroup("DemoInviteFutsal")
	u.applyEvents()
	if u.selected == nil || u.selected.ID != "futsal@g.us" {
		t.Errorf("futsal: open chat %v after joining, want futsal@g.us", u.selected)
	}

	// Once you're in, the link opens the chat.
	u.selected = nil
	u.openInvite("DemoInviteFutsal")
	u.applyEvents()
	if u.dialog.isOpen() || u.selected == nil || u.selected.ID != "futsal@g.us" {
		t.Error("futsal: the link of a group you're in didn't open its chat")
	}

	u.openInvite("Nope")
	u.applyEvents()
	if u.dialog.invite.err == "" {
		t.Error("an unknown code shows no error")
	}
}

// Two groups joined one after the other both say what became of it.
func TestInviteTwoPending(t *testing.T) {
	b := mock.New()
	u := New(b)
	u.joining = map[string]bool{"a": true, "b": true}
	for _, code := range []string{"a", "b"} {
		u.dialog, u.toastMsg.text = dialogState{}, ""
		u.inviteJoined(model.JoinedEvent{Code: code, Err: "The link was reset: " + code})
		if u.toastMsg.text != "The link was reset: "+code {
			t.Errorf("nothing said of %s: %q", code, u.toastMsg.text)
		}
	}
	if len(u.joining) != 0 {
		t.Errorf("still waiting for %v", u.joining)
	}
}
