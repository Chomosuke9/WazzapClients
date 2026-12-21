package ui

import (
	"testing"
	"time"
)

// New chat has New contact, New community and a keypad, like WhatsApp's;
// the keypad types a number, and New community creates one.
func TestNewChatPages(t *testing.T) {
	h := newInfoHarness(t, "family")
	u := h.u
	nc := &u.newChat
	u.openNewChat()
	h.frames(30)

	h.click("nc:contact")
	if u.dialog.title != "Manage contacts from web" {
		t.Fatalf("New contact opened %q", u.dialog.title)
	}
	u.dialog = dialogState{}

	h.click("nc:dial")
	if nc.step != ncPhone {
		t.Fatalf("the keypad button went to page %d", nc.step)
	}
	h.frames(30)
	for _, k := range []string{"+", "6", "2", "8", "del", "1"} {
		h.click("nc:key:" + k)
	}
	if got := nc.phone.Text(); got != "+621" {
		t.Errorf("the keypad typed %q", got)
	}
	h.click("nc:back")
	if nc.step != ncChat {
		t.Fatalf("Back from Phone number went to %d", nc.step)
	}
	h.frames(30)

	h.click("nc:community")
	h.frames(30)
	h.click("nc:commstart")
	if nc.step != ncCommForm || nc.commDesc.Text() != communityAbout {
		t.Fatalf("Get started: page %d, description %q", nc.step, nc.commDesc.Text())
	}
	h.frames(30)
	n := len(u.communities)
	h.click("nc:commcreate")
	if nc.creating {
		t.Fatal("a community without a name was created")
	}
	nc.commName.SetText("Street")
	h.click("nc:commcreate")
	h.frames(5)
	if nc.step != ncNone || len(u.communities) != n+1 {
		t.Errorf("after Create: page %d, %d communities (was %d)", nc.step, len(u.communities), n)
	}
}

// Add group members keeps the search after a pick, and a picked row
// unpicks; Next waits for a member.
func TestMembersPick(t *testing.T) {
	h := newInfoHarness(t, "family")
	u := h.u
	nc := &u.newChat
	u.openNewChat()
	h.frames(30)
	h.click("nc:group")
	h.frames(30)
	h.click("nc:next")
	if nc.step != ncMembers {
		t.Fatal("Next went on with no members")
	}
	c := nc.contacts[0]
	nc.members.SetText(c.Name)
	h.click("nc:m:" + c.ID)
	if len(nc.picked) != 1 || nc.members.Text() != c.Name {
		t.Fatalf("picked %d, search %q", len(nc.picked), nc.members.Text())
	}
	h.click("nc:m:" + c.ID)
	if len(nc.picked) != 0 {
		t.Fatal("a picked row didn't unpick")
	}
	h.click("nc:mclear")
	if nc.members.Text() != "" {
		t.Error("✕ didn't clear the search")
	}
}

// Starred messages opens in the left panel, searches, and Unstar all
// unstars every message.
func TestStarredPanel(t *testing.T) {
	h := newInfoHarness(t, "family")
	u := h.u
	nc := &u.newChat
	for _, m := range u.msgs[max(0, len(u.msgs)-2):] {
		u.backend.Star(m, true)
	}
	u.openStarred()
	h.frames(30)
	if nc.step != ncStarred || len(nc.starred.msgs) == 0 {
		t.Fatalf("page %d, %d messages", nc.step, len(nc.starred.msgs))
	}
	nc.starSearch.SetText("zzzz-nothing")
	h.frames(3)
	if len(nc.starred.msgs) != 0 {
		t.Errorf("the search kept %d messages", len(nc.starred.msgs))
	}
	nc.starSearch.SetText("")
	h.frames(3)
	u.confirmUnstarAll()
	u.dialog.buttons[0].run()
	h.frames(10)
	if nc.unstarring || len(nc.starred.msgs) != 0 {
		t.Errorf("after Unstar all: unstarring %v, %d left", nc.unstarring, len(nc.starred.msgs))
	}
	h.click("nc:back")
	if nc.step != ncNone {
		t.Error("Back didn't close Starred messages")
	}
}

// The chat search's date button opens a calendar; a past day jumps the
// chat there and closes it, a future day does nothing.
func TestSearchDate(t *testing.T) {
	h := newInfoHarness(t, "family")
	u := h.u
	u.openChatSearch()
	h.frames(20)
	h.click("search:date")
	if !u.search.dateOpen || u.search.oldest.IsZero() {
		t.Fatalf("open %v, oldest %v", u.search.dateOpen, u.search.oldest)
	}
	h.frames(20)
	tomorrow := u.now().AddDate(0, 0, 1)
	if tomorrow.Month() == u.now().Month() {
		h.click("search:day:" + tomorrow.Format("20060102"))
		if !u.search.dateOpen {
			t.Error("a future day was picked")
		}
	}
	day := u.search.oldest
	u.search.month = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, day.Location())
	h.frames(3)
	h.click("search:day:" + day.Format("20060102"))
	if u.search.dateOpen {
		t.Error("picking a day left the calendar open")
	}
}

// The reaction bar puts the reactions you picked lately first, then
// WhatsApp's, six in all.
func TestBarReactions(t *testing.T) {
	h := newInfoHarness(t, "family")
	u := h.u
	m := u.msgs[len(u.msgs)-1]
	if got := u.barReactions(m); len(got) != 6 || got[0] != quickReactions[0] {
		t.Fatalf("bar %q", got)
	}
	u.reacted("👀")
	u.reacted("🇮🇩")
	got := u.barReactions(m)
	if len(got) != 6 || got[0] != "🇮🇩" || got[1] != "👀" || got[2] != quickReactions[0] {
		t.Errorf("bar %q", got)
	}
}
