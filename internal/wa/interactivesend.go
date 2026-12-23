package wa

import (
	"context"
	"errors"
	"os"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// ixFile is one of an interactive message's files: its header's, or a
// card's. m stands for it alone, under the message's ID or the card's.
type ixFile struct {
	m     *model.Message
	up    upload
	msg   *waE2E.Message // inner alone, as a file's message is
	inner proto.Message  // the one in the message that goes
}

// ixHeaderFile reads a header's file, and makes the media message that
// heads the message or card. Nil for a header without one.
func ixHeaderFile(h model.IxHeader, chatID, id string) (*ixFile, *ixHeaderMedia, error) {
	a := model.Attachment{Path: h.File, Quality: model.QualityHD}
	switch h.Kind {
	case model.IxHeaderImage:
		a.Media = model.MediaImage
	case model.IxHeaderVideo:
		a.Media = model.MediaVideo
	case model.IxHeaderDocument:
		a.Media = model.MediaDocument
	default:
		return nil, nil, nil
	}
	m, up, err := readFile(a, "")
	if err != nil {
		return nil, nil, err
	}
	m.ID, m.ChatID = id, chatID
	f := &ixFile{m: m, up: up}
	f.msg, f.inner = fileMessage(m, up, "", nil, false)
	media := &ixHeaderMedia{}
	switch e := f.inner.(type) {
	case *waE2E.ImageMessage:
		media.Image = e
	case *waE2E.VideoMessage:
		media.Video = e
	case *waE2E.DocumentMessage:
		media.Document = e
	}
	return f, media, nil
}

// SendInteractive implements model.Backend.
func (b *Backend) SendInteractive(chatID string, d model.InteractiveDraft) *model.Message {
	jid, err := types.ParseJID(chatID)
	cli := b.client()
	if err != nil || cli == nil {
		return nil
	}
	refuse := func(err error) *model.Message {
		b.emit(model.NoticeEvent{Text: err.Error()})
		return nil
	}
	id, now := cli.GenerateMessageID(), b.sendTime()
	var files []*ixFile
	read := func(h model.IxHeader, id string) (*ixHeaderMedia, error) {
		f, media, err := ixHeaderFile(h, chatID, id)
		if f != nil {
			files = append(files, f)
		}
		return media, err
	}
	var head *ixHeaderMedia
	var cards []*ixHeaderMedia
	if d.Type == model.IxTypeCarousel {
		for i, c := range d.Cards {
			media, err := read(c.Header, model.CardID(id, i))
			if err != nil {
				return refuse(err)
			}
			cards = append(cards, media)
		}
	} else if d.Type == model.IxTypeButtons {
		if head, err = read(d.Header, id); err != nil {
			return refuse(err)
		}
	}
	msg, err := buildInteractive(&d, now, head, cards...)
	if err != nil {
		b.log.Errorf("build interactive message: %v", err)
		return refuse(errors.New("Couldn't make the message."))
	}
	if d.CopyForMac {
		b.sameForAll.Store(id, true)
	}
	if d.CopyForMac && len(files) > 0 {
		// The message that goes is a copy in an envelope: its own files
		// are what the uploads fill in.
		h := msg.GetDocumentWithCaptionMessage().GetMessage().GetInteractiveMessage().GetHeader()
		if inner := headerFile(h); inner != nil {
			files[0].inner = inner
		}
	}
	c := describe(msg)
	m := &model.Message{ID: id, ChatID: chatID, FromMe: true, Kind: c.kind, Media: c.media, Text: c.text,
		Time: now, Receipt: model.Pending}
	if len(files) == 0 {
		return b.storeAndSend(jid, storedMsg{Message: m}, msg)
	}
	for _, f := range files {
		b.keepSent(f.m, f.up, f.msg)
	}
	ctx, group := b.ctx, jid.Server == types.GroupServer
	if err := b.store.ensureChat(ctx, b.db, chatID, group, ""); err != nil {
		b.log.Errorf("store chat %s: %v", chatID, err)
	}
	if err := b.store.putMessage(ctx, b.db, storedMsg{Message: m, rawPayload: marshal(msg)}); err != nil {
		b.log.Errorf("store outgoing interactive message: %v", err)
	}
	b.emitChat(chatID)
	go b.uploadInteractive(cli, jid, m, files, msg)
	if r, ok := b.store.message(ctx, chatID, id); ok {
		return b.resolve(ctx, r, group)
	}
	cp := *m
	return &cp
}

// headerFile is the media message of an interactive message's header.
func headerFile(h *waE2E.InteractiveMessage_Header) proto.Message {
	switch {
	case h.GetImageMessage() != nil:
		return h.GetImageMessage()
	case h.GetVideoMessage() != nil:
		return h.GetVideoMessage()
	case h.GetDocumentMessage() != nil:
		return h.GetDocumentMessage()
	}
	return nil
}

// uploadInteractive uploads a stored message's files, one after the other,
// then sends it, all through cli: another account may be linked by the
// time they're up.
func (b *Backend) uploadInteractive(cli *whatsmeow.Client, jid types.JID, m *model.Message, files []*ixFile, msg *waE2E.Message) {
	stills := false
	for _, f := range files {
		if v, ok := f.inner.(*waE2E.VideoMessage); ok && videoStill(f.m, &f.up) {
			setStill(v, f.m, f.up)
			stills = true
		}
	}
	if stills {
		if err := b.store.setRawPayload(b.ctx, m.ChatID, m.ID, msg); err == nil {
			b.emitMessage(m.ChatID, m.ID)
		}
	}
	t := b.beginTransfer(m.ChatID, m.ID, true)
	ctx, cancel := context.WithTimeout(t.context(b.ctx), 30*time.Minute)
	defer cancel()
	var err error
	for _, f := range files {
		res, uerr := f.up.push(ctx, cli, f.m.Media, false)
		if err = uerr; err != nil {
			break
		}
		uploaded(f.inner, res)
	}
	if t.end() {
		for _, f := range files {
			_ = os.Remove(b.mediaPath(f.m.ChatID, f.m.ID))
			_ = os.Remove(b.mediaFilePath(payloadView(f.m, f.msg)))
		}
		b.takeBack(m.ChatID, m.ID)
		return
	}
	if err != nil {
		b.log.Errorf("upload an interactive message's files to %s: %v", m.ChatID, err)
		b.sendFailed(m.ChatID, m.ID, "Couldn't upload the message's files.")
		return
	}
	b.sendAsyncThen(cli, m.ChatID, jid, m.ID, msg, nil, nil, whatsmeow.SendRequestExtra{}, nil) // stores it as it goes
}
