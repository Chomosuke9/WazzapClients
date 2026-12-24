package wa

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/photo"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
	"github.com/chomosuke9/wazzapclients/internal/video"
)

// fileInfo is what a document or audio message says about its file.
type fileInfo struct {
	Name  string
	Size  int64
	Type  string
	Pages int
	Wave  []byte
}

func documentInfo(e *waE2E.DocumentMessage) fileInfo {
	return fileInfo{Name: first(e.GetFileName(), e.GetTitle()), Size: int64(e.GetFileLength()), Type: e.GetMimetype(),
		Pages: int(e.GetPageCount())}
}

func audioInfo(e *waE2E.AudioMessage) fileInfo {
	return fileInfo{Size: int64(e.GetFileLength()), Type: e.GetMimetype(), Wave: e.GetWaveform()}
}

func (f fileInfo) apply(m *model.Message) {
	m.FileName, m.FileSize, m.FileType, m.Pages, m.Waveform = f.Name, f.Size, f.Type, f.Pages, f.Wave
}

// mediaExt is the extension a downloaded file is kept with, so the system
// knows what opens it.
func mediaExt(m *model.Message) string {
	switch m.Media {
	case model.MediaVideo, model.MediaGIF:
		return ".mp4"
	case model.MediaVoice:
		return ".ogg"
	}
	if ext := strings.ToLower(filepath.Ext(m.FileName)); len(ext) > 1 && len(ext) <= 8 && safeExt(ext) {
		return ext
	}
	if t, _, err := mime.ParseMediaType(m.FileType); err == nil {
		switch t {
		case "audio/mpeg":
			return ".mp3"
		case "audio/ogg":
			return ".ogg"
		case "audio/mp4", "audio/aac":
			return ".m4a"
		case "application/pdf":
			return ".pdf"
		}
		if exts, _ := mime.ExtensionsByType(t); len(exts) > 0 {
			return exts[0]
		}
	}
	if m.Media == model.MediaAudio {
		return ".mp3"
	}
	return ".bin"
}

func safeExt(ext string) bool {
	for _, r := range ext[1:] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// mediaFilePath is where a video, audio file or document is downloaded to:
// next to the other media, with an extension.
func (b *Backend) mediaFilePath(m *model.Message) string {
	return b.mediaPath(m.ChatID, m.ID) + mediaExt(m)
}

// HasMediaFile implements model.Backend. A picture or sticker is where
// MediaData keeps it.
func (b *Backend) HasMediaFile(m *model.Message) bool {
	path := b.mediaFilePath(m)
	if m.Media == model.MediaImage || m.Media == model.MediaSticker {
		path = b.mediaPath(m.ChatID, m.ID)
	}
	_, err := os.Stat(path)
	return err == nil
}

// autoDownload starts the download of a message that just arrived when
// Settings > Chats downloads its kind of media by itself. Pictures are
// left to MediaData, which downloads them as they show.
func (b *Backend) autoDownload(m *model.Message) {
	switch m.Media {
	case model.MediaVoice, model.MediaAudio, model.MediaVideo, model.MediaDocument:
	default:
		return
	}
	if m.Kind == model.KindViewOnce || !model.AutoDownload(b.Pref, m.Media) {
		return
	}
	b.MediaFile(m)
}

// OpenMedia implements model.Backend.
func (b *Backend) OpenMedia(m *model.Message) {
	path := b.mediaFilePath(m)
	if _, busy := b.playing.LoadOrStore(path, true); busy {
		return // already downloading; it opens when done
	}
	go func() {
		defer b.playing.Delete(path)
		if _, err := os.Stat(path); err != nil {
			t := b.beginTransfer(m.ChatID, m.ID, false)
			defer t.end()
			ok := b.downloadFile(t, m, path)
			b.emit(model.MediaEvent{ChatID: m.ChatID, MsgID: m.ID, Failed: !ok})
			if !ok {
				return
			}
		}
		if err := openFile(path); err != nil {
			b.log.Warnf("open %s: %v", path, err)
			b.emit(model.NoticeEvent{Text: "Couldn't find an app to open this file."})
		}
	}()
}

// MediaFile implements model.Backend.
func (b *Backend) MediaFile(m *model.Message) string {
	path := b.mediaFilePath(m)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if _, busy := b.playing.LoadOrStore(path, true); !busy {
		go func() {
			defer b.playing.Delete(path)
			t := b.beginTransfer(m.ChatID, m.ID, false)
			defer t.end() // after the MediaEvent
			ok := b.downloadFile(t, m, path)
			b.emit(model.MediaEvent{ChatID: m.ChatID, MsgID: m.ID, Failed: !ok})
		}()
	}
	return ""
}

// downloadable returns the part of a stored media message that downloads.
func downloadable(media model.Media, blob []byte) whatsmeow.DownloadableMessage {
	m := mediaMessage(media, blob)
	switch {
	case m == nil:
		return nil
	case m.VideoMessage != nil:
		return m.VideoMessage
	case m.AudioMessage != nil:
		return m.AudioMessage
	case m.DocumentMessage != nil:
		return m.DocumentMessage
	case m.ImageMessage != nil:
		return m.ImageMessage
	case m.StickerMessage != nil:
		return m.StickerMessage
	}
	return nil
}

// downloadFile streams a message's media to path, so a big file never
// sits in memory.
func (b *Backend) downloadFile(t *transfer, m *model.Message, path string) bool {
	ctx, cancel := context.WithTimeout(t.context(b.ctx), 30*time.Minute)
	defer cancel()
	media, blob, _ := b.store.mediaBlob(ctx, m.ChatID, m.ID)
	return b.downloadTo(ctx, t, downloadable(media, blob), m.ID, path)
}

// downloadTo streams dl, part of message id, to path.
func (b *Backend) downloadTo(ctx context.Context, t *transfer, dl whatsmeow.DownloadableMessage, id, path string) bool {
	if t.canceled() {
		return false
	}
	cli := b.client()
	if dl == nil || cli == nil || !cli.IsConnected() {
		b.emit(model.NoticeEvent{Text: "This file isn't available."})
		return false
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	f, err := os.OpenFile(path+".part", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		b.emit(model.NoticeEvent{Text: "Couldn't save the file: " + err.Error()})
		return false
	}
	err = cli.DownloadToFile(ctx, dl, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(path+".part", path)
	}
	if err != nil {
		_ = os.Remove(path + ".part")
		if t.canceled() {
			return false
		}
		b.log.Infof("download %s: %v", id, err)
		if errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404) || errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410) {
			b.emit(model.NoticeEvent{Text: "This file is no longer on WhatsApp's servers. Ask the sender to send it again."})
		} else {
			b.emit(model.NoticeEvent{Text: "Couldn't download the file."})
		}
		return false
	}
	return true
}

// draftContext builds the context of an outgoing message m from a draft:
// its mentions and the message it replies to, which it gives m. It
// returns nil when there is nothing to add.
func (b *Backend) draftContext(chatID string, d model.Draft, m *model.Message) *waE2E.ContextInfo {
	if d.Reply == nil && len(d.Mentions) == 0 && !d.MentionAll && !d.MentionAdmins && d.MentionChat == "" && len(d.GroupNames) == 0 {
		return nil
	}
	ci := &waE2E.ContextInfo{MentionedJID: d.Mentions}
	if d.MentionAll {
		// "@all" is rendered by WhatsApp when nonJIDMentions is set.
		ci.NonJIDMentions = proto.Uint32(1)
	}
	if d.MentionAdmins {
		// The text mentions the group itself, which WhatsApp shows under
		// the given subject; the admins are the mentioned JIDs.
		ci.GroupMentions = []*waE2E.GroupMention{{GroupJID: proto.String(chatID), GroupSubject: proto.String("admin")}}
	}
	if d.MentionChat != "" {
		// Like @admin, under a name of its own. MentionedJID says whom it
		// notifies: the people of a custom mention, or for a snippet no one.
		ci.GroupMentions = append(ci.GroupMentions, &waE2E.GroupMention{GroupJID: proto.String(chatID), GroupSubject: proto.String(d.MentionChat)})
	}
	for i, name := range d.GroupNames {
		// More of them, each under a JID of its own (see model.GroupNameJID).
		ci.GroupMentions = append(ci.GroupMentions, &waE2E.GroupMention{
			GroupJID: proto.String(model.GroupNameJID(chatID, i+1)), GroupSubject: proto.String(name)})
	}
	if n := len(ci.GroupMentions); n > 0 && len(d.GroupPeople) == n && (n > 1 || namesPeople(d)) {
		// Say whose the people are, which the protobuf doesn't: those the
		// text names, then each name's (model.JoinMentions). A lone name's
		// people are otherwise those the text doesn't name, which leaves
		// out anyone both named and in it.
		var in []string
		for _, g := range d.GroupPeople {
			in = append(in, g...)
		}
		direct := slices.DeleteFunc(slices.Clone(d.Mentions), func(j string) bool { return slices.Contains(in, j) })
		ci.MentionedJID = model.JoinMentions(direct, d.GroupPeople)
	}
	if r := d.Reply; r != nil {
		m.Quote = b.quote(chatID, r, ci)
	}
	return ci
}

// namesPeople reports whether d's text mentions someone by name ("@<user>").
func namesPeople(d model.Draft) bool {
	return slices.ContainsFunc(d.Mentions, func(j string) bool {
		user, _, _ := strings.Cut(j, "@")
		return user != "" && strings.Contains(d.Text, "@"+user)
	})
}

// maxLocalCopy is the largest sent file kept as a local copy, so it opens
// without downloading it back.
const maxLocalCopy = 100 << 20

// SendFile implements model.Backend.
func (b *Backend) SendFile(chatID string, a model.Attachment, d model.Draft) *model.Message {
	jid, err := types.ParseJID(chatID)
	cli := b.client()
	if err != nil || cli == nil {
		return nil
	}
	m, up, err := readFile(a, d.Text)
	if err != nil {
		b.emit(model.NoticeEvent{Text: err.Error()})
		return nil
	}
	m.ID, m.ChatID, m.Time, m.Receipt = cli.GenerateMessageID(), chatID, b.sendTime(), model.Pending
	ci := b.draftContext(chatID, d, m)
	msg, inner := fileMessage(m, up, d.Text, ci, a.ViewOnce)
	if err := setFields(inner, a.Fields); err != nil {
		b.emit(model.NoticeEvent{Text: err.Error()})
		return nil
	}
	if m.Album != "" {
		inAlbum(msg, jid, m.Album)
	}
	b.keepSent(m, up, msg)
	ctx := b.ctx
	if err := b.store.ensureChat(ctx, b.db, chatID, jid.Server == types.GroupServer, ""); err != nil {
		b.log.Errorf("store chat %s: %v", chatID, err)
	}
	if err := b.store.putMessage(ctx, b.db, storedMsg{Message: m, rawPayload: marshal(msg)}); err != nil {
		b.log.Errorf("store outgoing file: %v", err)
	}
	b.emitChat(chatID)
	done := b.doing(m)
	go func() { done(b.uploadAndSend(jid, m, up, msg, inner)) }()
	if r, ok := b.store.message(ctx, chatID, m.ID); ok {
		return b.resolve(ctx, r, jid.Server == types.GroupServer)
	}
	cp := *m
	return &cp
}

// setFields sets the fields a script gave of a media message
// (model.Attachment.Fields).
func setFields(inner proto.Message, body string) error {
	if body == "" {
		return nil
	}
	x := inner.ProtoReflect().New().Interface()
	if err := protojs.Unmarshal([]byte(body), x); err != nil {
		return err
	}
	x.ProtoReflect().Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		inner.ProtoReflect().Set(f, v)
		return true
	})
	return nil
}

// readFile reads a file to send with caption: what its message shows,
// without an ID, chat or time yet, and its upload. Photos and voice
// messages are read into memory, so their file may go once it returns.
func readFile(a model.Attachment, caption string) (*model.Message, upload, error) {
	st, err := os.Stat(a.Path)
	if err != nil || st.IsDir() {
		return nil, upload{}, errors.New("Couldn't read " + filepath.Base(a.Path) + ".")
	}
	name := filepath.Base(a.Path)
	m := &model.Message{
		FromMe:   true,
		Media:    a.Media,
		Text:     caption,
		FileName: name,
		FileSize: st.Size(),
		FileType: fileType(a),
	}
	if a.Media == model.MediaImage || a.Media == model.MediaVideo {
		m.Album = a.Album
	}
	up := upload{path: a.Path, fields: a.Fields}
	switch a.Media {
	case model.MediaImage:
		m.Kind = model.KindImage
		if err := up.prepareImage(a.Quality); err != nil {
			return nil, upload{}, errors.New("Couldn't read the photo " + name + ".")
		}
		m.Thumb, m.FileType, m.FileSize = up.thumb, "image/jpeg", int64(len(up.data))
		if up.png {
			m.FileType = "image/png"
		}
	case model.MediaVideo:
		m.Kind = model.KindImage
		m.Duration = mp4Seconds(a.Path)
	case model.MediaGIF:
		m.Kind, m.Thumb = model.KindImage, a.Thumb
		m.Duration = mp4Seconds(a.Path)
		up.w, up.h = a.W, a.H
		if a.Klipy {
			up.from = waE2E.VideoMessage_KLIPY
		}
	case model.MediaAudio:
		m.Duration = audioSeconds(a.Path, m.FileType, st.Size())
	case model.MediaVoice:
		// A recording, small: read now, so its file can go once sent.
		m.Duration, m.Waveform, m.FileType = a.Seconds, a.Waveform, "audio/ogg; codecs=opus"
		data, err := os.ReadFile(a.Path)
		if err != nil {
			return nil, upload{}, errors.New("Couldn't read the voice message.")
		}
		up.data = data
	case model.MediaDocument:
		if m.Text == "" {
			m.Text = name
		}
	}
	if a.ViewOnce && m.Kind == model.KindImage {
		m.Kind, m.Album = model.KindViewOnce, ""
	}
	if a.Zap && (m.Media == model.MediaImage || m.Media == model.MediaVideo) {
		m.Kind, m.Album, m.Zap = model.KindViewOnce, "", true
	}
	return m, up, nil
}

// videoStill makes a video's preview, m.Thumb, from its first frame, and
// reads its size into up, unless m has one. It reports whether it made
// one. Without them a video nobody downloaded yet shows as a gray box of
// any size. It plays the video through the OS's decoder, so it runs on a
// goroutine, never the UI's.
func videoStill(m *model.Message, up *upload) bool {
	if m.Media != model.MediaVideo || len(m.Thumb) > 0 || up.path == "" {
		return false
	}
	img, size, err := video.Still(up.path, image.Pt(stillSide, stillSide), 5*time.Second)
	if err != nil || img == nil {
		return false
	}
	// WhatsApp's own thumbnails are about 100 px on the long side.
	thumb, w, h, err := photo.Fit(img, 100)
	if err != nil {
		return false
	}
	if size.X <= 0 || size.Y <= 0 {
		size = image.Pt(w, h) // the shape at least
	}
	m.Thumb, up.w, up.h = thumb, size.X, size.Y
	return true
}

// stillSide is the largest frame videoStill decodes, in pixels.
const stillSide = 320

// setStill puts a video's preview and size in its message.
func setStill(e *waE2E.VideoMessage, m *model.Message, up upload) {
	if len(m.Thumb) > 0 {
		e.JPEGThumbnail = m.Thumb
	}
	if up.w > 0 && up.h > 0 {
		e.Width, e.Height = proto.Uint32(uint32(up.w)), proto.Uint32(uint32(up.h))
	}
}

// keepSent keeps a copy of a file you send, msg, so your own media shows
// (and opens) without a download.
func (b *Backend) keepSent(m *model.Message, up upload, msg *waE2E.Message) {
	switch {
	case up.data != nil && m.Media == model.MediaVoice:
		up.keep(b.mediaFilePath(payloadView(m, msg)))
	case up.data != nil:
		up.keep(b.mediaPath(m.ChatID, m.ID))
	case m.FileSize <= maxLocalCopy:
		up.copyTo(b.mediaFilePath(payloadView(m, msg)))
	}
}

// fileType is the MIME type a file is sent with.
func fileType(a model.Attachment) string {
	ext := strings.ToLower(filepath.Ext(a.Path))
	switch ext {
	case ".mp3":
		return "audio/mpeg"
	case ".m4a", ".aac":
		return "audio/mp4"
	case ".ogg", ".opus", ".oga":
		return "audio/ogg; codecs=opus"
	case ".mp4", ".m4v":
		if a.Media == model.MediaAudio {
			return "audio/mp4"
		}
		return "video/mp4"
	case ".3gp":
		return "video/3gpp"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

// upload is a file on its way out. Photos are read, scaled and compressed
// up front (see photo.Prepare); anything else streams from disk.
type upload struct {
	path  string
	data  []byte // the photo to send
	png   bool
	thumb []byte
	w, h  int
	from  waE2E.VideoMessage_Attribution // where a GIF was found
	// fields are model.Attachment's.
	fields string
}

func (up *upload) prepareImage(q model.Quality) error {
	data, err := os.ReadFile(up.path)
	if err != nil {
		return err
	}
	p, err := photo.Prepare(data, q)
	if err != nil {
		return err
	}
	up.data, up.png, up.thumb, up.w, up.h = p.Data, p.PNG, p.Thumb, p.W, p.H
	return nil
}

// keep writes the photo to the media cache.
func (up *upload) keep(path string) {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, up.data, 0o600)
}

// copyTo copies the file to path.
func (up *upload) copyTo(path string) {
	src, err := os.Open(up.path)
	if err != nil {
		return
	}
	defer src.Close()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	dst, err := os.OpenFile(path+".part", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	_, err = io.Copy(dst, src)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(path+".part", path)
	}
	if err != nil {
		_ = os.Remove(path + ".part")
	}
}

// mediaTypes maps how a file is sent to the key WhatsApp encrypts it with.
var mediaTypes = map[model.Media]whatsmeow.MediaType{
	model.MediaImage:    whatsmeow.MediaImage,
	model.MediaVideo:    whatsmeow.MediaVideo,
	model.MediaGIF:      whatsmeow.MediaVideo,
	model.MediaAudio:    whatsmeow.MediaAudio,
	model.MediaVoice:    whatsmeow.MediaAudio,
	model.MediaDocument: whatsmeow.MediaDocument,
}

// uploadAndSend uploads the file of a stored pending message, msg, then
// sends it (sendAsyncThen, whose going has begun when it returns).
func (b *Backend) uploadAndSend(jid types.JID, m *model.Message, up upload, msg *waE2E.Message, inner proto.Message) error {
	fail := func(err error) error {
		b.log.Errorf("send file %s to %s: %v", m.FileName, m.ChatID, err)
		b.sendFailed(m.ChatID, m.ID, "Couldn't send "+m.FileName+".")
		return err
	}
	cli := b.client()
	if cli == nil {
		return fail(errors.New("not logged in"))
	}
	if v, ok := inner.(*waE2E.VideoMessage); ok && videoStill(m, &up) {
		setStill(v, m, up)
		_ = setFields(v, up.fields) // SendFile read them once
		if err := b.store.setRawPayload(b.ctx, m.ChatID, m.ID, msg); err == nil {
			b.emitMessage(m.ChatID, m.ID)
		}
	}
	t := b.beginTransfer(m.ChatID, m.ID, true)
	ctx, cancel := context.WithTimeout(t.context(b.ctx), 30*time.Minute)
	defer cancel()
	channel := jid.Server == types.NewsletterServer
	res, err := up.push(ctx, cli, m.Media, channel)
	if t.end() {
		_ = os.Remove(b.mediaPath(m.ChatID, m.ID))
		_ = os.Remove(b.mediaFilePath(payloadView(m, msg)))
		b.takeBack(m.ChatID, m.ID)
		return errTakenBack
	}
	if err != nil {
		return fail(err)
	}
	if channel {
		channelUploaded(inner, res, up.data)
	} else {
		uploaded(inner, res)
	}
	if v, ok := inner.(*waE2E.VideoMessage); ok && m.Zap {
		setInstantVideo(msg, v) // a copy of it travels in the unknown fields
	}
	if m.Album != "" {
		b.waitAlbum(b.ctx, m.Album) // the transfer's context is over
	}
	// A channel's post names its upload by the handle the upload got.
	b.sendAsyncExtra(m.ChatID, jid, m.ID, msg, nil, nil, res.Handle) // stores it as it goes
	return nil
}

// push uploads the file, sent as media, to WhatsApp's servers: encrypted,
// or as it is for a channel (whose posts anyone can download).
func (up *upload) push(ctx context.Context, cli *whatsmeow.Client, media model.Media, channel bool) (whatsmeow.UploadResponse, error) {
	if channel {
		if up.data != nil {
			return cli.UploadNewsletter(ctx, up.data, mediaTypes[media])
		}
		f, err := os.Open(up.path)
		if err != nil {
			return whatsmeow.UploadResponse{}, err
		}
		defer f.Close()
		return cli.UploadNewsletterReader(ctx, f, mediaTypes[media])
	}
	if up.data != nil {
		return cli.Upload(ctx, up.data, mediaTypes[media])
	}
	return uploadFile(ctx, cli, up.path, mediaTypes[media])
}

// fileMessage returns the message that sends the file of a pending
// message, and the media message inside it, which uploaded points at
// where the file went.
func fileMessage(m *model.Message, up upload, caption string, ci *waE2E.ContextInfo, viewOnce bool) (*waE2E.Message, proto.Message) {
	var (
		msg   *waE2E.Message
		inner proto.Message
	)
	size := proto.Uint64(uint64(m.FileSize))
	switch m.Media {
	case model.MediaImage:
		e := &waE2E.ImageMessage{
			FileLength: size, Mimetype: proto.String(m.FileType), Width: proto.Uint32(uint32(up.w)), Height: proto.Uint32(uint32(up.h)),
			JPEGThumbnail: m.Thumb, ContextInfo: ci,
		}
		if caption != "" {
			e.Caption = proto.String(caption)
		}
		if viewOnce {
			e.ViewOnce = proto.Bool(true)
		}
		msg, inner = &waE2E.Message{ImageMessage: e}, e
		if m.Zap {
			msg = &waE2E.Message{InstantImageMessage: e}
		}
	case model.MediaVideo:
		e := &waE2E.VideoMessage{
			FileLength: size, Mimetype: proto.String(m.FileType), Seconds: proto.Uint32(uint32(m.Duration)), ContextInfo: ci,
		}
		setStill(e, m, up)
		if caption != "" {
			e.Caption = proto.String(caption)
		}
		if viewOnce {
			e.ViewOnce = proto.Bool(true)
		}
		msg, inner = &waE2E.Message{VideoMessage: e}, e
		if m.Zap {
			msg = &waE2E.Message{}
			setInstantVideo(msg, e)
		}
	case model.MediaGIF:
		e := &waE2E.VideoMessage{
			FileLength: size, Mimetype: proto.String(m.FileType), Seconds: proto.Uint32(uint32(m.Duration)),
			GifPlayback: proto.Bool(true), JPEGThumbnail: m.Thumb, ContextInfo: ci,
		}
		if up.w > 0 && up.h > 0 {
			e.Width, e.Height = proto.Uint32(uint32(up.w)), proto.Uint32(uint32(up.h))
		}
		if up.from != waE2E.VideoMessage_NONE {
			e.GifAttribution = up.from.Enum()
		}
		if caption != "" {
			e.Caption = proto.String(caption)
		}
		msg, inner = &waE2E.Message{VideoMessage: e}, e
	case model.MediaAudio, model.MediaVoice:
		e := &waE2E.AudioMessage{
			PTT: proto.Bool(m.Media == model.MediaVoice), FileLength: size, Mimetype: proto.String(m.FileType),
			Seconds: proto.Uint32(uint32(m.Duration)), ContextInfo: ci,
		}
		if len(m.Waveform) > 0 {
			e.Waveform = m.Waveform
		}
		msg, inner = &waE2E.Message{AudioMessage: e}, e
	default:
		e := &waE2E.DocumentMessage{
			FileLength: size, Mimetype: proto.String(m.FileType), FileName: proto.String(m.FileName),
			Title: proto.String(m.FileName), ContextInfo: ci,
		}
		msg, inner = &waE2E.Message{DocumentMessage: e}, e
		if caption != "" {
			e.Caption = proto.String(caption)
			msg = &waE2E.Message{DocumentWithCaptionMessage: &waE2E.FutureProofMessage{Message: msg}}
		}
	}
	if viewOnce && (msg.ImageMessage != nil || msg.VideoMessage != nil) {
		msg = &waE2E.Message{ViewOnceMessageV2: &waE2E.FutureProofMessage{Message: msg}}
	}
	if ci != nil && len(ci.GroupMentions) > 0 && !m.Zap {
		msg = &waE2E.Message{GroupMentionedMessage: &waE2E.FutureProofMessage{Message: msg}}
	}
	return msg, inner
}

// uploaded points a media message at where an upload put its file.
func uploaded(inner proto.Message, res whatsmeow.UploadResponse) {
	url, path, size := proto.String(res.URL), proto.String(res.DirectPath), proto.Uint64(res.FileLength)
	ts := proto.Int64(time.Now().Unix())
	switch e := inner.(type) {
	case *waE2E.ImageMessage:
		e.URL, e.DirectPath, e.MediaKey, e.MediaKeyTimestamp = url, path, res.MediaKey, ts
		e.FileEncSHA256, e.FileSHA256, e.FileLength = res.FileEncSHA256, res.FileSHA256, size
	case *waE2E.VideoMessage:
		e.URL, e.DirectPath, e.MediaKey, e.MediaKeyTimestamp = url, path, res.MediaKey, ts
		e.FileEncSHA256, e.FileSHA256, e.FileLength = res.FileEncSHA256, res.FileSHA256, size
	case *waE2E.AudioMessage:
		e.URL, e.DirectPath, e.MediaKey, e.MediaKeyTimestamp = url, path, res.MediaKey, ts
		e.FileEncSHA256, e.FileSHA256, e.FileLength = res.FileEncSHA256, res.FileSHA256, size
	case *waE2E.DocumentMessage:
		e.URL, e.DirectPath, e.MediaKey, e.MediaKeyTimestamp = url, path, res.MediaKey, ts
		e.FileEncSHA256, e.FileSHA256, e.FileLength = res.FileEncSHA256, res.FileSHA256, size
	case *waE2E.StickerMessage:
		e.URL, e.DirectPath, e.MediaKey, e.MediaKeyTimestamp = url, path, res.MediaKey, ts
		e.FileEncSHA256, e.FileSHA256, e.FileLength = res.FileEncSHA256, res.FileSHA256, size
	}
}

// uploadFile uploads a file from disk, encrypting it through a temporary
// file rather than in memory.
func uploadFile(ctx context.Context, cli *whatsmeow.Client, path string, mt whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	f, err := os.Open(path)
	if err != nil {
		return whatsmeow.UploadResponse{}, err
	}
	defer f.Close()
	tmp, err := os.CreateTemp("", "wazzap-upload-*")
	if err != nil {
		return whatsmeow.UploadResponse{}, err
	}
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}()
	return cli.UploadReader(ctx, f, tmp, mt)
}

// SendContacts implements model.Backend.
func (b *Backend) SendContacts(chatID string, contactIDs []string) *model.Message {
	jid, err := types.ParseJID(chatID)
	cli := b.client()
	if err != nil || cli == nil || len(contactIDs) == 0 {
		return nil
	}
	ctx := b.ctx
	var cards []*waE2E.ContactMessage
	for _, id := range contactIDs {
		cj, err := types.ParseJID(id)
		if err != nil {
			continue
		}
		name := b.chatName(ctx, cj)
		pn := cj
		if cj.Server == types.HiddenUserServer {
			if p, err := cli.Store.LIDs.GetPNForLID(ctx, cj); err == nil && !p.IsEmpty() {
				pn = p
			} else {
				continue // without a phone number there is nothing to share
			}
		}
		cards = append(cards, &waE2E.ContactMessage{DisplayName: proto.String(name), Vcard: proto.String(vcard(name, pn.User))})
	}
	if len(cards) == 0 {
		b.emit(model.NoticeEvent{Text: "Couldn't find a phone number to share."})
		return nil
	}
	m := &model.Message{ID: cli.GenerateMessageID(), ChatID: chatID, FromMe: true, Media: model.MediaContact,
		Text: cards[0].GetDisplayName(), Time: b.sendTime(), Receipt: model.Pending}
	for _, c := range cards {
		m.Contacts = append(m.Contacts, parseVCard(c.GetVcard(), c.GetDisplayName()))
	}
	msg := &waE2E.Message{ContactMessage: cards[0]}
	if len(cards) > 1 {
		m.Text = fmt.Sprintf("%s and %d other contact", m.Text, len(cards)-1)
		if len(cards) > 2 {
			m.Text += "s"
		}
		msg = &waE2E.Message{ContactsArrayMessage: &waE2E.ContactsArrayMessage{DisplayName: proto.String(m.Text), Contacts: cards}}
	}
	return b.storeAndSend(jid, storedMsg{Message: m}, msg)
}

// vcard is the contact card WhatsApp sends: the waid parameter makes the
// number tappable in WhatsApp.
func vcard(name, user string) string {
	esc := strings.NewReplacer(`\`, `\\`, ",", `\,`, ";", `\;`, "\n", `\n`).Replace(name)
	return "BEGIN:VCARD\nVERSION:3.0\nN:;" + esc + ";;;\nFN:" + esc + "\nTEL;type=CELL;type=VOICE;waid=" + user + ":" +
		formatPhone(user) + "\nEND:VCARD"
}

// SendPoll implements model.Backend.
func (b *Backend) SendPoll(chatID string, p model.Poll) *model.Message {
	jid, err := types.ParseJID(chatID)
	cli := b.client()
	if err != nil || cli == nil {
		return nil
	}
	n := 1
	if p.Multiple {
		n = 0 // any number
	}
	msg := cli.BuildPollCreation(p.Question, p.Options, n)
	// WhatsApp sends a poll that hides voters or ends as a V6 one, with
	// the fields left out when unset (receivers check their presence).
	if p.HideVoters || !p.End.IsZero() {
		pc := msg.PollCreationMessage
		if p.HideVoters {
			pc.HideParticipantName = proto.Bool(true)
		}
		if !p.End.IsZero() {
			pc.EndTime = proto.Int64(p.End.UnixMilli())
		}
		msg.PollCreationMessage, msg.PollCreationMessageV6 = nil, pc
	}
	m := &model.Message{ID: cli.GenerateMessageID(), ChatID: chatID, FromMe: true, Media: model.MediaPoll,
		Text: p.Question, Time: b.sendTime(), Receipt: model.Pending, Poll: &model.PollState{Max: n}}
	for _, o := range p.Options {
		m.Poll.Options = append(m.Poll.Options, model.PollOption{Name: o})
	}
	return b.storeAndSend(jid, storedMsg{Message: m}, msg)
}

// SendEvent implements model.Backend. Like a poll, an event carries a
// message secret, which encrypts the answers to it.
func (b *Backend) SendEvent(chatID string, e model.NewEvent) *model.Message {
	jid, err := types.ParseJID(chatID)
	cli := b.client()
	if err != nil || cli == nil {
		return nil
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil
	}
	ev := &waE2E.EventMessage{Name: proto.String(e.Name), StartTime: proto.Int64(e.Start.Unix()),
		IsCanceled: proto.Bool(false), ExtraGuestsAllowed: proto.Bool(e.AllowGuests)}
	if e.Description != "" {
		ev.Description = proto.String(e.Description)
	}
	if !e.End.IsZero() {
		ev.EndTime = proto.Int64(e.End.Unix())
	}
	if e.Place != "" {
		ev.Location = &waE2E.LocationMessage{Name: proto.String(e.Place)}
	}
	msg := &waE2E.Message{EventMessage: ev, MessageContextInfo: &waE2E.MessageContextInfo{MessageSecret: secret}}
	m := &model.Message{ID: cli.GenerateMessageID(), ChatID: chatID, FromMe: true, Media: model.MediaEventInvite,
		Text: e.Name, Time: b.sendTime(), Receipt: model.Pending}
	return b.storeAndSend(jid, storedMsg{Message: m}, msg, nil)
}

// mp4Seconds reads the length of an MP4 (or M4A, 3GP) file from its movie
// header, or returns 0.
func mp4Seconds(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	// Walk the top-level boxes to moov, then its children to mvhd.
	var walk func(r io.ReadSeeker, end int64, want []string) int
	walk = func(r io.ReadSeeker, end int64, want []string) int {
		var hdr [8]byte
		for {
			pos, _ := r.Seek(0, io.SeekCurrent)
			if end >= 0 && pos+8 > end {
				return 0
			}
			if _, err := io.ReadFull(r, hdr[:]); err != nil {
				return 0
			}
			size := int64(binary.BigEndian.Uint32(hdr[:4]))
			typ := string(hdr[4:])
			body := pos + 8
			if size == 1 {
				var ext [8]byte
				if _, err := io.ReadFull(r, ext[:]); err != nil {
					return 0
				}
				size = int64(binary.BigEndian.Uint64(ext[:]))
				body += 8
			}
			if size < 8 && size != 0 {
				return 0
			}
			if typ == want[0] {
				if len(want) > 1 {
					boxEnd := int64(-1)
					if size != 0 {
						boxEnd = pos + size
					}
					return walk(r, boxEnd, want[1:])
				}
				var v [32]byte
				if _, err := io.ReadFull(r, v[:]); err != nil {
					return 0
				}
				var scale, dur uint64
				if v[0] == 1 { // version 1: 64-bit times
					scale, dur = uint64(binary.BigEndian.Uint32(v[20:24])), binary.BigEndian.Uint64(v[24:32])
				} else {
					scale, dur = uint64(binary.BigEndian.Uint32(v[12:16])), uint64(binary.BigEndian.Uint32(v[16:20]))
				}
				if scale == 0 {
					return 0
				}
				return int((dur + scale/2) / scale)
			}
			if size == 0 {
				return 0 // the last box, and not the one we want
			}
			if _, err := r.Seek(pos+size, io.SeekStart); err != nil {
				return 0
			}
		}
	}
	return walk(f, -1, []string{"moov", "mvhd"})
}

// audioSeconds estimates the length of an audio file: from the MP4 header,
// the last Ogg page, or an MP3's first frame (exact for constant bitrate).
func audioSeconds(path, typ string, size int64) int {
	switch {
	case strings.HasPrefix(typ, "audio/mp4"):
		return mp4Seconds(path)
	case strings.HasPrefix(typ, "audio/ogg"):
		return oggSeconds(path, size)
	case typ == "audio/mpeg":
		return mp3Seconds(path, size)
	}
	return 0
}

// oggSeconds reads the granule position of the last Ogg page, which counts
// 48 kHz samples for Opus.
func oggSeconds(path string, size int64) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := min(size, 64<<10)
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, size-n); err != nil && err != io.EOF {
		return 0
	}
	i := bytes.LastIndex(buf, []byte("OggS"))
	if i < 0 || i+14 > len(buf) {
		return 0
	}
	granule := binary.LittleEndian.Uint64(buf[i+6 : i+14])
	return int((granule + 24000) / 48000)
}

// mp3Seconds divides the file's size by the bitrate of its first frame.
func mp3Seconds(path string, size int64) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	start := 0
	if len(buf) > 10 && string(buf[:3]) == "ID3" {
		start = 10 + (int(buf[6])<<21 | int(buf[7])<<14 | int(buf[8])<<7 | int(buf[9]))
	}
	// MPEG-1 Layer III bitrates in kbit/s.
	rates := [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	for i := start; i+4 <= len(buf); i++ {
		if buf[i] != 0xff || buf[i+1]&0xfe != 0xfa { // sync, MPEG-1, Layer III
			continue
		}
		if r := rates[buf[i+2]>>4]; r > 0 {
			return int((size - int64(start)) * 8 / int64(r*1000))
		}
	}
	return 0
}
