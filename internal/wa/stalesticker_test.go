package wa

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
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
	a := b.rmr.takeAnswer(key)
	if a == nil || a.path != "/v/new" || b.rmr.takeAnswer(key) != nil {
		t.Fatalf("answer = %+v, or kept for a second download", a)
	}
	b.keepAnswer(b.ctx, a)
	if got := path(); got != "/v/new" {
		t.Fatalf("path after a download worked = %q", got)
	}
}
