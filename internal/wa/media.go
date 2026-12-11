package wa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// avatarTTL is how long a cached profile picture is trusted before refetching.
const avatarTTL = 24 * time.Hour

// fetcher runs background downloads one at a time, newest request first:
// the most recent requests are what's on screen right now.
type fetcher struct {
	mu      sync.Mutex
	stack   []fetchJob
	pending map[string]bool
	wake    chan struct{}
}

type fetchJob struct {
	key string
	run func()
}

func newFetcher() *fetcher {
	return &fetcher{pending: make(map[string]bool), wake: make(chan struct{}, 1)}
}

// add queues job under key and reports whether it did: not when the same
// key is already queued.
func (f *fetcher) add(key string, job func()) bool {
	f.mu.Lock()
	if f.pending[key] {
		f.mu.Unlock()
		return false
	}
	f.pending[key] = true
	f.stack = append(f.stack, fetchJob{key, func() {
		job()
		f.mu.Lock()
		delete(f.pending, key)
		f.mu.Unlock()
	}})
	f.mu.Unlock()
	select {
	case f.wake <- struct{}{}:
	default:
	}
	return true
}

// drop takes the job queued under key out of the queue, and reports
// whether it was still in it: not when it already runs.
func (f *fetcher) drop(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, j := range f.stack {
		if j.key == key {
			f.stack = slices.Delete(f.stack, i, i+1)
			delete(f.pending, key)
			return true
		}
	}
	return false
}

func (f *fetcher) run(ctx context.Context, gap time.Duration) {
	for {
		f.mu.Lock()
		var job func()
		if n := len(f.stack); n > 0 {
			job = f.stack[n-1].run
			f.stack = f.stack[:n-1]
		}
		f.mu.Unlock()
		if job == nil {
			select {
			case <-ctx.Done():
				return
			case <-f.wake:
			}
			continue
		}
		job()
		select {
		case <-ctx.Done():
			return
		case <-time.After(gap):
		}
	}
}

func fileKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		io.WriteString(h, p)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func (b *Backend) avatarPath(id string) string {
	return filepath.Join(b.dataDir, "avatars", fileKey(id)+".jpg")
}

// Avatar implements model.Backend. An empty cache file means "no picture".
func (b *Backend) Avatar(id string) []byte {
	path := b.avatarPath(id)
	st, err := os.Stat(path)
	fresh := err == nil && time.Since(st.ModTime()) < avatarTTL
	if !fresh {
		b.avatars.add(id, func() { b.fetchAvatar(id) })
	}
	if err != nil || st.Size() == 0 {
		return nil
	}
	data, _ := os.ReadFile(path)
	return data
}

// AvatarKnown implements model.Backend: the cache file is there, a
// picture or empty for none, even if it's old.
func (b *Backend) AvatarKnown(id string) bool {
	_, err := os.Stat(b.avatarPath(id))
	return err == nil
}

func (b *Backend) fetchAvatar(id string) {
	cli := b.client()
	if cli == nil || !cli.IsConnected() {
		return
	}
	jid, err := types.ParseJID(id)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	path := b.avatarPath(id)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)

	info, err := b.pictureInfo(ctx, cli, jid, true)
	switch {
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet), errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized),
		err == nil && info == nil:
		if os.WriteFile(path, nil, 0o600) == nil {
			b.emit(model.AvatarEvent{ID: id})
		}
		return
	case err != nil:
		b.log.Debugf("profile picture of %s: %v", id, err)
		return
	}
	data, err := httpGet(ctx, info.URL)
	if err != nil {
		b.log.Debugf("download profile picture of %s: %v", id, err)
		return
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		b.log.Warnf("save profile picture: %v", err)
		return
	}
	b.emit(model.AvatarEvent{ID: id})
}

// pictureInfo asks where the profile picture of jid is: its preview, or
// the full picture.
func (b *Backend) pictureInfo(ctx context.Context, cli *whatsmeow.Client, jid types.JID, preview bool) (*types.ProfilePictureInfo, error) {
	if isChannel(jid) {
		// Channel pictures come with their metadata, not the profile API.
		return b.channelPictureInfo(ctx, jid)
	}
	params := &whatsmeow.GetProfilePictureParams{Preview: preview, IsCommunity: b.store.isCommunity(ctx, jid.String())}
	info, err := cli.GetProfilePictureInfo(ctx, jid, params)
	// Your own picture may only be found under your other ID (the LID
	// of a phone number, or the other way round).
	if other := b.ownOtherID(jid); !other.IsEmpty() && (err != nil || info == nil) {
		if i, e := cli.GetProfilePictureInfo(ctx, other, params); e == nil && i != nil {
			info, err = i, nil
		}
	}
	return info, err
}

// ProfilePhoto implements model.Backend. The full picture isn't kept: it
// is only fetched to be looked at. A channel's is its preview.
func (b *Backend) ProfilePhoto(id string) []byte {
	cli := b.client()
	jid, err := types.ParseJID(id)
	if cli == nil || !cli.IsConnected() || err != nil {
		return b.Avatar(id)
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	info, err := b.pictureInfo(ctx, cli, jid, false)
	if err != nil || info == nil {
		if err != nil {
			b.log.Debugf("full profile picture of %s: %v", id, err)
		}
		return b.Avatar(id)
	}
	data, err := httpGet(ctx, info.URL)
	if err != nil {
		b.log.Debugf("download full profile picture of %s: %v", id, err)
		return b.Avatar(id)
	}
	return data
}

// ownOtherID returns your LID for your phone number JID and your phone
// number JID for your LID, or an empty JID for anyone else.
func (b *Backend) ownOtherID(j types.JID) types.JID {
	cli := b.client()
	if cli == nil || cli.Store.ID == nil || cli.Store.LID.IsEmpty() {
		return types.EmptyJID
	}
	pn, lid := cli.Store.ID.ToNonAD(), cli.Store.LID.ToNonAD()
	switch j = j.ToNonAD(); j {
	case pn:
		return lid
	case lid:
		return pn
	}
	return types.EmptyJID
}

// onPicture refreshes the cached picture of a user or group that changed
// it, under each ID the UI may ask for it by.
func (b *Backend) onPicture(e *events.Picture) {
	ctx := b.ctx
	j := e.JID.ToNonAD()
	ids := []types.JID{j, b.canonical(ctx, j)}
	if other := b.ownOtherID(j); !other.IsEmpty() {
		ids = append(ids, other)
	}
	seen := map[string]bool{}
	for _, jid := range ids {
		id := jid.String()
		if seen[id] {
			continue
		}
		seen[id] = true
		if e.Remove {
			if os.WriteFile(b.avatarPath(id), nil, 0o600) == nil {
				b.emit(model.AvatarEvent{ID: id})
			}
			continue
		}
		b.avatars.add(id, func() { b.fetchAvatar(id) }) // emits AvatarEvent
	}
}

func (b *Backend) channelPictureInfo(ctx context.Context, jid types.JID) (*types.ProfilePictureInfo, error) {
	if url := b.store.channelPicture(ctx, jid.String()); url != "" {
		return &types.ProfilePictureInfo{URL: url}, nil
	}
	n, err := b.client().GetNewsletterInfo(ctx, jid)
	if err != nil || n == nil {
		return nil, err
	}
	url := pictureURL(&n.ThreadMeta.Preview)
	if url == "" {
		url = pictureURL(n.ThreadMeta.Picture)
	}
	if url == "" {
		return nil, whatsmeow.ErrProfilePictureNotSet
	}
	return &types.ProfilePictureInfo{URL: url}, nil
}

func httpGet(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 10<<20))
}

func (b *Backend) mediaPath(chatID, msgID string) string {
	return filepath.Join(b.dataDir, "media", fileKey(chatID, msgID))
}

// failedPath marks a download that failed permanently (e.g. the media expired
// on WhatsApp's servers). Synced stickers use another name: before they could
// come from a chat's copy (stickerFromChats), they were marked ".failed".
func (b *Backend) failedPath(chatID, msgID string) string {
	if chatID == stickerChat {
		return b.mediaPath(chatID, msgID) + ".gone"
	}
	return b.mediaPath(chatID, msgID) + ".failed"
}

// MediaData implements model.Backend. Media with a failedPath marker is not
// downloaded again, unless it is a synced sticker whose link changed since
// (stickerLinkChanged).
func (b *Backend) MediaData(chatID, msgID string) []byte {
	if chatID == packChat {
		return b.store.packTray(b.ctx, msgID)
	}
	path := b.mediaPath(chatID, msgID)
	key := msgID
	if chatID != stickerChat {
		key = chatID + "/" + msgID
	}
	if data, err := os.ReadFile(path); err == nil {
		if b.rmr.due(key, b.now()) {
			// A kept sticker's file shows while the phone's new link,
			// whose download failed for a while, is tried again: only
			// once it works is the link stored, for sending it on.
			b.queueDownload(chatID, msgID)
		}
		return data
	}
	if _, err := os.Stat(b.failedPath(chatID, msgID)); err == nil {
		switch {
		case b.rmr.answerFor(key) != nil:
			// The phone's new path came after the marker, and a download
			// of it hasn't worked or failed for good yet: try it.
		case chatID != stickerChat:
			b.queueKeptSticker(chatID, msgID)
			return nil
		case !b.stickerLinkChanged(msgID):
			return nil
		}
		_ = os.Remove(b.failedPath(chatID, msgID))
	}
	b.queueDownload(chatID, msgID)
	return nil
}

// queueKeptSticker looks for the file of a chat message whose
// download failed among the stickers kept here (keptSticker): it may be a
// sticker whose own file can't be read. It looks once until another
// synced or pack sticker's file comes (keptGen).
func (b *Backend) queueKeptSticker(chatID, msgID string) {
	key := chatID + "/" + msgID
	b.keptMu.Lock()
	tried := b.keptTried[key] == b.keptGen.Load()+1
	b.keptMu.Unlock()
	if tried {
		return // looked for since the last sticker's file came
	}
	// A look already queued or under way is left to note what it saw.
	b.downloads.add(key+"#kept", func() {
		// The count of files come when this look began: one that comes
		// during it makes the next ask look again.
		gen := b.keptGen.Load() + 1
		media, blob, err := b.store.mediaBlob(b.ctx, chatID, msgID)
		m := &waE2E.StickerMessage{}
		if err == nil && media == model.MediaSticker && proto.Unmarshal(blob, m) == nil && b.keptSticker(chatID, msgID, m) {
			return
		}
		b.keptMu.Lock()
		if b.keptTried == nil {
			b.keptTried = make(map[string]uint64)
		}
		b.keptTried[key] = gen
		b.keptMu.Unlock()
	})
}

// keptChanged notes that synced or pack stickers' files or records came:
// chat stickers that found none of theirs look again (queueKeptSticker).
func (b *Backend) keptChanged() {
	b.keptGen.Add(1)
}

// keptSticker gives a chat message's sticker the file of the same sticker
// kept here (an added pack's, a synced or a recent one, under its SHA-256),
// checked against the hash the message names, and reports whether it did.
// Phones show a sticker from WhatsApp's own packs the same way: some come
// with a link to a file encrypted under other keys than the message's
// (Chomp and Flump's, December 2026), which no download can read.
func (b *Backend) keptSticker(chatID, msgID string, m *waE2E.StickerMessage) bool {
	// Read and written whole before a wipe, or after it (when there's
	// nothing to read).
	var ok bool
	b.sameAccount(b.wipes.Load(), func() { ok = b.keptStickerLocked(chatID, msgID, m) })
	return ok
}

func (b *Backend) keptStickerLocked(chatID, msgID string, m *waE2E.StickerMessage) bool {
	sha := m.GetFileSHA256()
	if len(sha) != 32 {
		return false
	}
	hash := hex.EncodeToString(sha)
	// Only a sticker this account knows (synced, or of an added pack):
	// files outlive a logout, the records don't.
	if _, err := b.store.stickerBlob(b.ctx, hash); err != nil {
		return false
	}
	data, err := os.ReadFile(b.mediaPath(stickerChat, hash))
	if err != nil {
		return false
	}
	if sum := sha256.Sum256(data); string(sum[:]) != string(sha) {
		return false
	}
	path := b.mediaPath(chatID, msgID)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if err := writeWhole(path, data); err != nil {
		b.log.Warnf("save media: %v", err)
		return false
	}
	_ = os.Remove(b.failedPath(chatID, msgID))
	b.emit(model.MediaEvent{ChatID: chatID, MsgID: msgID})
	return true
}

// queueDownload downloads a message's picture or sticker in the
// background. The sticker picker's are many and small: nobody follows
// those.
func (b *Backend) queueDownload(chatID, msgID string) {
	var t *transfer
	if chatID != stickerChat {
		t = b.beginTransfer(chatID, msgID, false)
	}
	queued := b.downloads.add(chatID+"/"+msgID, func() {
		defer t.end() // after the MediaEvent
		b.download(t.context(b.ctx), chatID, msgID)
	})
	if !queued {
		t.end()
	}
}

func (b *Backend) download(ctx context.Context, chatID, msgID string) {
	// Before anything of the account is read: a wipe after it drops what
	// the download gets.
	wipes := b.wipes.Load()
	key := msgID
	if chatID != stickerChat {
		key = chatID + "/" + msgID
	}
	if a, failed := b.rmr.toStore(key); a != nil {
		if _, err := os.Stat(b.mediaPath(chatID, msgID)); err == nil {
			// Its file came and was saved; storing its link failed. That
			// needs no connection, nor the link to work still.
			b.storeAnswer(b.ctx, chatID, msgID, key, a, failed)
			return
		}
	}
	cli := b.client()
	if cli == nil || !cli.IsConnected() {
		return
	}
	if b.rmr.waiting(key, b.now()) {
		return // the phone is uploading it again (reupload.go)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	media, blob, err := b.store.mediaBlob(ctx, chatID, msgID)
	if err != nil || len(blob) == 0 {
		return
	}
	var get func() ([]byte, error)
	var sticker *waE2E.StickerMessage
	var answer *reupload // a media retry's new path, being tried
	var failed string    // the link it stands in for
	switch media {
	case model.MediaImage:
		m := &waE2E.ImageMessage{}
		err = proto.Unmarshal(blob, m)
		get = func() ([]byte, error) { return cli.Download(ctx, m) }
	case model.MediaSticker:
		sticker = &waE2E.StickerMessage{}
		err = proto.Unmarshal(blob, sticker)
		if a := b.rmr.answerFor(key); err == nil && a != nil {
			failed = sticker.GetDirectPath()
			switch {
			case bytes.Equal(sticker.GetFileEncSHA256(), a.enc):
				// The phone uploaded it again (onMediaRetry): try its new path.
				sticker.DirectPath, sticker.URL = proto.String(a.path), nil
				answer = a
			case chatID == stickerChat && len(a.key) > 0:
				// A synced sticker asks through a chat copy of its file
				// (stickerCopies), which may be under other keys: the
				// copy's open the phone's upload.
				sticker = proto.Clone(sticker).(*waE2E.StickerMessage)
				sticker.MediaKey, sticker.FileEncSHA256 = a.key, a.enc
				sticker.DirectPath, sticker.URL = proto.String(a.path), nil
				answer = a
			default:
				b.rmr.dropAnswer(key, a)
			}
		}
		if err == nil && sticker.GetDirectPath() == "" && chatID == stickerChat {
			// A sticker of a pack, which came in its zip (packs.go).
			b.refetchPackSticker(ctx, msgID, wipes)
			return
		}
		// A retry answer is tried first, even with the file here: only
		// its download shows that its link works, to be stored.
		if err == nil && chatID != stickerChat && answer == nil && b.keptSticker(chatID, msgID, sticker) {
			return // the same sticker is here already: no download
		}
		get = func() ([]byte, error) { return cli.Download(ctx, sticker) }
	case model.MediaStickerPack:
		m := &waE2E.StickerPackMessage{}
		err = proto.Unmarshal(blob, m)
		get = func() ([]byte, error) { return downloadPackThumb(ctx, cli, m) }
	case model.MediaNone:
		// A link preview's big picture (linkImageOf).
		m := &waE2E.ExtendedTextMessage{}
		err = proto.Unmarshal(blob, m)
		get = func() ([]byte, error) { return cli.DownloadThumbnail(ctx, m) }
	default:
		return
	}
	if err != nil {
		return
	}
	data, err := get()
	b.downloaded(ctx, cli, chatID, msgID, key, sticker, answer, failed, data, err, wipes)
}

// downloadedHook, set by tests, runs in downloaded after its first check
// of the account, where a wipe may come.
var downloadedHook func()

// downloaded handles what a download got: data, or the error err. sticker
// is the sticker downloaded, if it is one, and answer the media retry
// answer tried, in place of the link failed. wipes is the count of wipes
// when the download began: one since drops what it got, which was the
// old account's.
func (b *Backend) downloaded(ctx context.Context, cli *whatsmeow.Client, chatID, msgID, key string,
	sticker *waE2E.StickerMessage, answer *reupload, failed string, data []byte, err error, wipes uint64) {
	if b.wipes.Load() != wipes {
		return
	}
	if downloadedHook != nil {
		downloadedHook() // tests: a wipe from here on
	}
	path := b.mediaPath(chatID, msgID)
	if errors.Is(err, whatsmeow.ErrInvalidMediaSHA256) && chatID == stickerChat && len(data) > 0 {
		// A synced sticker's plaintext hash comes from its app state index,
		// which may be missing or a different hash. The file passed its MAC
		// check, so file it under the hash it really has.
		if answer != nil {
			b.rmr.dropAnswer(key, answer)
		}
		b.sameAccount(wipes, func() { b.rehashSticker(msgID, data) })
		return
	}
	// A sticker's expired link (403) is as dead as a missing file: only
	// the phone can upload it again (reupload.go).
	dead := errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404) || errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410) ||
		sticker != nil && (errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith403) ||
			// A file the phone uploaded again under a key we don't have
			// (reupload.go): downloading it again won't help.
			errors.Is(err, whatsmeow.ErrInvalidMediaEncSHA256) || errors.Is(err, whatsmeow.ErrInvalidMediaHMAC))
	if err != nil {
		b.log.Infof("download media %s: %v", msgID, err)
	}
	// An answer's failure is noted before anything else shows the
	// sticker, or what shows it would ask for the answer again at once.
	if answer != nil && dead {
		// Its file can't be read: trying it again won't help.
		b.rmr.dropAnswer(key, answer)
	} else if answer != nil && err != nil {
		// After anything else (a timeout) it's tried again, in a while.
		b.rmr.retryLater(key, answer, b.now().Add(answerRetry))
	}
	if err != nil && answer != nil {
		if _, serr := os.Stat(path); serr == nil {
			return // a retry while a file shows: it stays as it is
		}
	}
	if err != nil && chatID == stickerChat && b.stickerFromChats(ctx, cli, msgID) {
		return
	}
	if err != nil && answer != nil && chatID != stickerChat && b.keptSticker(chatID, msgID, sticker) {
		// The answer was tried first; the same sticker's file kept here
		// shows meanwhile.
		return
	}
	if dead && sticker != nil {
		if chatID == stickerChat {
			if b.askStickerReupload(ctx, cli, msgID, sticker.GetFileSHA256()) {
				return
			}
		} else if b.askChatReupload(ctx, cli, chatID, msgID, sticker) {
			return
		}
	}
	if err != nil {
		if dead {
			// A synced sticker's marker names the dead link: the sticker
			// downloads again once it has another (stickerLinkChanged).
			var mark []byte
			if sticker != nil && chatID == stickerChat {
				mark = []byte(sticker.GetDirectPath())
			}
			if b.sameAccount(wipes, func() {
				_ = os.MkdirAll(filepath.Dir(path), 0o700)
				_ = os.WriteFile(b.failedPath(chatID, msgID), mark, 0o600)
			}) {
				b.emit(model.MediaEvent{ChatID: chatID, MsgID: msgID})
			}
		}
		return
	}
	// Whole or not at all: a retry may write over a file that shows. And
	// only while the account is the one that began the download.
	var werr error
	if !b.sameAccount(wipes, func() {
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		werr = writeWhole(path, data)
	}) {
		return
	}
	if err := werr; err != nil {
		b.log.Warnf("save media: %v", err)
		if answer != nil {
			b.rmr.retryLater(key, answer, b.now().Add(answerRetry))
		}
		return
	}
	if answer != nil {
		b.rmr.downloadedOnly(key, answer, failed)
		b.storeAnswer(ctx, chatID, msgID, key, answer, failed)
	}
	b.emit(model.MediaEvent{ChatID: chatID, MsgID: msgID})
}

// writeWhole writes data to path through a temporary file renamed over it,
// so a write that fails part way (a full disk) leaves nothing at path:
// MediaData shows any file it finds there.
func writeWhole(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o600)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// storeRetry is how long storeAnswer waits to store a link again after
// a write failed (a variable for tests).
var storeRetry = answerRetry

// storeAnswer stores the link of answer a, kept for key (the download of
// msgID in chatID), whose file downloaded and was saved, in place of
// failed. Until that works the answer is kept and stored again in a
// while, without downloading again: a timer queues it, since the sticker
// shows meanwhile and may not be asked for again.
func (b *Backend) storeAnswer(ctx context.Context, chatID, msgID, key string, a *reupload, failed string) {
	var err error
	if !b.sameAccount(a.wipes, func() { err = b.keepAnswer(ctx, a, failed) }) {
		return // an answer to an account logged out of since
	}
	if err != nil {
		b.log.Warnf("media retry: store the new link of %s: %v", a.id, err)
		b.rmr.retryLater(key, a, b.now().Add(answerRetry))
		time.AfterFunc(storeRetry, func() {
			if b.ctx.Err() == nil && b.rmr.answerFor(key) == a {
				b.queueDownload(chatID, msgID)
			}
		})
		return
	}
	b.rmr.dropAnswer(key, a)
}
