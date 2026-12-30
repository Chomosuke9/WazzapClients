package client

import (
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/bot"
)

// A list that comes while a change is on its way to the queue is older than
// the change: it mustn't undo it, nor forget where its script came from.
func TestBotListMeanwhile(t *testing.T) {
	b := &Backend{dir: t.TempDir()}
	x := &b.bots
	x.open(b)
	old := bot.Report{At: 1, List: 1, Bots: []*bot.Bot{{ID: "a", Name: "Old"}}}
	x.take(old, bot.Have{}, 0, false)
	if x.kept.Rev != 1 || len(x.kept.Bots) != 1 {
		t.Fatalf("the first list isn't here: %+v", x.kept)
	}
	x.change(func(k *keptBots) {
		k.Origins["b"] = "/shop.js"
		x.put(k, &bot.Bot{ID: "b", Name: "New"})
	}, func() {
		// Asked for after the change showed, so it has its count.
		x.take(bot.Report{At: 2, List: 2, Bots: old.Bots}, bot.Have{}, x.gen, false)
	})
	if find(x.kept.Bots, "b") == nil || x.kept.Origins["b"] == "" {
		t.Errorf("an older list undid the change: %+v", x.kept)
	}
	if x.waiting() {
		t.Error("the change still counts as on its way")
	}

	// Refused there: their list, the same as before, shows again.
	have := bot.Have{List: x.kept.Rev}
	if have.List == old.List {
		t.Fatal("their list isn't asked for again")
	}
	x.take(old, have, x.gen, false)
	if find(x.kept.Bots, "b") != nil || x.kept.Origins["b"] != "" {
		t.Errorf("what they refused still shows: %+v", x.kept)
	}
}
