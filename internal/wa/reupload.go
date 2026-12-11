package wa

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waMmsRetry"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Media links expire: WhatsApp's CDN signs each direct path until its "oe"
// time and answers 403 after it (404 or 410 once the file is gone). Only
// your phone can bring such media back: a "server-error" receipt (a media
// retry request) asks it to upload a message's media again, and it answers
// with a MediaRetry notification holding the new direct path.
//
// Stickers need this most. A favourite's link is the one it had when it
// was favourited, months ago maybe, and synced stickers have no message of
// their own to ask about: they ask about a chat message with the same
// file (stickerCopies), yours first, since your phone keeps what it sent.

// reuploadWait is how long a media retry request may go unanswered before
// the next copy is tried.
const reuploadWait = 45 * time.Second

// reuploadTries is how many chat messages a sticker asks about at most.
// In November 2026 most stickers the phone uploaded again came encrypted
// under a key of its own, which the answer doesn't carry (it holds the
// direct path alone: no messageSecret, no other field), and neither the
// message's nor any other stored copy's key opened them; some, like your
// own sent from WhatsApp Web, kept their key. Maybe the phone keeps a
// sticker's file once, under the key of the first copy it got. One try,
// so the phone isn't kept uploading files nobody can read: one that fails
// its hash check marks the sticker gone (download).
const reuploadTries = 1

// reupload is a media retry request waiting for the phone's answer.
type reupload struct {
	chat, id string // the chat message asked about
	key      []byte // its media key, which the answer is encrypted with
	enc      []byte // its file's encrypted hash, to find the media in its payload
	sticker  string // the synced sticker (its key in wz_stickers) it is for, or ""
	at       time.Time
	path     string // the new direct path, once answered
	// retryAt is when an answer whose download failed for a while (a
	// timeout) is tried again, while its sticker shows from a file kept
	// here meanwhile (MediaData).
	retryAt time.Time
	// wipes is the count of wipes when it was asked: an answer to an
	// account logged out of since is no answer.
	wipes uint64
	// saved is set once its file downloaded and was saved but storing
	// its link failed: the next try stores it without downloading again
	// (the link may be gone by then), in place of failed.
	saved  bool
	failed string
}

// answerRetry is how long an answer whose download failed for a while
// waits before it's tried again.
const answerRetry = time.Minute

// reuploads are the media retry requests of a backend.
type reuploads struct {
	mu      sync.Mutex
	pending map[string]*reupload // by message ID
	tries   map[string]int       // requests sent per sticker or chat message
	// answered are the new direct paths the phone sent, by the key of
	// the download they're for (a sticker's hash, or "chat/id"), until
	// that download tries them (onMediaRetry).
	answered map[string]*reupload
}

// answer keeps p's new direct path path for the download of key.
func (r *reuploads) answer(key string, p *reupload, path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.answered == nil {
		r.answered = map[string]*reupload{}
	}
	cp := *p
	cp.path = path
	r.answered[key] = &cp
}

// answerFor returns the answer kept for the download of key, or nil.
// It stays kept until dropAnswer: a download that fails for a while (a
// timeout, a full disk) tries it again the next time.
func (r *reuploads) answerFor(key string) *reupload {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.answered[key]
}

// dropAnswer forgets a, the answer kept for the download of key, once a
// download worked with it or showed that its file can't be read.
func (r *reuploads) dropAnswer(key string, a *reupload) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.answered[key] == a {
		delete(r.answered, key)
	}
}

// due reports whether an answer is kept for the download of key and may
// be tried again at now.
func (r *reuploads) due(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.answered[key]
	return a != nil && !now.Before(a.retryAt)
}

// retryLater has a, the answer kept for key, wait until at before it's
// tried again.
func (r *reuploads) retryLater(key string, a *reupload, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.answered[key] == a {
		a.retryAt = at
	}
}

// downloadedOnly notes that a, the answer kept for key, downloaded and
// its file was saved, but its link (in place of failed) isn't stored yet.
func (r *reuploads) downloadedOnly(key string, a *reupload, failed string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.answered[key] == a {
		a.saved, a.failed = true, failed
	}
}

// toStore returns the answer kept for key whose file is saved and whose
// link is still to be stored, or nil.
func (r *reuploads) toStore(key string) (a *reupload, failed string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a := r.answered[key]; a != nil && a.saved {
		return a, a.failed
	}
	return nil, ""
}

// reset forgets every request and answer: the account's data is being
// wiped, and an answer's path and keys are the old account's.
func (r *reuploads) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pending, r.tries, r.answered = nil, nil, nil
}

func (r *reuploads) init() {
	if r.pending == nil {
		r.pending, r.tries = map[string]*reupload{}, map[string]int{}
	}
}

// waiting reports whether a request for key (a sticker's, or a chat
// message's "chat/id") is still waiting for its answer.
func (r *reuploads) waiting(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.init()
	for _, p := range r.pending {
		if (p.sticker == key || p.chat+"/"+p.id == key) && now.Sub(p.at) < reuploadWait {
			return true
		}
	}
	return false
}

// stickerCopy is a chat message with a synced sticker's file.
type stickerCopy struct {
	chat, id, sender string
	fromMe           bool
	m                *waE2E.StickerMessage
}

// stickerCopies lists the chat messages with the sticker file whose
// plaintext hash is sha: yours first (your phone has them), then the
// newest first.
func (b *Backend) stickerCopies(ctx context.Context, sha []byte) []stickerCopy {
	rows, err := b.db.QueryContext(ctx, `SELECT chat, id, sender_jid, from_me, raw_payload FROM wz_messages
		WHERE media = ? AND raw_payload IS NOT NULL ORDER BY from_me DESC, ts DESC`, int(model.MediaSticker))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []stickerCopy
	for rows.Next() {
		var c stickerCopy
		var raw []byte
		if rows.Scan(&c.chat, &c.id, &c.sender, &c.fromMe, &raw) != nil {
			continue
		}
		m := &waE2E.StickerMessage{}
		if _, blob := rawMedia(raw); len(blob) > 0 && proto.Unmarshal(blob, m) == nil &&
			bytes.Equal(m.GetFileSHA256(), sha) && len(m.GetMediaKey()) > 0 {
			c.m = m
			out = append(out, c)
		}
	}
	return out
}

// askStickerReupload asks the phone to upload a synced sticker again,
// through one of its chat copies it hasn't asked about yet. It reports
// whether a request is on its way (or still waiting); the answer
// downloads the sticker again (onMediaRetry).
func (b *Backend) askStickerReupload(ctx context.Context, cli *whatsmeow.Client, hash string, sha []byte) bool {
	r := &b.rmr
	if r.waiting(hash, b.now()) {
		return true
	}
	r.mu.Lock()
	n := r.tries[hash]
	r.mu.Unlock()
	copies := b.stickerCopies(ctx, sha)
	if n >= len(copies) || n >= reuploadTries {
		return false
	}
	c := copies[n]
	return b.askReupload(ctx, cli, c.chat, c.id, c.sender, c.fromMe, c.m, hash)
}

// askChatReupload asks the phone to upload a chat message's sticker
// again, once.
func (b *Backend) askChatReupload(ctx context.Context, cli *whatsmeow.Client, chat, id string, m *waE2E.StickerMessage) bool {
	key := chat + "/" + id
	r := &b.rmr
	if r.waiting(key, b.now()) {
		return true
	}
	r.mu.Lock()
	r.init()
	n := r.tries[key]
	r.mu.Unlock()
	if n > 0 || len(m.GetMediaKey()) == 0 {
		return false
	}
	var sender string
	var fromMe bool
	if b.db.QueryRowContext(ctx, `SELECT sender_jid, from_me FROM wz_messages WHERE chat = ? AND id = ?`, chat, id).
		Scan(&sender, &fromMe) != nil {
		return false
	}
	return b.askReupload(ctx, cli, chat, id, sender, fromMe, m, "")
}

// askReupload sends a media retry request for one chat message.
func (b *Backend) askReupload(ctx context.Context, cli *whatsmeow.Client, chat, id, sender string, fromMe bool, m *waE2E.StickerMessage, sticker string) bool {
	chatJID, err := types.ParseJID(chat)
	if err != nil {
		return false
	}
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{Chat: chatJID, IsFromMe: fromMe, IsGroup: chatJID.Server == types.GroupServer},
		ID:            id,
	}
	if info.IsGroup {
		if info.Sender, err = types.ParseJID(sender); err != nil && !fromMe {
			return false
		}
		if fromMe {
			info.Sender = b.ownJID(chat)
		}
	}
	key := sticker
	if key == "" {
		key = chat + "/" + id
	}
	r := &b.rmr
	r.mu.Lock()
	r.init()
	r.tries[key]++
	r.pending[id] = &reupload{chat: chat, id: id, key: m.GetMediaKey(), enc: m.GetFileEncSHA256(), sticker: sticker, at: b.now(),
		wipes: b.wipes.Load()}
	r.mu.Unlock()
	if err := cli.SendMediaRetryReceipt(ctx, info, m.GetMediaKey()); err != nil {
		b.log.Infof("media retry %s in %s: %v", id, chat, err)
		r.mu.Lock()
		delete(r.pending, id)
		r.mu.Unlock()
		return false
	}
	b.log.Infof("media retry %s in %s: asked the phone (sticker %s)", id, chat, sticker)
	return true
}

// onMediaRetry handles the phone's answer to a media retry request: the
// message's media under a new direct path. The download it was for tries
// it, and the message's payload and the synced sticker take it on only
// once that download works (keepAnswer): the phone often uploads the file
// under a key it doesn't send, and a path stored with a key that can't
// open its file was sent on to others when the sticker was sent again.
func (b *Backend) onMediaRetry(e *events.MediaRetry) {
	r := &b.rmr
	r.mu.Lock()
	r.init()
	p := r.pending[e.MessageID]
	delete(r.pending, e.MessageID)
	r.mu.Unlock()
	if p == nil {
		return
	}
	key := p.chat + "/" + p.id
	if p.sticker != "" {
		key = p.sticker
	}
	n, err := whatsmeow.DecryptMediaRetryNotification(e, p.key)
	if err != nil || n.GetResult() != waMmsRetry.MediaRetryNotification_SUCCESS || n.GetDirectPath() == "" {
		b.log.Infof("media retry %s in %s: %v (result %v)", p.id, p.chat, err, n.GetResult())
	} else if !b.sameAccount(p.wipes, func() { r.answer(key, p, n.GetDirectPath()) }) {
		return // asked by an account logged out of since
	}
	// Downloads again: with the new path, or else the next copy or the
	// failure marker.
	if p.sticker != "" {
		b.queueDownload(stickerChat, p.sticker)
	} else {
		b.queueDownload(p.chat, p.id)
	}
}

// keepAnswer stores the new direct path of answer a, whose file just
// downloaded with it: in its chat message's payload and, for a synced
// sticker, in wz_stickers, in place of failed, the link whose download
// failed. It reports a write that failed, after which the answer is kept
// and stored again later (both writes are the same again).
func (b *Backend) keepAnswer(ctx context.Context, a *reupload, failed string) error {
	var raw []byte
	err := b.db.QueryRowContext(ctx, `SELECT raw_payload FROM wz_messages WHERE chat = ? AND id = ?`, a.chat, a.id).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		var pm waE2E.Message
		if proto.Unmarshal(raw, &pm) == nil && repath(pm.ProtoReflect(), a.enc, a.path) {
			if err := b.store.setRawPayload(ctx, a.chat, a.id, &pm); err != nil {
				return err
			}
		}
		// The chat's copy shows again too, whatever comes of the rest.
		defer b.emit(model.MediaEvent{ChatID: a.chat, MsgID: a.id})
	}
	if a.sticker != "" {
		if err := b.keepStickerAnswer(ctx, a, failed); err != nil {
			return err
		}
	}
	return nil
}

// keepStickerHook, set by tests, runs between keepStickerAnswer's read
// and its write.
var keepStickerHook func()

// keepStickerAnswer gives the synced sticker of answer a its new link in
// place of failed, unless a send or sync gave it a link that works and
// lasts longer meanwhile. The write is a compare-and-swap on the record as
// it was read, tried again on the record as it is when another came
// between.
func (b *Backend) keepStickerAnswer(ctx context.Context, a *reupload, failed string) error {
	if len(a.enc) == 0 {
		return nil
	}
	for try := 0; try < 5; try++ {
		var blob []byte
		err := b.db.QueryRowContext(ctx, `SELECT blob FROM wz_stickers WHERE hash = ?`, a.sticker).Scan(&blob)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // a pack's, or gone
		}
		if err != nil {
			return err
		}
		var s waE2E.StickerMessage
		if len(blob) == 0 || proto.Unmarshal(blob, &s) != nil {
			return nil
		}
		// The failed link never stays, however long it would have lasted.
		cur := linkExpiry(s.GetDirectPath())
		if s.GetDirectPath() != failed && cur > linkExpiry(a.path) && cur > b.now().Unix() {
			return nil
		}
		if !bytes.Equal(s.GetFileEncSHA256(), a.enc) {
			// The chat copy asked about has the same file under keys of
			// its own (stickerCopies), which opened the phone's upload:
			// the sticker takes them on.
			s.MediaKey, s.FileEncSHA256 = a.key, a.enc
		}
		s.DirectPath, s.URL = proto.String(a.path), nil
		if keepStickerHook != nil {
			keepStickerHook() // tests: another write here
		}
		next, err := proto.Marshal(&s)
		if err != nil {
			return err
		}
		res, err := b.db.ExecContext(ctx, `UPDATE wz_stickers SET blob = ? WHERE hash = ? AND blob = ?`, next, a.sticker, blob)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
		// Changed since it was read: look at it again.
	}
	return errors.New("the sticker kept changing")
}

// repath gives the media in m whose encrypted file hash is enc a new
// direct path, wherever it is nested, and drops its old URL. It reports
// whether it found it.
func repath(m protoreflect.Message, enc []byte, path string) bool {
	found := false
	fds := m.Descriptor().Fields()
	dp, eh := fds.ByName("directPath"), fds.ByName("fileEncSHA256")
	if dp != nil && eh != nil && dp.Kind() == protoreflect.StringKind && eh.Kind() == protoreflect.BytesKind &&
		len(enc) > 0 && bytes.Equal(m.Get(eh).Bytes(), enc) {
		m.Set(dp, protoreflect.ValueOfString(path))
		if u := fds.ByName("URL"); u != nil {
			m.Clear(u)
		}
		found = true
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() == protoreflect.MessageKind && !fd.IsList() && !fd.IsMap() && repath(v.Message(), enc, path) {
			found = true
		}
		return true
	})
	return found
}
