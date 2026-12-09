package wa

import (
	"context"

	"github.com/polymorfa/hypermeow"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/types"
)

// shareModeTag is a group's Send message history setting (Group
// permissions): who may share its recent messages with the people they add
// (grouphistorysend.go). The group's node holds it as
// <member_share_group_history_mode>admin_share</…> or all_member_share, read
// by hypermeow's patch. It's set like member_add_mode, a w:g2 set IQ to the
// group holding the same element.
const shareModeTag = "member_share_group_history_mode"

// setShareHistoryMode lets only admins share the group's history (adminsOnly)
// or every member.
func setShareHistoryMode(ctx context.Context, cli *whatsmeow.Client, jid types.JID, adminsOnly bool) error {
	mode := types.GroupMemberShareHistoryModeAllMember
	if adminsOnly {
		mode = types.GroupMemberShareHistoryModeAdmin
	}
	_, err := cli.DangerousInternals().SendGroupIQ(ctx, "set", jid, waBinary.Node{Tag: shareModeTag, Content: []byte(mode)})
	return err
}

// mayShareHistory reports whether you may share a group's recent messages
// with the people you add, asking the server for the group's mode rather
// than trusting a cached one: everyone may unless it's admin_share, when
// only admins may. A group whose node carries no mode (one from before the
// setting existed) is taken as all_member_share, as the app did before it
// read the mode; the server is the one that enforces it.
func (b *Backend) mayShareHistory(ctx context.Context, cli *whatsmeow.Client, jid types.JID) (bool, error) {
	g, err := cli.GetGroupInfo(ctx, jid)
	if err != nil {
		return false, err
	}
	return sharesHistory(g, b.isMe), nil
}

// sharesHistory is mayShareHistory's rule for a group's info.
func sharesHistory(g *types.GroupInfo, isMe func(types.JID) bool) bool {
	if g.MemberShareHistoryMode != types.GroupMemberShareHistoryModeAdmin {
		return true
	}
	for _, p := range g.Participants {
		if !p.IsAdmin && !p.IsSuperAdmin {
			continue
		}
		for _, j := range []types.JID{p.JID, p.LID, p.PhoneNumber} {
			if !j.IsEmpty() && isMe(j) {
				return true
			}
		}
	}
	return false
}
