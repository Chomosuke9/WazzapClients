package wa

import (
	"context"
	"testing"

	"github.com/polymorfa/hypermeow/types"
)

// TestBotNames checks Meta AI's chat is recognised under its bot JID, its
// LID-shaped user and its phone number, and named "Meta AI" before the
// bot list arrives; a person's LID isn't a bot.
func TestBotNames(t *testing.T) {
	b := &Backend{}
	ctx := context.Background()
	for _, j := range []types.JID{
		types.NewMetaAIJID,
		types.NewJID(types.NewMetaAIJID.User, types.HiddenUserServer),
		types.NewJID("13135550002", types.DefaultUserServer),
	} {
		if !b.isBot(ctx, j) {
			t.Errorf("%v isn't taken for a bot", j)
		}
		if n := b.botName(j); n != "Meta AI" {
			t.Errorf("%v is named %q", j, n)
		}
	}
	if b.isBot(ctx, types.NewJID("123456789012345", types.HiddenUserServer)) {
		t.Error("a person's LID is taken for a bot")
	}
	b.bots.m = map[string]string{"1807055946647697": "Muse"}
	if n := b.botName(types.MuseJID); n != "Muse" {
		t.Errorf("the bot list's name isn't used: %q", n)
	}
}
