package wa

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestKeptSticker checks that a chat sticker whose download failed shows
// the same sticker's file kept here (an added pack's), and only when that
// file has the hash the message names.
func TestKeptSticker(t *testing.T) {
	b := testBackend(t)
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	b.downloads = newFetcher()
	go b.downloads.run(ctx, 0)

	data := []byte("Chomp's dinosaur")
	sum := sha256.Sum256(data)
	write := func(path string, data []byte) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put := func(id string, sha []byte) *model.Message {
		t.Helper()
		m := &model.Message{ID: id, ChatID: "g@g.us", Kind: model.KindSticker, Media: model.MediaSticker}
		st := &waE2E.StickerMessage{FileSHA256: sha, DirectPath: pstr("/v/t62.15575-24/x.enc?oe=6B000000")}
		if err := b.store.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{StickerMessage: st})}); err != nil {
			t.Fatal(err)
		}
		// Its download failed: the file at its link is under other keys.
		write(b.failedPath(m.ChatID, m.ID), nil)
		return m
	}
	known := func(sha []byte) {
		t.Helper()
		if err := b.store.putSticker(b.ctx, b.db, hex.EncodeToString(sha), &waE2E.StickerMessage{FileSHA256: sha}, 1, 0); err != nil {
			t.Fatal(err)
		}
	}
	write(b.mediaPath(stickerChat, hex.EncodeToString(sum[:])), data)
	known(sum[:])
	ok := put("ok", sum[:])
	other := sha256.Sum256([]byte("another sticker"))
	write(b.mediaPath(stickerChat, hex.EncodeToString(other[:])), []byte("not its file"))
	known(other[:])
	bad := put("bad", other[:])
	// A file left by an account logged out of: no sticker record now.
	gone := []byte("an old account's sticker")
	goneSum := sha256.Sum256(gone)
	write(b.mediaPath(stickerChat, hex.EncodeToString(goneSum[:])), gone)
	old := put("old", goneSum[:])

	if got := b.MediaData(ok.ChatID, ok.ID); got != nil {
		t.Fatalf("file at once: %q", got)
	}
	b.MediaData(bad.ChatID, bad.ID)
	b.MediaData(old.ChatID, old.ID)
	deadline := time.Now().Add(5 * time.Second)
	for b.MediaData(ok.ChatID, ok.ID) == nil {
		if time.Now().After(deadline) {
			t.Fatal("the kept sticker's file never came")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := string(b.MediaData(ok.ChatID, ok.ID)); got != string(data) {
		t.Fatalf("file = %q", got)
	}
	if _, err := os.Stat(b.failedPath(ok.ChatID, ok.ID)); err == nil {
		t.Error("still marked failed")
	}
	time.Sleep(50 * time.Millisecond)
	if got := b.MediaData(bad.ChatID, bad.ID); got != nil {
		t.Errorf("a file of the wrong hash was used: %q", got)
	}
	if got := b.MediaData(old.ChatID, old.ID); got != nil {
		t.Errorf("a file of a sticker this account doesn't know was used: %q", got)
	}

	// A pack with it added later: once a sticker's file comes, it's
	// looked for again.
	known(goneSum[:])
	b.emit(model.MediaEvent{ChatID: stickerChat, MsgID: hex.EncodeToString(goneSum[:])})
	deadline = time.Now().Add(5 * time.Second)
	for b.MediaData(old.ChatID, old.ID) == nil {
		if time.Now().After(deadline) {
			t.Fatal("a sticker added after the first look wasn't looked for again")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func pstr(s string) *string { return &s }
