package wa

import (
	"bytes"
	"image"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/webpanim"
)

// A channel's files aren't encrypted, and a post names its file as phones
// do: no media key, the CDN's full link as its URL (the upload answers
// with a bare host, https://a.whatsapp.net, which phones can't load), and
// a contextInfo saying the file isn't end-to-end encrypted. A sticker
// also says its size: phones showed one without it blank. Captured from
// a phone's channel posts (December 2026).

// channelUploaded points inner, the media message of a channel's post, at
// its upload res. data is the file, which a sticker's size is read from
// (nil when it's on disk).
func channelUploaded(inner proto.Message, res whatsmeow.UploadResponse, data []byte) {
	uploaded(inner, res)
	url := proto.String("https://mmg.whatsapp.net" + res.DirectPath + "&mms3=true")
	nonE2EE := func(ci **waE2E.ContextInfo) {
		if *ci == nil {
			*ci = &waE2E.ContextInfo{}
		}
		(*ci).MediaDomainInfo = &waE2E.MediaDomainInfo{MediaKeyDomain: waE2E.MediaKeyDomain_MEDIA_KEY_DOMAIN_NON_E2EE.Enum()}
	}
	switch e := inner.(type) {
	case *waE2E.ImageMessage:
		e.URL, e.MediaKey, e.FileEncSHA256, e.MediaKeyTimestamp = url, nil, nil, nil
		nonE2EE(&e.ContextInfo)
	case *waE2E.VideoMessage:
		e.URL, e.MediaKey, e.FileEncSHA256, e.MediaKeyTimestamp = url, nil, nil, nil
		nonE2EE(&e.ContextInfo)
	case *waE2E.AudioMessage:
		e.URL, e.MediaKey, e.FileEncSHA256, e.MediaKeyTimestamp = url, nil, nil, nil
		nonE2EE(&e.ContextInfo)
	case *waE2E.DocumentMessage:
		e.URL, e.MediaKey, e.FileEncSHA256, e.MediaKeyTimestamp = url, nil, nil, nil
		nonE2EE(&e.ContextInfo)
	case *waE2E.StickerMessage:
		e.URL, e.MediaKey, e.FileEncSHA256, e.MediaKeyTimestamp = url, nil, nil, nil
		nonE2EE(&e.ContextInfo)
		stickerSize(e, data)
	}
}

// stickerSize gives a sticker without a size its file's, or WhatsApp's
// 512x512.
func stickerSize(e *waE2E.StickerMessage, data []byte) {
	if e.GetWidth() > 0 && e.GetHeight() > 0 {
		return
	}
	w, h := 512, 512
	if webpanim.IsAnimated(data) {
		// x/image reads an animated WebP's size wrong (64x64).
		if a, err := webpanim.Parse(data); err == nil {
			w, h = a.Width, a.Height
		}
	} else if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		w, h = cfg.Width, cfg.Height
	}
	e.Width, e.Height = proto.Uint32(uint32(w)), proto.Uint32(uint32(h))
}
