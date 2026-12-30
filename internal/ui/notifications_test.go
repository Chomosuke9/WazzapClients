package ui

import (
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/notify"
)

type notifyTest struct {
	n       *notifier
	b       *mock.Backend
	shown   []notify.Notification
	removed []string
	focused bool
}

func newNotifyTest(t *testing.T) *notifyTest {
	t.Helper()
	nt := &notifyTest{b: mock.New()}
	n := newNotifier(nt.b, &host{})
	n.enabled = true
	n.show = func(x notify.Notification) { nt.shown = append(nt.shown, x) }
	n.remove = func(id string) { nt.removed = append(nt.removed, id) }
	n.tooltip = func(string) {}
	n.focused = func() bool { return nt.focused }
	n.setChats([]*model.Chat{
		{ID: "ana@lid", Name: "Ana"},
		{ID: "team@g.us", Name: "Team", IsGroup: true},
		{ID: "quiet@g.us", Name: "Quiet", IsGroup: true, Muted: true},
		{ID: "hush@g.us", Name: "Hush", IsGroup: true, Muted: true, MuteAll: true},
		{ID: "old@lid", Name: "Old", Archived: true},
	})
	n.event(model.ConnEvent{State: model.StateOnline, MeID: "me@s.whatsapp.net"})
	nt.n = n
	return nt
}

func (nt *notifyTest) receive(chat, sender, text string) *model.Message {
	m := &model.Message{ID: text, ChatID: chat, Sender: sender, Text: text, Time: testNow()}
	nt.n.event(model.MessageEvent{Msg: m, New: true})
	return m
}

func (nt *notifyTest) flush(t *testing.T) []notify.Notification {
	t.Helper()
	if nt.n.flushAt.IsZero() && len(nt.n.pending) > 0 {
		t.Fatal("pending messages without a flush scheduled")
	}
	nt.n.flush()
	s := nt.shown
	nt.shown = nil
	return s
}

func TestNotifyOnePerChat(t *testing.T) {
	nt := newNotifyTest(t)
	nt.receive("ana@lid", "", "hi")
	nt.receive("team@g.us", "Bob", "standup?")
	nt.receive("ana@lid", "", "are you there?")
	got := nt.flush(t)
	if len(got) != 2 {
		t.Fatalf("got %d notifications, want 2: %+v", len(got), got)
	}
	ana, team := got[0], got[1]
	if ana.ID != "ana@lid" || ana.Title != "Ana" || ana.Body != "are you there?" || ana.Footer != "2 new messages" || !ana.Reply {
		t.Errorf("one-to-one: %+v", ana)
	}
	if team.Title != "Team" || team.Body != "Bob: standup?" || team.Footer != "" {
		t.Errorf("group: %+v", team)
	}
	if ana.Image == nil {
		t.Error("no default picture")
	}
	// A later message replaces the chat's notification and counts on.
	nt.receive("ana@lid", "", "hello?")
	if got := nt.flush(t); len(got) != 1 || got[0].Footer != "3 new messages" {
		t.Errorf("third message: %+v", got)
	}
}

func TestNotifyQuietChats(t *testing.T) {
	nt := newNotifyTest(t)
	nt.receive("quiet@g.us", "Bob", "lunch")
	nt.receive("old@lid", "", "remember me?")
	nt.receive("news@newsletter", "", "headline")
	if got := nt.flush(t); len(got) != 0 {
		t.Fatalf("muted, archived and channel messages notified: %+v", got)
	}
	// Muted and archived chats still notify mentions and replies to you.
	nt.receive("quiet@g.us", "Bob", "hey ⁨"+string(model.MentionNotifies)+"@You⁩")
	m := &model.Message{ID: "r", ChatID: "old@lid", Text: "yes", Time: testNow(),
		Quote: &model.Quote{Sender: "You", Text: "ok?"}}
	nt.n.event(model.MessageEvent{Msg: m, New: true})
	got := nt.flush(t)
	if len(got) != 2 || got[0].Body != "Bob: hey @You" {
		t.Fatalf("mention and reply: %+v", got)
	}
}

func TestNotifySkips(t *testing.T) {
	nt := newNotifyTest(t)
	nt.n.event(model.MessageEvent{Msg: &model.Message{ID: "x", ChatID: "ana@lid", Text: "old"}})
	nt.n.event(model.MessageEvent{Msg: &model.Message{ID: "y", ChatID: "ana@lid", Text: "mine", FromMe: true}, New: true})
	if got := nt.flush(t); len(got) != 0 {
		t.Fatalf("history or own messages notified: %+v", got)
	}
	nt.focused = true
	nt.receive("ana@lid", "", "while focused")
	if got := nt.flush(t); len(got) != 0 {
		t.Fatalf("notified while the window has focus: %+v", got)
	}
	nt.focused = false
	setPref(nt.b, prefNotifyGroups, false)
	nt.receive("team@g.us", "Bob", "x")
	if got := nt.flush(t); len(got) != 0 {
		t.Fatalf("group notified with group notifications off: %+v", got)
	}
}

func TestNotifyPrefs(t *testing.T) {
	nt := newNotifyTest(t)
	setPref(nt.b, prefNotifyPreviews, false)
	setPref(nt.b, prefNotifySound, false)
	nt.receive("ana@lid", "", "secret")
	nt.receive("ana@lid", "", "more secret")
	got := nt.flush(t)
	if len(got) != 1 || got[0].Body != "2 new messages" || got[0].Footer != "" || !got[0].Silent {
		t.Fatalf("without previews or sound: %+v", got)
	}
}

func TestNotifyRemovedWhenRead(t *testing.T) {
	nt := newNotifyTest(t)
	nt.receive("ana@lid", "", "hi")
	nt.flush(t)
	nt.n.event(model.ChatEvent{Chat: &model.Chat{ID: "ana@lid", Name: "Ana", Unread: 1}})
	// Read on the phone.
	nt.n.event(model.ChatEvent{Chat: &model.Chat{ID: "ana@lid", Name: "Ana"}})
	if len(nt.removed) != 1 || nt.removed[0] != "ana@lid" {
		t.Fatalf("removed %v", nt.removed)
	}
	// Counting starts again.
	nt.receive("ana@lid", "", "again")
	if got := nt.flush(t); len(got) != 1 || got[0].Footer != "" {
		t.Fatalf("after reading: %+v", got)
	}
	nt.n.read("ana@lid")
	if len(nt.removed) != 2 {
		t.Fatalf("read here: removed %v", nt.removed)
	}
}

func TestNotificationText(t *testing.T) {
	for _, c := range []struct {
		m    model.Message
		want string
	}{
		{model.Message{Text: "*bold* and _it_"}, "bold and it"},
		{model.Message{Media: model.MediaImage}, "📷 Photo"},
		{model.Message{Media: model.MediaImage, Text: "beach"}, "📷 beach"},
		{model.Message{Media: model.MediaVoice, Duration: 75}, "🎤 Voice message (1:15)"},
		{model.Message{Media: model.MediaDocument, Text: "report.pdf"}, "📄 report.pdf"},
	} {
		if got := notificationText(&c.m); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.m, got, c.want)
		}
	}
}

// TestNotifyChannels checks that a new post in a followed, unmuted channel
// notifies under the channel's name without a reply, and that a muted
// channel stays quiet.
func TestNotifyChannels(t *testing.T) {
	nt := newNotifyTest(t)
	nt.receive("techdaily@newsletter", "", "New launch notes")
	got := nt.flush(t)
	if len(got) != 1 {
		t.Fatalf("a followed channel's post shows %d notifications, want 1", len(got))
	}
	if got[0].Title != "Tech Daily" || got[0].Reply {
		t.Errorf("notification = title %q, reply %v; want Tech Daily, no reply", got[0].Title, got[0].Reply)
	}
	nt.receive("resep@newsletter", "", "Muted channel post")
	if got := nt.flush(t); len(got) != 0 {
		t.Errorf("a muted channel notified: %+v", got)
	}
}

// Mute @all mentions keeps a muted group's @all quiet, but not a mention
// of you.
func TestNotifyMuteAll(t *testing.T) {
	nt := newNotifyTest(t)
	nt.receive("quiet@g.us", "Bob", "meeting "+model.AllMention)
	nt.receive("hush@g.us", "Bob", "meeting "+model.AllMention)
	got := nt.flush(t)
	if len(got) != 1 || got[0].ID != "quiet@g.us" {
		t.Fatalf("@all: %+v", got)
	}
	nt.receive("hush@g.us", "Bob", "hey \u2068"+string(model.MentionNotifies)+"@You\u2069")
	if got := nt.flush(t); len(got) != 1 {
		t.Fatalf("mention of you: %+v", got)
	}
}

func TestNotifyReactions(t *testing.T) {
	nt := newNotifyTest(t)
	mine := &model.Message{ID: "m1", ChatID: "team@g.us", FromMe: true, Text: "lunch?"}
	nt.n.event(model.ReactionNoticeEvent{ChatID: "team@g.us", MsgID: "m1", Msg: mine, From: "Bob", Emoji: "👍", Time: testNow()})
	if len(nt.shown) != 1 || nt.shown[0].Body != "Bob: Reacted 👍 to \u201clunch?\u201d" || nt.shown[0].Title != "Team" {
		t.Fatalf("group reaction: %+v", nt.shown)
	}
	nt.shown = nil
	nt.b.SetPref(prefNotifyReactGroups, "off")
	nt.n.event(model.ReactionNoticeEvent{ChatID: "team@g.us", MsgID: "m1", Msg: mine, From: "Bob", Emoji: "❤️", Time: testNow()})
	if len(nt.shown) != 0 {
		t.Fatal("reactions off still notified")
	}
	nt.n.event(model.ReactionNoticeEvent{ChatID: "quiet@g.us", MsgID: "m2", From: "Bob", Emoji: "❤️", Time: testNow()})
	nt.n.event(model.ReactionNoticeEvent{ChatID: statusChatID, MsgID: "s1", Status: true, From: "Ana", Emoji: "😂", Time: testNow()})
	if len(nt.shown) != 1 || nt.shown[0].Body != "😂 Reacted to your status" {
		t.Fatalf("status reaction: %+v", nt.shown)
	}
	nt.shown = nil
	nt.b.SetPref(prefNotifyStatus, "off")
	nt.n.event(model.ReactionNoticeEvent{ChatID: statusChatID, MsgID: "s1", Status: true, From: "Ana", Emoji: "😂", Time: testNow()})
	if len(nt.shown) != 0 {
		t.Fatal("status off still notified")
	}
}

// A chat that began while the other computer was away notifies, but not
// those that come with the history, nor the first list.
func TestNotifyNewChatAfterAway(t *testing.T) {
	nt := newNotifyTest(t)
	now := testNow()
	nt.n.late, nt.n.now = true, func() time.Time { return now }
	chat := func(id string, at time.Time) *model.Chat {
		return &model.Chat{ID: id, Name: id, Unread: 1, Last: &model.Message{ID: "m" + id, ChatID: id, Text: "hi", Time: at}}
	}
	nt.n.listed, nt.n.chats = time.Time{}, map[string]chatInfo{}
	nt.n.setChats(nil)
	first := chat("first@lid", now.Add(-time.Minute))
	nt.n.setChats([]*model.Chat{first})
	if n := len(nt.flush(t)); n != 0 {
		t.Fatalf("the first list notified %d times", n)
	}
	now = now.Add(time.Hour)
	list := []*model.Chat{first, chat("new@lid", now.Add(-time.Minute)), chat("old@lid", now.Add(-48*time.Hour))}
	nt.n.setChats(list)
	if s := nt.flush(t); len(s) != 1 || s[0].Title != "new@lid" {
		t.Errorf("it notified %+v", s)
	}
}
