package wa

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/polymorfa/hypermeow"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Member labels are the tags group members give themselves ("Tyrant"),
// shown beside their name on their messages. Setting one sends the group a
// GROUP_MEMBER_LABEL_CHANGE protocol message (an empty label removes it),
// and history sync lists each participant's when a device links. There is
// no query for them: a label set before this app saw either never shows
// until it changes again. ContextInfo has a memberLabel too, though
// WhatsApp doesn't fill it on ordinary messages. The latest of them, by the
// time it was set, is kept per member in wz_member_labels.
//
// Yours is set the same way (sendMemberLabel): the protocol message, its
// labelTimestamp in seconds (WhatsApp Web's WAWebHandleMemberLabelChange
// reads it as a unix time) and at most 30 characters, in a stanza carrying
// <meta tag_reason="user_update" appdata="member_tag"/>, as Baileys'
// updateMemberLabel sends it.
//
// An admin's message shows an Admin pill beside their name only once they
// turned on "Show admin tag in chat" (it's off by default, as on phones):
// MemberLabel's showAdminBadge (field 3, missing from hypermeow's protobufs,
// so read from and written to the unknown fields), sent with the label. One
// without it leaves the last known choice. Kept in wz_member_labels: the
// pill shows when hide_ts is set and hide_admin isn't, so rows from before
// the choice was ever said read as off.

type memberLabel struct {
	label  string
	ts     int64 // when the label was set
	show   bool  // they turned on Show admin tag in chat
	showTS int64 // the time of the change that last said whether
}

// showAdminBadgeField is MemberLabel's showAdminBadge.
const showAdminBadgeField protowire.Number = 3

// showAdminBadge reads ml's showAdminBadge; set is false without one.
func showAdminBadge(ml *waE2E.MemberLabel) (show, set bool) {
	b := ml.ProtoReflect().GetUnknown()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == showAdminBadgeField && typ == protowire.VarintType {
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				break
			}
			show, set = v != 0, true // the last one wins, as in protobuf
			b = b[n:]
			continue
		}
		if n = protowire.ConsumeFieldValue(num, typ, b); n < 0 {
			break
		}
		b = b[n:]
	}
	return show, set
}

// setShowAdminBadge sets ml's showAdminBadge.
func setShowAdminBadge(ml *waE2E.MemberLabel, show bool) {
	b := slices.Clone(ml.ProtoReflect().GetUnknown())
	b = protowire.AppendTag(b, showAdminBadgeField, protowire.VarintType)
	b = protowire.AppendVarint(b, protowire.EncodeBool(show))
	ml.ProtoReflect().SetUnknown(b)
}

// labelsOf returns a group's labels by member, loading them once.
// b.labelMu must be held.
func (b *Backend) labelsOf(ctx context.Context, chat string) map[string]memberLabel {
	if m, ok := b.labels[chat]; ok {
		return m
	}
	m := map[string]memberLabel{}
	rows, err := b.store.db.QueryContext(ctx, `SELECT member, label, ts, hide_ts > 0 AND hide_admin = 0, hide_ts FROM wz_member_labels WHERE chat = ?`, chat)
	if err != nil {
		return m // not cached: tried again next time
	}
	defer rows.Close()
	for rows.Next() {
		var who string
		var l memberLabel
		if rows.Scan(&who, &l.label, &l.ts, &l.show, &l.showTS) == nil {
			m[who] = l
		}
	}
	if b.labels == nil {
		b.labels = map[string]map[string]memberLabel{}
	}
	b.labels[chat] = m
	return m
}

// setMemberLabel records member's label (and whether their Admin pill
// shows) in a group, unless a newer one is known. It reports whether
// either changed.
func (b *Backend) setMemberLabel(ctx context.Context, chat string, member types.JID, ml *waE2E.MemberLabel) bool {
	changed, _ := b.storeMemberLabel(ctx, chat, member, ml)
	return changed
}

// errLabelWiped: the account was wiped while the label was being sent.
var errLabelWiped = errors.New("the account was logged out")

// storeMemberLabel is setMemberLabel, with the error of a write that failed.
func (b *Backend) storeMemberLabel(ctx context.Context, chat string, member types.JID, ml *waE2E.MemberLabel) (bool, error) {
	return b.storeMemberLabelIn(ctx, chat, member, ml, nil)
}

// storeMemberLabelIn stores it only if no wipe came since gen was read
// (nil: any time).
func (b *Backend) storeMemberLabelIn(ctx context.Context, chat string, member types.JID, ml *waE2E.MemberLabel, gen *uint64) (bool, error) {
	if ml == nil || member.IsEmpty() {
		return false, nil
	}
	ts := ml.GetLabelTimestamp()
	if ts > 1e11 {
		ts /= 1000 // milliseconds
	}
	ids := b.labelIDs(ctx, member)
	who := ids[0] // the canonical ID, which it's kept under
	b.labelMu.Lock()
	defer b.labelMu.Unlock()
	if gen != nil && *gen != b.labelGen {
		return false, errLabelWiped
	}
	labels := b.labelsOf(ctx, chat)
	// What showed before is the newest of the member's IDs' rows (one may
	// be under a phone JID from before their LID was known).
	old, ok := newestLabel(labels, ids)
	// The label and the Admin pill's choice each go by their own time: a
	// change that doesn't say whether the pill shows (no showAdminBadge)
	// leaves the choice, so an older change that does say still counts.
	l := old
	if !ok || ts > old.ts || ts == old.ts && ml.GetLabel() != old.label {
		l.label, l.ts = ml.GetLabel(), ts
	}
	if show, set := showAdminBadge(ml); set && (!ok || ts >= old.showTS) {
		l.show, l.showTS = show, max(ts, 1) // a time of 0 would read as never said
	}
	if ok && l == old {
		return false, nil
	}
	_, err := b.store.db.ExecContext(ctx, `INSERT INTO wz_member_labels (chat, member, label, ts, hide_admin, hide_ts) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (chat, member) DO UPDATE SET label = excluded.label, ts = excluded.ts,
			hide_admin = excluded.hide_admin, hide_ts = excluded.hide_ts`,
		chat, who, l.label, l.ts, !l.show, l.showTS)
	if err != nil {
		return false, err
	}
	labels[who] = l
	return old.label != l.label || old.show != l.show, nil
}

// labelIDs are the IDs a member's labels may be kept under: their
// canonical ID (usually the LID), the ID as given and the phone JID of a
// LID. A label kept before the LID was known stays under the phone JID.
func (b *Backend) labelIDs(ctx context.Context, j types.JID) []string {
	j = j.ToNonAD()
	ids := []string{b.canonical(ctx, j).String()}
	add := func(id string) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	add(j.String())
	if cli := b.client(); cli != nil && j.Server == types.HiddenUserServer {
		if pn, err := cli.Store.LIDs.GetPNForLID(ctx, j); err == nil && !pn.IsEmpty() {
			add(pn.ToNonAD().String())
		}
	}
	return ids
}

// newestLabel merges the labels kept under any of ids: the newest label,
// and the Admin pill's choice of the change that last said it (each has its
// own time, and either may be under another of the member's IDs).
func newestLabel(labels map[string]memberLabel, ids []string) (memberLabel, bool) {
	var out memberLabel
	found := false
	for _, k := range ids {
		l, ok := labels[k]
		if !ok || k == "" {
			continue
		}
		if !found || l.ts > out.ts {
			out.label, out.ts = l.label, l.ts
		}
		if !found || l.showTS > out.showTS {
			out.show, out.showTS = l.show, l.showTS
		}
		found = true
	}
	return out, found
}

// memberLabelOf returns a group member's latest label ("" once removed).
// ok is false when none is known, and the message's own label stands.
func (b *Backend) memberLabelOf(ctx context.Context, chat, member string) (label string, ok bool) {
	j, err := types.ParseJID(member)
	if err != nil || j.IsEmpty() {
		return "", false
	}
	ids := b.labelIDs(ctx, j)
	b.labelMu.Lock()
	defer b.labelMu.Unlock()
	l, ok := newestLabel(b.labelsOf(ctx, chat), ids)
	return l.label, ok
}

// emitLabel tells the UI that member's label changed, under each of their
// IDs, since the messages it shows may carry any.
func (b *Backend) emitLabel(chat string, member types.JID, ml *waE2E.MemberLabel) {
	ids := b.labelIDs(b.ctx, member)
	ev := model.LabelEvent{ChatID: chat, Members: ids, Label: ml.GetLabel()}
	b.labelMu.Lock()
	if l, ok := newestLabel(b.labelsOf(b.ctx, chat), ids); ok {
		ev.Label, ev.ShowAdmin = l.label, l.show
	}
	b.labelMu.Unlock()
	b.emit(ev)
}

// cutLabel trims a member label to what WhatsApp takes.
func cutLabel(label string) string {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > model.MemberLabelMax {
		label = string([]rune(label)[:model.MemberLabelMax])
	}
	return strings.TrimSpace(label)
}

// memberLabelMeta is the stanza's meta that marks a member label change.
func memberLabelMeta() []waBinary.Node {
	return []waBinary.Node{{Tag: "meta", Attrs: waBinary.Attrs{"tag_reason": "user_update", "appdata": "member_tag"}}}
}

// sendMemberLabel sets your own member label in a group ("" removes it)
// and whether your Admin pill shows, and keeps them once the group took them.
func (b *Backend) sendMemberLabel(ctx context.Context, cli *whatsmeow.Client, jid types.JID, label string, showAdmin bool) error {
	ml := &waE2E.MemberLabel{Label: proto.String(cutLabel(label)), LabelTimestamp: proto.Int64(b.sendTime().Unix())}
	setShowAdminBadge(ml, showAdmin)
	msg := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type:        waE2E.ProtocolMessage_GROUP_MEMBER_LABEL_CHANGE.Enum(),
		MemberLabel: ml,
	}}
	me := b.ownJID(jid.String()) // before the send: the account that sends it
	b.labelMu.Lock()
	gen := b.labelGen
	b.labelMu.Unlock()
	meta := memberLabelMeta()
	if _, err := b.sendMessage(ctx, cli, jid, msg, whatsmeow.SendRequestExtra{AdditionalNodes: &meta}); err != nil {
		return err
	}
	changed, err := b.storeMemberLabelIn(ctx, jid.String(), me, ml, &gen)
	if errors.Is(err, errLabelWiped) {
		return nil // sent; the account it was for is gone
	}
	if err != nil {
		return errors.New("Member tag sent, but it couldn't be saved here.")
	}
	if changed {
		b.emitLabel(jid.String(), me, ml)
	}
	return nil
}

// fillLabels gives a group's members the labels known for them.
func (b *Backend) fillLabels(ctx context.Context, info *model.ChatInfo) {
	if !info.IsGroup || len(info.Members) == 0 {
		return
	}
	var mine []string // your own are kept under your canonical ID
	if me := b.ownJID(info.ID); !me.IsEmpty() {
		mine = b.labelIDs(ctx, me)
	}
	// Labels are kept under the canonical ID, which a member's (a phone
	// JID cached before its LID was known) may not be yet: try it, and the
	// ID and AltID as they are.
	keys := make([][]string, len(info.Members))
	for i, m := range info.Members {
		if m.Me {
			keys[i] = append(keys[i], mine...)
		}
		for _, id := range []string{m.ID, m.AltID} {
			if j, err := types.ParseJID(id); err == nil && !j.IsEmpty() {
				keys[i] = append(keys[i], b.labelIDs(ctx, j)...)
			}
		}
	}
	b.labelMu.Lock()
	defer b.labelMu.Unlock()
	labels := b.labelsOf(ctx, info.ID)
	for i := range info.Members {
		m := &info.Members[i]
		// Each ID may hold a row of its own: the newest wins.
		best, _ := newestLabel(labels, keys[i])
		m.Label, m.ShowAdmin = best.label, best.show
		// A member cached by phone JID before its LID was known gets the
		// LID as its alias now, so messages from it find them (senderAdmin).
		for _, k := range keys[i] {
			if m.AltID == "" && k != m.ID && !m.Me {
				m.AltID = k
			}
		}
	}
}
