package ui

import (
	"strings"
	"testing"

	"gioui.org/io/key"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestOpenFocusesComposer checks that opening a chat puts the caret in its
// composer, ready to type, as WhatsApp does.
func TestOpenFocusesComposer(t *testing.T) {
	st := newSlashTest(t, "rina")
	st.frame()
	ed := &st.u.conv.composer
	if !st.r.Source().Focused(ed) {
		t.Fatal("the composer isn't focused after opening a chat")
	}
	st.u.requestFocus(nil) // something else took the keys
	st.frame()
	st.u.SelectID("work")
	st.frame()
	st.frame()
	if !st.r.Source().Focused(ed) {
		t.Fatal("the composer isn't focused after switching chats")
	}
}

// TestMentionKeys checks that the arrow keys move through the mention
// picker, and that Enter and Tab pick the highlighted member.
func TestMentionKeys(t *testing.T) {
	st := newSlashTest(t, "work")
	st.typeText("@")
	ms := st.u.mentionQuery()
	if ms == nil || len(ms.members) < 3 {
		t.Fatalf("mention picker for @: %+v", ms)
	}
	picked := func(m model.Member) string {
		if m.Me {
			return "@" + st.u.meName() + " "
		}
		return "@" + strings.TrimPrefix(m.Name, "~") + " "
	}

	st.press(key.NameDownArrow)
	st.press(key.NameDownArrow)
	st.press(key.NameReturn)
	if want := picked(ms.members[2]); st.text() != want {
		t.Fatalf("Down, Down, Enter picked %q, want %q", st.text(), want)
	}

	// Up from the first row goes round to the last; Tab picks too.
	st.typeText("@")
	st.press(key.NameUpArrow)
	st.press(key.NameTab)
	if want := picked(ms.members[len(ms.members)-1]); st.text() != want {
		t.Fatalf("Up, Tab picked %q, want %q", st.text(), want)
	}

	// A new query starts on the first row again.
	st.typeText("@")
	st.press(key.NameDownArrow)
	st.typeText("@a") // "@all" still matches
	if st.u.mentionQuery() == nil || st.u.conv.mentionSel != 0 {
		t.Fatalf("highlight on row %d after typing, want 0", st.u.conv.mentionSel)
	}

	// Enter picks even when it adds a line rather than sending.
	st.u.conv.composer.Submit = false
	st.typeText("@")
	st.press(key.NameReturn)
	if want := picked(ms.members[0]); st.text() != want {
		t.Fatalf("Enter with Ctrl+Enter sending picked %q, want %q", st.text(), want)
	}
}

// TestEnterAfterMention checks that Enter sends once a mention is picked:
// the picked "@Name " no longer counts as a query that finds that member.
func TestEnterAfterMention(t *testing.T) {
	st := newSlashTest(t, "work")
	st.typeText("@Bim")
	st.press(key.NameReturn)
	if st.text() != "@Bima " {
		t.Fatalf("picked %q, want @Bima", st.text())
	}
	if ms := st.u.mentionQuery(); ms != nil {
		t.Fatalf("the picker reopened after picking: %+v", ms.members)
	}
	before := len(st.u.msgs)
	st.press(key.NameReturn)
	if st.text() != "" || len(st.u.msgs) != before+1 {
		t.Fatalf("Enter after the mention left %q and %d new messages, want it sent", st.text(), len(st.u.msgs)-before)
	}
	if m := st.u.msgs[len(st.u.msgs)-1]; !strings.Contains(m.Text, "Bima") {
		t.Errorf("sent %q", m.Text)
	}

	// Editing the name makes it a query again.
	st.typeText("@Bima")
	st.u.conv.mentions = []mentionRef{{name: "Bima", jid: "bima"}}
	st.u.conv.composer.SetCaret(3, 3) // "@Bi|ma"
	if st.u.mentionQuery() == nil {
		t.Error("no picker with the caret inside a picked mention")
	}
}

// TestPrivateMention checks that a private chat's mention picker, with
// Extended mentions on, offers the other person and you, and that picking
// either makes a real mention.
func TestPrivateMention(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	st.typeText("@")
	if u.extendedMentions || u.mentionQuery() != nil {
		t.Fatal("offered while off")
	}
	u.ShowPage(extraMessages)
	settingRowByKey(t, u, prefExtendedMentions).run()
	if st.b.Pref(prefExtendedMentions) != "on" || !New(st.b).extendedMentions {
		t.Fatal("the switch wasn't kept")
	}
	u.ShowPage("chats") // or the composer isn't drawn to take the key
	u.SelectID("rina")
	st.frame()

	st.typeText("@")
	ms := u.mentionQuery()
	if ms == nil || len(ms.members) != 2 || ms.members[0].ID != "rina" || !ms.members[1].Me {
		t.Fatalf("@ offered %+v, want Rina, then you", ms)
	}
	st.typeText("@all")
	if ms := u.mentionQuery(); ms != nil {
		t.Fatalf("@all offered %+v in a private chat", ms.members)
	}
	st.typeText("@rin")
	st.press(key.NameReturn)
	if st.text() != "@Rina Kartika " {
		t.Fatalf("picked %q", st.text())
	}
	if d := u.draftFrom(trimSpace(st.text())); d.Text != "@rina" || len(d.Mentions) != 1 || d.Mentions[0] != "rina" {
		t.Fatalf("draft %q mentions %v", d.Text, d.Mentions)
	}

	// Yourself.
	st.typeText("@myse")
	if ms := u.mentionQuery(); ms == nil || len(ms.members) != 1 || !ms.members[0].Me {
		t.Fatalf("@myse offered %+v, want you", ms)
	}
	st.press(key.NameReturn)
	if st.text() != "@"+u.meName()+" " {
		t.Fatalf("picked %q", st.text())
	}
	if d := u.draftFrom(trimSpace(st.text())); len(d.Mentions) != 1 || d.Mentions[0] != u.meID {
		t.Fatalf("draft %q mentions %v", d.Text, d.Mentions)
	}

	// Someone you haven't saved goes by their push name.
	m := u.mentionTarget(&model.Chat{ID: "6281@s.whatsapp.net", Name: "+62 811"})
	if memberTitle(m) != "+62 811" {
		t.Errorf("no info: %+v", m)
	}
	u.conv.members, u.conv.membersFor = &model.ChatInfo{Phone: "+62 811", Push: "Alazka"}, "6281@s.whatsapp.net"
	m = u.mentionTarget(&model.Chat{ID: "6281@s.whatsapp.net", Name: "+62 811"})
	if memberTitle(m) != "~Alazka" || memberSub(m) != "+62 811" || u.mentionName(m) != "Alazka" {
		t.Errorf("push name: %+v", m)
	}

	// In your own chat, you alone; not in a channel; groups as ever.
	self := &model.Chat{ID: "me@lid", Self: true}
	if !u.mentionsHere(self) {
		t.Error("no mentions in your own chat")
	}
	if hits := u.mentionCandidates(self, ""); len(hits) != 1 || !hits[0].Me {
		t.Errorf("your own chat offered %+v", hits)
	}
	if u.mentionsHere(&model.Chat{ID: "x@newsletter"}) {
		t.Error("mentions in a channel")
	}
	u.extendedMentions = false
	if u.mentionsHere(&model.Chat{ID: "rina"}) || !u.mentionsHere(&model.Chat{ID: "work", IsGroup: true}) {
		t.Error("the switch off should leave only groups")
	}
}

// TestMentionPickerNames checks that the mention picker finds members you
// haven't saved by their number typed any way, names them by the name they
// gave themselves, and ranks better matches first.
func TestMentionPickerNames(t *testing.T) {
	st := newSlashTest(t, "work")
	u := st.u
	u.conv.members, u.conv.membersFor = &model.ChatInfo{ID: "work", IsGroup: true, Members: []model.Member{
		{ID: "me", Name: "You", Me: true},
		{ID: "hasan@lid", Name: "Hasan", Contact: "Hasan", Phone: "+62 811-0000-1111"},
		{ID: "budi@lid", Name: "Budi Santoso", Contact: "Budi Santoso", Phone: "+62 812-3456-7890"},
		{ID: "milo@lid", Name: "+62 857-1111-2222", Push: "milooo", Phone: "+62 857-1111-2222"},
	}}, "work"
	u.conv.hitsOK = false

	st.typeText("@0857")
	ms := u.mentionQuery()
	if ms == nil || len(ms.members) != 1 || ms.members[0].ID != "milo@lid" {
		t.Fatalf("@0857 found %+v, want only milo", ms)
	}
	st.press(key.NameReturn)
	if st.text() != "@milooo " {
		t.Fatalf("picked %q, want the push name", st.text())
	}
	if d := u.draftFrom(trimSpace(st.text())); d.Text != "@milo" || len(d.Mentions) != 1 || d.Mentions[0] != "milo@lid" {
		t.Fatalf("draft %q mentions %v", d.Text, d.Mentions)
	}

	// A word's start beats the same letters inside a name.
	st.typeText("@san")
	if ms := u.mentionQuery(); ms == nil || len(ms.members) != 2 || ms.members[0].ID != "budi@lid" {
		t.Fatalf("@san found %+v, want Budi Santoso, then Hasan", ms)
	}

	// The slash commands' member picker finds and shows them the same way.
	st.typeText("/kick @2222")
	sp := u.slashQuery()
	if sp == nil || len(sp.vals) != 1 || sp.vals[0].id != "milo@lid" ||
		sp.vals[0].title != "~milooo" || sp.vals[0].sub != "+62 857-1111-2222" {
		t.Fatalf("/kick @2222 offers %+v", sp)
	}
}
