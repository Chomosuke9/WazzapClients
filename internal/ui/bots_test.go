package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
)

// clickKey clicks a button and draws what comes of it.
func (st *slashTest) clickKey(key string) {
	st.t.Helper()
	st.u.btn(key).Click()
	st.frame()
	st.frame()
}

func (st *slashTest) lastIn(chat string) string {
	ms := st.b.Messages(chat, 1)
	if len(ms) == 0 {
		return ""
	}
	return ms[len(ms)-1].Text
}

// TestBotRule makes a rule in the builder, which then answers.
func TestBotRule(t *testing.T) {
	st := newSlashTest(t, "rina")
	st.u.ShowPage("bots")
	st.frame()
	settingRowByKey(t, st.u, "bot:new:rule").run()
	st.frame()
	f := st.u.dialog.bot
	if f == nil || f.rule == nil {
		t.Fatal("no builder")
	}
	st.clickKey("bot:save")
	if len(st.u.bots.List()) != 0 {
		t.Fatal("saved without a name")
	}
	f.name.SetText("Prices")
	st.clickKey("bot:m:3") // Is a command
	f.words[0].SetText("!price")
	st.clickKey("bot:addword")
	f.words[1].SetText("!cost")
	st.clickKey("bot:w:1")
	f.steps[0].text.SetText("Hi ")
	f.steps[0].text.SetCaret(3, 3)
	st.clickKey("bot:s:0:v:0")
	st.clickKey("bot:add:2") // React
	st.clickKey("bot:s:1:up")
	x := f.bot()
	if r := x.Rule; r.Match != bot.Command || len(r.Words) != 2 || r.Where != bot.Private || r.Steps[0].Kind != bot.React ||
		r.Steps[1].Text != "Hi {"+bot.Variables[0].Name+"}" {
		t.Fatalf("the form holds %+v", x.Rule)
	}

	// Closed without saving, it's there again.
	st.clickKey("bot:close")
	st.until("closed", func() bool { return st.u.dialog.kind == dialogNone })
	settingRowByKey(t, st.u, "bot:new:rule").run()
	st.frame()
	if st.u.dialog.bot != f {
		t.Fatal("the changes are gone")
	}
	f.steps[1].text.SetText("It's $5, {name}")
	st.clickKey("bot:save")
	st.until("saved", func() bool { return st.u.dialog.kind == dialogNone })
	list := st.u.bots.List()
	if len(list) != 1 || !st.u.bots.Enabled() || len(st.u.botDrafts) != 0 {
		t.Fatalf("saved %d bots, on %v, %d drafts", len(list), st.u.bots.Enabled(), len(st.u.botDrafts))
	}
	id := list[0].ID
	settingRowByKey(t, st.u, "bot:"+id)

	st.b.Receive("rina", "Rina Kartika", "!price please")
	st.until("answered", func() bool { return strings.HasPrefix(st.lastIn("rina"), "It's $5") })

	// Off with its switch, then deleted from the builder.
	st.clickKey("bot:on:" + id)
	if st.u.bots.Find(id).On {
		t.Fatal("still on")
	}
	st.clickKey("bot:open:" + id)
	st.clickKey("bot:delete")
	st.clickKey("dialog:1")
	if len(st.u.bots.List()) != 0 {
		t.Fatal("not deleted")
	}
}

// TestBotImport adds a Baileys bot's file, once it's agreed to, and opens
// it with its console.
func TestBotImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ping.js")
	write := func(answer string) {
		os.WriteFile(path, []byte(`const { default: makeWASocket } = require("@whiskeysockets/baileys");
const sock = makeWASocket({});
console.log("ready");
sock.ev.on("messages.upsert", async ({ messages }) => {
  for (const m of messages)
    if (!m.key.fromMe && m.message?.conversation === "!ping")
      await sock.sendMessage(m.key.remoteJid, { text: "`+answer+`" });
});`), 0o600)
	}
	write("pong")
	old := openFiles
	defer func() { openFiles = old }()
	openFiles = func(string, bool, ...filepick.Filter) ([]string, error) { return []string{path}, nil }

	st := newSlashTest(t, "rina")
	st.u.ShowPage("bots")
	st.frame()
	st.u.pickBot()
	st.until("asked", func() bool { return st.u.dialog.isOpen() })
	st.clickKey("dialog:1")
	if len(st.u.bots.List()) != 0 {
		t.Fatal("added without agreeing")
	}
	st.clickKey("dialog:agreement")
	st.clickKey("dialog:1")
	st.until("opened", func() bool { return st.u.dialog.kind == dialogBot })
	id := st.u.dialog.bot.id
	st.until("logged", func() bool { l := st.u.bots.Log(id); return len(l) > 0 && l[0].Text == "ready" })
	st.b.Receive("rina", "Rina Kartika", "!ping")
	st.until("answered", func() bool { return st.lastIn("rina") == "pong" })

	write("PONG!")
	st.clickKey("bot:reload")
	st.until("reloaded", func() bool { return strings.Contains(st.u.bots.Find(id).Source, "PONG!") })
	st.b.Receive("rina", "Rina Kartika", "!ping")
	st.until("answered by the new code", func() bool { return st.lastIn("rina") == "PONG!" })

	// Broken code isn't saved while it's on.
	st.u.dialog.bot.code.SetText("bot.command(")
	st.clickKey("bot:save")
	if strings.HasPrefix(st.u.bots.Find(id).Source, "bot.command(") {
		t.Fatal("broken code saved")
	}
	st.u.bots.Remove(id)
}

// TestBotTry draws the builder with every kind of step, match and place,
// and nothing is sent.
func TestBotTry(t *testing.T) {
	st := newSlashTest(t, "rina")
	x := bot.Bot{Name: "All", Rule: &bot.Rule{Match: bot.Contains, Words: []string{"hi"}}}
	for _, k := range bot.Kinds {
		x.Rule.Steps = append(x.Rule.Steps, bot.Step{Kind: k, Text: "hello {name}", Seconds: 1})
	}
	before := st.lastIn("rina")
	for i := range botMatches {
		for j := range botWheres {
			x.Rule.Match, x.Rule.Where, x.Rule.From = botMatches[i].m, botWheres[j], botFroms[j%len(botFroms)]
			st.u.openBot(x)
			st.u.dialog.bot.try.SetText("hi there")
			st.u.dialog.bot.chatSearch.SetText("a")
			st.frame()
			st.u.dialog.bot.form.ScrollTo(12)
			st.frame()
		}
	}
	if got := st.lastIn("rina"); got != before {
		t.Fatalf("sent %q", got)
	}
}

// TestBotsKeptApart checks that the bots stand between the window and the
// backend, with the AFK replies under them.
func TestBotsKeptApart(t *testing.T) {
	st := newSlashTest(t, "rina")
	if st.u.bots == nil || st.u.auto == nil || st.u.bots.(*bot.Backend).Backend != st.u.auto {
		t.Fatal("not wrapped")
	}
	if b, a := withAuto(st.u.backend); b != st.u.backend || a != st.u.auto {
		t.Fatal("wrapped twice")
	}
	if b, a := withAuto(hostBackend{Backend: st.u.backend}); a != st.u.auto || botsOf(b) != st.u.bots {
		t.Fatal("the host's backend hides the bots")
	}
}
