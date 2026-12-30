package bot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

// Trial runs what the flow editor's Try it can't pretend: a block's code and
// the pages it opens. Both are real, but the code's account isn't: what it
// sends is only shown, and nothing reaches WhatsApp.
type Trial struct {
	Chat model.Chat // the made-up chat
	Me   string     // your name
	// Dir is the bot's own folder, "" for one not saved. What the code
	// remembers (db) starts as it is there, and is never written back.
	Dir string
	// Do is command.Host's. The rest is called on the UI goroutine.
	Do func(work func() func())
	// Show takes a message it would send, and gives it its ID; Note says
	// what else it would do, or what it printed.
	Show func(m *model.Message)
	Note func(text string, bad bool)
	// Edited says that a message shown reads otherwise now. It may be nil.
	Edited func(m *model.Message)

	mu    sync.Mutex
	lines []Line // printed, and not noted yet

	n    int    // the runs so far
	data string // where it keeps what it writes
	run  *usercmd.Bot
	sent []*model.Message
	in   *model.Message // what the block running answers
}

// Stop drops what runs: its done isn't called.
func (t *Trial) Stop() {
	t.n++
	if t.run != nil {
		t.run.Stop()
		t.run = nil
	}
}

// Close stops what runs, and forgets what the code kept.
func (t *Trial) Close() {
	t.Stop()
	if t.data != "" {
		_ = os.RemoveAll(t.data)
		t.data = ""
	}
}

// Run runs a Run JavaScript or Get from the web on what in said, and changes
// vars as the flow's would be. done has the path it goes on, or why the flow
// stops.
func (t *Trial) Run(s *Block, vars map[string]string, in *model.Message, done func(port int, err error)) {
	t.Stop()
	n := t.n
	t.in = in
	if s.Kind == DoWeb {
		at, body := s.page(vars)
		t.Do(func() func() {
			text, err := s.read(at, body)
			return func() {
				if t.n != n {
					return
				}
				if err != nil {
					t.Note(err.Error(), true)
					done(1, nil)
					return
				}
				if k := s.Saves(); k != "" {
					vars[k] = text
				}
				done(0, nil)
			}
		})
		return
	}
	if t.data == "" {
		d, err := os.MkdirTemp("", "wazzap-try-")
		if err != nil {
			done(0, err)
			return
		}
		t.data = d
		if db, err := os.ReadFile(filepath.Join(t.Dir, "db.json")); err == nil && t.Dir != "" {
			_ = os.WriteFile(filepath.Join(d, "db.json"), db, 0o600)
		}
	}
	dir := t.Dir
	if _, err := os.Stat(dir); dir == "" || err != nil {
		dir = t.data
	}
	o := usercmd.BotOptions{ID: "try", Name: "Try it", Source: s.Text, Dir: dir, Data: t.data, Given: in, Args: strings.Fields(vars["args"]), Vars: vars,
		Now: time.Now, Mine: func(string) {}, Trial: true,
		Context: &command.Context{Input: "Try it", Backend: &trialBackend{t: t}, Host: trialHost{t: t}},
		Log:     t.print}
	o.Ended = func(err error) {
		if t.n != n {
			return
		}
		t.printed()
		if err != nil {
			done(0, err)
			return
		}
		if s.keep(vars, t.run) {
			t.Note(s.keptNothing(), true)
		}
		done(0, nil)
	}
	t.run = usercmd.StartBot(o)
}

// print is told what the code prints, on its goroutine.
func (t *Trial) print(text string, bad bool) {
	t.mu.Lock()
	t.lines = append(t.lines, Line{Text: text, Bad: bad})
	t.mu.Unlock()
	t.Do(func() func() { return t.printed })
}

func (t *Trial) printed() {
	t.mu.Lock()
	ls := t.lines
	t.lines = nil
	t.mu.Unlock()
	for _, l := range ls {
		t.Note(l.Text, l.Bad)
	}
}

// keep puts what code returned and changed in vars. It reports whether it
// should have returned something and didn't.
func (b *Block) keep(vars map[string]string, run *usercmd.Bot) (nothing bool) {
	value, given, changed := run.Result()
	for k, v := range changed {
		vars[strings.ToLower(k)] = v
	}
	k := b.Saves()
	if k == "" {
		return false
	}
	if given {
		vars[k] = value
	} else if _, ok := vars[k]; !ok {
		vars[k] = "" // left out, a message would show the variable's name
		return true
	}
	return false
}

func (b *Block) keptNothing() string {
	return "it returned nothing, so {" + b.Saves() + "} is empty. Write return before what it should keep."
}

// trialHost is the command.Host of a trial's code.
type trialHost struct {
	command.Host // nil: what bots don't use
	t            *Trial
}

func (h trialHost) Note(n *command.Note) { h.t.Note(n.Text, n.Failed) }
func (h trialHost) Online() bool         { return true }
func (h trialHost) Sent(*model.Message)  {}
func (h trialHost) ChatOf(id string) (string, bool) {
	if id == h.t.Chat.ID {
		return h.t.Chat.Name, h.t.Chat.IsGroup
	}
	return "", strings.HasSuffix(id, "@g.us")
}
func (h trialHost) Do(work func() func()) { h.t.Do(work) }

// trialBackend is the account of a trial's code: a stand-in that shows what
// would be sent. The one in it is nil on purpose, so nothing can reach the
// real one; usercmd lets a trial call only what's here (BotOptions.Trial).
type trialBackend struct {
	model.Backend
	t *Trial
}

func (b *trialBackend) Account() *model.Account { return &model.Account{ID: "me", Name: b.t.Me} }
func (b *trialBackend) ChatID(id string) string { return id }
func (b *trialBackend) Pref(string) string      { return "" }
func (b *trialBackend) MessagesFrom(string, string, int) []*model.Message {
	return nil // the script remembers those it was given and sent
}
func (b *trialBackend) Messages(string, int) []*model.Message { return b.t.sent }
func (b *trialBackend) MessagePayload(string, string) (string, error) {
	return "", errors.New("there's none in Try it")
}
func (b *trialBackend) AltID(string) string { return "" }
func (b *trialBackend) ReportTyping(string) {}
func (b *trialBackend) MarkRead([]string)   { b.t.Note("Marks the chat as read", false) }

// Info is the made-up group's: whoever writes, you, and some more. Both of
// you are admins.
func (b *trialBackend) Info(chat string) *model.ChatInfo {
	in := &model.ChatInfo{ID: chat, Name: b.t.Chat.Name, IsGroup: chat == b.t.Chat.ID && b.t.Chat.IsGroup, Created: time.Now()}
	if in.IsGroup {
		in.Members = []model.Member{{ID: "me", Name: b.t.Me, Me: true, Admin: true}, {ID: b.t.in.SenderID, Name: b.t.in.Sender, Admin: true}}
		for i, name := range []string{"Budi Santoso", "Sari Dewi", "Dimas Pratama"} {
			in.Members = append(in.Members, model.Member{ID: "100" + strconv.Itoa(i) + "@lid", Name: name})
		}
	}
	return in
}

// named is a text with its mentions as the members' names.
func (b *trialBackend) named(chat, text string, mentions []string) string {
	for _, m := range b.Info(chat).Members {
		if slices.Contains(mentions, m.ID) {
			user, _, _ := strings.Cut(m.ID, "@")
			text = strings.ReplaceAll(text, "@"+user, "@"+m.Name)
		}
	}
	return text
}

func (b *trialBackend) show(chat, text string, reply *model.Message) *model.Message {
	m := &model.Message{ID: "try" + strconv.Itoa(len(b.t.sent)), ChatID: chat, FromMe: true, Text: text, Time: time.Now(), Receipt: model.Read}
	if reply != nil {
		m.Quote = &model.Quote{ID: reply.ID, Sender: reply.Sender, SenderID: reply.SenderID, Text: reply.Text}
	}
	b.t.Show(m)
	b.t.sent = append(b.t.sent, m)
	return m
}

// told is something sent that Try it only tells of.
func (b *trialBackend) told(chat, what string) *model.Message {
	b.t.Note(what, false)
	m := &model.Message{ID: "try" + strconv.Itoa(len(b.t.sent)), ChatID: chat, FromMe: true, Time: time.Now(), Receipt: model.Read}
	b.t.sent = append(b.t.sent, m)
	return m
}

func (b *trialBackend) Send(chat string, d model.Draft) *model.Message {
	return b.show(chat, b.named(chat, d.Text, d.Mentions), d.Reply)
}
func (b *trialBackend) SendFile(chat string, a model.Attachment, d model.Draft) *model.Message {
	s := "Sends " + filepath.Base(a.Path)
	if t := strings.TrimSpace(d.Text); t != "" {
		s += ", with “" + t + "”"
	}
	return b.told(chat, s)
}
func (b *trialBackend) SendPoll(chat string, p model.Poll) *model.Message {
	return b.told(chat, "Sends the poll “"+p.Question+"”: "+strings.Join(p.Options, ", "))
}
func (b *trialBackend) SendContacts(chat string, ids []string) *model.Message {
	return b.told(chat, "Sends contacts: "+strings.Join(ids, ", "))
}
func (b *trialBackend) SendNewSticker(chat string, _ []byte, _ *model.StickerSound, _ *model.Message) *model.Message {
	return b.told(chat, "Sends a sticker")
}
func (b *trialBackend) SendSticker(chat string, _, _ *model.Message) { b.told(chat, "Sends a sticker") }
func (b *trialBackend) SendPayload(chat, _ string, _ model.PayloadOptions) (*model.Message, bool, error) {
	return b.told(chat, "Sends a message made with relayMessage"), false, nil
}
func (b *trialBackend) WhenSent(_, _ string, f func(error)) { f(nil) }

// ScriptCall gives what a message a script makes itself needs, without
// WhatsApp: a file that was never uploaded, and what was never encrypted.
func (b *trialBackend) ScriptCall(_ context.Context, name string, args []any) (any, error) {
	arg := func(i int) any {
		if i < len(args) {
			return args[i]
		}
		return nil
	}
	switch name {
	case "upload":
		d, _ := arg(1).([]byte)
		return model.Fields{"url", "https://mmg.whatsapp.net/try", "directPath", "/try", "mediaKey", make([]byte, 32), "fileLength", int64(len(d))}, nil
	case "encrypt":
		return model.Fields{"key", arg(1), "encPayload", arg(2), "encIv", make([]byte, 12)}, nil
	case "stickerPack":
		p, _ := arg(0).(map[string]any)
		return model.Fields{"name", p["name"], "publisher", p["publisher"]}, nil
	}
	return nil, errors.New("Try it has no account to do that with; save the flow and turn it on instead")
}
func (b *trialBackend) Forward(ms []*model.Message, chats []string) {
	for _, c := range chats {
		b.told(c, "Forwards “"+ms[0].Text+"”")
	}
}
func (b *trialBackend) React(_ *model.Message, emoji string) { b.t.Note("Reacts with "+emoji, false) }
func (b *trialBackend) Edit(m *model.Message, d model.Draft) {
	m.Text, m.Edited = d.Text, time.Now()
	if b.t.Edited != nil {
		b.t.Edited(m)
	}
}
func (b *trialBackend) PinMessage(*model.Message, time.Duration) {
	b.t.Note("Pins or unpins a message", false)
}
func (b *trialBackend) Delete(m *model.Message, _ bool) {
	b.t.Note("Deletes “"+m.Text+"” for everyone", false)
}
func (b *trialBackend) DeleteGroupStatus(string, string) error { return model.ErrNoStatus }
