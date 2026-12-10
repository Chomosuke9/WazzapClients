package wa

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waHistorySync"
	"github.com/polymorfa/hypermeow/store"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	waLog "github.com/polymorfa/hypermeow/util/log"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestMemberLabels checks that a group member's label comes from their
// messages and label changes, the newest winning, and shows on all their
// messages, older ones too.
func TestMemberLabels(t *testing.T) {
	b := testBackend(t)
	const chat = "123@g.us"
	label := func(l string, ts int64) *waE2E.MemberLabel {
		return &waE2E.MemberLabel{Label: proto.String(l), LabelTimestamp: proto.Int64(ts)}
	}
	text := func(id string, ml *waE2E.MemberLabel) {
		b.onMessage(snippetEvent(id, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(id), ContextInfo: &waE2E.ContextInfo{MemberLabel: ml}}}))
	}
	shown := func(id string) string {
		t.Helper()
		r, ok := b.store.message(b.ctx, chat, id)
		if !ok {
			t.Fatalf("%s isn't stored", id)
		}
		return b.resolve(b.ctx, r, true).SenderLabel
	}
	changed := func() (out []string) {
		for _, e := range b.Poll() {
			if l, ok := e.(model.LabelEvent); ok {
				out = append(out, l.Label)
			}
		}
		return out
	}

	text("first", label("Tyrant", 1_700_000_000))
	if got := shown("first"); got != "Tyrant" {
		t.Errorf("label %q, want Tyrant", got)
	}
	if got := changed(); len(got) != 1 {
		t.Errorf("label events %q, want one", got)
	}
	text("second", label("Tyrant", 1_700_000_000))
	if got := changed(); len(got) != 0 {
		t.Errorf("the same label again changed it: %q", got)
	}

	b.onMessage(snippetEvent("change", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_GROUP_MEMBER_LABEL_CHANGE.Enum(), MemberLabel: label("Boss", 1_700_000_100_000)}})) // ms
	if got := changed(); len(got) != 1 || got[0] != "Boss" {
		t.Errorf("label events %q, want Boss", got)
	}
	if _, ok := b.store.message(b.ctx, chat, "change"); ok {
		t.Error("a label change was stored as a message")
	}
	// A message sent before the change, delivered late, keeps the newer one.
	text("late", label("Tyrant", 1_700_000_000))
	for _, id := range []string{"first", "second", "late"} {
		if got := shown(id); got != "Boss" {
			t.Errorf("%s: label %q, want Boss", id, got)
		}
	}

	b.onMessage(snippetEvent("removed", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_GROUP_MEMBER_LABEL_CHANGE.Enum(), MemberLabel: label("", 1_700_000_200)}}))
	if got := shown("first"); got != "" {
		t.Errorf("removed label still shows as %q", got)
	}

	b.labels = nil // as after a restart
	if got := shown("first"); got != "" {
		t.Errorf("after a reload, label %q, want none", got)
	}
}

// TestMemberLabelInfo checks that the group's member list carries each
// member's latest label, and what a label change sends.
func TestMemberLabelInfo(t *testing.T) {
	b := testBackend(t)
	const chat = "123@g.us"
	info := model.ChatInfo{ID: chat, IsGroup: true, Members: []model.Member{
		{ID: "456@lid", Name: "Andre"}, {ID: "789@lid", Name: "Clara"}}}
	raw, _ := json.Marshal(info)
	if err := b.store.setMetaValue(b.ctx, "info:"+chat, string(raw)); err != nil {
		t.Fatal(err)
	}
	b.infoFetched = map[string]bool{chat: true} // no client to ask
	b.onMessage(snippetEvent("change", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type:        waE2E.ProtocolMessage_GROUP_MEMBER_LABEL_CHANGE.Enum(),
		MemberLabel: &waE2E.MemberLabel{Label: proto.String("Tech lead"), LabelTimestamp: proto.Int64(1_700_000_000)}}}))
	got := b.Info(chat)
	if got.Members[0].Label != "Tech lead" || got.Members[1].Label != "" {
		t.Errorf("labels %q and %q, want Tech lead and none", got.Members[0].Label, got.Members[1].Label)
	}

	long := strings.Repeat("é", 40)
	if c := cutLabel("  " + long); utf8.RuneCountInString(c) != model.MemberLabelMax {
		t.Errorf("cut to %d characters, want %d", utf8.RuneCountInString(c), model.MemberLabelMax)
	}
	if m := memberLabelMeta(); len(m) != 1 || m[0].Tag != "meta" || m[0].Attrs["appdata"] != "member_tag" ||
		m[0].Attrs["tag_reason"] != "user_update" {
		t.Errorf("meta %v", m)
	}
}

// TestShowAdminBadge reads and writes MemberLabel's showAdminBadge (field 3,
// which hypermeow's protobufs lack): the Admin pill is off until a change
// carries true, one without the field leaves it, and false turns it off.
func TestShowAdminBadge(t *testing.T) {
	ml := &waE2E.MemberLabel{Label: proto.String("x"), LabelTimestamp: proto.Int64(1)}
	if _, set := showAdminBadge(ml); set {
		t.Fatal("a label without the field has it")
	}
	setShowAdminBadge(ml, false)
	raw, err := proto.Marshal(ml)
	if err != nil {
		t.Fatal(err)
	}
	// What WhatsApp sends: label, labelTimestamp, showAdminBadge = 3.
	if !strings.HasSuffix(string(raw), "\x18\x00") {
		t.Errorf("encoded as %x, want it to end in field 3 false (1800)", raw)
	}
	back := &waE2E.MemberLabel{}
	if err := proto.Unmarshal(raw, back); err != nil {
		t.Fatal(err)
	}
	if show, set := showAdminBadge(back); !set || show {
		t.Fatalf("read back show %v set %v, want false, true", show, set)
	}

	b := testBackend(t)
	const chat = "123@g.us"
	shown := func() bool {
		t.Helper()
		var show bool
		for _, e := range b.Poll() {
			if l, ok := e.(model.LabelEvent); ok {
				show = l.ShowAdmin
			}
		}
		return show
	}
	change := func(id string, ml *waE2E.MemberLabel) {
		b.onMessage(snippetEvent(id, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_GROUP_MEMBER_LABEL_CHANGE.Enum(), MemberLabel: ml}}))
	}
	change("tag", &waE2E.MemberLabel{Label: proto.String("Lead"), LabelTimestamp: proto.Int64(1_700_000_000)})
	if shown() {
		t.Error("a tag that never said showAdminBadge turned the pill on")
	}
	on := &waE2E.MemberLabel{Label: proto.String("Lead"), LabelTimestamp: proto.Int64(1_700_000_100)}
	setShowAdminBadge(on, true)
	change("on", on)
	if !shown() {
		t.Error("showAdminBadge true didn't turn the pill on")
	}
	change("later", &waE2E.MemberLabel{Label: proto.String("Boss"), LabelTimestamp: proto.Int64(1_700_000_200)})
	if !shown() {
		t.Error("a label without the field turned the pill back off")
	}
	off := &waE2E.MemberLabel{Label: proto.String("Boss"), LabelTimestamp: proto.Int64(1_700_000_300)}
	setShowAdminBadge(off, false)
	change("off", off)
	if shown() {
		t.Error("showAdminBadge false left the pill on")
	}
}

// TestHistoryLabelsRefreshInfo: a tag that comes in history sync's
// participants goes to the UI as a LabelEvent, which refreshes the member
// list and the loaded messages.
func TestHistoryLabelsRefreshInfo(t *testing.T) {
	b := testBackend(t)
	const chat = "123@g.us"
	sync := func() bool {
		b.onHistory(&events.HistorySync{Data: &waHistorySync.HistorySync{
			SyncType: waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum(),
			Conversations: []*waHistorySync.Conversation{{
				ID: proto.String(chat), Name: proto.String("Team"),
				Participant: []*waHistorySync.GroupParticipant{{
					UserJID:     proto.String("456@lid"),
					MemberLabel: &waE2E.MemberLabel{Label: proto.String("Tech lead"), LabelTimestamp: proto.Int64(1_700_000_000)},
				}},
			}},
		}})
		for _, e := range b.Poll() {
			if ev, ok := e.(model.LabelEvent); ok && ev.ChatID == chat && ev.Label == "Tech lead" &&
				slices.Contains(ev.Members, "456@lid") {
				return true
			}
		}
		return false
	}
	if !sync() {
		t.Error("a new tag from history sync didn't reach the UI")
	}
	if sync() {
		t.Error("the same tag again was sent again")
	}
}

// TestStoreMemberLabelError: a write that fails is reported, even for a
// removal that matches what's known (nothing).
func TestStoreMemberLabelError(t *testing.T) {
	b := testBackend(t)
	me, _ := types.ParseJID("456@lid")
	b.store.db.Close()
	ml := &waE2E.MemberLabel{Label: proto.String(""), LabelTimestamp: proto.Int64(1_700_000_000)}
	if changed, err := b.storeMemberLabel(b.ctx, "123@g.us", me, ml); err == nil || changed {
		t.Errorf("changed %v, err %v; want the write's error", changed, err)
	}
}

// TestWipeMemberLabels: unlinking forgets the member tags, kept and cached.
func TestWipeMemberLabels(t *testing.T) {
	b := testBackend(t)
	who, _ := types.ParseJID("456@lid")
	ml := &waE2E.MemberLabel{Label: proto.String("Tech lead"), LabelTimestamp: proto.Int64(1_700_000_000)}
	if !b.setMemberLabel(b.ctx, "123@g.us", who, ml) {
		t.Fatal("the tag wasn't kept")
	}
	b.wipeData()
	if l, ok := b.memberLabelOf(b.ctx, "123@g.us", "456@lid"); ok {
		t.Errorf("tag %q survived the wipe", l)
	}
}

// TestFillLabelsByAltID: a member listed by phone JID gets the tag kept
// under their LID.
func TestFillLabelsByAltID(t *testing.T) {
	b := testBackend(t)
	lid, _ := types.ParseJID("456@lid")
	ml := &waE2E.MemberLabel{Label: proto.String("Tech lead"), LabelTimestamp: proto.Int64(1_700_000_000)}
	setShowAdminBadge(ml, true)
	b.setMemberLabel(b.ctx, "123@g.us", lid, ml)
	info := &model.ChatInfo{ID: "123@g.us", IsGroup: true, Members: []model.Member{
		{ID: "62812@s.whatsapp.net", AltID: "456@lid", Admin: true}}}
	b.fillLabels(b.ctx, info)
	if m := info.Members[0]; m.Label != "Tech lead" || !m.ShowAdmin {
		t.Errorf("tag %q, show %v; want Tech lead, true", m.Label, m.ShowAdmin)
	}
}

// TestFillLabelsNewest: with rows under both of a member's IDs, the newer
// one shows.
func TestFillLabelsNewest(t *testing.T) {
	b := testBackend(t)
	for _, r := range []struct {
		id, label string
		ts        int64
	}{{"62812@s.whatsapp.net", "Lead", 1_700_000_200}, {"456@lid", "Intern", 1_700_000_100}} {
		if _, err := b.store.db.ExecContext(b.ctx, `INSERT INTO wz_member_labels (chat, member, label, ts) VALUES (?, ?, ?, ?)`,
			"123@g.us", r.id, r.label, r.ts); err != nil {
			t.Fatal(err)
		}
	}
	info := &model.ChatInfo{ID: "123@g.us", IsGroup: true, Members: []model.Member{
		{ID: "456@lid", AltID: "62812@s.whatsapp.net"}}}
	b.fillLabels(b.ctx, info)
	if got := info.Members[0].Label; got != "Lead" {
		t.Errorf("tag %q, want the newer Lead", got)
	}
}

// oneLID maps one LID to one phone JID.
type oneLID struct {
	store.NoopStore
	lid, pn types.JID
}

func (o *oneLID) GetPNForLID(_ context.Context, lid types.JID) (types.JID, error) {
	if lid == o.lid {
		return o.pn, nil
	}
	return types.JID{}, nil
}

func (o *oneLID) GetLIDForPN(_ context.Context, pn types.JID) (types.JID, error) {
	if pn == o.pn {
		return o.lid, nil
	}
	return types.JID{}, nil
}

// TestLabelsAcrossIDs: a tag kept under a member's phone JID, before
// their LID was known, still shows on their messages, and a change under
// the LID reaches messages that carry the phone JID.
func TestLabelsAcrossIDs(t *testing.T) {
	b := testBackend(t)
	lid, _ := types.ParseJID("456@lid")
	pn, _ := types.ParseJID("62812@s.whatsapp.net")
	if _, err := b.store.db.ExecContext(b.ctx, `INSERT INTO wz_member_labels (chat, member, label, ts) VALUES (?, ?, ?, ?)`,
		"123@g.us", pn.String(), "Lead", 1_700_000_000); err != nil {
		t.Fatal(err)
	}
	none := &store.NoopStore{}
	me := types.NewJID("999", types.DefaultUserServer)
	b.cli = whatsmeow.NewClient(&store.Device{ID: &me, Contacts: none, LIDs: &oneLID{lid: lid, pn: pn}}, waLog.Noop)
	if l, ok := b.memberLabelOf(b.ctx, "123@g.us", pn.String()); !ok || l != "Lead" {
		t.Errorf("tag %q (%v) by phone JID, want Lead", l, ok)
	}
	if l, ok := b.memberLabelOf(b.ctx, "123@g.us", lid.String()); !ok || l != "Lead" {
		t.Errorf("tag %q (%v) by LID, want Lead", l, ok)
	}

	ml := &waE2E.MemberLabel{Label: proto.String("Boss"), LabelTimestamp: proto.Int64(1_700_000_100)}
	if !b.setMemberLabel(b.ctx, "123@g.us", lid, ml) {
		t.Fatal("the newer tag wasn't kept")
	}
	b.emitLabel("123@g.us", lid, ml)
	var ev model.LabelEvent
	for _, e := range b.Poll() {
		if l, ok := e.(model.LabelEvent); ok {
			ev = l
		}
	}
	if ev.Label != "Boss" || !slices.Contains(ev.Members, pn.String()) || !slices.Contains(ev.Members, lid.String()) {
		t.Errorf("event %+v, want Boss for both IDs", ev)
	}
}

// TestLabelUpdateKeepsAliasHide: an update under the LID without
// showAdminBadge keeps the choice a phone JID's row holds, and your own
// tag kept under your phone JID still shows in the member list.
func TestLabelUpdateKeepsAliasHide(t *testing.T) {
	b := testBackend(t)
	lid, _ := types.ParseJID("456@lid")
	pn, _ := types.ParseJID("62812@s.whatsapp.net")
	if _, err := b.store.db.ExecContext(b.ctx, `INSERT INTO wz_member_labels (chat, member, label, ts, hide_admin, hide_ts) VALUES (?, ?, ?, ?, 0, 1700000000)`,
		"123@g.us", pn.String(), "Lead", 1_700_000_000); err != nil {
		t.Fatal(err)
	}
	none := &store.NoopStore{}
	b.cli = whatsmeow.NewClient(&store.Device{ID: &pn, LID: lid, Contacts: none, LIDs: &oneLID{lid: lid, pn: pn}}, waLog.Noop)

	info := &model.ChatInfo{ID: "123@g.us", IsGroup: true, Members: []model.Member{{ID: lid.String(), Me: true, Admin: true}}}
	b.fillLabels(b.ctx, info)
	if m := info.Members[0]; m.Label != "Lead" || !m.ShowAdmin {
		t.Errorf("your tag %q, show %v; want Lead, true", m.Label, m.ShowAdmin)
	}

	ml := &waE2E.MemberLabel{Label: proto.String("Boss"), LabelTimestamp: proto.Int64(1_700_000_100)}
	if !b.setMemberLabel(b.ctx, "123@g.us", lid, ml) {
		t.Fatal("the newer tag wasn't kept")
	}
	b.fillLabels(b.ctx, info)
	if m := info.Members[0]; m.Label != "Boss" || !m.ShowAdmin {
		t.Errorf("tag %q, show %v; want Boss with the pill still on", m.Label, m.ShowAdmin)
	}
}

// TestAdminBadgeOrder: a newer tag that doesn't say whether the pill shows
// doesn't shut out an older change that does, whichever comes first.
func TestAdminBadgeOrder(t *testing.T) {
	who, _ := types.ParseJID("456@lid")
	tag := &waE2E.MemberLabel{Label: proto.String("Lead"), LabelTimestamp: proto.Int64(1_700_000_200)}
	on := &waE2E.MemberLabel{Label: proto.String(""), LabelTimestamp: proto.Int64(1_700_000_100)}
	setShowAdminBadge(on, true)
	for _, order := range [][]*waE2E.MemberLabel{{tag, on}, {on, tag}} {
		b := testBackend(t)
		for _, ml := range order {
			b.setMemberLabel(b.ctx, "123@g.us", who, ml)
		}
		info := &model.ChatInfo{ID: "123@g.us", IsGroup: true, Members: []model.Member{{ID: who.String(), Admin: true}}}
		b.fillLabels(b.ctx, info)
		if m := info.Members[0]; m.Label != "Lead" || !m.ShowAdmin {
			t.Errorf("tag %q, show %v; want Lead with the pill on", m.Label, m.ShowAdmin)
		}
	}
}

// TestAliasBadgeMerge: a phone JID's row that turned the pill on still
// counts beside a newer LID row that never said, and a later tag carries
// it into the LID's row.
func TestAliasBadgeMerge(t *testing.T) {
	b := testBackend(t)
	lid, _ := types.ParseJID("456@lid")
	pn, _ := types.ParseJID("62812@s.whatsapp.net")
	if _, err := b.store.db.ExecContext(b.ctx, `INSERT INTO wz_member_labels (chat, member, label, ts, hide_admin, hide_ts) VALUES
		(?1, ?2, 'Old', 1700000100, 0, 1700000100), (?1, ?3, 'New', 1700000200, 0, 0)`,
		"123@g.us", pn.String(), lid.String()); err != nil {
		t.Fatal(err)
	}
	none := &store.NoopStore{}
	me := types.NewJID("999", types.DefaultUserServer)
	b.cli = whatsmeow.NewClient(&store.Device{ID: &me, Contacts: none, LIDs: &oneLID{lid: lid, pn: pn}}, waLog.Noop)
	info := &model.ChatInfo{ID: "123@g.us", IsGroup: true, Members: []model.Member{{ID: lid.String(), Admin: true}}}
	b.fillLabels(b.ctx, info)
	if m := info.Members[0]; m.Label != "New" || !m.ShowAdmin {
		t.Errorf("tag %q, show %v; want New with the pill on", m.Label, m.ShowAdmin)
	}
	b.setMemberLabel(b.ctx, "123@g.us", lid, &waE2E.MemberLabel{Label: proto.String("Newer"), LabelTimestamp: proto.Int64(1_700_000_300)})
	b.labels = nil // read the rows again
	b.fillLabels(b.ctx, info)
	if m := info.Members[0]; m.Label != "Newer" || !m.ShowAdmin {
		t.Errorf("after a tag: %q, show %v; want Newer with the pill on", m.Label, m.ShowAdmin)
	}
}

// TestLabelAfterWipe: a tag sent before a wipe isn't kept after it.
func TestLabelAfterWipe(t *testing.T) {
	b := testBackend(t)
	who, _ := types.ParseJID("456@lid")
	gen := b.labelGen
	b.wipeData()
	ml := &waE2E.MemberLabel{Label: proto.String("Lead"), LabelTimestamp: proto.Int64(1_700_000_000)}
	if _, err := b.storeMemberLabelIn(b.ctx, "123@g.us", who, ml, &gen); !errors.Is(err, errLabelWiped) {
		t.Fatalf("err %v, want errLabelWiped", err)
	}
	if l, ok := b.memberLabelOf(b.ctx, "123@g.us", who.String()); ok {
		t.Errorf("tag %q kept after the wipe", l)
	}
}

// TestParticipantLID: a participant the group lists by phone number with a
// LID beside it, unmapped here, is keyed by that LID, so the tag kept under
// it shows.
func TestParticipantLID(t *testing.T) {
	b := testBackend(t)
	pn, _ := types.ParseJID("62812@s.whatsapp.net")
	lid, _ := types.ParseJID("456@lid")
	b.setMemberLabel(b.ctx, "123@g.us", lid, &waE2E.MemberLabel{Label: proto.String("Tech lead"), LabelTimestamp: proto.Int64(1_700_000_000)})
	g := &types.GroupInfo{Participants: []types.GroupParticipant{{JID: pn, PhoneNumber: pn, LID: lid, IsAdmin: true}}}
	info := &model.ChatInfo{ID: "123@g.us"}
	b.fillGroupInfo(b.ctx, info, g)
	b.fillLabels(b.ctx, info)
	m := info.Members[0]
	if m.ID != "456@lid" || m.AltID != "62812@s.whatsapp.net" || m.Label != "Tech lead" {
		t.Errorf("member %q / %q with tag %q; want 456@lid / 62812@s.whatsapp.net, Tech lead", m.ID, m.AltID, m.Label)
	}
}

// TestFillLabelsAddsLID: a member cached by phone JID alone gets their LID
// as an alias once the mapping is known.
func TestFillLabelsAddsLID(t *testing.T) {
	b := testBackend(t)
	pn, _ := types.ParseJID("62812@s.whatsapp.net")
	lid, _ := types.ParseJID("456@lid")
	me := types.NewJID("999", types.DefaultUserServer)
	b.cli = whatsmeow.NewClient(&store.Device{ID: &me, Contacts: &store.NoopStore{}, LIDs: &oneLID{lid: lid, pn: pn}}, waLog.Noop)
	info := &model.ChatInfo{ID: "123@g.us", IsGroup: true, Members: []model.Member{{ID: pn.String(), Admin: true}}}
	b.fillLabels(b.ctx, info)
	if got := info.Members[0].AltID; got != lid.String() {
		t.Errorf("AltID %q, want %s", got, lid)
	}
}

// TestAdminPillOffByDefault: an admin's pill is off until they turn it on,
// rows kept before the choice was said included (hide_admin 0, hide_ts 0).
func TestAdminPillOffByDefault(t *testing.T) {
	b := testBackend(t)
	if _, err := b.store.db.ExecContext(b.ctx, `INSERT INTO wz_member_labels (chat, member, label, ts) VALUES ('123@g.us', '456@lid', 'Lead', 1700000000)`); err != nil {
		t.Fatal(err)
	}
	info := &model.ChatInfo{ID: "123@g.us", IsGroup: true, Members: []model.Member{
		{ID: "456@lid", Admin: true}, {ID: "789@lid", Admin: true}}}
	b.fillLabels(b.ctx, info)
	for _, m := range info.Members {
		if m.ShowAdmin {
			t.Errorf("%s's pill shows without being turned on", m.ID)
		}
	}
}
