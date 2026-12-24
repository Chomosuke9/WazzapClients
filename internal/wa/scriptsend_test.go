package wa

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/util/gcmutil"
	"github.com/polymorfa/hypermeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/sticker"
)

// What a script encrypts opens the way decryptEventResponse and hypermeow's
// DecryptPollVote and DecryptSecretEncryptedMessage do it.
func TestSealFor(t *testing.T) {
	secret, by, me := bytes.Repeat([]byte{7}, 32), types.NewJID("22", types.HiddenUserServer), types.JID{User: "99", Device: 3, Server: types.HiddenUserServer}
	for use, aad := range map[whatsmeow.MsgSecretType]string{
		whatsmeow.EncSecretEventResponse: "ID\x0099@lid", whatsmeow.EncSecretPollVote: "ID\x0099@lid", whatsmeow.EncSecretEventEdit: "",
	} {
		sealed, iv, err := sealFor(use, "ID", by, me, secret, []byte("answer"))
		if err != nil {
			t.Fatal(err)
		}
		key := hkdfutil.SHA256(secret, nil, []byte("ID22@lid99@lid"+string(use)), 32)
		var extra []byte
		if aad != "" {
			extra = []byte(aad)
		}
		if got, err := gcmutil.Decrypt(key, iv, sealed, extra); err != nil || string(got) != "answer" {
			t.Errorf("%s: %q %v", use, got, err)
		}
	}
}

// testWebP is a sticker with a line of color c.
func testWebP(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range 64 {
		img.Set(i, i, c)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	d, err := sticker.FromImage(buf.Bytes(), sticker.Text{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A script's pack reads back as the app reads anyone's.
func TestMakePack(t *testing.T) {
	var cover bytes.Buffer
	_ = png.Encode(&cover, image.NewNRGBA(image.Rect(0, 0, 100, 50)))
	red, blue := testWebP(t, color.NRGBA{255, 0, 0, 255}), testWebP(t, color.NRGBA{0, 0, 255, 255})
	pack := func() map[string]any {
		return map[string]any{"name": "Cats", "publisher": "Me", "packId": "cats-1", "description": "d", "cover": cover.Bytes(), "stickers": []any{
			map[string]any{"data": red, "emojis": []any{"😺", "❤️"}, "accessibilityLabel": "a cat"}, map[string]any{"data": blue}, map[string]any{"data": red}}}
	}
	p, err := makePack(pack())
	if err != nil {
		t.Fatal(err)
	}
	if _, f, err := image.DecodeConfig(bytes.NewReader(p.thumb)); err != nil || f != "jpeg" {
		t.Errorf("the picture is %s, %v", f, err)
	}
	z, err := zip.NewReader(bytes.NewReader(p.zip), int64(len(p.zip)))
	if err != nil || len(z.File) != 3 { // two pictures and the tray icon
		t.Fatalf("%v, %d files", err, len(z.File))
	}
	b := testBackend(t)
	sp, err := b.savePackZip(b.ctx, p.msg, p.zip)
	if err != nil || sp.Name != "Cats" || sp.Publisher != "Me" {
		t.Fatalf("%+v %v", sp, err)
	}
	if got := b.PackStickers(sp.ID); len(got) != 3 { // one of them twice
		t.Errorf("%d stickers", len(got))
	}
	if !slices.Equal(p.msg.Stickers[0].Emojis, []string{"😺", "❤️"}) || p.msg.Stickers[0].GetAccessibilityLabel() != "a cat" {
		t.Errorf("%v", p.msg.Stickers[0])
	}
	for want, f := range map[string]func(map[string]any){
		"publisher": func(m map[string]any) { delete(m, "publisher") },
		"packId":    func(m map[string]any) { m["packId"] = "../x" },
		"1 to 60":   func(m map[string]any) { m["stickers"] = slices.Repeat(m["stickers"].([]any)[:1], 61) },
		"cover":     func(m map[string]any) { m["cover"] = []byte("x") },
		"sticker 1": func(m map[string]any) { m["stickers"] = []any{map[string]any{"data": []byte("x")}} },
		"at most 180": func(m map[string]any) {
			m["stickers"].([]any)[0].(map[string]any)["emojis"] = slices.Repeat([]any{"😺"}, 181)
		},
	} {
		o := pack()
		f(o)
		if _, err := makePack(o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// What a script says of its file is set over what the app read from it.
func TestSetFields(t *testing.T) {
	d := &waE2E.DocumentMessage{Mimetype: proto.String("text/plain"), FileName: proto.String("a"), FileLength: proto.Uint64(5)}
	if err := setFields(d, `{"mimetype":"application/pdf","pageCount":3,"jpegThumbnail":"/9g="}`); err != nil {
		t.Fatal(err)
	}
	if d.GetMimetype() != "application/pdf" || d.GetPageCount() != 3 || d.GetFileName() != "a" || d.GetFileLength() != 5 || len(d.JPEGThumbnail) != 2 {
		t.Errorf("%v", d)
	}
}
