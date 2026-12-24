package wa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/appstate"
	"github.com/polymorfa/hypermeow/proto/waCommon"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waSyncAction"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// ownJID is how you appear in a chat: your phone number in chats addressed
// by phone number, your LID everywhere else.
func (b *Backend) ownJID(chatID string) types.JID {
	cli := b.client()
	if cli == nil || cli.Store.ID == nil {
		return types.EmptyJID
	}
	pn := cli.Store.ID.ToNonAD()
	lid := cli.Store.GetLID().ToNonAD()
	if j, err := types.ParseJID(chatID); err == nil && j.Server == types.DefaultUserServer || lid.IsEmpty() {
		return pn
	}
	return lid
}

// senderOf returns the author of a message.
func (b *Backend) senderOf(m *model.Message) types.JID {
	if m.FromMe {
		return b.ownJID(m.ChatID)
	}
	if j, err := types.ParseJID(m.SenderID); err == nil && !j.IsEmpty() {
		return j.ToNonAD()
	}
	j, _ := types.ParseJID(m.ChatID)
	return j
}

// connected returns the client if it is online, reporting a toast if not.
func (b *Backend) connected() *whatsmeow.Client {
	cli := b.client()
	if cli == nil || !cli.IsConnected() {
		b.emit(model.NoticeEvent{Text: "You're offline. Try again once connected."})
		return nil
	}
	return cli
}

// quotedMessage rebuilds the content of a stored message for a reply's
// context. Media keep their original (downloadable) message; everything
// else is quoted as text.
func (b *Backend) quotedMessage(ctx context.Context, chatID, id string) *waE2E.Message {
	if chatID == statusChat {
		m := b.store.statusMessage(ctx, id)
		setQuoteContext(m, nil)
		return m
	}
	r, ok := b.store.message(ctx, chatID, id)
	if !ok {
		return &waE2E.Message{Conversation: proto.String("")}
	}
	if r.Kind == model.KindViewOnce {
		// Never its media or text: whoever sees the reply would see them.
		return viewOnceQuote(r.Media)
	}
	qc := quoteContext(r.Text, r.mentions)
	if media, blob, err := b.store.mediaBlob(ctx, chatID, id); err == nil && len(blob) > 0 {
		if m := mediaMessage(media, blob); m != nil {
			if r.Round {
				asVideoNote(m)
			}
			// The caption shown, an edit's included, with its mentions.
			setCaption(m, namedGroupMentions(r.Text, r.mentions))
			setQuoteContext(m, qc)
			return wrapSound(m)
		}
	}
	switch r.Media {
	case model.MediaLocation, model.MediaContact, model.MediaPoll, model.MediaEventInvite:
		// Quoted as what it is, so the quote shows a poll as a poll.
		if pm, err := b.rawMessage(chatID, id); err == nil {
			if q := cardOf(pm); q != nil {
				return q
			}
		}
	}
	if r.Kind == model.KindUnsupported {
		// What this app can't show, other clients may: quote it as it came.
		if pm, err := b.rawMessage(chatID, id); err == nil {
			if pm = unwrap(pm); pm != nil && hasContent(pm) {
				pm = proto.Clone(pm).(*waE2E.Message)
				setQuoteContext(pm, nil)
				return pm
			}
		}
	}
	text := namedGroupMentions(r.Text, r.mentions)
	if qc == nil {
		return &waE2E.Message{Conversation: proto.String(text)}
	}
	return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String(text), ContextInfo: qc}}
}

// quoteContext is what a quoted message keeps of its context: the people
// its text names as "@<user>", so that every client shows their names. Its
// own quote, forwarding and the rest are about it, not the reply. A group
// mention is written as its name (namedGroupMentions), so none is kept.
func quoteContext(text, mentions string) *waE2E.ContextInfo {
	var people []string
	for _, s := range readMentions(mentions, text).people {
		if j, err := types.ParseJID(s); err == nil && j.User != "" && strings.Contains(text, "@"+j.User) {
			people = append(people, s)
		}
	}
	if len(people) == 0 {
		return nil
	}
	return &waE2E.ContextInfo{MentionedJID: people}
}

// setQuoteContext gives the content m carries the context ci, or none when
// nil, and drops m's messageContextInfo (its secret, among others).
func setQuoteContext(m *waE2E.Message, ci *waE2E.ContextInfo) {
	m.MessageContextInfo = nil
	ciName := (&waE2E.ContextInfo{}).ProtoReflect().Descriptor().FullName()
	m.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind || fd.IsList() || fd.IsMap() {
			return true
		}
		sub := v.Message()
		f := sub.Descriptor().Fields().ByName("contextInfo")
		if f == nil || f.Message() == nil || f.Message().FullName() != ciName {
			return true
		}
		if ci == nil {
			sub.Clear(f)
		} else {
			sub.Set(f, protoreflect.ValueOfMessage(proto.Clone(ci).ProtoReflect()))
		}
		return true
	})
}

// setCaption sets the caption of the photo, video or document in m, when
// it has one or text isn't empty.
func setCaption(m *waE2E.Message, text string) {
	set := func(caption **string) {
		if *caption != nil || text != "" {
			*caption = proto.String(text)
		}
	}
	if c := m.GetImageMessage(); c != nil {
		set(&c.Caption)
	}
	if c := m.GetVideoMessage(); c != nil {
		set(&c.Caption)
	}
	if c := m.GetPtvMessage(); c != nil && c.Caption != nil {
		set(&c.Caption)
	}
	if c := m.GetDocumentMessage(); c != nil {
		set(&c.Caption)
	}
}

// viewOnceQuote is a view once message (or a Zap) quoted as only what it
// is: no media, thumbnail, caption or text, which it shows once.
func viewOnceQuote(media model.Media) *waE2E.Message {
	vo := proto.Bool(true)
	var inner waE2E.Message
	switch media {
	case model.MediaImage:
		inner.ImageMessage = &waE2E.ImageMessage{ViewOnce: vo, Mimetype: proto.String("image/jpeg")}
	case model.MediaVideo:
		inner.VideoMessage = &waE2E.VideoMessage{ViewOnce: vo, Mimetype: proto.String("video/mp4")}
	case model.MediaVoice:
		inner.AudioMessage = &waE2E.AudioMessage{ViewOnce: vo, PTT: vo, Mimetype: proto.String("audio/ogg; codecs=opus")}
	default:
		inner.ExtendedTextMessage = &waE2E.ExtendedTextMessage{ViewOnce: vo, Text: proto.String("")}
	}
	return &waE2E.Message{ViewOnceMessageV2: &waE2E.FutureProofMessage{Message: &inner}}
}

// nameCaption writes the group mentions in a media message's caption as the
// names they show, for a copy that goes without its mentions.
func nameCaption(m *waE2E.Message, mentions string) {
	named := func(caption *string) *string {
		if caption == nil {
			return nil
		}
		return proto.String(namedGroupMentions(*caption, mentions))
	}
	if c := m.GetImageMessage(); c != nil {
		c.Caption = named(c.Caption)
	}
	if c := m.GetVideoMessage(); c != nil {
		c.Caption = named(c.Caption)
	}
	if c := m.GetDocumentMessage(); c != nil {
		c.Caption = named(c.Caption)
	}
}

// cardOf returns the place, contact cards, poll or event in m, without
// what they reply to or mention, as a message of its own; or nil.
func cardOf(m *waE2E.Message) *waE2E.Message {
	m = unwrap(m)
	c := &waE2E.Message{
		LocationMessage: m.GetLocationMessage(), LiveLocationMessage: m.GetLiveLocationMessage(),
		ContactMessage: m.GetContactMessage(), ContactsArrayMessage: m.GetContactsArrayMessage(),
		PollCreationMessage: m.GetPollCreationMessage(), PollCreationMessageV2: m.GetPollCreationMessageV2(),
		PollCreationMessageV3: m.GetPollCreationMessageV3(), PollCreationMessageV5: m.GetPollCreationMessageV5(),
		PollCreationMessageV6: m.GetPollCreationMessageV6(), EventMessage: m.GetEventMessage(),
	}
	if proto.Size(c) == 0 {
		return nil
	}
	c = proto.Clone(c).(*waE2E.Message)
	for _, p := range []*waE2E.PollCreationMessage{c.PollCreationMessage, c.PollCreationMessageV2,
		c.PollCreationMessageV3, c.PollCreationMessageV5, c.PollCreationMessageV6} {
		if p != nil {
			p.ContextInfo = nil
		}
	}
	if c.LocationMessage != nil {
		c.LocationMessage.ContextInfo = nil
	}
	if c.LiveLocationMessage != nil {
		c.LiveLocationMessage.ContextInfo = nil
	}
	if c.ContactMessage != nil {
		c.ContactMessage.ContextInfo = nil
	}
	if c.ContactsArrayMessage != nil {
		c.ContactsArrayMessage.ContextInfo = nil
	}
	if c.EventMessage != nil {
		c.EventMessage.ContextInfo = nil
	}
	return c
}

// mediaMessage turns a stored media blob back into a sendable message.
func mediaMessage(media model.Media, blob []byte) *waE2E.Message {
	var (
		m   waE2E.Message
		err error
	)
	switch media {
	case model.MediaImage:
		m.ImageMessage = &waE2E.ImageMessage{}
		err = proto.Unmarshal(blob, m.ImageMessage)
	case model.MediaSticker:
		m.StickerMessage = &waE2E.StickerMessage{}
		err = proto.Unmarshal(blob, m.StickerMessage)
	case model.MediaVideo, model.MediaGIF:
		m.VideoMessage = &waE2E.VideoMessage{}
		err = proto.Unmarshal(blob, m.VideoMessage)
	case model.MediaVoice, model.MediaAudio:
		m.AudioMessage = &waE2E.AudioMessage{}
		err = proto.Unmarshal(blob, m.AudioMessage)
	case model.MediaDocument:
		m.DocumentMessage = &waE2E.DocumentMessage{}
		err = proto.Unmarshal(blob, m.DocumentMessage)
	case model.MediaStickerPack:
		m.StickerPackMessage = &waE2E.StickerPackMessage{}
		err = proto.Unmarshal(blob, m.StickerPackMessage)
	default:
		return nil
	}
	if err != nil {
		return nil
	}
	return &m
}

// asVideoNote turns a video from mediaMessage back into the video note it
// was stored from. Both are a VideoMessage, so the blob doesn't tell them
// apart; the message's Round does.
func asVideoNote(m *waE2E.Message) {
	m.PtvMessage, m.VideoMessage = m.VideoMessage, nil
}

// setContext attaches ci to whichever content m carries.
func setContext(m *waE2E.Message, ci *waE2E.ContextInfo) {
	switch {
	case m.ImageMessage != nil:
		m.ImageMessage.ContextInfo = ci
	case m.StickerMessage != nil:
		m.StickerMessage.ContextInfo = ci
	case m.VideoMessage != nil:
		m.VideoMessage.ContextInfo = ci
	case m.PtvMessage != nil:
		m.PtvMessage.ContextInfo = ci
	case m.AudioMessage != nil:
		m.AudioMessage.ContextInfo = ci
	case m.DocumentMessage != nil:
		m.DocumentMessage.ContextInfo = ci
	case m.ExtendedTextMessage != nil:
		m.ExtendedTextMessage.ContextInfo = ci
	}
}

// Send stores the message as pending, returns it, and sends it in the background.
func (b *Backend) Send(chatID string, d model.Draft) *model.Message {
	jid, err := types.ParseJID(chatID)
	cli := b.client()
	if err != nil || cli == nil {
		return nil
	}
	m := &model.Message{
		ID:      cli.GenerateMessageID(),
		ChatID:  chatID,
		FromMe:  true,
		Text:    d.Text,
		Time:    b.sendTime(),
		Receipt: model.Pending,
	}
	msg, prep := b.textMessage(cli, jid, d, m)
	if d.ViewOnce {
		m.Kind = model.KindViewOnce
	}
	return b.storeAndSendAfter(jid, storedMsg{Message: m}, msg, nil, prep)
}

// textMessage makes the message that sends d to jid, and fills in what m,
// the message as it shows, takes from it: the link preview, and the quote.
// prep, when not nil, uploads the link preview's picture into the message
// before it goes.
func (b *Backend) textMessage(cli *whatsmeow.Client, jid types.JID, d model.Draft, m *model.Message) (msg *waE2E.Message, prep func(context.Context)) {
	chatID := m.ChatID
	msg = &waE2E.Message{Conversation: proto.String(d.Text)}
	link := d.Link.Shown(d.Text)
	if link {
		m.Link, m.Thumb = d.Link, d.LinkThumb
		if img := d.LinkImage; len(img.Data) > 0 {
			l := *d.Link
			l.W, l.H = img.W, img.H
			m.Link = &l
			// Ours to show at once; the upload makes it the others'.
			path := b.mediaPath(chatID, m.ID)
			_ = os.MkdirAll(filepath.Dir(path), 0o700)
			if err := os.WriteFile(path, img.Data, 0o600); err != nil {
				b.log.Warnf("save link preview picture: %v", err)
			}
		}
	}
	ci := b.draftContext(chatID, d, m)
	if ci == nil && !link && !d.ViewOnce {
		return msg, nil
	}
	e := &waE2E.ExtendedTextMessage{
		Text:                  proto.String(d.Text),
		ContextInfo:           ci,
		InviteLinkGroupTypeV2: waE2E.ExtendedTextMessage_DEFAULT.Enum(),
	}
	if d.ViewOnce {
		// WhatsApp's view once text: its server hands linked devices
		// nothing but that it came (onUndecryptable).
		e.ViewOnce = proto.Bool(true)
	}
	if link {
		addLink(e, d.Link, d.LinkThumb)
		if img := d.LinkImage; len(img.Data) > 0 && jid.Server != types.NewsletterServer {
			// Its size makes the card wide at once (see describe). A
			// channel's post keeps the small thumbnail: its uploads
			// aren't encrypted, and this one would be.
			e.ThumbnailWidth, e.ThumbnailHeight = proto.Uint32(uint32(img.W)), proto.Uint32(uint32(img.H))
			prep = func(ctx context.Context) { b.uploadLinkImage(ctx, cli, e, img) }
		}
	}
	msg = &waE2E.Message{ExtendedTextMessage: e}
	if d.MentionAdmins || d.MentionChat != "" || len(d.GroupNames) > 0 {
		msg = &waE2E.Message{GroupMentionedMessage: &waE2E.FutureProofMessage{Message: msg}}
	}
	return msg, prep
}

// quote makes a message sent to chatID a reply to r: it fills in ci and
// returns the quote the message shows.
func (b *Backend) quote(chatID string, r *model.Message, ci *waE2E.ContextInfo) *model.Quote {
	sender := b.senderOf(r)
	ci.StanzaID = proto.String(r.ID)
	ci.Participant = proto.String(sender.String())
	ci.QuotedMessage = b.quotedMessage(b.ctx, r.ChatID, r.ID)
	if r.ChatID != chatID {
		// "Reply privately" quotes a group message in a one-to-one chat.
		ci.RemoteJID = proto.String(r.ChatID)
	}
	if r.Whole != nil && r.Album != "" {
		// The album is named by its own message, which isn't stored.
		ci.StanzaID = proto.String(r.Album)
		ci.QuotedMessage = &waE2E.Message{AlbumMessage: albumOfSize(r.Whole.Photos, r.Whole.Videos)}
		q := &model.Quote{ID: r.Album, SenderID: sender.String(), Album: true}
		q.Text, q.Media = r.Whole.Text()
		return q
	}
	q := &model.Quote{ID: r.ID, SenderID: sender.String(), Text: r.Text, Media: r.Media, Round: r.Round,
		Status: r.ChatID == statusChat}
	// Store the raw quoted text, not the display text with resolved names.
	if raw, ok := b.store.message(b.ctx, r.ChatID, r.ID); ok {
		q.Text = raw.Text
	}
	if r.Kind == model.KindViewOnce {
		q.Text, q.ViewOnce = "", true
	}
	return q
}

// storeAndSend stores an outgoing message as pending, sends it in the
// background and returns it.
//
// If the server rejects msg, the fallbacks are sent in turn instead.
func (b *Backend) storeAndSend(jid types.JID, sm storedMsg, msg *waE2E.Message, fallbacks ...*waE2E.Message) *model.Message {
	return b.storeAndSendAfter(jid, sm, msg, fallbacks, nil)
}

// storeAndSendAfter is storeAndSend that first runs prep, if not nil, on
// the sending goroutine: an upload that fills in msg.
func (b *Backend) storeAndSendAfter(jid types.JID, sm storedMsg, msg *waE2E.Message, fallbacks []*waE2E.Message, prep func(context.Context)) *model.Message {
	sm.rawPayload = marshal(msg)
	ctx, chatID, m := b.ctx, sm.ChatID, sm.Message
	if err := b.store.ensureChat(ctx, b.db, chatID, jid.Server == types.GroupServer, ""); err != nil {
		b.log.Errorf("store chat %s: %v", chatID, err)
	}
	if err := b.store.putMessage(ctx, b.db, sm); err != nil {
		b.log.Errorf("store outgoing message: %v", err)
	}
	b.emitChat(chatID)
	b.sendAsyncPrep(chatID, jid, m.ID, msg, fallbacks, prep)
	if r, ok := b.store.message(ctx, chatID, m.ID); ok {
		return b.resolve(ctx, r, jid.Server == types.GroupServer)
	}
	cp := *m
	return &cp
}

// sendAsync sends msg in the background and marks it sent when done.
func (b *Backend) sendAsync(chatID string, jid types.JID, id string, msg *waE2E.Message) {
	b.sendAsyncOr(chatID, jid, id, msg)
}

// sendAsyncOr is sendAsync that sends the fallbacks in turn instead when
// the server rejects msg.
func (b *Backend) sendAsyncOr(chatID string, jid types.JID, id string, msg *waE2E.Message, fallbacks ...*waE2E.Message) {
	b.sendAsyncPrep(chatID, jid, id, msg, fallbacks, nil)
}

// sendAsyncPrep is sendAsyncOr that runs prep, if not nil, before sending.
func (b *Backend) sendAsyncPrep(chatID string, jid types.JID, id string, msg *waE2E.Message, fallbacks []*waE2E.Message, prep func(context.Context)) {
	b.sendAsyncExtra(chatID, jid, id, msg, fallbacks, prep, "")
}

// sendAsyncExtra is sendAsyncPrep for a channel's post of a file uploaded
// under mediaHandle.
func (b *Backend) sendAsyncExtra(chatID string, jid types.JID, id string, msg *waE2E.Message, fallbacks []*waE2E.Message, prep func(context.Context), mediaHandle string) {
	b.sendAsyncThen(b.client(), chatID, jid, id, msg, fallbacks, prep, whatsmeow.SendRequestExtra{MediaHandle: mediaHandle}, nil)
}

// sendAsyncThen is sendAsyncExtra through cli, the client the work began
// with (another account may be linked by now), that calls sent once the
// message went.
func (b *Backend) sendAsyncThen(cli *whatsmeow.Client, chatID string, jid types.JID, id string, msg *waE2E.Message, fallbacks []*waE2E.Message, prep func(context.Context), extra whatsmeow.SendRequestExtra, sent func()) {
	done := b.out.going(chatID, id)
	go func() {
		var err error
		defer func() { done(err) }()
		if prep != nil {
			prep(b.ctx)
		}
		if err = b.store.setRawPayload(b.ctx, chatID, id, msg); err != nil {
			b.sendFailed(chatID, id, "Couldn't store the message payload.")
			return
		}
		extra.ID = id
		var resp whatsmeow.SendResponse
		resp, err = b.sendMessage(b.ctx, cli, jid, msg, extra)
		// SendMessage can add a message secret and other protocol metadata.
		_ = b.store.setRawPayload(b.ctx, chatID, id, msg)
		for _, fallback := range fallbacks {
			if err == nil {
				break
			}
			b.log.Warnf("send to %s: %v; sending the fallback", chatID, err)
			resp, err = b.sendMessage(b.ctx, cli, jid, fallback, whatsmeow.SendRequestExtra{ID: id})
			if err == nil {
				_ = b.store.setRawPayload(b.ctx, chatID, id, fallback)
			}
		}
		if err != nil {
			b.log.Errorf("send to %s: %v", chatID, err)
			b.sendFailed(chatID, id, "Couldn't send the message.")
			return
		}
		r := model.Sent
		if b.isMeID(chatID) {
			r = model.Read // nobody else to read it
		}
		if resp.ServerID != 0 && jid.Server == types.NewsletterServer {
			// A post in your channel: reactions to it go by this ID.
			_ = b.store.putPost(b.ctx, chatID, id, resp.ServerID, nil)
		}
		_ = b.store.setReceipt(b.ctx, chatID, []string{id}, r)
		b.emit(model.ReceiptEvent{ChatID: chatID, IDs: []string{id}, Receipt: r})
		b.serverTime(chatID, id, resp.Timestamp)
		if sent != nil {
			sent()
		}
	}()
}

// serverTime gives a sent message the time the server took it at, which
// is what the others see and what their messages carry, so it sorts among
// theirs. Our own clock can be seconds off, and within a second ours had
// milliseconds theirs lack. The skew is kept for the next sends.
func (b *Backend) serverTime(chatID, id string, at time.Time) {
	if at.IsZero() {
		return
	}
	b.serverSkew.Store(at.Unix() - b.now().Unix())
	changed, err := b.store.setTime(b.ctx, chatID, id, at)
	if err != nil {
		b.log.Warnf("set the server time of %s: %v", id, err)
	}
	if changed {
		b.emitMessage(chatID, id)
	}
}

// sendFailed marks a pending message failed, so it stops showing a clock,
// and says so.
func (b *Backend) sendFailed(chatID, id, notice string) {
	if err := b.store.setFailed(b.ctx, chatID, id); err != nil {
		b.log.Errorf("mark %s failed: %v", id, err)
	}
	b.emit(model.ReceiptEvent{ChatID: chatID, IDs: []string{id}, Receipt: model.Failed})
	b.emit(model.NoticeEvent{Text: notice})
}

// sendCopy sends an existing message's content to another chat, as a
// sticker/forward, and stores the copy. A sticker can reply to a message.
func (b *Backend) sendCopy(src *model.Message, chatID string, forwarded bool, reply *model.Message) bool {
	ctx := b.ctx
	cli := b.client()
	jid, err := types.ParseJID(chatID)
	if err != nil || cli == nil {
		return false
	}
	var msg *waE2E.Message
	media, blob, _ := b.store.mediaBlob(ctx, src.ChatID, src.ID)
	raw, ok := b.store.message(ctx, src.ChatID, src.ID)
	if src.ChatID == stickerChat {
		raw, ok = rawMsg{Message: &model.Message{Kind: model.KindSticker, Media: model.MediaSticker}}, true
	}
	if src.ChatID == statusChat {
		// A status update forwarded from the viewer: its text or caption
		// and its media, as WhatsApp Web's Forward sends one.
		var txt string
		if b.store.db.QueryRowContext(ctx, `SELECT text FROM wz_status WHERE id = ?`, src.ID).Scan(&txt) == nil {
			raw, ok = rawMsg{Message: &model.Message{Text: txt, Media: media}}, true
		}
	}
	if !ok {
		return false
	}
	if len(blob) > 0 {
		msg = mediaMessage(media, blob)
		if msg != nil && raw.Round {
			asVideoNote(msg)
		}
		if msg != nil {
			nameCaption(msg, raw.mentions)
		}
	}
	// A copy goes without the mentions, whose "@<group JID>" means nothing
	// without them.
	text := namedGroupMentions(raw.Text, raw.mentions)
	var ci *waE2E.ContextInfo
	if forwarded {
		// Each forward adds one to the score, which says "Forwarded many
		// times" from manyForwards on.
		ci = &waE2E.ContextInfo{IsForwarded: proto.Bool(true), ForwardingScore: proto.Uint32(raw.fwdScore + 1)}
		if f := b.forwardedFrom(ctx, &raw, jid); f != nil {
			// The bubble names the channel and offers to view it.
			ci.ForwardedNewsletterMessageInfo = f
			ci.ForwardOrigin = waE2E.ContextInfo_UNKNOWN.Enum()
		}
	}
	if reply != nil {
		if ci == nil {
			ci = &waE2E.ContextInfo{}
		}
		b.quote(chatID, reply, ci)
	}
	if msg == nil && raw.Kind != model.KindDeleted {
		msg = cardMessage(raw.Message)
	}
	switch {
	case msg != nil:
		setContext(msg, ci)
		if srcJID, _ := types.ParseJID(src.ChatID); isChannel(srcJID) || isChannel(jid) {
			// Only the sticker's file is uploaded again below.
			dropSound(msg)
		}
		b.markPremium(msg.GetStickerMessage())
	case raw.Media != model.MediaNone || raw.Kind == model.KindDeleted || raw.Text == "":
		return false // media we can't resend
	default:
		e := &waE2E.ExtendedTextMessage{Text: proto.String(text), ContextInfo: ci}
		if raw.Link.Shown(raw.Text) {
			addLink(e, raw.Link, raw.Thumb)
			if media == model.MediaNone {
				copyLinkImage(e, blob)
			}
		}
		msg = &waE2E.Message{ExtendedTextMessage: e}
	}
	m := &model.Message{
		ID: cli.GenerateMessageID(), ChatID: chatID, FromMe: true, Time: b.sendTime(), Receipt: model.Pending,
		Kind: raw.Kind, Media: raw.Media, Text: text,
	}
	part := mediaPart(msg)
	msg = wrapSound(msg)
	sm := storedMsg{Message: m, rawPayload: marshal(msg)}
	if err := b.store.putMessage(ctx, b.db, sm); err != nil {
		b.log.Errorf("store forwarded message: %v", err)
	}
	// The picture is already on disk; share it with the copy.
	if data, err := os.ReadFile(b.mediaPath(src.ChatID, src.ID)); err == nil {
		_ = os.WriteFile(b.mediaPath(chatID, m.ID), data, 0o600)
	}
	if data, err := os.ReadFile(b.soundPath(src.ChatID, src.ID)); err == nil && hasSound(msg) {
		keepSound(data, b.soundPath(chatID, m.ID))
	}
	srcJID, _ := types.ParseJID(src.ChatID)
	if len(blob) > 0 && part != nil && (isChannel(srcJID) || isChannel(jid)) {
		// A channel's files aren't encrypted and a chat's are: the copy
		// needs the file uploaded again, the way its new chat takes it.
		id := m.ID
		done := b.doing(m)
		go func() {
			var err error
			defer func() { done(err) }()
			t := b.beginTransfer(chatID, id, true)
			local, _ := os.ReadFile(b.mediaPath(chatID, id))
			var handle string
			handle, err = b.reupload(t.context(ctx), cli, part, isChannel(jid), local)
			if t.end() {
				b.takeBack(chatID, id)
				err = errTakenBack
				return
			}
			if err != nil {
				b.log.Warnf("upload the copy of %s again: %v", src.ID, err)
				b.sendFailed(chatID, id, "Couldn't send the file.")
				return
			}
			if e := msg.GetStickerMessage(); e != nil && isChannel(jid) {
				b.log.Infof("post sticker %s to %s: %dx%d %s, %d bytes, %s, handle %q", id, chatID, e.GetWidth(), e.GetHeight(),
					e.GetMimetype(), e.GetFileLength(), e.GetURL(), handle)
			}
			b.sendAsyncExtra(chatID, jid, id, msg, nil, nil, handle)
		}()
	} else {
		b.sendAsync(chatID, jid, m.ID, msg)
	}
	if r, ok := b.store.message(ctx, chatID, m.ID); ok {
		b.emit(model.MessageEvent{Msg: b.resolve(ctx, r, jid.Server == types.GroupServer)})
	}
	b.emitChat(chatID)
	return true
}

// mediaPart returns the part of m that names its file, or nil.
func mediaPart(m *waE2E.Message) whatsmeow.DownloadableMessage {
	switch {
	case m == nil:
	case m.ImageMessage != nil:
		return m.ImageMessage
	case m.VideoMessage != nil:
		return m.VideoMessage
	case m.PtvMessage != nil:
		return m.PtvMessage
	case m.AudioMessage != nil:
		return m.AudioMessage
	case m.DocumentMessage != nil:
		return m.DocumentMessage
	case m.StickerMessage != nil:
		return m.StickerMessage
	}
	return nil
}

// reupload uploads the file part names again, for a channel (as it is)
// or a chat (encrypted), and points part at the new upload: local, the
// copy on disk, when it's that file, or else what part's link downloads
// (a recent or favourite sticker's link has often expired). It returns
// the upload's handle, which a channel's post names.
func (b *Backend) reupload(ctx context.Context, cli *whatsmeow.Client, part whatsmeow.DownloadableMessage, channel bool, local []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	data := local
	var err error
	if sum := sha256.Sum256(local); len(local) == 0 || !bytes.Equal(sum[:], part.GetFileSHA256()) {
		if data, err = cli.Download(ctx, part); err != nil {
			return "", err
		}
	}
	var res whatsmeow.UploadResponse
	if mt := whatsmeow.GetMediaType(part); channel {
		res, err = cli.UploadNewsletter(ctx, data, mt)
	} else {
		res, err = cli.Upload(ctx, data, mt)
	}
	if err != nil {
		return "", err
	}
	if pm, ok := part.(proto.Message); ok {
		if channel {
			channelUploaded(pm, res, data)
		} else {
			uploaded(pm, res)
		}
	}
	return res.Handle, nil
}

// Forward implements model.Backend.
func (b *Backend) Forward(msgs []*model.Message, chatIDs []string) {
	if b.connected() == nil {
		return
	}
	skipped := 0
	for _, c := range chatIDs {
		for _, m := range msgs {
			if !b.sendCopy(m, c, true, nil) {
				skipped++
			}
		}
	}
	if skipped > 0 {
		b.emit(model.NoticeEvent{Text: "Some messages couldn't be forwarded."})
	}
}

// SendSticker implements model.Backend. The sticker becomes a recent one.
func (b *Backend) SendSticker(chatID string, sticker, reply *model.Message) {
	if sticker.ChatID == stickerChat && strings.HasPrefix(sticker.ID, encStickerPrefix) {
		// Its plaintext hash, which a sent sticker carries, is known only
		// once it has downloaded and been re-keyed (rehashSticker).
		b.emit(model.NoticeEvent{Text: "This sticker is still loading."})
		return
	}
	// The client and the account first, before the sticker's file is read:
	// a logout and another account linked meanwhile sends nothing of it.
	cli, wipes := b.connected(), b.wipes.Load()
	if e, data, loading := b.stickerUpload(sticker); loading || e != nil {
		// Uploaded as it's sent (sendStickerData), after which it's a
		// recent sticker with a link of its own.
		jid, err := types.ParseJID(chatID)
		switch {
		case cli == nil || err != nil:
		case loading:
			b.emit(model.NoticeEvent{Text: "This sticker is still loading."})
		default:
			if m := b.sendStickerData(chatID, jid, cli, data, nil, e, reply, wipes); m != nil {
				b.emit(model.MessageEvent{Msg: m})
			}
		}
		return
	}
	if b.connected() == nil || !b.sendCopy(sticker, chatID, false, reply) {
		return
	}
	if _, blob, err := b.store.mediaBlob(b.ctx, sticker.ChatID, sticker.ID); err == nil {
		b.recentSticker(blob, time.Now(), sticker.ChatID, sticker.ID)
	}
}

// React implements model.Backend.
func (b *Backend) React(m *model.Message, emoji string) {
	cli := b.connected()
	jid, err := types.ParseJID(m.ChatID)
	if cli == nil || err != nil {
		b.doing(m)(errNotConnected)
		return
	}
	if isChannel(jid) {
		b.reactChannel(cli, jid, m, emoji)
		return
	}
	_ = b.store.putReaction(b.ctx, b.db, m.ChatID, m.ID, reaction{who: meVoter, ts: b.sendTime().UnixMilli(), emoji: emoji})
	b.emitMessage(m.ChatID, m.ID)
	// A whole album is reacted to by its own message's ID, as phones do;
	// its reactions show on its first picture (albumTarget). Taking one
	// back from that picture goes to both, since either may hold it.
	targets := []string{m.ID}
	if m.Album != "" && (m.Whole != nil || emoji == "" && b.albumTarget(b.ctx, m.ChatID, m.Album) == m.ID) {
		targets = []string{m.Album}
		if emoji == "" {
			targets = append(targets, m.ID)
		}
	}
	for _, id := range targets {
		b.sendReaction(cli, jid, m, id, emoji)
	}
}

// sendReaction sends emoji as your reaction to message id of m's chat,
// sent by m's sender.
func (b *Backend) sendReaction(cli *whatsmeow.Client, jid types.JID, m *model.Message, id, emoji string) {
	msg := cli.BuildReaction(jid, b.senderOf(m), id, emoji)
	done := b.doing(m)
	go func() {
		var extra whatsmeow.SendRequestExtra
		if b.store.announces(b.ctx, m.ChatID) {
			msg = b.encryptReaction(b.ctx, cli, jid, m, msg)
			if msg.GetEncReactionMessage() != nil {
				// With Meta, hypermeow sends it to announcements as your LID.
				extra.Meta = &types.MsgMetaInfo{DeprecatedLIDSession: proto.Bool(false)}
			}
		}
		_, err := b.sendMessage(b.ctx, cli, jid, msg, extra)
		if err != nil {
			b.log.Warnf("react in %s: %v", m.ChatID, err)
			b.emit(model.NoticeEvent{Text: "Couldn't send the reaction."})
		}
		done(err)
	}()
}

// emitMessage re-reads a message and sends it to the UI.
func (b *Backend) emitMessage(chatID, id string) {
	if r, ok := b.store.message(b.ctx, chatID, id); ok {
		j, _ := types.ParseJID(chatID)
		b.emit(model.MessageEvent{Msg: b.resolve(b.ctx, r, j.Server == types.GroupServer)})
	}
}

// messageKey returns the key of a stored message and its chat JID.
func (b *Backend) messageKey(m *model.Message) (types.JID, *waCommon.MessageKey) {
	jid, _ := types.ParseJID(m.ChatID)
	return jid, b.client().BuildMessageKey(jid, b.senderOf(m), m.ID)
}

// Delete implements model.Backend.
func (b *Backend) Delete(m *model.Message, forEveryone bool) {
	cli := b.connected()
	if cli == nil {
		b.doing(m)(errNotConnected)
		return
	}
	ctx := b.ctx
	jid, _ := types.ParseJID(m.ChatID)
	if forEveryone {
		sender, by := types.EmptyJID, ""
		if !m.FromMe {
			sender = b.senderOf(m) // as a group admin
			by = b.ownJID(m.ChatID).String()
		}
		// One that never went isn't kept: nobody else has it.
		keep := m.Receipt != model.Failed && b.Pref(model.PrefKeepDeleted) == "on"
		if keep {
			_ = b.store.markRevoked(ctx, m.ChatID, m.ID, b.now(), by)
		} else {
			_ = b.store.markDeleted(ctx, m.ChatID, m.ID, by)
		}
		b.emitMessage(m.ChatID, m.ID)
		b.emitChat(m.ChatID)
		done := b.doing(m)
		go func() {
			_, err := b.sendMessage(ctx, cli, jid, cli.BuildRevoke(jid, sender, m.ID))
			defer done(err)
			if err != nil {
				b.log.Warnf("revoke in %s: %v", m.ChatID, err)
				b.emit(model.NoticeEvent{Text: "Couldn't delete the message for everyone."})
				if keep { // it's still there, and can be deleted again
					_ = b.store.unmarkRevoked(ctx, m.ChatID, m.ID)
					b.emitMessage(m.ChatID, m.ID)
					b.emitChat(m.ChatID)
				}
			}
		}()
		return
	}
	_ = b.store.deleteMessage(ctx, m.ChatID, m.ID)
	b.emit(model.DeletedEvent{ChatID: m.ChatID, IDs: []string{m.ID}})
	b.emitChat(m.ChatID)
	participant := "0"
	if !m.FromMe && jid.Server == types.GroupServer {
		participant = b.senderOf(m).String()
	}
	patch := appstate.PatchInfo{
		Type: appstate.WAPatchRegularHigh,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexDeleteMessageForMe, jid.String(), m.ID, fromMeFlag(m.FromMe), participant},
			Version: 3,
			Value: &waSyncAction.SyncActionValue{DeleteMessageForMeAction: &waSyncAction.DeleteMessageForMeAction{
				DeleteMedia:      proto.Bool(true),
				MessageTimestamp: proto.Int64(m.Time.Unix()),
			}},
		}},
	}
	b.sendAppState(patch)
}

func fromMeFlag(fromMe bool) string {
	if fromMe {
		return "1"
	}
	return "0"
}

// sendAppState sends a patch in the background.
func (b *Backend) sendAppState(patch appstate.PatchInfo) {
	cli := b.client()
	go b.sendAppStateNow(cli, patch)
}

// sendAppStateNow sends a patch and waits for it, so several patches go
// one after the other.
func (b *Backend) sendAppStateNow(cli *whatsmeow.Client, patch appstate.PatchInfo) {
	if err := cli.SendAppState(b.ctx, patch); err != nil {
		b.log.Warnf("send app state %s: %v", patch.Type, err)
		if errors.Is(err, appstate.ErrMismatchingLTHash) {
			// requestAppStateRecovery is on it (AppStateSyncError).
			b.emit(model.NoticeEvent{Text: "Your phone is repairing sync. Try again in a minute."})
			return
		}
		b.emit(model.NoticeEvent{Text: "Couldn't sync the change to your phone."})
	}
}

// Star implements model.Backend.
func (b *Backend) Star(m *model.Message, starred bool) {
	cli := b.connected()
	if cli == nil {
		return
	}
	_ = b.store.setMessageFlag(b.ctx, m.ChatID, m.ID, "starred", starred)
	b.emitMessage(m.ChatID, m.ID)
	jid, _ := types.ParseJID(m.ChatID)
	sender := jid // "0" in the index: one-to-one chats and your own messages
	if jid.Server == types.GroupServer && !m.FromMe {
		sender = b.senderOf(m)
	}
	b.sendAppState(appstate.BuildStar(jid, sender, m.ID, m.FromMe, starred))
}

// OpenedViewOnce implements model.Backend. Only this computer hears of
// it: the phone keeps its own view once messages.
func (b *Backend) OpenedViewOnce(m *model.Message) {
	_ = b.store.setMessageFlag(b.ctx, m.ChatID, m.ID, "opened", true)
	b.emitMessage(m.ChatID, m.ID)
	b.zapPlayed(m)
}

// PinMessage implements model.Backend.
func (b *Backend) PinMessage(m *model.Message, d time.Duration) {
	pinned := d != 0
	forever := d < 0 // model.PinForever: no duration, no end
	if forever {
		d = 0
	}
	cli := b.connected()
	if cli == nil {
		b.doing(m)(errNotConnected)
		return
	}
	ctx := b.ctx
	now := b.sendTime()
	until := now.Add(d).Unix()
	if forever {
		until = 0
	}
	jid, key := b.messageKey(m)
	if m.Whole != nil && m.Album != "" {
		// A whole album is pinned by its own message's ID, as phones do;
		// the pin shows on its first picture (albumTarget).
		key.ID = proto.String(m.Album)
	}
	typ := waE2E.PinInChatMessage_PIN_FOR_ALL
	if !pinned {
		typ = waE2E.PinInChatMessage_UNPIN_FOR_ALL
	}
	msg := &waE2E.Message{
		PinInChatMessage: &waE2E.PinInChatMessage{
			Key: key, Type: typ.Enum(), SenderTimestampMS: proto.Int64(now.UnixMilli()),
		},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageAddOnDurationInSecs: proto.Uint32(uint32(d / time.Second)),
		},
	}
	if err := b.store.setPin(ctx, b.db, m.ChatID, m.ID, pinned, now.UnixMilli(), until); err != nil {
		b.log.Warnf("pin %s in %s: %v", m.ID, m.ChatID, err)
	}
	b.emitAllMessages(m.ChatID)
	done := b.doing(m)
	go func() {
		_, err := b.sendMessage(ctx, cli, jid, msg)
		if err != nil {
			b.log.Warnf("pin in %s: %v", m.ChatID, err)
			b.emit(model.NoticeEvent{Text: "Couldn't pin the message."})
		}
		done(err)
	}()
}

// KeepInChat implements model.Backend.
func (b *Backend) KeepInChat(m *model.Message, keep bool) {
	cli := b.connected()
	if cli == nil {
		b.doing(m)(errNotConnected)
		return
	}
	ctx := b.ctx
	jid, key := b.messageKey(m)
	typ := waE2E.KeepType_KEEP_FOR_ALL
	if !keep {
		typ = waE2E.KeepType_UNDO_KEEP_FOR_ALL
	}
	msg := &waE2E.Message{KeepInChatMessage: &waE2E.KeepInChatMessage{
		Key: key, KeepType: typ.Enum(), TimestampMS: proto.Int64(time.Now().UnixMilli()),
	}}
	_ = b.store.setMessageFlag(ctx, m.ChatID, m.ID, "kept", keep)
	b.emitMessage(m.ChatID, m.ID)
	done := b.doing(m)
	go func() {
		_, err := b.sendMessage(ctx, cli, jid, msg)
		defer done(err)
		if err != nil {
			b.log.Warnf("keep in %s: %v", m.ChatID, err)
			_ = b.store.setMessageFlag(ctx, m.ChatID, m.ID, "kept", !keep)
			b.emitMessage(m.ChatID, m.ID)
			text := "Couldn't keep the message."
			if !keep {
				text = "Couldn't unkeep the message."
			}
			b.emit(model.NoticeEvent{Text: text})
		}
	}()
}

// emitAllMessages asks the UI to reload an open chat.
func (b *Backend) emitAllMessages(chatID string) {
	b.emit(model.DeletedEvent{ChatID: chatID})
}

// SaveMedia implements model.Backend. Several (an album's pictures) are
// saved one after the other, and one notice reports them all.
func (b *Backend) SaveMedia(ms ...*model.Message) {
	go func() {
		var saved []string
		problem := ""
		for _, m := range ms {
			path, p := b.saveMedia(m)
			if path != "" {
				saved = append(saved, path)
			} else if p != "" && problem == "" {
				problem = p
			}
		}
		switch {
		case len(saved) == 1 && problem == "":
			b.emit(model.NoticeEvent{Text: "Saved to " + saved[0]})
		case len(saved) > 1 && problem == "":
			b.emit(model.NoticeEvent{Text: fmt.Sprintf("Saved %d files to %s", len(saved), filepath.Dir(saved[0]))})
		case len(saved) > 0:
			b.emit(model.NoticeEvent{Text: fmt.Sprintf("Saved %d of %d files to %s. %s", len(saved), len(ms),
				filepath.Dir(saved[0]), problem)})
		case problem != "":
			b.emit(model.NoticeEvent{Text: problem})
		}
	}()
}

// saveMedia saves m's picture or file to the Downloads folder, getting it
// first when it isn't on this computer, and returns where, or else what
// went wrong ("" when its download was canceled).
func (b *Backend) saveMedia(m *model.Message) (path, problem string) {
	ctx := b.ctx
	data, err := os.ReadFile(b.mediaPath(m.ChatID, m.ID))
	if err != nil {
		data, err = os.ReadFile(b.mediaFilePath(m))
	}
	media, blob, _ := b.store.mediaBlob(ctx, m.ChatID, m.ID)
	if err != nil {
		dl := mediaMessage(media, blob)
		cli := b.client()
		if dl == nil || cli == nil || !cli.IsConnected() {
			return "", "This media isn't available."
		}
		t := b.beginTransfer(m.ChatID, m.ID, false)
		defer t.end()
		dctx, cancel := context.WithTimeout(t.context(ctx), 5*time.Minute)
		defer cancel()
		if data, err = cli.DownloadAny(dctx, dl); t.canceled() {
			return "", ""
		} else if err != nil {
			b.log.Infof("download for saving %s: %v", m.ID, err)
			return "", "Couldn't download the media."
		}
	}
	path, err = saveDownload(fileName(m, media, blob), data)
	if err != nil {
		return "", "Couldn't save the file: " + err.Error()
	}
	return path, ""
}

// openFile opens a file with the system's default app for its type.
func openFile(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap the process
	return nil
}

// fileName picks a name for a saved attachment.
func fileName(m *model.Message, media model.Media, blob []byte) string {
	stamp := m.Time.Format("2006-01-02 at 15.04.05")
	switch media {
	case model.MediaDocument:
		var d waE2E.DocumentMessage
		if proto.Unmarshal(blob, &d) == nil && d.GetFileName() != "" {
			return d.GetFileName()
		}
		return "WhatsApp Document " + stamp
	case model.MediaVideo, model.MediaGIF:
		return "WhatsApp Video " + stamp + ".mp4"
	case model.MediaVoice:
		return "WhatsApp Voice " + stamp + ".ogg"
	case model.MediaAudio:
		return "WhatsApp Audio " + stamp + mediaExt(m)
	case model.MediaSticker:
		return "WhatsApp Sticker " + stamp + ".webp"
	}
	return "WhatsApp Image " + stamp + ".jpg"
}

// saveDownload writes data into the Downloads folder without overwriting.
func saveDownload(name string, data []byte) (string, error) {
	f, err := createDownload(name)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return f.Name(), err
}

// createDownload creates a new file in the Downloads folder, numbering the
// name ("file (1).txt") rather than overwriting one.
func createDownload(name string) (*os.File, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 || isBidiFormatRune(r) {
			return '_'
		}
		return r
	}, name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	path := filepath.Join(dir, name)
	for i := 1; ; i++ {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			path = filepath.Join(dir, base+" ("+itoa(i)+")"+ext)
			continue
		}
		return f, err
	}
}

func isBidiFormatRune(r rune) bool {
	return r == 0x061C || r == 0x200E || r == 0x200F ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var s []byte
	for ; n > 0; n /= 10 {
		s = append([]byte{byte('0' + n%10)}, s...)
	}
	return string(s)
}

// lastKey returns the timestamp and key of a chat's newest message, which
// archive, read and delete patches refer to. System messages don't count:
// the ones made from live changes have IDs of the app's own.
func (b *Backend) lastKey(chatID string) (time.Time, *waCommon.MessageKey) {
	row := b.db.QueryRowContext(b.ctx, `SELECT `+msgColumns+` FROM wz_messages WHERE chat = ? AND kind != ?
		ORDER BY ts DESC, rowid DESC LIMIT 1`, chatID, int(model.KindSystem))
	last, err := scanMessage(row)
	if err != nil {
		return time.Time{}, nil
	}
	_, key := b.messageKey(last.Message)
	return last.Time, key
}

// chatAction applies a chat setting locally, shows it, and syncs it.
func (b *Backend) chatAction(chatID, field string, v any, patch func(types.JID) appstate.PatchInfo) {
	jid, err := types.ParseJID(chatID)
	if err != nil {
		return
	}
	if err := b.store.setField(b.ctx, chatID, field, v); err != nil {
		b.log.Warnf("set %s of %s: %v", field, chatID, err)
	}
	b.emitChat(chatID)
	if patch != nil && b.connected() != nil {
		b.sendAppState(patch(jid))
	}
}

func (b *Backend) SetArchived(chatID string, archived bool) {
	ts, key := b.lastKey(chatID)
	if archived {
		_ = b.store.setField(b.ctx, chatID, "pinned", 0) // archiving unpins
	}
	b.chatAction(chatID, "archived", boolInt(archived), func(j types.JID) appstate.PatchInfo {
		return appstate.BuildArchive(j, archived, ts, key)
	})
}

func (b *Backend) SetMuted(chatID string, muted bool, d time.Duration) {
	v := int64(0)
	var end *int64
	switch {
	case muted && d > 0:
		v = time.Now().Add(d).Unix()
		end = proto.Int64(v * 1000) // milliseconds
	case muted:
		v = -1
	}
	all := false
	if rc, ok := b.store.chat(b.ctx, chatID); ok && rc.Chat != nil {
		all = rc.MuteAll
	}
	b.chatAction(chatID, "muted_until", v, func(j types.JID) appstate.PatchInfo {
		return mutePatch(j, muted, end, all)
	})
}

// SetMuteAll implements model.Backend: "Mute @all mentions", which rides
// on the chat's mute action with the mute as it is.
func (b *Backend) SetMuteAll(chatID string, on bool) {
	muted, end := false, (*int64)(nil)
	if rc, ok := b.store.chat(b.ctx, chatID); ok && rc.Chat != nil && rc.Muted {
		muted = true
		if !rc.MuteUntil.IsZero() {
			end = proto.Int64(rc.MuteUntil.UnixMilli())
		}
	}
	v := int64(0)
	if on {
		v = -1
	}
	b.chatAction(chatID, "mute_all", v, func(j types.JID) appstate.PatchInfo {
		return mutePatch(j, muted, end, on)
	})
}

// mutePatch is a chat's mute action, with its "Mute @all mentions".
func mutePatch(j types.JID, muted bool, end *int64, all bool) appstate.PatchInfo {
	p := appstate.BuildMuteAbs(j, muted, end)
	if all {
		p.Mutations[0].Value.MuteAction.MuteEveryoneMentionEndTimestamp = proto.Int64(-1)
	}
	return p
}

func (b *Backend) SetPinned(chatID string, pinned bool) {
	v := int64(0)
	if pinned {
		v = time.Now().Unix()
	}
	b.chatAction(chatID, "pinned", v, func(j types.JID) appstate.PatchInfo {
		return appstate.BuildPin(j, pinned)
	})
}

func (b *Backend) SetUnread(chatID string, unread bool) {
	v := 0
	if unread {
		v = -1
	}
	ts, key := b.lastKey(chatID)
	b.chatAction(chatID, "unread", v, func(j types.JID) appstate.PatchInfo {
		return appstate.BuildMarkChatAsRead(j, !unread, ts, key)
	})
}

// SetFavorite implements model.Backend. Favourites sync through the
// predefined Favourites list when the phone has created it.
func (b *Backend) SetFavorite(chatID string, favorite bool) {
	fav := b.store.meta(b.ctx, "favorites_list")
	var patch func(types.JID) appstate.PatchInfo
	if fav != "" {
		patch = func(j types.JID) appstate.PatchInfo { return appstate.BuildLabelChat(j, fav, favorite) }
	}
	b.chatAction(chatID, "favorite", boolInt(favorite), patch)
}

// Lists implements model.Backend.
func (b *Backend) Lists() []*model.ChatList {
	ls, err := b.store.lists(b.ctx)
	if err != nil {
		b.log.Warnf("load lists: %v", err)
	}
	return ls
}

func (b *Backend) SetInList(chatID, listID string, in bool) {
	if err := b.store.setInList(b.ctx, listID, chatID, in); err != nil {
		b.log.Warnf("set list of %s: %v", chatID, err)
	}
	jid, err := types.ParseJID(chatID)
	if err == nil && b.connected() != nil {
		b.sendAppState(appstate.BuildLabelChat(jid, listID, in))
	}
	b.emitChat(chatID)
	b.emit(model.ListsEvent{})
}

// CreateList implements model.Backend. The list syncs to the phone as a
// custom label, numbered after the highest label known.
func (b *Backend) CreateList(name string, chats []string) {
	cli := b.connected()
	if cli == nil {
		return
	}
	ctx := b.ctx
	id, order, err := b.store.nextList(ctx)
	if err != nil {
		b.log.Warnf("new list: %v", err)
		return
	}
	if err := b.store.putList(ctx, id, name, true, false, order); err != nil {
		b.log.Warnf("store list %s: %v", id, err)
		return
	}
	var jids []types.JID
	for _, c := range chats {
		j, err := types.ParseJID(c)
		if err != nil {
			continue
		}
		_ = b.store.setInList(ctx, id, c, true)
		jids = append(jids, j)
	}
	b.emit(model.ListsEvent{})
	go func() {
		listType := waSyncAction.LabelEditAction_CUSTOM
		b.sendAppStateNow(cli, appstate.PatchInfo{
			Type: appstate.WAPatchRegular,
			Mutations: []appstate.MutationInfo{{
				Index:   []string{appstate.IndexLabelEdit, id},
				Version: 3,
				Value: &waSyncAction.SyncActionValue{LabelEditAction: &waSyncAction.LabelEditAction{
					Name:       proto.String(name),
					Color:      proto.Int32(int32(order % 20)),
					Deleted:    proto.Bool(false),
					OrderIndex: proto.Int32(int32(order)),
					IsActive:   proto.Bool(true),
					Type:       &listType,
				}},
			}},
		})
		for _, j := range jids {
			b.sendAppStateNow(cli, appstate.BuildLabelChat(j, id, true))
		}
	}()
}

// ClearChat implements model.Backend.
func (b *Backend) ClearChat(chatID string, keepStarred bool) {
	jid, err := types.ParseJID(chatID)
	if err != nil {
		return
	}
	ts, key := b.lastKey(chatID)
	_ = b.store.clearChat(b.ctx, chatID, 0, keepStarred)
	b.emit(model.DeletedEvent{ChatID: chatID})
	b.emitChat(chatID)
	if b.connected() == nil {
		return
	}
	if ts.IsZero() {
		ts = time.Now()
	}
	b.sendAppState(appstate.PatchInfo{
		Type: appstate.WAPatchRegularHigh,
		Mutations: []appstate.MutationInfo{{
			// The third field asks the other devices to delete starred
			// messages too, the fourth their media files.
			Index:   []string{appstate.IndexClearChat, jid.String(), boolIndex(!keepStarred), "0"},
			Version: 6,
			Value: &waSyncAction.SyncActionValue{ClearChatAction: &waSyncAction.ClearChatAction{
				MessageRange: &waSyncAction.SyncActionMessageRange{
					LastMessageTimestamp: proto.Int64(ts.Unix()),
					Messages:             messageRange(key, ts),
				},
			}},
		}},
	})
}

// boolIndex is a flag as an app state index field.
func boolIndex(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func messageRange(key *waCommon.MessageKey, ts time.Time) []*waSyncAction.SyncActionMessage {
	if key == nil {
		return nil
	}
	return []*waSyncAction.SyncActionMessage{{Key: key, Timestamp: proto.Int64(ts.Unix())}}
}

// DeleteChat implements model.Backend.
func (b *Backend) DeleteChat(chatID string) {
	jid, err := types.ParseJID(chatID)
	if err != nil {
		return
	}
	ts, key := b.lastKey(chatID)
	_ = b.store.deleteChat(b.ctx, chatID, 0)
	b.emitAllChats()
	if b.connected() != nil {
		b.sendAppState(appstate.BuildDeleteChat(jid, ts, key, true))
	}
}

// LeaveGroup implements model.Backend.
func (b *Backend) LeaveGroup(chatID string) {
	cli := b.connected()
	jid, err := types.ParseJID(chatID)
	if cli == nil || err != nil {
		return
	}
	go func() {
		if err := cli.LeaveGroup(b.ctx, jid); err != nil {
			b.log.Warnf("leave %s: %v", chatID, err)
			b.emit(model.NoticeEvent{Text: "Couldn't exit the group."})
			return
		}
		b.emit(model.NoticeEvent{Text: "You exited the group."})
	}()
}

func (b *Backend) Pref(key string) string {
	b.prefMu.Lock()
	defer b.prefMu.Unlock()
	if v, ok := b.prefs[key]; ok {
		return v
	}
	v, err := b.store.metaErr(b.ctx, "pref:"+key)
	if err != nil {
		// Not kept: the next read tries the database again.
		return v
	}
	if b.prefs == nil {
		b.prefs = make(map[string]string)
	}
	b.prefs[key] = v
	return v
}

// forgetPrefs drops the preferences kept in memory, after they were
// changed in the database by other means.
func (b *Backend) forgetPrefs() {
	b.prefMu.Lock()
	clear(b.prefs)
	b.prefMu.Unlock()
}

// storePref writes a preference and the copy kept in memory together,
// under prefMu, so no read in between sees the old value kept. After a
// failed write what's in the database stands: the next read reads it.
func (b *Backend) storePref(ctx context.Context, key, value string) error {
	b.prefMu.Lock()
	defer b.prefMu.Unlock()
	err := b.store.setMetaValue(ctx, "pref:"+key, value)
	if err != nil {
		delete(b.prefs, key)
	} else if b.prefs != nil {
		b.prefs[key] = value
	}
	return err
}

func (b *Backend) SetPref(key, value string) {
	err := b.storePref(b.ctx, key, value)
	if err != nil {
		b.log.Warnf("save pref %s: %v", key, err)
		b.emit(model.NoticeEvent{Text: "Couldn't save the setting."})
		return
	}
	if key == model.PrefStatusSharing {
		// Set here, it stands until your phone posts a newer update.
		_ = b.store.setMetaValue(b.ctx, metaStatusSharingTS, strconv.FormatInt(time.Now().Unix(), 10))
	}
	if key == model.PrefGhost {
		if value == "on" {
			b.ReportTyping("")
		}
		if cli := b.client(); cli != nil && cli.IsConnected() {
			go b.sendPresence(cli)
		}
	}
}

// Store helpers for the actions above and their app state counterparts.

func (s *msgStore) setMessageFlag(ctx context.Context, chat, id, field string, v bool) error {
	// field is always a constant from this package.
	_, err := s.db.ExecContext(ctx, `UPDATE wz_messages SET `+field+` = ? WHERE chat = ? AND id = ?`, boolInt(v), chat, id)
	return err
}

func (s *msgStore) deleteMessage(ctx context.Context, chat, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wz_messages WHERE chat = ?1 AND id = ?2;
		DELETE FROM wz_edits WHERE chat = ?1 AND id = ?2;
		DELETE FROM wz_receipts WHERE chat = ?1 AND id = ?2;
		DELETE FROM wz_votes WHERE chat = ?1 AND id = ?2;
		DELETE FROM wz_transcripts WHERE chat = ?1 AND id = ?2;
		DELETE FROM wz_translations WHERE chat = ?1 AND id = ?2;
		DELETE FROM wz_reactions WHERE chat = ?1 AND id = ?2;
		DELETE FROM wz_sticker_reacts WHERE rchat = ?1 AND parent = ?2;
		DELETE FROM wz_comments WHERE cchat = ?1 AND cparent = ?2`, chat, id)
	return err
}

// dropOrphanEdits deletes the versions, receipts, votes, transcripts, translations and reactions (sticker ones too) of
// chat ?1's messages that are gone.
const dropOrphanEdits = `DELETE FROM wz_edits WHERE chat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = wz_edits.chat AND m.id = wz_edits.id);
	DELETE FROM wz_receipts WHERE chat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = wz_receipts.chat AND m.id = wz_receipts.id);
	DELETE FROM wz_votes WHERE chat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = wz_votes.chat AND m.id = wz_votes.id);
	DELETE FROM wz_transcripts WHERE chat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = wz_transcripts.chat AND m.id = wz_transcripts.id);
	DELETE FROM wz_translations WHERE chat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = wz_translations.chat AND m.id = wz_translations.id);
	DELETE FROM wz_reactions WHERE chat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = wz_reactions.chat AND m.id = wz_reactions.id);
	DELETE FROM wz_sticker_reacts WHERE rchat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = rchat AND m.id = parent);
	DELETE FROM wz_comments WHERE cchat = ?1 AND NOT EXISTS
	(SELECT 1 FROM wz_messages m WHERE m.chat = cchat AND m.id = cparent)`

// clearChat deletes the chat's unstarred messages sent at or before upTo
// (unix seconds), or all of them when upTo is 0.
func (s *msgStore) clearChat(ctx context.Context, chat string, upTo int64, keepStarred bool) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wz_messages WHERE chat = ?1 AND (?3 = 0 OR starred = 0) AND (?2 = 0 OR ts <= ?2);
		`+dropOrphanEdits, chat, upTo, boolInt(keepStarred))
	return err
}

// deleteChat deletes the chat's messages sent at or before upTo (unix
// seconds), or all of them when upTo is 0, and then the chat itself unless
// newer messages are left.
func (s *msgStore) deleteChat(ctx context.Context, chat string, upTo int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wz_messages WHERE chat = ?1 AND (?2 = 0 OR ts <= ?2);
		DELETE FROM wz_chats WHERE jid = ?1 AND NOT EXISTS (SELECT 1 FROM wz_messages WHERE chat = ?1);
		DELETE FROM wz_list_chats WHERE chat = ?1 AND NOT EXISTS (SELECT 1 FROM wz_chats WHERE jid = ?1);
		`+dropOrphanEdits, chat, upTo)
	return err
}

func (s *msgStore) putList(ctx context.Context, id, name string, custom, deleted bool, order int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO wz_lists (id, name, custom, ord, deleted) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, custom = excluded.custom, ord = excluded.ord,
			deleted = excluded.deleted`, id, name, boolInt(custom), order, boolInt(deleted))
	return err
}

// nextList returns the ID and place of a new list: one more than the
// highest numbered label and the last list's place.
func (s *msgStore) nextList(ctx context.Context) (id string, order int, err error) {
	var maxID, maxOrd int
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(CAST(id AS INTEGER)), 0), COALESCE(MAX(ord), 0)
		FROM wz_lists`).Scan(&maxID, &maxOrd)
	return strconv.Itoa(maxID + 1), maxOrd + 1, err
}

func (s *msgStore) setInList(ctx context.Context, list, chat string, in bool) error {
	q := `INSERT OR IGNORE INTO wz_list_chats (list, chat) VALUES (?, ?)`
	if !in {
		q = `DELETE FROM wz_list_chats WHERE list = ? AND chat = ?`
	}
	_, err := s.db.ExecContext(ctx, q, list, chat)
	return err
}

func (s *msgStore) lists(ctx context.Context) ([]*model.ChatList, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT l.id, l.name, COALESCE(c.chat, '') FROM wz_lists l
		LEFT JOIN wz_list_chats c ON c.list = l.id
		WHERE l.custom = 1 AND l.deleted = 0 AND l.name <> '' ORDER BY l.ord, l.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.ChatList
	for rows.Next() {
		var id, name, chat string
		if err := rows.Scan(&id, &name, &chat); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			out = append(out, &model.ChatList{ID: id, Name: name})
		}
		if chat != "" {
			l := out[len(out)-1]
			l.Chats = append(l.Chats, chat)
		}
	}
	return out, rows.Err()
}

// App state events from the phone for the same actions.

func (b *Backend) onLabelEdit(id string, a *waSyncAction.LabelEditAction) {
	ctx := b.ctx
	if a.GetType() == waSyncAction.LabelEditAction_FAVORITES {
		_ = b.store.setMetaValue(ctx, "favorites_list", id)
	}
	custom := a.GetType() == waSyncAction.LabelEditAction_CUSTOM || a.GetType() == waSyncAction.LabelEditAction_NONE
	if err := b.store.putList(ctx, id, a.GetName(), custom, a.GetDeleted(), int(a.GetOrderIndex())); err != nil {
		b.log.Warnf("store list %s: %v", id, err)
	}
	b.emit(model.ListsEvent{})
}

func (b *Backend) onLabelChat(j types.JID, list string, labeled, quiet bool) {
	ctx := b.ctx
	chat := b.canonical(ctx, j).String()
	_ = b.store.setInList(ctx, list, chat, labeled)
	if list == b.store.meta(ctx, "favorites_list") {
		_ = b.store.setField(ctx, chat, "favorite", boolInt(labeled))
	}
	if !quiet {
		b.emitChat(chat)
		b.emit(model.ListsEvent{})
	}
}

// onFavorites applies the phone's full list of favourite chats.
func (b *Backend) onFavorites(a *waSyncAction.FavoritesAction) {
	ctx := b.ctx
	_, _ = b.db.ExecContext(ctx, `UPDATE wz_chats SET favorite = 0`)
	for _, f := range a.GetFavorites() {
		if j, err := types.ParseJID(f.GetID()); err == nil {
			_ = b.store.setField(ctx, b.canonical(ctx, j).String(), "favorite", 1)
		}
	}
	b.emitAllChats()
}
