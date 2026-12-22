package wa

import (
	"context"
	"strings"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A stored message is its payload: the waE2E protobuf it came or went as
// (raw_payload, which /catch shows), and its latest edit's
// (edit_payload). Everything it shows is read from them here, as parse
// reads a message that arrives, so there is no format of the app's own
// to keep in step with them. The columns beside them are the envelope
// (sender, time), what happened to the message since (receipts,
// reactions, stars...), and kind, media and text, kept for queries.

// fill completes a message loaded from its columns with what its payloads
// hold. A deleted message has none, an unsupported one shows nothing of
// it, and a system message's is its stub (system.go).
func (r *rawMsg) fill(raw, edit []byte) {
	m := r.Message
	if m.Kind == model.KindDeleted || m.Kind == model.KindUnsupported {
		return
	}
	if m.Kind == model.KindSystem {
		r.stub, r.stubParams, _ = readStub(raw)
		if call, ok := missedCallStub(r.stub); ok {
			// Stored as a system message by earlier versions.
			m.Kind, m.Call = model.KindText, callOf(call, m.ChatID)
		}
		return
	}
	c, pm := describeRaw(raw)
	if pm == nil {
		return
	}
	m.Thumb, r.hasBlob = c.keptThumb(), c.keepsBlob(pm)
	m.Round = c.round
	m.Lottie = c.lottie
	m.Sound = c.sound
	m.Zap = c.zap
	m.LocationRequest = c.locReq
	if c.call != nil {
		m.Call = callOf(c.call, m.ChatID)
	}
	m.Duration = c.duration
	m.Link = c.link
	m.StatusMention = c.mention
	m.Rich = c.rich
	c.file.apply(m)
	if m.Kind == model.KindImage {
		m.Album = albumOf(pm)
	}
	m.Forwarded = c.ctx.GetIsForwarded()
	m.Disappears = c.ctx.GetExpiration() > 0
	m.ForwardedMany = forwardedMany(c.ctx)
	m.FromChannel = channelOrigin(c.ctx)
	r.fwdScore = c.ctx.GetForwardingScore()
	m.SenderLabel = c.ctx.GetMemberLabel().GetLabel() // as sent; resolve has the latest
	if !c.buttons.empty() {
		r.buttons = c.buttons
		c.buttons.apply(m)
	}
	r.cards, m.Cards = c.cards, cardMessages(m, c.cards)
	r.quote = quoteOf(c.ctx)
	// The text shown is the edit's (the text column), and so are its
	// mentions; an event's edit changes the event.
	ctx := c.ctx
	if ec, em := describeRaw(edit); em != nil {
		ctx = ec.ctx
		if ec.extra.Event != nil {
			c.extra.Event = ec.extra.Event
		}
		if ec.rich != nil {
			m.Rich = ec.rich
		}
	}
	c.extra.apply(m)
	r.mentions = strings.Join(mentionsOf(ctx), ",")
}

// describeRaw describes a stored payload, and returns it unmarshaled, or
// nil when there is none.
func describeRaw(raw []byte) (content, *waE2E.Message) {
	var m waE2E.Message
	if len(raw) == 0 || proto.Unmarshal(raw, &m) != nil {
		return content{}, nil
	}
	return describe(&m), &m
}

// rawMedia returns the thumbnail and media blob a stored payload holds,
// or nils.
func rawMedia(raw []byte) (thumb, blob []byte) {
	c, m := describeRaw(raw)
	if m == nil {
		return nil, nil
	}
	return c.keptThumb(), c.keptBlob(m)
}

// rawText returns the text and mentions of a stored payload.
func rawText(raw []byte) (text, mentions string) {
	c, _ := describeRaw(raw)
	return c.text, strings.Join(mentionsOf(c.ctx), ",")
}

// payloadView returns m as it reads back once stored with the payload
// msg: what a file kept on disk for it is named after.
func payloadView(m *model.Message, msg *waE2E.Message) *model.Message {
	cp := *m
	r := rawMsg{Message: &cp}
	r.fill(marshal(msg), nil)
	return r.Message
}

// rawQuote is what a payload says about the message it replies to.
type rawQuote struct {
	id     string
	sender string // as the payload names them
	text   string
	media  model.Media
	round  bool
	album  bool // it's a whole album (album.go): id is the album's
	once   bool // it's view once, or a Zap: its text isn't shown
	quoted bool // the payload carries the quoted message
	// mentions are those of the quoted message, when the payload carries
	// them, and remote the chat it's in, when another (a private reply).
	mentions, remote string
}

// manyForwards is the forwarding score from which WhatsApp says
// "Forwarded many times".
const manyForwards = 5

// forwardedMany reports whether a message's context marks it forwarded
// many times.
func forwardedMany(ci *waE2E.ContextInfo) bool {
	return ci.GetIsForwarded() && ci.GetForwardingScore() >= manyForwards
}

// channelOrigin reads the channel post a message was forwarded from, or
// returns nil.
func channelOrigin(ci *waE2E.ContextInfo) *model.ChannelOrigin {
	f := ci.GetForwardedNewsletterMessageInfo()
	if f.GetNewsletterJID() == "" {
		return nil
	}
	return &model.ChannelOrigin{ID: f.GetNewsletterJID(), Name: f.GetNewsletterName(), ServerID: int(f.GetServerMessageID())}
}

// forwardedFrom is what a forward of a channel's post, or of a message
// forwarded from one, says of the channel, as phones send it. A forward
// to a channel names none.
func (b *Backend) forwardedFrom(ctx context.Context, src *rawMsg, to types.JID) *waE2E.ContextInfo_ForwardedNewsletterMessageInfo {
	if isChannel(to) {
		return nil
	}
	o := src.FromChannel
	if from, _ := types.ParseJID(src.ChatID); isChannel(from) {
		_, sid := b.store.postCounts(ctx, src.ChatID, src.ID)
		name := ""
		if m, ok := b.store.channelMeta(ctx, src.ChatID); ok {
			name = m.name
		}
		o = &model.ChannelOrigin{ID: src.ChatID, Name: name, ServerID: int(sid)}
	}
	if o == nil {
		return nil
	}
	f := &waE2E.ContextInfo_ForwardedNewsletterMessageInfo{NewsletterJID: proto.String(o.ID), NewsletterName: proto.String(o.Name)}
	if o.ServerID > 0 {
		f.ServerMessageID = proto.Int32(int32(o.ServerID))
	}
	return f
}

// quoteOf reads the quote in a message's context, or returns nil.
func quoteOf(ci *waE2E.ContextInfo) *rawQuote {
	id, q := ci.GetStanzaID(), ci.GetQuotedMessage()
	if id == "" && q == nil {
		return nil
	}
	qc := describe(q)
	album := false
	if a := unwrap(q).GetAlbumMessage(); a != nil {
		album = true
		qc.text, qc.media = model.AlbumSize{Photos: int(a.GetExpectedImageCount()), Videos: int(a.GetExpectedVideoCount())}.Text()
	}
	once := isViewOnce(q) || qc.zap
	if once {
		qc.text = ""
	}
	return &rawQuote{album: album, once: once, id: id, sender: ci.GetParticipant(), text: qc.text, media: qc.media, round: qc.round, quoted: q != nil,
		mentions: strings.Join(mentionsOf(qc.ctx), ","), remote: ci.GetRemoteJID()}
}

// resolveQuote turns a payload's quote in chat into the one shown. The
// quoted message normally travels with the reply; when it is missing (or
// of a type that isn't rendered) the original is looked up by its ID.
func (b *Backend) resolveQuote(ctx context.Context, chat string, q *rawQuote) *model.Quote {
	if q == nil {
		return nil
	}
	quote := &model.Quote{ID: q.id, Text: q.text, Media: q.media, Round: q.round, Album: q.album,
		ViewOnce: q.once, Status: q.remote == statusChat}
	sender := q.sender
	if q.text == "" && (q.media == model.MediaNone || q.once) && q.id != "" {
		orig, ok := b.store.message(ctx, chat, q.id)
		switch {
		case ok:
			quote.Text, quote.Media, quote.Round = orig.Text, orig.Media, orig.Round
			switch orig.Kind {
			case model.KindDeleted:
				quote.Text = "This message was deleted"
			case model.KindUnsupported:
				quote.Text = "This message couldn't load"
			case model.KindWaiting:
				quote.Text = waitingText(orig.Restricted)
			case model.KindViewOnce:
				quote.Text, quote.ViewOnce = "", true
			}
			if sender == "" {
				sender = orig.senderJID
				if orig.FromMe {
					sender = b.ownJID(chat).String()
				}
			}
		case !q.quoted:
			return nil // only an ID, of a message we don't have
		}
	}
	if j, err := types.ParseJID(sender); err == nil && !j.IsEmpty() {
		sender = b.canonical(ctx, j).String()
	}
	quote.SenderID = sender
	return quote
}
