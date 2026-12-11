package wa

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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

	// A pack with it, added after the first look: the sticker is looked
	// for again.
	if _, err := b.savePackZip(b.ctx, packWith(t, "a.webp", gone), packZip(t, "a.webp", gone)); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for b.MediaData(old.ChatID, old.ID) == nil {
		if time.Now().After(deadline) {
			t.Fatal("a sticker of a pack added after the first look wasn't looked for again")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestKeptStickerPendingLook checks that a pack added while a chat
// sticker's look is queued, not yet run, is seen by that look.
func TestKeptStickerPendingLook(t *testing.T) {
	b := testBackend(t)
	b.downloads = newFetcher() // run below, after the pack comes
	data := []byte("a pack's sticker")
	sum := sha256.Sum256(data)
	m := &model.Message{ID: "m1", ChatID: "g@g.us", Kind: model.KindSticker, Media: model.MediaSticker}
	st := &waE2E.StickerMessage{FileSHA256: sum[:], DirectPath: pstr("/v/t62.15575-24/x.enc?oe=6B000000")}
	if err := b.store.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{StickerMessage: st})}); err != nil {
		t.Fatal(err)
	}
	marker := b.failedPath(m.ChatID, m.ID)
	_ = os.MkdirAll(filepath.Dir(marker), 0o700)
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b.MediaData(m.ChatID, m.ID) // queues the look
	if _, err := b.savePackZip(b.ctx, packWith(t, "s.webp", data), packZip(t, "s.webp", data)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	go b.downloads.run(ctx, 0)
	deadline := time.Now().Add(5 * time.Second)
	for b.MediaData(m.ChatID, m.ID) == nil {
		if time.Now().After(deadline) {
			t.Fatal("the queued look missed the pack added meanwhile")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// packWith is a sticker pack message of one sticker, the file name.
func packWith(t *testing.T, name string, data []byte) *waE2E.StickerPackMessage {
	t.Helper()
	return &waE2E.StickerPackMessage{StickerPackID: pstr("pack-" + name), Name: pstr("A pack"),
		Stickers: []*waE2E.StickerPackMessage_Sticker{{FileName: pstr(name)}}}
}

// packZip is a pack's zip holding data as name.
func packZip(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err == nil {
		_, err = w.Write(data)
	}
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pstr(s string) *string { return &s }

// TestPackWipedBeforeDownload checks that a pack read before a wipe and
// downloaded after it stores nothing of the old account's: neither its
// stickers' files nor its records, nor a failure marker.
func TestPackWipedBeforeDownload(t *testing.T) {
	b := testBackend(t)
	data := []byte("the old account's pack sticker")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	wipes := b.wipes.Load() // the pack's message read here
	b.wipeData()
	if _, err := b.storePackZip(b.ctx, packWith(t, "a.webp", data), packZip(t, "a.webp", data), wipes); err == nil {
		t.Error("a pack downloaded after a wipe was stored")
	}
	if _, err := os.Stat(b.mediaPath(stickerChat, hash)); err == nil {
		t.Error("its sticker's file was written")
	}
	if _, err := b.store.stickerBlob(b.ctx, hash); err == nil {
		t.Error("its sticker's record was written")
	}
	b.refetchPackSticker(b.ctx, hash, wipes) // offline here: it would mark the sticker failed
	if _, err := os.Stat(b.failedPath(stickerChat, hash)); err == nil {
		t.Error("a failure marker was written after the wipe")
	}
}

// TestLoadPackWipedMidway runs loadPack, the production path, with a wipe
// between its read of the pack's message and the zip's download: nothing
// of the old account's is stored. Without the wipe the pack is stored.
func TestLoadPackWipedMidway(t *testing.T) {
	for _, wipe := range []bool{true, false} {
		b := testBackend(t)
		data := []byte(fmt.Sprintf("a pack's sticker, wiped %v", wipe))
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:])
		spm := packWith(t, "a.webp", data)
		spm.DirectPath = pstr("/v/t62.15575-24/pack.enc")
		const chat, id = "g@g.us", "pm1"
		m := &model.Message{ID: id, ChatID: chat, Kind: model.KindText, Time: time.Unix(1_800_000_000, 0)}
		if err := b.store.putMessage(b.ctx, b.db, storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{StickerPackMessage: spm})}); err != nil {
			t.Fatal(err)
		}
		zipData := packZip(t, "a.webp", data)
		b.packFetch = func(context.Context, *waE2E.StickerPackMessage) ([]byte, error) { return zipData, nil }
		if wipe {
			// Right after the message was read, before unzipPack begins:
			// the count must come from before the read.
			loadPackHook = b.wipeData
		}
		_, err := b.loadPack(b.ctx, model.StickerPack{}, chat, id)
		loadPackHook = nil
		_, ferr := os.Stat(b.mediaPath(stickerChat, hash))
		_, rerr := b.store.stickerBlob(b.ctx, hash)
		if wipe && (err == nil || ferr == nil || rerr == nil) {
			t.Errorf("wiped midway: err %v, file written %v, record written %v", err, ferr == nil, rerr == nil)
		}
		if !wipe && (err != nil || ferr != nil || rerr != nil) {
			t.Errorf("not wiped: err %v, file %v, record %v", err, ferr, rerr)
		}
	}
}
