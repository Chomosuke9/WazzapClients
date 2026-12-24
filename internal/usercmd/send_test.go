package usercmd

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// given is a script's way in: a picture, a sticker, a voice message and
// the message it came with.
const given = `const { sock } = ctx, jid = "22@lid", group = "120363@g.us", status = "status@broadcast";
const jpg = Buffer.from("/9j/4AAQSkZJRgABAQ==", "base64"), webp = Buffer.from("UklGRhIAAABXRUJQVlA4TAYAAAAvQWxvAGs=", "base64"), ogg = Buffer.from("T2dnUwACAHcBAAAAAAABAAAAAAAAAAAAAAABE09wdXNIZWFkAQE4AYC7AAAAAAA=", "base64");
const m = { key: { remoteJid: jid, id: "IN1", fromMe: false, participant: jid }, message: { conversation: "ping" } }, gone = { remoteJid: group, id: "GONE", fromMe: true };
`

// asCommand runs body as a custom command, and gives what the app was asked
// for and what the script was told, a line each.
func asCommand(t *testing.T, body string) string {
	t.Helper()
	cmd, err := Load([]byte(script(given + body)))
	if err != nil {
		t.Fatal(err)
	}
	h, b := &testHost{}, &baileysBackend{payloads: map[string]string{}, known: map[string]*model.Message{}}
	b.known["IN1"] = &model.Message{ID: "IN1", ChatID: "22@lid", SenderID: "22@lid", Text: "ping", Time: time.Unix(1766500000, 0)}
	b.payloads["IN1"] = `{"conversation":"ping"}`
	q := uiHost{h, make(chan func(), 8)}
	c := &command.Context{Cmd: cmd.Cmd, Input: "/x", Backend: b, Host: q, Now: time.Now(), Chat: &model.Chat{ID: "22@lid"}}
	if err := command.Execute(c); err != nil {
		t.Fatal(err)
	}
	for end := time.After(20 * time.Second); len(running) > 0; {
		select {
		case f := <-q.q:
			f()
		case <-end:
			StopCommands()
			t.Fatalf("%s: it didn't end", body)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := strings.Join(b.out, "\n")
	for _, n := range h.notes {
		if n.Text != "" {
			out += "\nnote " + n.Text
		}
	}
	return out
}

// A custom command sends what a bot does (testdata/baileys.txt), written as
// Baileys has it.
func TestCommandsSend(t *testing.T) {
	for body, want := range map[string]string{
		// Files, with what Baileys lets a script say about them.
		`await sock.sendMessage(jid, { document: jpg, mimetype: "application/pdf", fileName: "a.pdf", pageCount: 3, caption: "c" })`: `(?s)file 22@lid media=\d+ a\.pdf caption="c".*"mimetype":"application/pdf".*"pageCount":3`,
		`await sock.sendMessage(jid, { audio: ogg, ptt: true, mimetype: "audio/mp4", seconds: 7 })`:                                  `media=4 .*"mimetype":"audio/ogg; codecs=opus","seconds":7`,
		`await sock.sendMessage(jid, { sticker: webp, sound: ogg })`:                                                                 `with a sound of 47 bytes`,
		`await sock.sendMessage(jid, { image: jpg, jpegThumbnail: "not base64!" })`:                                                  `note .*(?i)jpegThumbnail`,
		`await sock.sendMessage("9@newsletter", { image: jpg }, { messageId: "ID1" })`:                                               `payload 9@newsletter .*"directPath":"/c".* handle=HANDLE`,
		// What's done to a message, at once after it's sent, and by a key
		// alone for one the app doesn't have.
		`const s = await sock.sendMessage(jid, { text: "a" }); await sock.sendMessage(jid, { text: "b", edit: s.key })`:                                                                                `send 22@lid a.*\nedit$`,
		`const s = await sock.sendMessage(jid, { poll: { name: "q", values: ["a", "b"] } }); await sock.sendMessage(jid, { text: "b", edit: s.key })`:                                                  `payload 22@lid .*"editedMessage".*"text":"b".*"type":(14|"MESSAGE_EDIT")`,
		`await sock.sendMessage(group, { text: "b", edit: gone })`:                                                                                                                                     `payload 120363@g.us .*"editedMessage".*"id":"GONE"`,
		`await sock.sendMessage(group, { delete: gone })`:                                                                                                                                              `payload 120363@g.us .*"protocolMessage".*"id":"GONE"`,
		`await sock.sendMessage(group, { react: { text: "👍", key: gone } })`:                                                                                                                           `payload 120363@g.us .*"reactionMessage".*"id":"GONE"`,
		`await sock.sendMessage(group, { pin: gone, type: 1, time: 86400 })`:                                                                                                                           `payload 120363@g.us .*"pinInChatMessage"`,
		`await sock.sendMessage(jid, { edit: m.key, text: "x" })`:                                                                                                                                      `note .*only a message of yours can be edited`,
		`await sock.sendMessage(jid, { eventResponse: { key: m.key, response: "going", messageSecret: new Uint8Array(32) } })`:                                                                         `"encEventResponseMessage".*"event_type":"response".*attrs=map\[type:event\]`,
		`await sock.sendMessage(jid, { event: { name: "Sync", startDate: new Date(2e12) } })`:                                                                                                          `"eventMessage".*"event_type":"creation".*attrs=map\[type:event\]`,
		`await sock.sendMessage(jid, { stickerPack: { name: "Cats", publisher: "Me", cover: jpg, stickers: [{ data: webp, emojis: ["😺"] }] } })`:                                                       `(?s)pack Cats by Me: 1 stickers.*"stickerPackMessage"`,
		`await sock.sendMessage(jid, { stickerPack: { name: "Cats", publisher: "Me", stickers: [] } })`:                                                                                                `^\nnote .*1 to 60 stickers`,
		`await sock.sendMessage(group, { chatTheme: { colorScheme: "Red", wallpaper: { type: "solid", color: "#102030" } } })`:                                                                         `"backgroundLightArgb":4279246896.*"colorSchemeId":"Red"|"colorSchemeId":"Red".*"backgroundLightArgb":4279246896`,
		`await sock.sendMessage(group, { chatTheme: false })`:                                                                                                                                          `"clearTheme":true`,
		`await sock.sendMessage(status, { chatTheme: false })`:                                                                                                                                         `^\nnote .*can't have a chat theme`,
		`await sock.sendMessage(jid, { requestLocation: true })`:                                                                                                                                       `"requestLocationMessage"`,
		`await sock.sendMessage("9@newsletter", { text: "x" }, { newsletterSubscriberOnly: true })`:                                                                                                    `^\nnote .*wasn't posted for everyone`,
		`await sock.sendMessage("123@broadcast", { text: "hi" })`:                                                                                                                                      `payload 123@broadcast .*"text":"hi"`,
		`await sock.sendMessage(status, { text: "hi" }, { statusJidList: ["1@s.whatsapp.net"], statusMentions: [group, "62899@s.whatsapp.net"] })`:                                                     `(?s)payload status@broadcast .*mentioned_users.*to=1@s.whatsapp.net.*payload 120363@g.us .*groupStatusMentionMessage.*is_group_status_mention.*payload 62899@s.whatsapp.net .*statusMentionMessage.*is_status_mention`,
		`await sock.sendMessage(status, { text: "hi" }, { statusMentions: ["1@s.whatsapp.net", "2@s.whatsapp.net", "3@s.whatsapp.net", "4@s.whatsapp.net", "5@s.whatsapp.net", "6@s.whatsapp.net"] })`: `^\nnote .*at most 5`,
		`await sock.sendMessage(group, { text: "hi" }, { groupStatus: true })`:                                                                                                                         `payload 120363@g.us .*"groupStatusMessageV2"`,
		`await sock.sendMessage(group, { react: { text: "💚", key: m.key } }, { groupStatus: true })`:                                                                                                   `payload 120363@g.us \{"reactionMessage".*"content_type":"add_on"`,
		`await sock.sendMessage(group, { delete: gone }, { groupStatus: true })`:                                                                                                                       `"groupStatusMessageV2".*"protocolMessage".*"origin":"group_status"`,
		// relayMessage, which takes what Baileys' does.
		`const s = await sock.relayMessage(jid, { extendedTextMessage: { text: "x" } }, { additionalAttributes: { edit: "1" }, messageId: "ID1", useUserDevicesCache: true }); await ctx.note(s.key.id)`: `(?s)payload 22@lid .*attrs=map\[edit:1\].*note ID1`,
		`await sock.relayMessage(group, { extendedTextMessage: { text: "x" } }, { groupStatus: true })`:                                                                                                  `"groupStatusMessageV2"`,
		`await sock.relayMessage(jid, { extendedTextMessage: { text: "x" } }, { participant: { jid } })`:                                                                                                 `^\nnote .*one device`,
		`await sock.relayMessage(jid, { extendedTextMessage: { text: "x" } }, { quotd: m })`:                                                                                                             `^\nnote .*quotd`,
		// A field WhatsApp's message doesn't have is left out, and said so.
		`await sock.relayMessage(jid, { extendedTextMessage: { text: "x", mine: 1, contextInfo: { foo: 2, isForwarded: true } } })`: `(?s)payload 22@lid \{"extendedTextMessage":\{"contextInfo":\{"isForwarded":true\},"text":"x"\}\}.*note .*contextInfo\.foo, extendedTextMessage\.mine`,
		`await sock.relayMessage(jid, { nopeMessage: { text: "x" } })`:                                                              `^\nnote .*nopeMessage`,
	} {
		if got := asCommand(t, body); !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("%s:\n%s\nwant %s", body, got, want)
		}
	}
}

// sendMessage answers once its message went: what can't go fails.
func TestSendFails(t *testing.T) {
	r := newRunner(t, script(`try { await ctx.sock.sendMessage('g', { text: 'x' }) } catch (e) { await ctx.note(e.message) }`))
	r.b.sendErr = errors.New("no network")
	if err := r.run(); err != nil {
		t.Fatal(err)
	}
	for end := time.After(5 * time.Second); len(running) > 0; {
		select {
		case <-end:
			t.Fatal("it didn't end")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	if len(r.h.notes) != 1 || !strings.Contains(r.h.notes[0].Text, "it wasn't sent: no network") {
		t.Errorf("notes: %+v", r.h.notes)
	}
}
