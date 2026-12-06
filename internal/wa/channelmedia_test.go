package wa

import (
	"testing"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// TestChannelUploaded: a sticker posted in a channel names its file as a
// phone's does: the CDN's link, no key, not end-to-end encrypted, and a
// size.
func TestChannelUploaded(t *testing.T) {
	e := &waE2E.StickerMessage{MediaKey: []byte("old key"), FileEncSHA256: []byte("old")}
	res := whatsmeow.UploadResponse{URL: "https://a.whatsapp.net", DirectPath: "/m1/v/t24/x?ccb=10-5", FileSHA256: []byte("sha"), FileLength: 9}
	channelUploaded(e, res, nil)
	if e.GetURL() != "https://mmg.whatsapp.net/m1/v/t24/x?ccb=10-5&mms3=true" || e.GetDirectPath() != res.DirectPath {
		t.Errorf("URL %q", e.GetURL())
	}
	if e.MediaKey != nil || e.FileEncSHA256 != nil || string(e.FileSHA256) != "sha" {
		t.Errorf("keys %v %v %v", e.MediaKey, e.FileEncSHA256, e.FileSHA256)
	}
	if e.GetContextInfo().GetMediaDomainInfo().GetMediaKeyDomain() != waE2E.MediaKeyDomain_MEDIA_KEY_DOMAIN_NON_E2EE {
		t.Error("not marked as unencrypted")
	}
	if e.GetWidth() != 512 || e.GetHeight() != 512 {
		t.Errorf("size %dx%d", e.GetWidth(), e.GetHeight())
	}
	// A size it has stays.
	e = &waE2E.StickerMessage{Width: proto.Uint32(256), Height: proto.Uint32(256)}
	channelUploaded(e, res, nil)
	if e.GetWidth() != 256 {
		t.Errorf("width %d", e.GetWidth())
	}
}
