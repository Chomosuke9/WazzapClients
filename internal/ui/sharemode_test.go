package ui

import "testing"

// TestSendMessageHistory turns Group permissions' Send message history off
// and on, and checks who may then share a group's history with the people
// they add.
func TestSendMessageHistory(t *testing.T) {
	it := newInfoTest(t, "work")
	u := it.u
	it.click("info:perms")
	if u.info.sub != infoPerms {
		t.Fatalf("Group permissions opened page %q", u.info.sub)
	}
	it.click("perm:history")
	it.frame()
	if info := u.backend.Info("work"); !info.AdminsShare {
		t.Fatal("turning Send message history off left members sharing")
	}
	// You're an admin of the demo group, so you still may.
	if !u.canShareHistory("work") {
		t.Error("an admin can't share the group's history")
	}
	it.click("perm:history")
	it.frame()
	if info := u.backend.Info("work"); info.AdminsShare {
		t.Error("turning Send message history on left it to admins")
	}
}

// TestAdminNames lists admins by first name, you last, as WhatsApp Web does.
func TestAdminNames(t *testing.T) {
	info := newInfoTest(t, "work").u.backend.Info("work")
	got := adminNames(info)
	if got == "" || got[len(got)-3:] != "You" {
		t.Errorf("adminNames = %q, want you last", got)
	}
}
