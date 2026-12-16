package wa

import (
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// premiumSticker is what WhatsApp's sticker store gives the stickers of its
// premium packs (Flump, Chomp...), and their messages carry.
const premiumSticker = 1

// markPremium makes a sticker about to be sent say it's a premium one,
// while the picker's premium button is there (model.PrefPremiumStickers)
// and on (model.PrefSendPremium). Phones then show it as premium and keep
// people without premium from saving it. Its file stays as it is: the effect
// a premium sticker plays is the second animation of its .was file
// (lottie.LoadSecondary), which another sticker doesn't have. A nil e, of a
// message that's no sticker, stays as it is.
func (b *Backend) markPremium(e *waE2E.StickerMessage) {
	if e != nil && b.Pref(model.PrefPremiumStickers) == "on" && b.Pref(model.PrefSendPremium) == "on" {
		e.Premium = proto.Int32(premiumSticker)
	}
}

// stickerRecord is the sent sticker e as the recent stickers keep it: with
// the premium it had before markPremium, so that it's sent unmarked once
// the button is off.
func stickerRecord(e *waE2E.StickerMessage, premium *int32) []byte {
	c := proto.Clone(e).(*waE2E.StickerMessage)
	c.Premium = premium
	return marshal(c)
}
