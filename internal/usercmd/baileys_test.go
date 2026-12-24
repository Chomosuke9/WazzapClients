package usercmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
)

// testdata/baileys.txt has bots as people write them for Baileys: from its
// documentation (the first ones it shows), and the ways of its forks and of
// the scripts that go around. Each comes after a line with its name
// (-- poll --), and says what it's sent (say, in
// chat) or told (event), and what it must do (want), one of the lines
// baileysBackend keeps. One with "load: only" just has to run.

// baileysBackend writes down what a bot does.
type baileysBackend struct {
	model.Backend
	mu       sync.Mutex
	out      []string
	payloads map[string]string
	known    map[string]*model.Message
	n        int
	planned  []*model.Scheduled
	listened bool
}

func (b *baileysBackend) add(f string, a ...any) {
	b.mu.Lock()
	b.out = append(b.out, strings.ReplaceAll(fmt.Sprintf(f, a...), "\n", " "))
	b.mu.Unlock()
}

func (b *baileysBackend) mine(chat, text string) *model.Message {
	b.n++
	m := &model.Message{ID: fmt.Sprintf("OUT%d", b.n), ChatID: chat, FromMe: true, Text: text, Time: time.Now(), Receipt: model.Pending}
	b.known[m.ID] = m
	return m
}

// WhenSent lets a message go only when asked for, so a script that didn't
// wait would find it on its way.
func (b *baileysBackend) WhenSent(_, id string, f func(error)) {
	if m := b.known[id]; m != nil && m.Receipt == model.Pending {
		m.Receipt = model.Sent
	}
	go f(nil)
}

func (b *baileysBackend) Send(chat string, d model.Draft) *model.Message {
	quoting := ""
	if d.Reply != nil {
		quoting = " quoting " + d.Reply.ID
	}
	b.add("send %s %s mentions=%v%s", chat, d.Text, d.Mentions, quoting)
	return b.mine(chat, d.Text)
}

func (b *baileysBackend) SendFile(chat string, a model.Attachment, d model.Draft) *model.Message {
	b.add("file %s media=%d %s caption=%q%s", chat, a.Media, filepath.Base(a.Path), d.Text, a.Fields)
	return b.mine(chat, d.Text)
}

func (b *baileysBackend) SendNewSticker(chat string, webp []byte, sound *model.StickerSound, _ *model.Message) *model.Message {
	b.add("sticker %s %d bytes", chat, len(webp))
	if sound != nil {
		b.add("with a sound of %d bytes", len(sound.Ogg))
	}
	return b.mine(chat, "")
}

func (b *baileysBackend) SendPoll(chat string, p model.Poll) *model.Message {
	b.add("poll %s %s %v", chat, p.Question, p.Options)
	return b.mine(chat, "")
}

func (b *baileysBackend) SendPayload(chat, payload string, o model.PayloadOptions) (*model.Message, bool, error) {
	if _, err := protojs.Encode("Message", []byte(payload)); err != nil {
		return nil, false, err // WhatsApp's protobufs don't have it so
	}
	nodes, _ := json.Marshal(o.Nodes)
	how := ""
	if len(o.Attrs) > 0 {
		how += fmt.Sprintf(" attrs=%v", o.Attrs)
	}
	if o.Handle != "" {
		how += " handle=" + o.Handle
	}
	if o.SameForAll {
		how += " same for all"
	}
	b.add("payload %s %s nodes=%s to=%s%s", chat, payload, nodes, strings.Join(o.To, ","), how)
	m := b.mine(chat, "")
	if o.ID != "" {
		m.ID = o.ID
		b.known[o.ID] = m
	}
	return m, true, nil
}

func (b *baileysBackend) Schedule(chat string, d model.Draft, _ string, at time.Time) error {
	b.add("schedule %s %s %s", chat, d.Text, at)
	b.planned = append(b.planned, &model.Scheduled{ID: "PLAN", ChatID: chat, At: at})
	return nil
}
func (b *baileysBackend) Scheduled(string) []*model.Scheduled { return b.planned }

func (b *baileysBackend) ScriptCall(_ context.Context, name string, args []any) (any, error) {
	switch name {
	case "listen":
		b.mu.Lock()
		b.listened = true
		b.mu.Unlock()
		return nil, nil
	case "upload":
		f := model.Fields{"url", "https://mmg.whatsapp.net/u", "directPath", "/u", "mediaKey", []byte("key"), "fileSha256", []byte("sha"),
			"fileEncSha256", []byte("enc"), "fileLength", int64(len(args[1].([]byte))), "mediaKeyTimestamp", int64(1)}
		if len(args) > 2 && args[2] == true {
			f = model.Fields{"url", "https://mmg.whatsapp.net/c", "directPath", "/c", "fileSha256", []byte("sha"), "handle", "HANDLE"}
		}
		if k := args[0]; k == "image" || k == "video" {
			f = append(f, "jpegThumbnail", []byte("thumb"))
		}
		return f, nil
	case "encrypt":
		k := args[1].(map[string]any)
		return model.Fields{"key", model.Fields{"remoteJid", "22@lid", "id", k["id"], "fromMe", k["fromMe"] == true}, "encPayload", append([]byte(args[0].(string)+":"), args[2].([]byte)...), "encIv", []byte("iv")}, nil
	case "stickerPack":
		p := args[0].(map[string]any)
		b.add("pack %v by %v: %d stickers", p["name"], p["publisher"], len(p["stickers"].([]any)))
		return model.Fields{"stickerPackId", "pack", "name", p["name"], "directPath", "/p"}, nil
	case "download":
		return []byte("\xff\xd8\xffjpegdata"), nil
	}
	b.add("call %s %v", name, args)
	return nil, nil
}

// phones are the people the test's app knows the number of.
var phones = map[string]string{"22@lid": "62822@s.whatsapp.net", "99@lid": "628111222333@s.whatsapp.net"}

func (b *baileysBackend) AltID(id string) string { return phones[id] }
func (b *baileysBackend) ChatID(id string) string {
	if strings.HasSuffix(id, "@broadcast") || !strings.Contains(id, "@") { // as internal/wa's
		return ""
	}
	for lid, pn := range phones {
		if id == pn {
			return lid
		}
	}
	return id
}
func (b *baileysBackend) Account() *model.Account {
	return &model.Account{ID: "628111222333@s.whatsapp.net", LID: "99@lid", Name: "Me"}
}
func (b *baileysBackend) Pref(string) string                     { return "" }
func (b *baileysBackend) React(m *model.Message, emoji string)   { b.add("react %s", emoji) }
func (b *baileysBackend) Delete(*model.Message, bool)            { b.add("delete") }
func (b *baileysBackend) Edit(*model.Message, model.Draft)       { b.add("edit") }
func (b *baileysBackend) DeleteGroupStatus(string, string) error { return model.ErrNoStatus }
func (b *baileysBackend) MessagesFrom(_, id string, _ int) []*model.Message {
	if m := b.known[id]; m != nil {
		return []*model.Message{m}
	}
	return nil
}
func (b *baileysBackend) MessagePayload(_, id string) (string, error) {
	if p := b.payloads[id]; p != "" {
		return p, nil
	}
	return "", errors.New("none")
}
func (b *baileysBackend) MediaData(string, string) []byte { return []byte("\xff\xd8\xffjpegdata") }
func (b *baileysBackend) ReportTyping(string)             {}
func (b *baileysBackend) MarkRead([]string)               {}
func (b *baileysBackend) Chats() []*model.Chat            { return nil }
func (b *baileysBackend) Contacts() []*model.Contact      { return nil }
func (b *baileysBackend) Info(string) *model.ChatInfo {
	return &model.ChatInfo{IsGroup: true, Name: "Work", Members: members}
}

// sayings are the messages that aren't a text, by name.
var sayings = map[string]string{
	"@image":  `{"imageMessage":{"URL":"https://mmg.whatsapp.net/v/x","mimetype":"image/jpeg","fileSHA256":"q83v","fileLength":"12","mediaKey":"q83v","directPath":"/v/x"}}`,
	"@button": `{"templateButtonReplyMessage":{"selectedID":"size_l","selectedDisplayText":"Large","selectedIndex":1}}`,
}

// happenings are the events by name, with what they bring.
var happenings = map[string]struct {
	name  string
	value any
}{
	"join":  {"group-participants.update", model.Fields{"id", "120363@g.us", "author", "99@lid", "participants", []any{"22@lid"}, "action", "add"}},
	"leave": {"group-participants.update", model.Fields{"id", "120363@g.us", "author", "99@lid", "participants", []any{"22@lid"}, "action", "remove"}},
	"call": {"call", []any{model.Fields{"id", "C1", "from", "22@lid", "chatId", "22@lid", "date", int64(1766500000000), "status", "offer", "isVideo", false,
		"isGroup", false}}},
	"vote": {"messages.update", []any{model.Fields{"key", model.Fields{"remoteJid", "120363@g.us", "id", "POLL", "fromMe", true}, "update", model.Fields{"pollUpdates",
		[]any{model.Fields{"pollUpdateMessageKey", model.Fields{"remoteJid", "120363@g.us", "id", "V", "participant", "22@lid", "fromMe", false},
			// The SHA-256 of "A".
			"vote", model.Fields{"selectedOptions", []any{[]byte("\x55\x9a\xea\xd0\x82\x64\xd5\x79\x5d\x39\x09\x71\x8c\xdd\x05\xab\xd4\x95\x72\xe8\x4f\xe5\x55\x90\xee\xf3\x1a\x88\xa0\x8f\xdf\xfd")}}}}}}}},
	"status": {"messages.upsert", model.Fields{"messages", []any{model.Fields{"key", model.Fields{"remoteJid", "status@broadcast", "id", "S", "fromMe", false, "participant", "22@lid"},
		"message", model.Fields{"extendedTextMessage", model.Fields{"text", "story"}}}}, "type", "notify", "quiet", true}},
	"reaction": {"messages.reaction", []any{model.Fields{"key", model.Fields{"remoteJid", "22@lid", "id", "OUT", "fromMe", true}, "reaction", model.Fields{"text", "👍"}}}},
}

// botRe begins a bot in testdata/baileys.txt.
var botRe = regexp.MustCompile(`(?m)^-- (\S+) --\n`)

var headRe = regexp.MustCompile(`(?m)^// (\w+): (.*)$`)

func TestBaileysBots(t *testing.T) {
	all, err := os.ReadFile("testdata/baileys.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(all), "\r\n", "\n") // a Windows checkout
	names, bots := botRe.FindAllStringSubmatch(text, -1), botRe.Split(text, -1)[1:]
	if len(names) < 74 {
		t.Fatalf("%d bots", len(names))
	}
	for i, d := range bots {
		t.Run(names[i][1], func(t *testing.T) {
			t.Parallel()
			head := map[string]string{}
			for _, m := range headRe.FindAllStringSubmatch(d, -1) {
				head[m[1]] = m[2]
			}
			b := &baileysBackend{payloads: map[string]string{}, known: map[string]*model.Message{}}
			if err := CheckBot(d); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if f, c, ok := strings.Cut(head["file"], " = "); ok {
				f = filepath.Join(dir, filepath.FromSlash(f))
				if err := errors.Join(os.MkdirAll(filepath.Dir(f), 0o700), os.WriteFile(f, []byte(c), 0o600)); err != nil {
					t.Fatal(err)
				}
			}
			h := &botHost{fs: make(chan func(), 1000)}
			ended := false
			bot := StartBot(BotOptions{ID: "x", Name: "bot.js", Source: d, Dir: dir, Data: dir, Now: time.Now,
				Context: &command.Context{Backend: b, Host: h, Input: "test"}, Mine: func(string) {},
				Log: func(s string, bad bool) {
					if bad {
						b.add("! %s", s)
					} else {
						b.add("log %s", s)
					}
				},
				Ended: func(err error) {
					ended = true
					if err != nil {
						b.add("! ended: %v", err)
					}
				}})
			defer bot.Stop()
			want, told := regexp.MustCompile(head["want"]), false
			has := func(f func(s string) bool) bool {
				b.mu.Lock()
				defer b.mu.Unlock()
				return slices.ContainsFunc(b.out, f)
			}
			bad := func(s string) bool { return strings.HasPrefix(s, "! ") }
			ok := func(s string) bool { return !bad(s) && want.MatchString(s) }
			for end := time.After(20 * time.Second); !has(ok) && !ended && !has(bad); {
				select {
				case f := <-h.fs:
					f()
				case <-time.After(5 * time.Millisecond):
				case <-end:
					ended = true
				}
				bot.mu.Lock()
				ready := bot.loaded
				bot.mu.Unlock()
				if !ready || told || head["load"] != "" {
					continue
				}
				told = true
				bot.Connection(true)
				if e, ok := happenings[head["event"]]; ok {
					bot.Event(e.name, e.value)
					continue
				}
				m := &model.Message{ID: "IN1", ChatID: "22@lid", SenderID: "22@lid", Sender: "~Budi", Text: head["say"], Time: time.Now()}
				if head["chat"] == "group" {
					m.ChatID = "120363@g.us"
				}
				if p := sayings[m.Text]; p != "" {
					m.Text, b.payloads[m.ID] = "", p
					if head["say"] == "@image" {
						m.Media = model.MediaImage
					}
				} else {
					text, _ := json.Marshal(m.Text)
					b.payloads[m.ID] = `{"extendedTextMessage":{"text":` + string(text) + `,"contextInfo":{"participant":"99@lid"}}}`
				}
				b.known[m.ID] = m
				bot.Messages("messages.upsert", "notify", m)
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			if !slices.ContainsFunc(b.out, ok) || slices.ContainsFunc(b.out, bad) {
				t.Errorf("want %q, it did:\n%.3000s", head["want"], strings.Join(b.out, "\n"))
			}
		})
	}
}
