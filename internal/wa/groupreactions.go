package wa

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/types"
)

// A group's custom default reactions (December 2026) are the reaction bar's
// six emoji, set by a member with WhatsApp Plus and reset by its admins.
// They're kept in wz_chats.reactions, one per line. WhatsApp Web reads them
// in two forms (WASmaxInGroupsGroupInfoMixin, WAWebHandleGroupNotification,
// WAWebMexGroupPropertyUpdateNotificationHandler): a <group_reaction_settings>
// of up to six <default_reaction>s in a group's node and in a w:gp2
// notification, and a mex notification from the group, the one phones send:
//
//	<notification type="mex" from="<group>@g.us"><update
//	  op_name="NotificationGroupCustomReactionsPropertyUpdate">{"data":
//	  {"xwa2_notify_group_on_prop_change":{"id":"<group>@g.us","properties":
//	  {"group_custom_reactions":{"default_reactions":["🇮🇱","😡",...]}},
//	  "update_time":"<ms>","updated_by":{"id":"<lid>",...}}}}</update>

// groupPropMex is the JSON of a group property's mex notification.
type groupPropMex struct {
	Data struct {
		Change *struct {
			ID         string                     `json:"id"`
			Properties map[string]json.RawMessage `json:"properties"`
			UpdateTime string                     `json:"update_time"` // unix ms
			UpdatedBy  struct {
				ID string `json:"id"`
			} `json:"updated_by"`
		} `json:"xwa2_notify_group_on_prop_change"`
	} `json:"data"`
}

// noteGroupReactions keeps a group's custom default reactions from a mex
// notification. Any other group property it doesn't read is logged whole.
func (b *Backend) noteGroupReactions(ctx context.Context, node *waBinary.Node) {
	for _, u := range node.GetChildrenByTag("update") {
		op, _ := u.Attrs["op_name"].(string)
		data, ok := u.Content.([]byte)
		if !ok || !strings.HasPrefix(op, "NotificationGroup") || !strings.HasSuffix(op, "PropertyUpdate") {
			continue
		}
		var m groupPropMex
		if err := json.Unmarshal(data, &m); err != nil {
			b.log.Warnf("%s: %v", op, err)
			continue
		}
		c := m.Data.Change
		if c != nil && b.noteGroupLimitSharing(ctx, op, c.ID, c.UpdateTime, c.UpdatedBy.ID, c.Properties["limit_sharing"]) {
			continue
		}
		var raw json.RawMessage
		if c != nil {
			raw, ok = c.Properties["group_custom_reactions"]
		}
		if !ok {
			b.log.Infof("group property mex %s: %s", op, data)
			continue
		}
		// A reset may come as null or an empty list: both are WhatsApp's own.
		var r struct {
			Default []string `json:"default_reactions"`
		}
		_ = json.Unmarshal(raw, &r)
		j, err := types.ParseJID(c.ID)
		if err != nil || j.Server != types.GroupServer {
			b.log.Warnf("%s: bad group %q", op, c.ID)
			continue
		}
		list := r.Default
		b.log.Infof("%s: %s reacts with %v", op, j, list)
		b.updateChat(j, "reactions", joinReactions(list), false)
		var at time.Time
		if ms, err := strconv.ParseInt(c.UpdateTime, 10, 64); err == nil && ms > 0 {
			at = time.UnixMilli(ms)
		}
		actor, _ := types.ParseJID(c.UpdatedBy.ID)
		b.reactionsSystem(ctx, j, at, actor, list)
	}
}

// noteGroupLimitSharing keeps a group's Restricted chat (Advanced chat
// privacy) from a mex notification, which is how it comes for a group:
//
//	"properties":{"limit_sharing":{"limit_sharing_enabled":true,
//	  "limit_companion_sharing_enabled":true,"limit_sharing_trigger":"CHAT_SETTING"}}
//
// It reports whether the properties held it.
func (b *Backend) noteGroupLimitSharing(ctx context.Context, op, id, updateTime, by string, raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var ls struct {
		On        bool `json:"limit_sharing_enabled"`
		Companion bool `json:"limit_companion_sharing_enabled"`
	}
	if err := json.Unmarshal(raw, &ls); err != nil {
		b.log.Warnf("%s: %v", op, err)
		return true
	}
	j, err := types.ParseJID(id)
	if err != nil || j.Server != types.GroupServer {
		b.log.Warnf("%s: bad group %q", op, id)
		return true
	}
	ms, _ := strconv.ParseInt(updateTime, 10, 64)
	on := ls.On || ls.Companion
	b.log.Infof("%s: Restricted chat in %s is %s", op, j, onOffWord(on))
	if changed, at := b.setLimitSharing(ctx, j.String(), on, ms, true); changed {
		actor, _ := types.ParseJID(by)
		b.limitSharingSystem(ctx, j.String(), on, at, actor)
	}
	return true
}

func onOffWord(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// reactionsSystem notes a group's default reactions changing in the chat,
// as phones do ("You changed the default group reactions. View reactions").
func (b *Backend) reactionsSystem(ctx context.Context, group types.JID, at time.Time, actor types.JID, list []string) {
	what := "changed"
	if len(list) == 0 {
		what = "reset"
	}
	b.liveSystem(ctx, group.String(), at, actor, stubGroupReactions, what)
}

// joinReactions stores a reaction set: its emoji, one per line. An empty
// one (reset) is WhatsApp's own.
func joinReactions(list []string) string {
	var out []string
	for _, e := range list {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return strings.Join(out, "\n")
}

// splitReactions reads what joinReactions stored.
func splitReactions(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// reactionSettings reads a <group_reaction_settings>: its <default_reaction>s.
func reactionSettings(n waBinary.Node) []string {
	var out []string
	for _, c := range n.GetChildrenByTag("default_reaction") {
		if e, ok := c.Content.([]byte); ok {
			out = append(out, string(e))
		}
	}
	return out
}

// maxGroupReactions is how many default reactions a group takes.
const maxGroupReactions = 6

// mutationUpdateGroupProperty is WhatsApp Web's WAWebMexUpdateGroupPropertyJob:
// xwa2_group_update_property(group_id, update), where update holds one group
// property in the shape its notification brings (membership_form,
// encryption_keys, group_custom_reactions...).
const mutationUpdateGroupProperty = "9418211574894172"

// setGroupReactions sets a group's default reactions (none resets them)
// through the group property mutation, as phones do. A w:g2 set of the
// <group_reaction_settings> WhatsApp Web reads went unanswered.
func (b *Backend) setGroupReactions(ctx context.Context, cli *whatsmeow.Client, jid types.JID, list []string) error {
	list = splitReactions(joinReactions(list))
	if len(list) > maxGroupReactions {
		list = list[:maxGroupReactions]
	}
	if list == nil {
		list = []string{} // a reset is an empty list, not null
	}
	data, err := cli.DangerousInternals().SendMexIQ(ctx, mutationUpdateGroupProperty, map[string]any{
		"group_id": jid.String(),
		"update":   map[string]any{"group_custom_reactions": map[string]any{"default_reactions": list}},
	})
	if err != nil {
		b.log.Warnf("set reactions of %s to %v: %v (%s)", jid, list, err, data)
		return err
	}
	var resp struct {
		Update struct {
			State string `json:"state"`
		} `json:"xwa2_group_update_property"`
	}
	_ = json.Unmarshal(data, &resp)
	b.log.Infof("set reactions of %s to %v: %s", jid, list, data)
	if st := resp.Update.State; st != "" && st != "ACTIVE" {
		return fmt.Errorf("the group is %s", strings.ToLower(st))
	}
	b.updateChat(jid, "reactions", joinReactions(list), false)
	return nil
}
