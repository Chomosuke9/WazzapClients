package wa

import (
	"strings"
	"time"

	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
)

// Baileys' events (sock.ev), for the scripts the user adds. Messages that
// show in a chat, typing and the connection reach them as they reach the app
// (package bot); the rest is made here from hypermeow's events, and only
// while a script listens.

func (b *Backend) script(name string, value func() any) {
	b.emit(model.ScriptEvent{Name: name, Value: value})
}

// scriptID is a JID as the app names it: people by their LID when it's known.
func (b *Backend) scriptID(j types.JID) string { return b.canonical(b.ctx, j).String() }

func (b *Backend) scriptIDs(js []types.JID) []any {
	out := make([]any, len(js))
	for i, j := range js {
		out[i] = b.scriptID(j)
	}
	return out
}

// one is a list of one.
func one(k ...any) []any { return []any{model.Fields(k)} }

// scriptKey names a message.
func (b *Backend) scriptKey(chat types.JID, id string, fromMe bool, sender types.JID) model.Fields {
	k := model.Fields{"remoteJid", b.scriptID(chat), "id", id, "fromMe", fromMe}
	if (chat.Server == types.GroupServer || chat == types.StatusBroadcastJID) && !sender.IsEmpty() {
		k = append(k, "participant", b.scriptID(sender))
	}
	return k
}

// scriptMessage is a message as Baileys' WAMessage.
func (b *Backend) scriptMessage(e *events.Message) model.Fields {
	raw := e.RawMessage
	if raw == nil {
		raw = e.Message
	}
	return model.Fields{"key", b.scriptKey(e.Info.Chat, e.Info.ID, e.Info.IsFromMe, e.Info.Sender), "messageTimestamp", e.Info.Timestamp.Unix(),
		"pushName", e.Info.PushName, "broadcast", e.Info.Chat.Server == types.BroadcastServer, "message", protojs.Value(raw)}
}

// scriptEvent tells the scripts of what hypermeow says happened.
func (b *Backend) scriptEvent(evt any) {
	if !b.scripting.Load() {
		return
	}
	switch e := evt.(type) {
	case *events.Message:
		b.scriptOther(e)
	case *events.GroupInfo:
		b.scriptGroup(e)
	case *events.JoinedGroup:
		b.script("groups.upsert", func() any { return []any{groupValue(&e.GroupInfo)} })
	case *events.CallOffer:
		b.scriptCall(e.BasicCallMeta, "offer", offerHasVideo(e))
	case *events.CallOfferNotice:
		b.scriptCall(e.BasicCallMeta, "offer", e.Media == "video")
	case *events.CallAccept:
		b.scriptCall(e.BasicCallMeta, "accept", false)
	case *events.CallReject:
		b.scriptCall(e.BasicCallMeta, "reject", false)
	case *events.CallTerminate:
		status := "terminate"
		if e.Reason == "timeout" {
			status = "timeout"
		}
		b.scriptCall(e.BasicCallMeta, status, false)
	case *events.Receipt:
		b.scriptReceipt(e)
	case *events.Presence:
		b.script("presence.update", func() any {
			state := "available"
			if e.Unavailable {
				state = "unavailable"
			}
			id := b.scriptID(e.From)
			p := model.Fields{"lastKnownPresence", state}
			if !e.LastSeen.IsZero() {
				p = append(p, "lastSeen", e.LastSeen.Unix())
			}
			return model.Fields{"id", id, "presences", model.Fields{id, p}}
		})
	case *events.PushName:
		b.script("contacts.update", func() any { return one("id", b.scriptID(e.JID), "notify", e.NewPushName) })
	case *events.Contact:
		if !e.FromFullSync && e.Action != nil {
			b.script("contacts.upsert", func() any { return one("id", b.scriptID(e.JID), "name", e.Action.GetFullName()) })
		}
	case *events.Picture:
		b.script("contacts.update", func() any {
			how := "changed"
			if e.Remove {
				how = "removed"
			}
			return one("id", b.scriptID(e.JID), "imgUrl", how)
		})
	case *events.Blocklist:
		for _, c := range e.Changes {
			b.script("blocklist.update", func() any {
				how := "add"
				if c.Action == events.BlocklistChangeActionUnblock {
					how = "remove"
				}
				return model.Fields{"blocklist", []any{b.scriptID(c.JID)}, "type", how}
			})
		}
	case *events.Archive:
		if !e.FromFullSync {
			b.script("chats.update", func() any { return one("id", b.scriptID(e.JID), "archived", e.Action.GetArchived()) })
		}
	case *events.Pin:
		if !e.FromFullSync {
			b.script("chats.update", func() any {
				var at any
				if e.Action.GetPinned() {
					at = e.Timestamp.Unix()
				}
				return one("id", b.scriptID(e.JID), "pinned", at)
			})
		}
	case *events.Mute:
		if !e.FromFullSync {
			b.script("chats.update", func() any {
				var until any
				if e.Action.GetMuted() {
					until = e.Action.GetMuteEndTimestamp()
				}
				return one("id", b.scriptID(e.JID), "muteEndTime", until)
			})
		}
	case *events.MarkChatAsRead:
		if !e.FromFullSync {
			b.script("chats.update", func() any {
				n := int64(-1) // marked unread
				if e.Action.GetRead() {
					n = 0
				}
				return one("id", b.scriptID(e.JID), "unreadCount", n)
			})
		}
	case *events.DeleteChat:
		if !e.FromFullSync {
			b.script("chats.delete", func() any { return []any{b.scriptID(e.JID)} })
		}
	case *events.DeleteForMe:
		if !e.FromFullSync {
			b.script("messages.delete", func() any {
				return model.Fields{"keys", []any{b.scriptKey(e.ChatJID, e.MessageID, e.IsFromMe, e.SenderJID)}}
			})
		}
	}
}

// scriptOther tells of the messages that show nothing of their own in a
// chat: what they do to another one, and status updates. The others come as
// the app has stored them.
func (b *Backend) scriptOther(e *events.Message) {
	m, status := e.Message, isStatus(e.Info.Chat) || isGroupStatus(e)
	react, vote := m.GetReactionMessage(), m.GetPollUpdateMessage()
	if !status && react == nil && vote == nil && m.GetProtocolMessage() == nil && m.GetPinInChatMessage() == nil && m.GetKeepInChatMessage() == nil {
		return
	}
	typ := "notify"
	if time.Since(e.Info.Timestamp) > 5*time.Minute {
		typ = "append"
	}
	// Made here: the app goes on with the message, and may change it.
	came := model.Fields{"messages", []any{b.scriptMessage(e)}, "type", typ, "quiet", true} // quiet: no command is in it
	b.script("messages.upsert", func() any { return came })
	switch {
	case react != nil:
		b.script("messages.reaction", func() any {
			own := b.scriptKey(e.Info.Chat, e.Info.ID, e.Info.IsFromMe, e.Info.Sender)
			var text any = react.GetText()
			if text == "" {
				text = nil // taken back
			}
			return one("key", b.scriptTarget(e, react.GetKey()),
				"reaction", model.Fields{"text", text, "key", own, "senderTimestampMs", react.GetSenderTimestampMS()})
		})
	case vote != nil:
		cli := b.client()
		if cli == nil {
			return
		}
		v, err := cli.DecryptPollVote(b.ctx, e)
		if err != nil {
			return // logged as the vote is read (parseVote)
		}
		b.script("messages.update", func() any {
			chosen := []any{}
			for _, h := range v.GetSelectedOptions() {
				chosen = append(chosen, h)
			}
			return one("key", b.scriptTarget(e, vote.GetPollCreationMessageKey()), "update", model.Fields{"pollUpdates", one(
				"pollUpdateMessageKey", b.scriptKey(e.Info.Chat, e.Info.ID, e.Info.IsFromMe, e.Info.Sender),
				"vote", model.Fields{"selectedOptions", chosen}, "senderTimestampMs", vote.GetSenderTimestampMS())})
		})
	}
}

// scriptTarget is the key of the message another one is about, from the
// side of this account: its sender wrote it from theirs.
func (b *Backend) scriptTarget(e *events.Message, k interface {
	GetID() string
	GetFromMe() bool
	GetParticipant() string
}) model.Fields {
	sender := types.EmptyJID
	switch p, err := types.ParseJID(k.GetParticipant()); {
	case err == nil && k.GetParticipant() != "":
		sender = p
	case k.GetFromMe():
		sender = e.Info.Sender
	case !e.Info.IsGroup && e.Info.IsFromMe:
		sender = e.Info.Chat
	case !e.Info.IsGroup:
		sender = b.ownJID(e.Info.Chat.String())
	}
	return b.scriptKey(e.Info.Chat, k.GetID(), !sender.IsEmpty() && b.isMe(sender), sender)
}

func (b *Backend) scriptGroup(e *events.GroupInfo) {
	author := func() any {
		if e.Sender == nil {
			return nil
		}
		return b.scriptID(*e.Sender)
	}
	id := e.JID.String()
	for _, c := range []struct {
		how string
		who []types.JID
	}{{"add", e.Join}, {"remove", e.Leave}, {"promote", e.Promote}, {"demote", e.Demote}} {
		if len(c.who) > 0 {
			b.script("group-participants.update", func() any {
				return model.Fields{"id", id, "author", author(), "participants", b.scriptIDs(c.who), "action", c.how}
			})
		}
	}
	for _, n := range e.UnknownChanges {
		if how := map[string]string{"created_membership_requests": "created", "revoked_membership_requests": "revoked"}[n.Tag]; how != "" {
			ag := n.AttrGetter()
			method := ag.OptionalString("request_method")
			b.script("group.join-request", func() any {
				return model.Fields{"id", id, "author", author(), "participant", author(), "action", how, "method", method}
			})
		}
	}
	up := model.Fields{}
	if e.Name != nil {
		up = append(up, "subject", e.Name.Name, "subjectTime", unix(e.Name.NameSetAt))
	}
	if e.Topic != nil {
		up = append(up, "desc", e.Topic.Topic, "descId", e.Topic.TopicID)
	}
	if e.Announce != nil {
		up = append(up, "announce", e.Announce.IsAnnounce)
	}
	if e.Locked != nil {
		up = append(up, "restrict", e.Locked.IsLocked)
	}
	if e.Ephemeral != nil {
		up = append(up, "ephemeralDuration", int64(e.Ephemeral.DisappearingTimer))
	}
	if e.MembershipApprovalMode != nil {
		up = append(up, "joinApprovalMode", e.MembershipApprovalMode.IsJoinApprovalRequired)
	}
	if e.NewInviteLink != nil {
		up = append(up, "inviteCode", (*e.NewInviteLink)[strings.LastIndexByte(*e.NewInviteLink, '/')+1:])
	}
	if len(up) > 0 {
		b.script("groups.update", func() any { return []any{append(model.Fields{"id", id, "author", author()}, up...)} })
	}
}

func (b *Backend) scriptCall(c types.BasicCallMeta, status string, video bool) {
	b.script("call", func() any {
		chat := c.CallCreator
		if chat.IsEmpty() {
			chat = c.From
		}
		f := model.Fields{"id", c.CallID, "from", b.scriptID(chat), "date", c.Timestamp.UnixMilli(),
			"offline", time.Since(c.Timestamp) > time.Minute, "status", status, "isVideo", video, "isGroup", !c.GroupJID.IsEmpty()}
		if !c.GroupJID.IsEmpty() {
			return []any{append(f, "chatId", c.GroupJID.String(), "groupJid", c.GroupJID.String())}
		}
		return []any{append(f, "chatId", b.scriptID(chat))}
	})
}

// receiptOf is Baileys' status of a message for a receipt, and the name of
// its time.
func receiptOf(t types.ReceiptType) (status int64, when string) {
	switch t {
	case types.ReceiptTypeDelivered, types.ReceiptTypeInactive:
		return 3, "receiptTimestamp"
	case types.ReceiptTypeRead, types.ReceiptTypeReadSelf:
		return 4, "readTimestamp"
	case types.ReceiptTypePlayed, types.ReceiptTypePlayedSelf:
		return 5, "playedTimestamp"
	}
	return 0, ""
}

func (b *Backend) scriptReceipt(e *events.Receipt) {
	status, when := receiptOf(e.Type)
	if status == 0 {
		return
	}
	mine := !e.IsFromMe // others' receipts are of your messages
	many := e.IsGroup || e.Chat.Server == types.BroadcastServer
	b.script("message-receipt.update", func() any {
		out := []any{}
		for _, id := range e.MessageIDs {
			out = append(out, model.Fields{"key", b.scriptKey(e.Chat, id, mine, e.MessageSender), "receipt", model.Fields{"userJid", b.scriptID(e.Sender), when, e.Timestamp.Unix()}})
		}
		return out
	})
	if many {
		return
	}
	b.script("messages.update", func() any {
		out := []any{}
		for _, id := range e.MessageIDs {
			out = append(out, model.Fields{"key", b.scriptKey(e.Chat, id, mine, types.EmptyJID), "update", model.Fields{"status", status}})
		}
		return out
	})
}

// scriptReceipts tells of a group's receipts that came in one stanza, which
// hypermeow's events leave out (groupedReceipts).
func (b *Backend) scriptReceipts(chat types.JID, rs []userReceipt) {
	if !b.scripting.Load() {
		return
	}
	b.script("message-receipt.update", func() any {
		out := []any{}
		for _, r := range rs {
			typ := types.ReceiptType(r.typ)
			if r.typ == "delivery" {
				typ = types.ReceiptTypeDelivered
			}
			if _, when := receiptOf(typ); when != "" {
				out = append(out, model.Fields{"key", b.scriptKey(chat, r.id, true, types.EmptyJID), "receipt", model.Fields{"userJid", b.scriptID(r.who), when, r.at}})
			}
		}
		return out
	})
}

// scriptNode gives a script that asked for them (sock.ws) every stanza as it
// comes.
func (b *Backend) scriptNode(node *waBinary.Node) {
	if b.scriptNodes.Load() {
		n := *node
		b.script("ws", func() any { return nodeValue(&n) })
	}
}
