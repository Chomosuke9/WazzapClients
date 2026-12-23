package usercmd

import (
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A command has Baileys, and Node's modules that need nothing but the
// engine; no files, network or programs.
func TestCommandBaileys(t *testing.T) {
	for body, want := range map[string]string{
		`await ctx.sock.sendMessage(ctx.chat.id, { text: "Pick", footer: "f", interactiveButtons: [{ name: "quick_reply", buttonParamsJson: "{}" }] })`:                                                                                                                                 `"nativeFlowMessage"`,
		`await ctx.sock.sendMessage(ctx.chat.id, { text: "x", contextInfo: { isForwarded: true } })`:                                                                                                                                                                                    `"isForwarded":true`,
		`await ctx.sock.relayMessage(ctx.chat.id, { extendedTextMessage: { text: "x" } }, { additionalNodes: [{ tag: "a", attrs: { b: "1" } }] })`:                                                                                                                                      `nodes=[{"Tag":"a"`,
		`await ctx.sock.sendMessage(ctx.chat.id, { image: Buffer.from("x"), caption: "c", contextInfo: { isForwarded: true } })`:                                                                                                                                                        `"caption":"c"`,
		`const { proto, generateWAMessageFromContent } = require("baileys"); const m = generateWAMessageFromContent("g", { conversation: "x" }, {}); await ctx.sock.relayMessage(ctx.chat.id, m.message, { messageId: m.key.id }); if (proto.PinInChat.Type.PIN_FOR_ALL !== 1) throw 1`: `"conversation":"x"`,
		`await ctx.sock.newsletterFollow("1@newsletter")`:                                                                                               `call newsletterFollow [1@newsletter]`,
		`await ctx.send(require("crypto").createHash("md5").update("a").digest("hex"))`:                                                                 `0cc175b9c0f1b6a831c399e269772661`,
		`await ctx.send(new Date(0).toLocaleDateString("id-ID", { dateStyle: "full", timeZone: "Asia/Jakarta" }) + imported.jidDecode("1:2@lid").user)`: `Kamis, 1 Januari 19701`,
		`await ctx.sock.sendMessage(ctx.chat.id, { image: { url: "https://example.com/a.jpg" } })`:                                                      `opens no files or addresses`,
		`await ctx.sock.sendMessage(ctx.chat.id, { image: "/etc/passwd" })`:                                                                             `pickFile`,
		`require("child_process")`:           `can't load modules`,
		`await fetch("https://example.com")`: `fetch is not defined`,
		`await ctx.sock.addLabel("x")`:       `isn't in this app`,
	} {
		cmd, err := Load([]byte("import * as imported from 'baileys';\n" + script(body)))
		if err != nil {
			t.Fatal(err)
		}
		h, b := &testHost{}, &baileysBackend{payloads: map[string]string{}, known: map[string]*model.Message{}}
		q := uiHost{h, make(chan func(), 8)}
		c := &command.Context{Cmd: cmd.Cmd, Input: "/x", Backend: b, Host: q, Now: time.Unix(0, 0), Chat: &model.Chat{ID: "1@g.us", IsGroup: true}}
		if err := command.Execute(c); err != nil {
			t.Fatal(err)
		}
		for len(running) > 0 {
			(<-q.q)()
		}
		got := strings.Join(b.out, "\n")
		for _, n := range h.notes {
			got += "\n" + n.Text
		}
		if !strings.Contains(got, want) {
			t.Errorf("%s:\n%s\nwant %s", body, got, want)
		}
	}
}

// BenchmarkCommand is what a command costs that only says something.
func BenchmarkCommand(b *testing.B) {
	cmd, err := Load([]byte(script("ctx.note('x')")))
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		h := uiHost{&testHost{}, make(chan func(), 8)}
		c := &command.Context{Cmd: cmd.Cmd, Input: "/x", Backend: &baileysBackend{}, Host: h, Now: time.Unix(0, 0), Chat: &model.Chat{ID: "1@g.us", IsGroup: true}}
		_ = command.Execute(c)
		for len(running) > 0 {
			(<-h.q)()
		}
	}
}
