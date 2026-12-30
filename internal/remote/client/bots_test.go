package client

import (
	"os"
	"path/filepath"
	"slices"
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

// What a require of a folder loads: its package.json's main file.
func TestRequired(t *testing.T) {
	dir := t.TempDir()
	for name, s := range map[string]string{
		"a.js": "", "lib/package.json": `{"main": "./src/entry"}`, "lib/src/entry.js": `require("./more")`, "lib/src/more.js": "", "lib/index.js": "",
		"plain/index.js": "", "bare/package.json": `{}`, "bare/index.js": "",
		"bot.js": `require("./lib"); require("./plain"); require("./bare"); require("./a")`,
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, f := range codeFiles(filepath.Join(dir, "bot.js")) {
		got = append(got, f.Name)
	}
	slices.Sort(got)
	if want := []string{"a.js", "bare/index.js", "bare/package.json", "bot.js", "lib/package.json", "lib/src/entry.js", "lib/src/more.js", "plain/index.js"}; !slices.Equal(got, want) {
		t.Errorf("it takes %q, not %q", got, want)
	}
}
