package wa

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/store"
	waLog "github.com/polymorfa/hypermeow/util/log"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/lottie"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// sentSticker is the sticker the newest message of chat goes out with.
func sentSticker(t *testing.T, b *Backend, chat string) *waE2E.StickerMessage {
	t.Helper()
	var raw []byte
	if err := b.db.QueryRow(`SELECT raw_payload FROM wz_messages WHERE chat = ? ORDER BY rowid DESC LIMIT 1`, chat).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var m waE2E.Message
	if err := proto.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	e := unwrap(&m).GetStickerMessage()
	if e == nil {
		t.Fatalf("no sticker sent: %v", &m)
	}
	return e
}

// With the button on, every sticker sent says it's premium, whatever
// it is and however it's sent; off, each goes as it came.
func TestPremiumStickers(t *testing.T) {
	b := testBackend(t)
	b.cli = whatsmeow.NewClient(&store.Device{}, waLog.Noop)
	const to = "789@lid"
	if err := b.store.ensureChat(b.ctx, b.db, to, false, ""); err != nil {
		t.Fatal(err)
	}
	put := func(name string, e *waE2E.StickerMessage) *model.Message {
		sum := sha256.Sum256([]byte(name))
		hash := hex.EncodeToString(sum[:])
		e.FileSHA256, e.DirectPath, e.MediaKey = sum[:], proto.String("/v/"+name), []byte("key")
		if err := b.store.putSticker(b.ctx, b.db, hash, e, 1, 0); err != nil {
			t.Fatal(err)
		}
		return &model.Message{ChatID: stickerChat, ID: hash, Kind: model.KindSticker, Media: model.MediaSticker}
	}
	stickers := []struct {
		name string
		m    *model.Message
		own  int32
	}{
		{"still", put("still", &waE2E.StickerMessage{Mimetype: proto.String("image/webp")}), 0},
		{"animated", put("animated", &waE2E.StickerMessage{Mimetype: proto.String("image/webp"), IsAnimated: proto.Bool(true)}), 0},
		{"lottie", put("lottie", &waE2E.StickerMessage{Mimetype: proto.String("application/was"), IsLottie: proto.Bool(true)}), 0},
		{"premium", put("premium", &waE2E.StickerMessage{Mimetype: proto.String("application/was"), IsLottie: proto.Bool(true), Premium: proto.Int32(1)}), 1},
	}
	// The button alone does nothing without the extra feature.
	for _, pref := range []string{"", "on", "off", "no button"} {
		b.SetPref(model.PrefPremiumStickers, "on")
		b.SetPref(model.PrefSendPremium, pref)
		if pref == "no button" {
			b.SetPref(model.PrefPremiumStickers, "off")
			b.SetPref(model.PrefSendPremium, "on")
		}
		for _, s := range stickers {
			want := s.own
			if pref == "on" {
				want = 1
			}
			for _, forwarded := range []bool{false, true} {
				if !b.sendCopy(s.m, to, forwarded, nil) {
					t.Fatalf("%s not sent", s.name)
				}
				if got := sentSticker(t, b, to).GetPremium(); got != want {
					t.Errorf("pref %q, %s, forwarded %v: premium %d, want %d", pref, s.name, forwarded, got, want)
				}
			}
		}
	}
}

// A sticker made here goes marked too, and its file is what it was: the
// mark doesn't give it the effect premium stickers play.
func TestPremiumNewSticker(t *testing.T) {
	var was bytes.Buffer
	zw := zip.NewWriter(&was)
	w, err := zw.Create("animation/animation.json")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(`{"fr":60,"ip":0,"op":60,"w":512,"h":512,"layers":[]}`))
	zw.Close()

	for _, on := range []bool{false, true} {
		b := testBackend(t)
		b.cli = whatsmeow.NewClient(&store.Device{}, waLog.Noop)
		if on {
			b.SetPref(model.PrefPremiumStickers, "on")
			b.SetPref(model.PrefSendPremium, "on")
		}
		const to = "789@lid"
		m := b.SendNewSticker(to, was.Bytes(), nil, nil)
		if m == nil {
			t.Fatal("not sent")
		}
		e := sentSticker(t, b, to)
		if got := e.GetPremium() == 1; got != on {
			t.Errorf("on %v: premium %d", on, e.GetPremium())
		}
		data, err := os.ReadFile(b.mediaPath(to, m.ID))
		if err != nil || !bytes.Equal(data, was.Bytes()) {
			t.Errorf("on %v: the file changed (err %v)", on, err)
		}
		if _, err := lottie.LoadSecondary(data); err == nil {
			t.Errorf("on %v: the sticker has an effect", on)
		}
		// The upload fails, offline: wait for it, so that nothing writes
		// to the test's folder after it.
		for range 200 {
			if r, ok := b.store.message(b.ctx, to, m.ID); ok && r.Receipt == model.Failed {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// The mark doesn't stay on the recent sticker a send leaves.
func TestPremiumNotKept(t *testing.T) {
	b := testBackend(t)
	b.SetPref(model.PrefPremiumStickers, "on")
	b.SetPref(model.PrefSendPremium, "on")
	sum := sha256.Sum256([]byte("s"))
	for _, own := range []*int32{nil, proto.Int32(1)} {
		e := &waE2E.StickerMessage{FileSHA256: sum[:], Premium: own}
		b.markPremium(e)
		if e.GetPremium() != 1 {
			t.Fatal("not marked")
		}
		b.recentSticker(stickerRecord(e, own), time.Unix(1, 0), "", "")
		blob, err := b.store.stickerBlob(b.ctx, hex.EncodeToString(sum[:]))
		var kept waE2E.StickerMessage
		if err != nil || proto.Unmarshal(blob, &kept) != nil {
			t.Fatal(err)
		}
		if (kept.Premium == nil) != (own == nil) {
			t.Errorf("own %v: kept premium %v", own, kept.Premium)
		}
		if e.GetPremium() != 1 {
			t.Error("the sticker being sent lost its mark")
		}
	}
	b.markPremium(nil) // a message that's no sticker
}
