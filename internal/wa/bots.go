package wa

import (
	"context"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow/types"
)

// Meta AI and WhatsApp's other AI bots chat from a bot JID
// (types.BotServer, or a 1313555xxxx phone number), and a chat with one
// can be stored under the bot's LID. WhatsApp names such a chat by the
// bot's profile ("Meta AI") with a verified badge; without this the chat
// was titled with the bot's bare number.

// botNames keeps the bots' profile names by user (the number, whatever
// the server), fetched once per connection.
type botNames struct {
	mu      sync.Mutex
	m       map[string]string
	fetched bool
}

// defaultBotNames are names to use before (or without) the bot list:
// Meta AI under its bot JID, its LID-shaped user and its phone number.
var defaultBotNames = map[string]string{
	types.NewMetaAIJID.User: "Meta AI",
	"13135550002":           "Meta AI",
}

func (bn *botNames) name(user string) (string, bool) {
	bn.mu.Lock()
	defer bn.mu.Unlock()
	if n, ok := bn.m[user]; ok {
		return n, true
	}
	n, ok := defaultBotNames[user]
	return n, ok
}

// isBot reports whether j is an AI bot's chat or user.
func (b *Backend) isBot(ctx context.Context, j types.JID) bool {
	j = j.ToNonAD()
	if j.IsBot() {
		return true
	}
	if _, ok := b.bots.name(j.User); ok {
		return true
	}
	if j.Server != types.HiddenUserServer {
		return false
	}
	cli := b.client()
	if cli == nil || cli.Store == nil || cli.Store.LIDs == nil {
		return false
	}
	pn, err := cli.Store.LIDs.GetPNForLID(ctx, j)
	return err == nil && !pn.IsEmpty() && pn.IsBot()
}

// botName is a bot's name: its profile's when fetched, else "Meta AI".
func (b *Backend) botName(j types.JID) string {
	if n, ok := b.bots.name(j.ToNonAD().User); ok && n != "" {
		return n
	}
	return "Meta AI"
}

// refreshBots fetches the bots' names once per connection. A chat with a
// bot named before they came gets its name the next time it's listed.
func (b *Backend) refreshBots() {
	cli := b.client()
	if cli == nil || !cli.IsConnected() {
		return
	}
	b.bots.mu.Lock()
	if b.bots.fetched {
		b.bots.mu.Unlock()
		return
	}
	b.bots.fetched = true
	b.bots.mu.Unlock()
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	list, err := cli.GetBotListV2(ctx)
	if err != nil || len(list) == 0 {
		b.log.Debugf("bot list: %v", err)
		return
	}
	profiles, err := cli.GetBotProfiles(ctx, list)
	if err != nil {
		b.log.Debugf("bot profiles: %v", err)
		return
	}
	m := map[string]string{}
	for _, p := range profiles {
		if p.Name != "" && !p.JID.IsEmpty() {
			m[p.JID.User] = p.Name
		}
	}
	if len(m) == 0 {
		return
	}
	b.bots.mu.Lock()
	b.bots.m = m
	b.bots.mu.Unlock()
	b.names.clear()
}
