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
