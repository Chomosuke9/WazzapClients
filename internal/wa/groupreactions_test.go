package wa

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A group's custom default reactions come in a mex notification from the
// group, as logged from a real one, and a reset brings WhatsApp's back.
func TestGroupReactionsMex(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := "120363408109130578@g.us"
	if _, err := b.db.Exec(`INSERT INTO wz_chats (jid, is_group) VALUES (?, 1)`, group); err != nil {
		t.Fatal(err)
	}
	mex := func(list string) *waBinary.Node {
		return &waBinary.Node{Tag: "notification", Attrs: waBinary.Attrs{"from": group, "type": "mex", "t": "1796473738"},
			Content: []waBinary.Node{{Tag: "update", Attrs: waBinary.Attrs{"op_name": "NotificationGroupCustomReactionsPropertyUpdate"},
				Content: []byte(`{"data":{"xwa2_notify_group_on_prop_change":{"__typename":"XWA2GroupPropertyUpdate","id":"` + group +
					`","lid_migration_state":{"addressing_mode":"LID"},"missing_participant_identification":false,"properties":{"__typename":"XWA2CommunitySubGroupProperties","group_custom_reactions":{"default_reactions":` +
					list + `}},"update_time":"1796473738145","updated_by":{"id":"219713397325904@lid","notify_name":"whoami","pn":"6282132318899@s.whatsapp.net","username_info":null}}}}`)}}}
	}
	b.rawNodes(ctx, mex(`["🇮🇱","😡","🥹","😭","⁉️","🥺"]`))
	c, ok := b.store.chat(ctx, group)
	if want := []string{"🇮🇱", "😡", "🥹", "😭", "⁉️", "🥺"}; !ok || !slices.Equal(c.Reactions, want) {
		t.Fatalf("reactions %q, want %q", c.Reactions, want)
	}
	for _, reset := range []string{`[]`, `null`} {
		b.rawNodes(ctx, mex(`["😡"]`))
		b.rawNodes(ctx, mex(reset))
		if c, _ := b.store.chat(ctx, group); c.Reactions != nil {
			t.Fatalf("reactions %q after a reset to %s", c.Reactions, reset)
		}
	}
}

// The stanza form, which WhatsApp Web reads in a group's node and a w:gp2
// notification, is read back, and a group change carrying one is kept.
func TestGroupReactionSettings(t *testing.T) {
	b := testBackend(t)
	group := types.NewJID("120363408109130578", types.GroupServer)
	if _, err := b.db.Exec(`INSERT INTO wz_chats (jid, is_group) VALUES (?, 1)`, group.String()); err != nil {
		t.Fatal(err)
	}
	want := []string{"🇮🇱", "😡", "🥹", "😭", "⁉️", "🥺"}
	node := groupReactionsNode(want)
	if got := node.String(); !strings.HasPrefix(got, "<group_reaction_settings><default_reaction>🇮🇱</default_reaction>") {
		t.Fatalf("node %s", got)
	}
	if got := reactionSettings(node); !slices.Equal(got, want) {
		t.Fatalf("read back %q", got)
	}
	b.handle(&events.GroupInfo{JID: group, UnknownChanges: []*waBinary.Node{&node}})
	if c, _ := b.store.chat(b.ctx, group.String()); !slices.Equal(c.Reactions, want) {
		t.Fatalf("reactions %q after a w:gp2 change", c.Reactions)
	}
	empty := groupReactionsNode(nil)
	b.handle(&events.GroupInfo{JID: group, UnknownChanges: []*waBinary.Node{&empty}})
	if c, _ := b.store.chat(b.ctx, group.String()); c.Reactions != nil {
		t.Fatalf("reactions %q after a reset", c.Reactions)
	}
}

// groupReactionsNode is the <group_reaction_settings> of a reaction set.
func groupReactionsNode(list []string) waBinary.Node {
	var kids []waBinary.Node
	for _, e := range list {
		kids = append(kids, waBinary.Node{Tag: "default_reaction", Content: []byte(e)})
	}
	return waBinary.Node{Tag: "group_reaction_settings", Content: kids}
}

// A change of a group's reactions is noted in the chat, worded from who
// made it, once however often its notification comes.
func TestGroupReactionsSystem(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := types.NewJID("120363408109130578", types.GroupServer)
	alice := types.NewJID("111", types.HiddenUserServer)
	at := time.Unix(1796473738, 0)
	b.reactionsSystem(ctx, group, at, alice, []string{"😡"})
	b.reactionsSystem(ctx, group, at, alice, []string{"😡"})
	b.reactionsSystem(ctx, group, at.Add(time.Minute), types.EmptyJID, nil)
	ms, _ := b.store.messages(ctx, group.String(), 10)
	var texts []string
	for _, m := range ms {
		if m.Kind == model.KindSystem {
			r := b.resolve(ctx, m, true)
			if r.Notice != model.NoticeReactions {
				t.Errorf("%q has notice %v", r.Text, r.Notice)
			}
			texts = append(texts, r.Text)
		}
	}
	slices.Sort(texts)
	if len(texts) != 2 || !strings.HasSuffix(texts[0], " changed the default group reactions.") ||
		texts[1] != "The default group reactions were reset." {
		t.Fatalf("system messages %q", texts)
	}
}

// A group's Restricted chat comes as a mex notification of its own, as
// logged from a real one, and is kept with the group's info.
func TestGroupLimitSharingMex(t *testing.T) {
	b := testBackend(t)
	ctx := b.ctx
	group := "120363301345388226@g.us"
	mex := func(on bool, ms string) *waBinary.Node {
		v := "false"
		if on {
			v = "true"
		}
		return &waBinary.Node{Tag: "notification", Attrs: waBinary.Attrs{"from": group, "type": "mex", "t": ms[:10]},
			Content: []waBinary.Node{{Tag: "update", Attrs: waBinary.Attrs{"op_name": "NotificationGroupLimitSharingPropertyUpdate"},
				Content: []byte(`{"data":{"xwa2_notify_group_on_prop_change":{"__typename":"XWA2GroupPropertyUpdate","id":"` + group +
					`","lid_migration_state":{"addressing_mode":"LID"},"missing_participant_identification":false,"properties":{"__typename":"XWA2GroupRegularGroupProperties","limit_sharing":{"limit_companion_sharing_enabled":` +
					v + `,"limit_sharing_enabled":` + v + `,"limit_sharing_trigger":"CHAT_SETTING"}},"update_time":"` + ms +
					`","updated_by":{"id":"219713397325904@lid","notify_name":"whoami","username_info":null}}}}`)}}}
	}
	limited := func() bool {
		var info model.ChatInfo
		_ = json.Unmarshal([]byte(b.store.meta(ctx, "info:"+group)), &info)
		return info.LimitSharing
	}
	b.rawNodes(ctx, mex(true, "1796666042153"))
	if !limited() {
		t.Fatal("Restricted chat isn't on after the notification")
	}
	b.rawNodes(ctx, mex(false, "1796666016000")) // older: ignored
	if !limited() {
		t.Fatal("an older notification turned Restricted chat off")
	}
	b.rawNodes(ctx, mex(false, "1796666216128"))
	if limited() {
		t.Fatal("Restricted chat is still on")
	}
}
