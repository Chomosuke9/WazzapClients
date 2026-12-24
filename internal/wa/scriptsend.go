package wa

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"regexp"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/util/gcmutil"
	"github.com/polymorfa/hypermeow/util/hkdfutil"
	xdraw "golang.org/x/image/draw"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/photo"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
	"github.com/chomosuke9/wazzapclients/internal/webpanim"
)

// What a script's sendMessage needs of this side for the messages it makes
// itself (internal/usercmd/node/baileys.js): what's encrypted with another
// message's secret, and sticker packs.

// encrypt is encrypt(use, key, data, secret): data encrypted for the
// message key names, with its secret (or the one given) as WhatsApp does a
// poll's votes and an event's answers and edits, and the key to name that
// message with.
func (c *call) encrypt() (any, error) {
	use, k := whatsmeow.MsgSecretType(c.text(0)), c.object(1)
	data, _ := c.arg(2).([]byte)
	given, _ := c.arg(3).([]byte)
	id, _ := k["id"].(string)
	if id == "" {
		return nil, errors.New("the key needs an id and a remoteJid")
	}
	chat := c.b.canonical(c.ctx, c.jidOf(k["remoteJid"]))
	me, _ := k["fromMe"].(bool)
	sender := chat
	switch p, _ := k["participant"].(string); {
	case me:
		sender = c.b.ownJID(chat.String())
	case p != "":
		sender = c.jidOf(p)
	case chat.Server == types.GroupServer:
		return nil, errors.New("the key needs the participant who sent it")
	}
	secret, stored, err := c.cli.Store.MsgSecrets.GetMessageSecret(c.ctx, chat, sender, id)
	if err != nil {
		return nil, err
	}
	if !stored.IsEmpty() {
		sender = stored // under their other JID (LID or phone number)
	}
	if len(given) > 0 {
		secret = given
	}
	if len(secret) == 0 {
		return nil, errors.New("this account doesn't have that message's secret: give it as messageSecret")
	}
	own := c.b.ownJID("")
	if sender.Server == types.DefaultUserServer {
		own = c.b.ownJID(sender.String())
	}
	payload, iv, err := sealFor(use, id, sender, own, secret, data)
	if err != nil {
		return nil, err
	}
	// The key names the sender the secret goes with, or nobody could open it.
	key := model.Fields{"remoteJid", chat.String(), "id", id, "fromMe", me}
	if chat.Server == types.GroupServer {
		key = append(key, "participant", sender.ToNonAD().String())
	} else if !me {
		key[1] = sender.ToNonAD().String()
	}
	return model.Fields{"key", key, "encPayload", payload, "encIv", iv}, nil
}

// sealFor encrypts data from own for message id of sender's, as hypermeow's
// encryptMsgSecret does (decryptEventResponse is the way back).
func sealFor(use whatsmeow.MsgSecretType, id string, sender, own types.JID, secret, data []byte) (payload, iv []byte, err error) {
	from, me := sender.ToNonAD().String(), own.ToNonAD().String()
	key := hkdfutil.SHA256(secret, nil, []byte(id+from+me+string(use)), 32)
	var aad []byte
	switch use {
	case whatsmeow.EncSecretPollVote, whatsmeow.EncSecretEventResponse:
		aad = fmt.Appendf(nil, "%s\x00%s", id, me)
	}
	iv = make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		return nil, nil, err
	}
	payload, err = gcmutil.Encrypt(key, iv, data, aad)
	return payload, iv, err
}

const (
	packStickers    = 60
	packEmojis      = 180
	packStickerSize = 1 << 20
	packThumb       = 252 // px, the side of a pack's picture
)

var packIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// stickerPack is stickerPack({name, publisher, description, packId, cover,
// stickers}): it uploads a pack made of WebP stickers, and gives the
// stickerPackMessage that sends it.
func (c *call) stickerPack() (any, error) {
	p, err := makePack(c.object(0))
	if err != nil {
		return nil, err
	}
	up, err := c.cli.Upload(c.ctx, p.zip, whatsmeow.MediaStickerPack)
	if err != nil {
		return nil, err
	}
	th, err := c.cli.UploadStickerPackThumbnail(c.ctx, p.thumb, up.MediaKey)
	if err != nil {
		return nil, err
	}
	m := p.msg
	m.FileLength, m.StickerPackSize = proto.Uint64(up.FileLength), proto.Uint64(up.FileLength)
	m.FileSHA256, m.FileEncSHA256, m.MediaKey = up.FileSHA256, up.FileEncSHA256, up.MediaKey
	m.DirectPath, m.MediaKeyTimestamp = proto.String(up.DirectPath), proto.Int64(time.Now().Unix())
	m.ThumbnailDirectPath, m.ThumbnailSHA256, m.ThumbnailEncSHA256 = proto.String(th.DirectPath), th.FileSHA256, th.FileEncSHA256
	m.ThumbnailWidth, m.ThumbnailHeight = proto.Uint32(packThumb), proto.Uint32(packThumb)
	sum := sha256.Sum256(p.thumb)
	m.ImageDataHash = proto.String(base64.StdEncoding.EncodeToString(sum[:]))
	return protojs.Value(m), nil
}

type madePack struct {
	msg        *waE2E.StickerPackMessage
	zip, thumb []byte
}

// makePack makes a pack's zip and picture, and the message without its
// uploads. What it refuses, it does before anything is uploaded.
func makePack(o map[string]any) (*madePack, error) {
	text := func(o map[string]any, k string) string { s, _ := o[k].(string); return s }
	name, publisher, id := text(o, "name"), text(o, "publisher"), text(o, "packId")
	if name == "" || publisher == "" {
		return nil, errors.New("a sticker pack needs a name and a publisher")
	}
	if id == "" {
		var r [16]byte
		_, _ = rand.Read(r[:])
		id = hex.EncodeToString(r[:])
	}
	if !packIDRe.MatchString(id) {
		return nil, errors.New("packId is 1 to 128 letters, digits, dots, dashes and underscores")
	}
	list, _ := o["stickers"].([]any)
	if len(list) == 0 || len(list) > packStickers {
		return nil, fmt.Errorf("a sticker pack has 1 to %d stickers", packStickers)
	}
	cover, _ := o["cover"].([]byte)
	coverImg, err := stickerImage(cover)
	if err != nil {
		return nil, errors.New("the cover isn't a picture")
	}
	m := &waE2E.StickerPackMessage{StickerPackID: proto.String(id), Name: proto.String(name), Publisher: proto.String(publisher),
		StickerPackOrigin: waE2E.StickerPackMessage_USER_CREATED.Enum(), TrayIconFileName: proto.String(id + ".png")}
	if d := text(o, "description"); d != "" {
		m.PackDescription = proto.String(d)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name string, d []byte) error {
		// Pictures don't get smaller.
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err == nil {
			_, err = w.Write(d)
		}
		return err
	}
	emojis, first, in := 0, []image.Image(nil), map[string]bool{}
	for i, x := range list {
		s, _ := x.(map[string]any)
		d, _ := s["data"].([]byte)
		if len(d) == 0 || len(d) > packStickerSize {
			return nil, fmt.Errorf("sticker %d is empty or over 1 MB", i+1)
		}
		img, err := stickerImage(d)
		if err != nil {
			return nil, fmt.Errorf("sticker %d isn't a WebP picture", i+1)
		}
		if len(first) < 4 {
			first = append(first, img)
		}
		sum := sha256.Sum256(d)
		file := base64.RawURLEncoding.EncodeToString(sum[:]) + ".webp"
		e := &waE2E.StickerPackMessage_Sticker{FileName: proto.String(file), Mimetype: proto.String("image/webp"),
			IsAnimated: proto.Bool(webpanim.IsAnimated(d)), IsLottie: proto.Bool(false), AccessibilityLabel: proto.String(text(s, "accessibilityLabel"))}
		es, _ := s["emojis"].([]any)
		for _, x := range es {
			if t, ok := x.(string); ok && t != "" {
				e.Emojis = append(e.Emojis, t)
			}
		}
		emojis += len(e.Emojis)
		m.Stickers = append(m.Stickers, e)
		if !in[file] {
			in[file] = true
			if err := put(file, d); err != nil {
				return nil, err
			}
		}
	}
	if emojis > packEmojis {
		return nil, fmt.Errorf("a sticker pack has at most %d emojis, and this one %d", packEmojis, emojis)
	}
	icon := cover
	if !bytes.HasPrefix(cover, []byte("\x89PNG")) {
		var b bytes.Buffer
		if err := png.Encode(&b, squared(packThumb, nil, coverImg)); err != nil {
			return nil, err
		}
		icon = b.Bytes()
	}
	if err := errors.Join(put(id+".png", icon), z.Close()); err != nil {
		return nil, err
	}
	thumb, _, _, err := photo.Fit(squared(packThumb, color.White, first...), packThumb)
	if err != nil {
		return nil, err
	}
	return &madePack{msg: m, zip: buf.Bytes(), thumb: thumb}, nil
}

// stickerImage decodes a picture, an animated one's first frame.
func stickerImage(d []byte) (image.Image, error) {
	if !webpanim.IsAnimated(d) {
		img, _, err := image.Decode(bytes.NewReader(d))
		return img, err
	}
	a, err := webpanim.Parse(d)
	if err != nil {
		return nil, err
	}
	img, _, err := a.Next()
	return img, err
}

// squared draws pictures into a square of side px: one fills it, up to four
// share it, two to a row.
func squared(side int, bg color.Color, imgs ...image.Image) image.Image {
	out := image.NewRGBA(image.Rect(0, 0, side, side))
	if bg != nil {
		draw.Draw(out, out.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	}
	cell := side
	if len(imgs) > 1 {
		cell = side / 2
	}
	for i, img := range imgs {
		b := img.Bounds()
		w, h := cell, cell
		if b.Dx() > b.Dy() {
			h = max(1, cell*b.Dy()/b.Dx())
		} else if b.Dy() > 0 {
			w = max(1, cell*b.Dx()/b.Dy())
		}
		at := image.Pt(i%2*cell+(cell-w)/2, i/2*cell+(cell-h)/2)
		xdraw.ApproxBiLinear.Scale(out, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, img, b, draw.Over, nil)
	}
	return out
}
