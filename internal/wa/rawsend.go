package wa

import (
	"errors"
	"strings"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
)

// Messages that commands the user added make themselves (internal/usercmd's
// sock): any waE2E message, as JSON.

// ChatID implements model.Backend.
func (b *Backend) ChatID(id string) string {
	jid, err := types.ParseJID(id)
	if err != nil || jid.User == "" {
		return ""
	}
	switch jid.Server {
	case types.DefaultUserServer, types.HiddenUserServer, types.GroupServer, types.NewsletterServer:
		return b.canonical(b.ctx, jid).String()
	}
	return ""
}

// SendPayload implements model.Backend. What shows in a chat is stored and
// shown before it goes, as any message is. What doesn't (a reaction, an
// edit, a protocol message) is sent, and then taken as it would be had the
// phone sent it.
func (b *Backend) SendPayload(chat, body string, o model.PayloadOptions) (m *model.Message, shown bool, err error) {
	if b.Pref(model.PrefGhost) == "on" {
		return nil, false, errors.New("Turn off ghost mode to send messages.")
	}
	msg, err := decodePayload(body)
	if err != nil {
		return nil, false, err
	}
	jid, err := types.ParseJID(chat)
	if err != nil {
		return nil, false, errors.New("This isn't a chat: " + chat)
	}
	cli := b.client()
	if cli == nil {
		return nil, false, errors.New("Connect to WhatsApp first.")
	}
	reply := o.Reply
	if reply != nil {
		var ci *waE2E.ContextInfo
		msg, ci = snippetContext(msg)
		b.quote(chat, reply, ci)
	}
	if o.Expires > 0 {
		var ci *waE2E.ContextInfo
		msg, ci = snippetContext(msg)
		ci.Expiration = proto.Uint32(o.Expires)
	}
	mid, now := o.ID, b.sendTime()
	if mid == "" {
		mid = cli.GenerateMessageID()
	}
	nodes, err := stanzaNodes(o.Nodes)
	if err != nil {
		return nil, false, err
	}
	extra := whatsmeow.SendRequestExtra{ID: mid, MediaHandle: o.Handle}
	if len(nodes) > 0 {
		extra.AdditionalNodes = &nodes
	}
	if len(o.Attrs) > 0 {
		extra.Attrs = stanzaAttrs(o.Attrs)
	}
	if o.SameForAll {
		b.sameForAll.Store(mid, true)
	}
	if jid == types.StatusBroadcastJID {
		return b.relayStatus(cli, msg, extra, o, now)
	}
	if jid.Server == types.BroadcastServer {
		return b.relayBroadcast(cli, jid, msg, extra, o, now)
	}
	// A group status needs its meta node and secret, and is kept with the
	// statuses (onStatus), never as an ordinary message, whatever its text.
	gsExtra, groupStatus := groupStatusRelay(msg, jid)
	if groupStatus {
		nodes = append(nodes, *gsExtra.AdditionalNodes...)
		extra.AdditionalNodes = &nodes
	}
	e := &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: jid, Sender: b.ownJID(chat),
		IsFromMe: true, IsGroup: jid.Server == types.GroupServer}, ID: mid, Timestamp: now}, Message: msg, RawMessage: msg}
	e.UnwrapRaw()
	p, ok := b.parse(b.ctx, e)
	// A system message's payload is its stub, made as it's noted (onMessage).
	if groupStatus || !ok || p.target != "" || p.msg.isCopy || p.msg.Kind == model.KindSystem {
		if !cli.IsConnected() {
			return nil, false, errors.New("You're offline. Try again once connected.")
		}
		// A group status is stored with the statuses now, before the send, so
		// a { delete } right after it finds it in wz_status and revokes it as a
		// status. Otherwise the send's own onMessage would store it only after
		// the server acks, and a delete in between falls back to a plain
		// message revoke, which the server ignores for a status.
		stored := false
		if groupStatus {
			if st, ok := b.parseStatus(b.ctx, e); ok {
				if err := b.store.putStatus(b.ctx, b.db, st); err != nil {
					b.log.Warnf("store relayed group status %s: %v", mid, err)
				} else {
					stored = true
					b.emit(model.StatusEvent{})
				}
			}
		}
		done := b.out.going(chat, mid)
		go func() {
			_, err := b.sendMessage(b.ctx, cli, jid, msg, extra)
			defer done(err)
			if err != nil {
				b.log.Errorf("send payload to %s: %v", chat, err)
				b.emit(model.NoticeEvent{Text: "Couldn't send the message."})
				return
			}
			if !stored {
				b.onMessage(e)
			}
		}()
		return &model.Message{ID: mid, ChatID: chat, FromMe: true, Time: now, Receipt: model.Pending}, false, nil
	}
	p.msg.ChatID, p.msg.Receipt, p.msg.rawPayload = chat, model.Pending, marshal(msg)
	if reply != nil {
		p.msg.Quote = b.quote(chat, reply, &waE2E.ContextInfo{})
	}
	if err := b.store.ensureChat(b.ctx, b.db, chat, jid.Server == types.GroupServer, ""); err != nil {
		return nil, false, err
	}
	if err := b.store.putMessage(b.ctx, b.db, p.msg); err != nil {
		return nil, false, err
	}
	b.emitChat(chat)
	b.sendAsyncThen(cli, chat, jid, mid, msg, nil, nil, extra, nil)
	return p.msg.Message, true, nil
}

// recipients reads who a status or a broadcast list's message goes to.
func recipients(ids []string) ([]types.JID, error) {
	var out []types.JID
	for _, id := range ids {
		j, err := types.ParseJID(id)
		if err != nil || j.User == "" {
			return nil, errors.New("This isn't someone: " + id)
		}
		out = append(out, j.ToNonAD())
	}
	return out, nil
}

// relayBroadcast sends a message to a broadcast list. Only the phone knows
// who is in one, so o names them.
func (b *Backend) relayBroadcast(cli *whatsmeow.Client, jid types.JID, msg *waE2E.Message, extra whatsmeow.SendRequestExtra, o model.PayloadOptions, now time.Time) (*model.Message, bool, error) {
	if !cli.IsConnected() {
		return nil, false, errors.New("You're offline. Try again once connected.")
	}
	if len(o.To) == 0 {
		return nil, false, errors.New("Only the phone knows who is in a broadcast list: name them in statusJidList.")
	}
	var err error
	if extra.StatusRecipients, err = recipients(o.To); err != nil {
		return nil, false, err
	}
	m := &model.Message{ID: extra.ID, ChatID: jid.String(), FromMe: true, Time: now, Receipt: model.Pending}
	done := b.doing(m)
	go func() {
		_, err := b.sendMessage(b.ctx, cli, jid, msg, extra)
		if err != nil {
			b.log.Errorf("send payload to %s: %v", jid, err)
			b.emit(model.NoticeEvent{Text: "Couldn't send the message."})
		}
		done(err)
	}()
	return m, false, nil
}

// relayStatus sends a status update a script made, to those o names or else
// to the audience chosen in Status privacy, or what's done to one: a
// reaction goes to its poster alone, and a delete to who got it.
func (b *Backend) relayStatus(cli *whatsmeow.Client, msg *waE2E.Message, extra whatsmeow.SendRequestExtra, o model.PayloadOptions, now time.Time) (*model.Message, bool, error) {
	if !cli.IsConnected() {
		return nil, false, errors.New("You're offline. Try again once connected.")
	}
	to := o.To
	if key := msg.GetReactionMessage().GetKey(); key != nil && len(to) == 0 {
		if key.GetParticipant() == "" {
			return nil, false, errors.New("A reaction to a status needs its key's participant.")
		}
		to = []string{key.GetParticipant()}
	}
	var err error
	if extra.StatusRecipients, err = recipients(to); err != nil {
		return nil, false, err
	}
	me := b.ownJID("")
	e := &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.StatusBroadcastJID, Sender: me, IsFromMe: true},
		ID: extra.ID, Timestamp: now}, Message: msg, RawMessage: msg}
	e.UnwrapRaw()
	m := &model.Message{ID: extra.ID, ChatID: statusChat, SenderID: me.String(), FromMe: true, Time: now, Receipt: model.Pending}
	st, shows := b.parseStatus(b.ctx, e)
	if shows && st.revoke == "" && !b.storeStatus(st) {
		return nil, false, errors.New("The status couldn't be stored.")
	}
	done := b.doing(m)
	go func() {
		var err error
		defer func() { done(err) }()
		if len(extra.StatusRecipients) == 0 && shows && st.revoke == "" {
			err = b.sendStatusExtra(cli, extra, msg, "")
			return
		}
		if len(extra.StatusRecipients) == 0 {
			_, extra.StatusRecipients, _ = b.statusAudience(b.ctx)
		}
		if _, err = b.sendMessage(b.ctx, cli, types.StatusBroadcastJID, msg, extra); err != nil {
			if shows && st.revoke == "" {
				b.statusFailed(extra.ID, err)
				return
			}
			b.log.Errorf("send payload to status: %v", err)
			b.emit(model.NoticeEvent{Text: "Couldn't send the message."})
			return
		}
		if shows && st.revoke != "" {
			b.onStatus(e)
		} else if shows {
			_, _ = b.db.ExecContext(b.ctx, `DELETE FROM wz_meta WHERE key = ?`, pendingStatus+extra.ID)
		}
	}()
	return m, false, nil
}

// stanzaNodes are a script's nodes as hypermeow has them. It adds what the
// buttons need, <biz>, itself: a second one gets the message refused.
func stanzaNodes(ns []model.Node) ([]waBinary.Node, error) {
	var out []waBinary.Node
	for _, n := range ns {
		if n.Tag == "biz" {
			continue
		}
		x, err := stanzaNode(n)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

func stanzaNode(n model.Node) (waBinary.Node, error) {
	out := waBinary.Node{Tag: n.Tag, Attrs: stanzaAttrs(n.Attrs)}
	if n.Tag == "" {
		return out, errors.New("A node needs a tag.")
	}
	switch c := n.Content.(type) {
	case nil:
	case []model.Node:
		kids := make([]waBinary.Node, len(c))
		for i, k := range c {
			x, err := stanzaNode(k)
			if err != nil {
				return out, err
			}
			kids[i] = x
		}
		out.Content = kids
	case []byte:
		out.Content = c
	case string:
		out.Content = []byte(c)
	default:
		return out, errors.New("A node holds nodes, bytes or text.")
	}
	return out, nil
}

func stanzaAttrs(as map[string]string) waBinary.Attrs {
	out := waBinary.Attrs{}
	for k, v := range as {
		out[k] = v
		// JIDs have an encoding of their own.
		if j, err := types.ParseJID(v); err == nil && strings.Contains(v, "@") {
			switch j.Server {
			case types.DefaultUserServer, types.HiddenUserServer, types.GroupServer, types.NewsletterServer, types.BroadcastServer, types.BotServer, types.LegacyUserServer, "call":
				out[k] = j
			}
		}
	}
	return out
}

// decodePayload reads a message's JSON (protojs.Unmarshal).
func decodePayload(body string) (*waE2E.Message, error) {
	if len(body) > maxPayload {
		return nil, errors.New("The message is over 8 MB.")
	}
	msg := new(waE2E.Message)
	if err := protojs.Unmarshal([]byte(body), msg); err != nil {
		return nil, err
	}
	if proto.Size(msg) == 0 {
		return nil, errors.New("The message is empty.")
	}
	return msg, nil
}

// maxPayload is the size of the longest message's JSON. Its thumbnails are
// in it.
const maxPayload = 8 << 20
