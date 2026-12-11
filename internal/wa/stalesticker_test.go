package wa

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestStickerUploadStale checks that a sticker whose link expires within
// staleMargin is uploaded again from its file as it's sent, and that one
// with a link that lasts, no file here or a sound goes as it is.
func TestStickerUploadStale(t *testing.T) {
	b := testBackend(t)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	b.clock = func() time.Time { return now }
	data := []byte("a sticker's file")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	link := func(d time.Duration) *string {
		return proto.String(fmt.Sprintf("/v/t62.15575-24/x.enc?oe=%X&_nc_sid=1", now.Add(d).Unix()))
	}
	put := func(s *waE2E.StickerMessage) {
		t.Helper()
		if err := b.store.putSticker(b.ctx, b.db, hash, s, now.Unix(), 0); err != nil {
			t.Fatal(err)
		}
	}
	sticker := &model.Message{ChatID: stickerChat, ID: hash}
	mime := proto.String("application/was")

	// Expiring in an hour, but no file here: it goes as it is.
	put(&waE2E.StickerMessage{FileSHA256: sum[:], MediaKey: []byte("k"), DirectPath: link(time.Hour), Mimetype: mime})
	if e, _, loading := b.stickerUpload(sticker); e != nil || loading {
		t.Fatalf("no file: %v, loading %v", e, loading)
	}
	path := b.mediaPath(stickerChat, hash)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	e, got, _ := b.stickerUpload(sticker)
	if e == nil || string(got) != string(data) {
		t.Fatalf("an expiring link isn't uploaded again: %v", e)
	}
	if e.GetDirectPath() != "" || e.MediaKey != nil || e.GetMimetype() != "application/was" {
		t.Fatalf("upload's sticker = %v", e)
	}

	// A link that lasts a week goes as it is.
	if _, err := b.db.Exec(`DELETE FROM wz_stickers`); err != nil {
		t.Fatal(err)
	}
	put(&waE2E.StickerMessage{FileSHA256: sum[:], MediaKey: []byte("k"), DirectPath: link(7 * 24 * time.Hour)})
	if e, _, _ := b.stickerUpload(sticker); e != nil {
		t.Fatalf("a lasting link is uploaded again: %v", e)
	}

	// An expired one with a sound goes as it is: its sound would be lost.
	if _, err := b.db.Exec(`DELETE FROM wz_stickers`); err != nil {
		t.Fatal(err)
	}
	put(&waE2E.StickerMessage{FileSHA256: sum[:], MediaKey: []byte("k"), DirectPath: link(-time.Hour),
		Audio: &waE2E.StickerMessage_AudioMessage{AudioMessage: &waE2E.AudioMessage{}}})
	if e, _, _ := b.stickerUpload(sticker); e != nil {
		t.Fatalf("a sticker with a sound is uploaded again: %v", e)
	}
}

// TestRetryAnswerKept checks that a media retry's new path is kept for
// one download, and stored only by keepAnswer, after that download.
func TestRetryAnswerKept(t *testing.T) {
	b := testBackend(t)
	enc := []byte("enc-hash")
	st := &waE2E.StickerMessage{FileEncSHA256: enc, DirectPath: proto.String("/v/old"), MediaKey: []byte("k")}
	m := &model.Message{ID: "m1", ChatID: "g@g.us", Kind: model.KindSticker, Media: model.MediaSticker}
	if err := b.store.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{StickerMessage: st})}); err != nil {
		t.Fatal(err)
	}
	path := func() string {
		_, blob, err := b.store.mediaBlob(b.ctx, m.ChatID, m.ID)
		var s waE2E.StickerMessage
		if err != nil || proto.Unmarshal(blob, &s) != nil {
			t.Fatal(err)
		}
		return s.GetDirectPath()
	}

	key := m.ChatID + "/" + m.ID
	b.rmr.answer(key, &reupload{chat: m.ChatID, id: m.ID, enc: enc}, "/v/new")
	if path() != "/v/old" {
		t.Fatal("the answer was stored before a download tried it")
	}
	a := b.rmr.answerFor(key)
	if a == nil || a.path != "/v/new" {
		t.Fatalf("answer = %+v", a)
	}
	// A download that timed out leaves it for the next one.
	if b.rmr.answerFor(key) != a {
		t.Fatal("the answer was lost before a download worked with it")
	}
	b.rmr.dropAnswer(key, a)
	if b.rmr.answerFor(key) != nil {
		t.Fatal("the answer was kept after a download worked with it")
	}
	b.keepAnswer(b.ctx, a, "/v/old")
	if got := path(); got != "/v/new" {
		t.Fatalf("path after a download worked = %q", got)
	}
}

// TestRetryAnswerCopyKeys checks that a synced sticker asking through a
// chat copy of its file under other keys takes on that copy's keys once
// the phone's upload opened with them.
func TestRetryAnswerCopyKeys(t *testing.T) {
	b := testBackend(t)
	sum := sha256.Sum256([]byte("a sticker"))
	hash := hex.EncodeToString(sum[:])
	own := &waE2E.StickerMessage{FileSHA256: sum[:], FileEncSHA256: []byte("synced-enc"), MediaKey: []byte("synced-key"),
		DirectPath: proto.String("/v/old")}
	if err := b.store.putSticker(b.ctx, b.db, hash, own, 1, 0); err != nil {
		t.Fatal(err)
	}
	b.keepAnswer(b.ctx, &reupload{chat: "g@g.us", id: "m1", key: []byte("copy-key"), enc: []byte("copy-enc"),
		sticker: hash, path: "/v/new"}, "/v/old")
	blob, err := b.store.stickerBlob(b.ctx, hash)
	var s waE2E.StickerMessage
	if err != nil || proto.Unmarshal(blob, &s) != nil {
		t.Fatal(err)
	}
	if s.GetDirectPath() != "/v/new" || string(s.GetMediaKey()) != "copy-key" || string(s.GetFileEncSHA256()) != "copy-enc" {
		t.Fatalf("sticker = %v", &s)
	}
}

// TestRetryAnswerKeepsNewerLink checks that a retry answer that worked
// doesn't replace a link that works and lasts longer, given to the
// synced sticker while the download ran.
func TestRetryAnswerKeepsNewerLink(t *testing.T) {
	b := testBackend(t)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	b.clock = func() time.Time { return now }
	sum := sha256.Sum256([]byte("a sticker"))
	hash := hex.EncodeToString(sum[:])
	link := func(d time.Duration) string {
		return fmt.Sprintf("/v/t62.15575-24/x.enc?oe=%X&_nc_sid=1", now.Add(d).Unix())
	}
	newer := &waE2E.StickerMessage{FileSHA256: sum[:], FileEncSHA256: []byte("synced-enc"), MediaKey: []byte("synced-key"),
		DirectPath: proto.String(link(30 * 24 * time.Hour))}
	if err := b.store.putSticker(b.ctx, b.db, hash, newer, 1, 0); err != nil {
		t.Fatal(err)
	}
	answer := &reupload{chat: "g@g.us", id: "m1", key: []byte("copy-key"), enc: []byte("copy-enc"),
		sticker: hash, path: link(14 * 24 * time.Hour)}
	stored := func() *waE2E.StickerMessage {
		t.Helper()
		blob, err := b.store.stickerBlob(b.ctx, hash)
		var s waE2E.StickerMessage
		if err != nil || proto.Unmarshal(blob, &s) != nil {
			t.Fatal(err)
		}
		return &s
	}
	b.keepAnswer(b.ctx, answer, link(time.Hour)) // the link that failed was another
	if s := stored(); s.GetDirectPath() != link(30*24*time.Hour) || string(s.GetMediaKey()) != "synced-key" {
		t.Fatalf("the newer link was replaced: %v", s)
	}
	// The link that failed (a 404) is replaced, however long it would
	// have lasted.
	b.keepAnswer(b.ctx, answer, link(30*24*time.Hour))
	if s := stored(); s.GetDirectPath() != link(14*24*time.Hour) || string(s.GetMediaKey()) != "copy-key" {
		t.Fatalf("the failed link stayed: %v", s)
	}
}

// TestRetryAnswersWiped checks that the phone's answers about an
// account's media go with the account's data.
func TestRetryAnswersWiped(t *testing.T) {
	b := testBackend(t)
	b.rmr.answer("hash", &reupload{chat: "g@g.us", id: "m1", key: []byte("k"), enc: []byte("e")}, "/v/new")
	kept := b.mediaPath(stickerChat, "hash")
	_ = os.MkdirAll(filepath.Dir(kept), 0o700)
	if err := os.WriteFile(kept, []byte("a sticker"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.wipeData()
	if b.rmr.answerFor("hash") != nil {
		t.Error("an answer outlived the wipe of its account")
	}
	if _, err := os.Stat(kept); err == nil {
		t.Error("the account's media files outlived its wipe")
	}
}

// TestRetryAnswerAgain checks that an answer whose download failed for a
// while (a timeout) is tried again, in a while, while its sticker shows
// from a file kept here.
func TestRetryAnswerAgain(t *testing.T) {
	b := testBackend(t)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	b.clock = func() time.Time { return now }
	b.downloads = newFetcher() // not run: what's queued stays queued
	const chat, id = "g@g.us", "m1"
	key := chat + "/" + id
	path := b.mediaPath(chat, id)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	queued := func() bool {
		b.downloads.mu.Lock()
		defer b.downloads.mu.Unlock()
		return b.downloads.pending[key]
	}

	b.rmr.answer(key, &reupload{chat: chat, id: id, enc: []byte("e")}, "/v/new")
	a := b.rmr.answerFor(key)
	b.rmr.retryLater(key, a, now.Add(answerRetry)) // its download timed out
	if got := string(b.MediaData(chat, id)); got != "kept" || queued() {
		t.Fatalf("file %q, queued %v: tried again at once", got, queued())
	}
	now = now.Add(answerRetry)
	if got := string(b.MediaData(chat, id)); got != "kept" || !queued() {
		t.Fatalf("file %q, queued %v: not tried again", got, queued())
	}
	// Once it worked (or showed its file unreadable) it's not tried again.
	b.downloads.drop(key)
	b.rmr.dropAnswer(key, a)
	b.MediaData(chat, id)
	if queued() {
		t.Error("tried again after it was dropped")
	}
}

// TestRetryAnswerStoreFails checks that an answer whose link fails to be
// stored (here, the synced sticker's write) is kept and stored again
// without downloading, and that the chat's copy, stored already, shows.
func TestRetryAnswerStoreFails(t *testing.T) {
	b := testBackend(t)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	b.clock = func() time.Time { return now }
	const chat, id = "g@g.us", "m1"
	data := []byte("a sticker")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	enc := []byte("enc")
	st := &waE2E.StickerMessage{FileSHA256: sum[:], FileEncSHA256: enc, MediaKey: []byte("k"), DirectPath: proto.String("/v/old")}
	m := &model.Message{ID: id, ChatID: chat, Kind: model.KindSticker, Media: model.MediaSticker}
	if err := b.store.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{StickerMessage: st})}); err != nil {
		t.Fatal(err)
	}
	if err := b.store.putSticker(b.ctx, b.db, hash, st, 1, 0); err != nil {
		t.Fatal(err)
	}
	// The sticker's file is saved; its write fails, reads still work.
	path := b.mediaPath(stickerChat, hash)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.Exec(`CREATE TRIGGER no_sticker_writes BEFORE UPDATE ON wz_stickers
		BEGIN SELECT RAISE(ABORT, 'no writes'); END`); err != nil {
		t.Fatal(err)
	}
	b.Poll()
	b.rmr.answer(hash, &reupload{chat: chat, id: id, key: []byte("k"), enc: enc, sticker: hash}, "/v/new")
	a := b.rmr.answerFor(hash)
	b.downloaded(b.ctx, nil, stickerChat, hash, hash, st, a, "/v/old", data, nil, b.wipes.Load())

	chatPath := func() string {
		_, blob, err := b.store.mediaBlob(b.ctx, chat, id)
		var s waE2E.StickerMessage
		if err != nil || proto.Unmarshal(blob, &s) != nil {
			t.Fatal(err)
		}
		return s.GetDirectPath()
	}
	stickerPath := func() string {
		blob, err := b.store.stickerBlob(b.ctx, hash)
		var s waE2E.StickerMessage
		if err != nil || proto.Unmarshal(blob, &s) != nil {
			t.Fatal(err)
		}
		return s.GetDirectPath()
	}
	if chatPath() != "/v/new" || stickerPath() != "/v/old" {
		t.Fatalf("chat %q, sticker %q", chatPath(), stickerPath())
	}
	shown := false
	for _, e := range b.Poll() {
		if me, ok := e.(model.MediaEvent); ok && me.ChatID == chat && me.MsgID == id {
			shown = true
		}
	}
	if !shown {
		t.Error("the chat's copy, stored already, wasn't shown again")
	}
	if got, _ := b.rmr.toStore(hash); got != a {
		t.Fatal("the answer isn't kept to be stored again")
	}

	// Later, with writes working again, it's stored without a download
	// (no client here: one would return at once).
	if _, err := b.db.Exec(`DROP TRIGGER no_sticker_writes`); err != nil {
		t.Fatal(err)
	}
	now = now.Add(answerRetry)
	b.download(b.ctx, stickerChat, hash)
	if stickerPath() != "/v/new" || b.rmr.answerFor(hash) != nil {
		t.Errorf("sticker %q, answer kept %v", stickerPath(), b.rmr.answerFor(hash) != nil)
	}
}

// TestRetryAnswerTimeoutThenWorks follows a chat sticker through a media
// retry answer whose download times out, the same sticker's file kept
// here showing meanwhile, and a later download of the answer that works
// and stores its link.
func TestRetryAnswerTimeoutThenWorks(t *testing.T) {
	b := testBackend(t)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	b.clock = func() time.Time { return now }
	b.downloads = newFetcher() // not run: what's queued stays queued
	const chat, id = "g@g.us", "m1"
	key := chat + "/" + id
	data := []byte("the sticker's file")
	sum := sha256.Sum256(data)
	enc := []byte("enc")
	st := &waE2E.StickerMessage{FileSHA256: sum[:], FileEncSHA256: enc, MediaKey: []byte("k"), DirectPath: proto.String("/v/old")}
	m := &model.Message{ID: id, ChatID: chat, Kind: model.KindSticker, Media: model.MediaSticker}
	if err := b.store.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{StickerMessage: st})}); err != nil {
		t.Fatal(err)
	}
	if err := b.store.putSticker(b.ctx, b.db, hex.EncodeToString(sum[:]), st, 1, 0); err != nil {
		t.Fatal(err)
	}
	kept := b.mediaPath(stickerChat, hex.EncodeToString(sum[:]))
	_ = os.MkdirAll(filepath.Dir(kept), 0o700)
	if err := os.WriteFile(kept, data, 0o600); err != nil {
		t.Fatal(err)
	}
	queued := func() bool {
		b.downloads.mu.Lock()
		defer b.downloads.mu.Unlock()
		return b.downloads.pending[key]
	}
	storedPath := func() string {
		_, blob, err := b.store.mediaBlob(b.ctx, chat, id)
		var s waE2E.StickerMessage
		if err != nil || proto.Unmarshal(blob, &s) != nil {
			t.Fatal(err)
		}
		return s.GetDirectPath()
	}

	// The phone answers; the download of its link times out.
	b.rmr.answer(key, &reupload{chat: chat, id: id, key: []byte("k"), enc: enc}, "/v/new")
	a := b.rmr.answerFor(key)
	tried := proto.Clone(st).(*waE2E.StickerMessage)
	tried.DirectPath = proto.String(a.path)
	b.downloaded(b.ctx, nil, chat, id, key, tried, a, "/v/old", nil, context.DeadlineExceeded, b.wipes.Load())
	if got := string(b.MediaData(chat, id)); got != string(data) {
		t.Fatalf("the kept file doesn't show: %q", got)
	}
	if queued() || storedPath() != "/v/old" || b.rmr.answerFor(key) != a {
		t.Fatalf("queued %v, link %q, answer kept %v", queued(), storedPath(), b.rmr.answerFor(key) == a)
	}

	// A minute on, showing it tries the answer again; this time it works.
	now = now.Add(answerRetry)
	b.MediaData(chat, id)
	if !queued() {
		t.Fatal("the answer isn't tried again")
	}
	b.downloads.drop(key)
	b.downloaded(b.ctx, nil, chat, id, key, tried, a, "/v/old", data, nil, b.wipes.Load())
	if got := storedPath(); got != "/v/new" {
		t.Errorf("the working link isn't stored: %q", got)
	}
	if b.rmr.answerFor(key) != nil {
		t.Error("the answer is kept after it was stored")
	}
	if got := string(b.MediaData(chat, id)); got != string(data) || queued() {
		t.Errorf("file %q, queued %v after it worked", got, queued())
	}
}

// TestRetryAnswerStoreTimer checks that a link whose store failed is
// stored again by a timer, not only when its sticker is asked for again.
func TestRetryAnswerStoreTimer(t *testing.T) {
	b := testBackend(t)
	defer func(d time.Duration) { storeRetry = d }(storeRetry)
	storeRetry = 10 * time.Millisecond
	b.downloads = newFetcher() // not run: what's queued stays queued
	const chat, id = "g@g.us", "m1"
	key := chat + "/" + id
	b.rmr.answer(key, &reupload{chat: chat, id: id, enc: []byte("e")}, "/v/new")
	a := b.rmr.answerFor(key)
	_ = b.db.Close() // every store fails
	b.storeAnswer(b.ctx, chat, id, key, a, "/v/old")
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.downloads.mu.Lock()
		queued := b.downloads.pending[key]
		b.downloads.mu.Unlock()
		if queued {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the store wasn't tried again")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestDownloadedAfterWipe checks that a download that ends after the
// account's data was wiped (logged out) writes nothing of what it got.
func TestDownloadedAfterWipe(t *testing.T) {
	b := testBackend(t)
	const chat, id = "g@g.us", "m1"
	wipes := b.wipes.Load()
	b.wipeData()
	b.downloaded(b.ctx, nil, chat, id, chat+"/"+id, nil, nil, "", []byte("the old account's file"), nil, wipes)
	if _, err := os.Stat(b.mediaPath(chat, id)); err == nil {
		t.Error("a download that ended after the wipe wrote its file")
	}
}

// TestDownloadedWipedMidway checks that a wipe coming after a download's
// first check of the account leaves no file, nor failure marker, of the
// old account's.
func TestDownloadedWipedMidway(t *testing.T) {
	b := testBackend(t)
	defer func() { downloadedHook = nil }()
	downloadedHook = b.wipeData
	const chat, id = "g@g.us", "m1"
	key := chat + "/" + id
	b.downloaded(b.ctx, nil, chat, id, key, nil, nil, "", []byte("the old account's file"), nil, b.wipes.Load())
	if _, err := os.Stat(b.mediaPath(chat, id)); err == nil {
		t.Error("a download wiped midway wrote its file")
	}
	b.downloaded(b.ctx, nil, chat, id, key, nil, nil, "", nil, whatsmeow.ErrMediaDownloadFailedWith404, b.wipes.Load())
	if _, err := os.Stat(b.failedPath(chat, id)); err == nil {
		t.Error("a download wiped midway wrote its failure marker")
	}
	if _, err := os.Stat(filepath.Dir(b.mediaPath(chat, id))); err == nil {
		t.Error("the wiped media folder was made again")
	}
}

// TestRetryAnswerKeepsLinkSetMeanwhile checks that a link that works and
// lasts longer, given to the synced sticker between the retry's read of
// it and its write, stays.
func TestRetryAnswerKeepsLinkSetMeanwhile(t *testing.T) {
	b := testBackend(t)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	b.clock = func() time.Time { return now }
	sum := sha256.Sum256([]byte("a sticker"))
	hash := hex.EncodeToString(sum[:])
	link := func(d time.Duration) string {
		return fmt.Sprintf("/v/t62.15575-24/x.enc?oe=%X&_nc_sid=1", now.Add(d).Unix())
	}
	put := func(path string) {
		t.Helper()
		st := &waE2E.StickerMessage{FileSHA256: sum[:], FileEncSHA256: []byte("enc"), MediaKey: []byte("k"), DirectPath: proto.String(path)}
		if err := b.store.putSticker(b.ctx, b.db, hash, st, 1, 0); err != nil {
			t.Fatal(err)
		}
	}
	put(link(-time.Hour)) // the link whose download failed
	defer func() { keepStickerHook = nil }()
	keepStickerHook = func() {
		keepStickerHook = nil
		put(link(30 * 24 * time.Hour)) // a sync gives it a newer link
	}
	a := &reupload{chat: "g@g.us", id: "m1", key: []byte("k"), enc: []byte("enc"), sticker: hash, path: link(14 * 24 * time.Hour)}
	if err := b.keepAnswer(b.ctx, a, link(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	blob, err := b.store.stickerBlob(b.ctx, hash)
	var s waE2E.StickerMessage
	if err != nil || proto.Unmarshal(blob, &s) != nil {
		t.Fatal(err)
	}
	if s.GetDirectPath() != link(30*24*time.Hour) {
		t.Errorf("the link set meanwhile was replaced: %q", s.GetDirectPath())
	}
}

// TestSendStickerWipedMidway checks that a wipe coming right after
// sendStickerData's first check of the account leaves nothing of the
// sticker: no file, no pending message. Without it the send goes on.
func TestSendStickerWipedMidway(t *testing.T) {
	b := testBackend(t)
	defer func() { sendStickerHook = nil }()
	sendStickerHook = b.wipeData
	const chat = "g@g.us"
	jid, _ := types.ParseJID(chat)
	e := &waE2E.StickerMessage{Mimetype: proto.String("image/webp")}
	if m := b.sendStickerData(chat, jid, nil, []byte("the old account's sticker"), nil, e, nil, b.wipes.Load()); m != nil {
		t.Fatalf("a send wiped midway went on: %+v", m)
	}
	var n int
	if err := b.db.QueryRow(`SELECT COUNT(*) FROM wz_messages WHERE chat = ?`, chat).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d pending messages left (err %v)", n, err)
	}
	if _, err := os.Stat(filepath.Join(b.dataDir, "media")); err == nil {
		t.Error("the wiped media folder was made again")
	}
}

// TestSameAccount checks the gate late work writes through: it runs while
// the account is the one the work began with, and not after a wipe.
func TestSameAccount(t *testing.T) {
	b := testBackend(t)
	wipes := b.wipes.Load()
	ran := false
	if !b.sameAccount(wipes, func() { ran = true }) || !ran {
		t.Error("work for the same account didn't run")
	}
	b.wipeData()
	ran = false
	if b.sameAccount(wipes, func() { ran = true }) || ran {
		t.Error("work begun before a wipe ran after it")
	}
	if !b.sameAccount(b.wipes.Load(), func() { ran = true }) || !ran {
		t.Error("work begun after the wipe didn't run")
	}
}
