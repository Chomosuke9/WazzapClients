package ui

import (
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

func TestForwardPickerBits(t *testing.T) {
	info := &model.ChatInfo{Members: []model.Member{{Me: true, Name: "Me"}, {Contact: "Agus Kebab"}, {Push: "vivy"}}}
	if got := memberLine(info); got != "Agus Kebab, ~vivy, You" {
		t.Errorf("memberLine = %q", got)
	}
	text := &model.Message{ChatID: "a@s.whatsapp.net", Kind: model.KindText, Text: "hi"}
	voice := &model.Message{ChatID: "a@s.whatsapp.net", Kind: model.KindText, Media: model.MediaVoice}
	if !chatStatusOK([]*model.Message{text}) || chatStatusOK([]*model.Message{text, voice}) {
		t.Error("chatStatusOK: text goes to status, a voice message doesn't")
	}
	d := &dialogState{fwd: []*model.Message{text}}
	if !d.forwarding() {
		t.Error("a forward isn't forwarding")
	}
	d.toList = true
	if d.forwarding() {
		t.Error("Add to list counts as forwarding")
	}
}

// Add member lists "Frequently contacted" then "Contacts", hides chats
// known only by a raw LID, and has Share / Copy link for admins.
func TestAddMemberRows(t *testing.T) {
	if !rawIDName(&model.Chat{ID: "123456789012345@lid", Name: "123456789012345"}) {
		t.Error("a raw LID name isn't hidden")
	}
	if rawIDName(&model.Chat{ID: "x@lid", Name: "Budi"}) || rawIDName(&model.Chat{ID: "6281@s.whatsapp.net", Name: "+62 81"}) {
		t.Error("a named or phone chat is hidden")
	}
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	u.openAddMembers(u.chatByID("work"))
	rows := u.forwardRows(&u.dialog)
	var heads []string
	for _, r := range rows {
		if r.header != "" {
			heads = append(heads, r.header)
		}
		if r.group {
			t.Errorf("a group %q offered", r.name)
		}
	}
	if len(heads) == 0 || heads[0] != "Frequently contacted" {
		t.Errorf("headers %v", heads)
	}
}

// A group in common has a ⌄ menu: Message group and Group info.
func TestCommonGroupMenu(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	items := u.commonGroupMenuItems("work")
	if len(items) != 2 || items[0].label != "Message group" || items[1].label != "Group info" {
		t.Fatalf("items %v", items)
	}
	items[1].run()
	if u.selected == nil || u.selected.ID != "work" || !u.info.open || u.info.chatID != "work" {
		t.Error("Group info didn't open the group's info")
	}
}

// A chat's Starred messages has a search that asks again as it changes.
func TestInfoStarredSearch(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	u.SelectID("rina")
	u.openInfo("rina")
	u.openInfoSub(infoStarred)
	u.info.starQuery.SetText("villa")
	u.starredRows(layout.Context{Ops: new(op.Ops)})
	if u.info.starRan != "villa" || u.info.starred.q.Text != "villa" || u.info.starred.q.ChatID != "rina" {
		t.Errorf("searched %q in %q", u.info.starred.q.Text, u.info.starred.q.ChatID)
	}
}

// The viewer's ⋮ on someone's update has Forward, Report and Hide.
func TestStatusViewerMenu(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	var th *model.StatusThread
	for _, s := range u.statuses {
		if !s.Mine && !s.Group && !s.Muted {
			th = s
			break
		}
	}
	if th == nil {
		t.Skip("no status thread in the mock")
	}
	u.status.viewer.show(th)
	items := u.statusViewerItems(th.ID)
	var got []string
	for _, it := range items {
		got = append(got, it.label)
	}
	if len(got) != 3 || got[0] != "Forward" || got[1] != "Report" || got[2] != "Hide" {
		t.Fatalf("items %v", got)
	}
	items[0].run()
	if u.dialog.kind != dialogForward || len(u.dialog.fwd) != 1 || u.dialog.fwd[0].ChatID != statusChatID {
		t.Error("Forward didn't open the picker on the update")
	}
}

// Your own update's ⋮ deletes it for everyone.
func TestMyStatusDelete(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	var mine *model.StatusThread
	for _, s := range u.statuses {
		if s.Mine {
			mine = s
		}
	}
	if mine == nil || len(mine.Updates) == 0 {
		t.Skip("no own status in the mock")
	}
	n := len(mine.Updates)
	u.status.viewer.show(mine)
	items := u.myStatusItems()
	del := items[len(items)-1]
	if del.label != "Delete" {
		t.Fatalf("last item %q", del.label)
	}
	del.run()
	if u.dialog.kind != dialogConfirm {
		t.Fatal("Delete didn't ask first")
	}
	u.dialog.buttons[0].run()
	u.applyEvents()
	for _, s := range u.statuses {
		if s.Mine && len(s.Updates) != n-1 {
			t.Errorf("%d updates left, want %d", len(s.Updates), n-1)
		}
	}
}

// Blocked contacts' "Add blocked contact" picks people and asks first.
func TestAddBlockedContact(t *testing.T) {
	u := New(mock.New())
	u.Start(func() {})
	u.applyEvents()
	u.openBlockPicker()
	if !u.dialog.toBlock || u.dialog.kind != dialogForward {
		t.Fatal("the picker didn't open")
	}
	u.confirmBlockPicked([]string{"budi"})
	if u.dialog.kind != dialogConfirm || u.dialog.buttons[0].label != "Block" {
		t.Fatalf("no question: %+v", u.dialog.title)
	}
	u.dialog.buttons[0].run()
	u.applyEvents()
	if info := u.backend.Info("budi"); info == nil || !info.Blocked {
		t.Error("budi isn't blocked")
	}
}

func TestAppLockPage(t *testing.T) {
	u := New(mock.New())
	u.openSettingsSub("applock")
	secs := u.appLockSettings()
	if len(secs) != 2 || secs[1].rows[0].title != "Enable app lock" || secs[1].rows[0].on {
		t.Fatalf("off page: %+v", secs)
	}
	secs[1].rows[0].run()
	if u.dialog.kind != dialogAppLock || u.lockDlg.page != lockSetup {
		t.Fatalf("enable opens setup: %v %v", u.dialog.kind, u.lockDlg.page)
	}
	u.closeDialog()
	u.backend.SetPref(prefAppLock, hashPassword("secret1"))
	secs = u.appLockSettings()
	if len(secs) != 3 || !secs[1].rows[0].on || secs[2].rows[0].title != "Lock automatically" {
		t.Fatalf("on page: %+v", secs)
	}
	secs[1].rows[0].run()
	if u.lockDlg.page != lockOff {
		t.Fatalf("disable opens turn-off page: %v", u.lockDlg.page)
	}
}

func TestReplaceEmoticon(t *testing.T) {
	u := New(mock.New())
	ed := &u.conv.composer
	ed.SetText("hi :)")
	ed.SetCaret(5, 5)
	before := ed.Text()
	ed.Insert(" ")
	u.replaceEmoticon(before)
	if got := ed.Text(); got != "hi 🙂 " {
		t.Fatalf("got %q", got)
	}
	u.backend.SetPref(prefEmojiReplace, "off")
	ed.SetText(":D")
	ed.SetCaret(2, 2)
	before = ed.Text()
	ed.Insert(" ")
	u.replaceEmoticon(before)
	if got := ed.Text(); got != ":D " {
		t.Fatalf("off: got %q", got)
	}
}

func TestAutoQualityPage(t *testing.T) {
	u := New(mock.New())
	secs := u.autoQuality()
	if !secs[0].rows[0].on || secs[0].rows[1].on {
		t.Fatal("standard is the default")
	}
	secs[0].rows[1].run()
	if u.backend.Pref(model.PrefAutoHD) != "on" || autoQualityLabel(u.backend) != "HD quality" {
		t.Fatal("HD not kept")
	}
}

func TestResetAutoDownload(t *testing.T) {
	u := New(mock.New())
	secs := u.autoDownloads()
	if r := secs[1].rows[0]; !r.dim {
		t.Fatal("reset should be greyed at the defaults")
	}
	u.backend.SetPref(model.PrefAutoVideos, "on")
	secs = u.autoDownloads()
	r := secs[1].rows[0]
	if r.dim {
		t.Fatal("reset should be live after a change")
	}
	r.run()
	if u.backend.Pref(model.PrefAutoVideos) != "" {
		t.Fatal("not reset")
	}
}

func TestWAShortcuts(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	st.pressMod("I", key.ModAlt)
	st.frame()
	if !u.info.open {
		t.Fatal("Alt+I should open chat info")
	}
	st.pressMod("G", key.ModShortcut|key.ModAlt)
	st.frame()
	if !u.picker.open || u.picker.tab != tabGIF {
		t.Fatal("Ctrl+Alt+G should open the GIF panel")
	}
}

func TestAccountPages(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	u.ShowPage("account")
	st.frame()
	rows := u.accountSettings()[0].rows
	if rows[0].title != "Security notifications" || rows[1].title != "Request account info" || rows[2].title != "How to delete my account" {
		t.Fatalf("account rows: %+v", rows)
	}
	sec := u.securitySettings()
	if r := sec[1].rows[0]; r.key != "security" || !r.on {
		t.Fatalf("security toggle: %+v", r)
	}
	sec[1].rows[0].run()
	if u.backend.Pref(prefSecurityMsg) != "off" {
		t.Fatal("toggle didn't turn it off")
	}
}

func TestFilterEmptyFavourites(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	for _, c := range u.chats {
		c.Favorite = false
	}
	u.sidebar.filter = filterFavorites
	st.frame()
	u.btn("filterempty:action").Click()
	st.frame()
	if !u.dialog.toFav {
		t.Fatal("Add to Favourites should open the chat picker")
	}
	id := u.chats[0].ID
	u.dialog.picked = []string{id}
	u.btn("fwd:send").Click()
	st.frame()
	if !u.chatByID(id).Favorite {
		t.Fatal("picked chat isn't a favourite")
	}
}

func TestCommunityInfoTabs(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	u.ShowOverlay("communityinfo", 0, 0)
	st.frame()
	if u.communityOfAnnouncements(u.info.chatID) == nil {
		t.Fatal("info isn't a community's announcements")
	}
	u.btn("info:commtab:1").Click()
	st.frame()
	st.frame()
	if u.info.commTab != 1 {
		t.Fatal("Announcements tab didn't open")
	}
}

func TestMetaAIBanner(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	u.openMetaAI()
	st.frame()
	if !isBotChat(u.selected) {
		t.Fatal("Meta AI chat isn't a bot chat")
	}
	u.btn("metaai:bannerx").Click()
	st.frame()
	if u.backend.Pref(prefMetaAIBanner) != "off" {
		t.Fatal("banner didn't close")
	}
}

// WhatsApp's message shortcuts act on the newest message when none has
// the focus.
func TestWAMessageShortcuts(t *testing.T) {
	st := newSlashTest(t, "rina")
	u := st.u
	last := u.shortcutMessage()
	if last == nil {
		t.Fatal("no message to act on")
	}
	st.pressMod("R", key.ModAlt)
	st.frame()
	if u.conv.reply != last {
		t.Fatalf("Alt+R replied to %v, want the newest message", u.conv.reply)
	}
	was := last.Starred
	st.pressMod("8", key.ModAlt)
	st.frame()
	if m := u.shortcutMessage(); m.Starred == was {
		t.Fatal("Alt+8 didn't star the message")
	}
	st.pressMod("A", key.ModAlt)
	st.frame()
	if u.ctx.kind != ctxAttach {
		t.Fatal("Alt+A should open the attach menu")
	}
}
