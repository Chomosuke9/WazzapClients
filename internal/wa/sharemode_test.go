package wa

import (
	"testing"

	"github.com/polymorfa/hypermeow/types"
)

// TestSharesHistory: under admin_share only admins share a group's
// history; under all_member_share, or with no mode, anyone does.
func TestSharesHistory(t *testing.T) {
	me, _ := types.ParseJID("456@lid")
	isMe := func(j types.JID) bool { return j == me }
	group := func(mode types.GroupMemberShareHistoryMode, admin bool) *types.GroupInfo {
		g := &types.GroupInfo{MemberShareHistoryMode: mode}
		g.Participants = []types.GroupParticipant{{JID: me, IsAdmin: admin}}
		return g
	}
	for _, c := range []struct {
		mode  types.GroupMemberShareHistoryMode
		admin bool
		want  bool
	}{
		{types.GroupMemberShareHistoryModeAdmin, false, false},
		{types.GroupMemberShareHistoryModeAdmin, true, true},
		{types.GroupMemberShareHistoryModeAllMember, false, true},
		{"", false, true},
	} {
		if got := sharesHistory(group(c.mode, c.admin), isMe); got != c.want {
			t.Errorf("mode %q, admin %v: %v, want %v", c.mode, c.admin, got, c.want)
		}
	}
	// An admin known to the group by phone number alone.
	other, _ := types.ParseJID("789@lid")
	pn, _ := types.ParseJID("62812@s.whatsapp.net")
	g := &types.GroupInfo{MemberShareHistoryMode: types.GroupMemberShareHistoryModeAdmin,
		Participants: []types.GroupParticipant{{JID: other, PhoneNumber: pn, IsAdmin: true}}}
	if !sharesHistory(g, func(j types.JID) bool { return j == pn }) {
		t.Error("an admin matched by phone number may not share")
	}
}
