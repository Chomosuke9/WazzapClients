package usercmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	stdtime "time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
)

// A bot (package bot, docs/bots.md) is a script that goes on: it hears what
// arrives, as Baileys' sock.ev tells it, and answers. It runs on the same
// engine as a command and has the same sock, without a command's limits,
// and with what Node has (free.go, node/node.js): files, the network,
// other programs and require. Whoever adds one is told it can do anything.

const (
	// MaxBotSource is the size of a bot's file.
	MaxBotSource = 4 << 20
	// botBusy is how long a bot goes on without waiting for anything until
	// its log says so: a loop without end takes a core until it's turned off.
	botBusy = stdtime.Minute
	// maxPending is how many events may wait for a bot that is busy.
	maxPending = 10_000
	// maxKnown is how many messages a bot is remembered to have been given.
	maxKnown = 2000
)

// BotOptions are what a bot runs with. Its functions are called on the UI
// goroutine, but for Log.
type BotOptions struct {
	ID, Name string
	Source   string
	// Dir is the folder it's in: where its relative paths and require
	// start. Data is its own, for what it keeps.
	Dir, Data string
	// Given makes it the code of a rule's step, which runs once: Source is
	// the body of an async function of ctx, made from this message.
	Given *model.Message
	Args  []string
	// Vars are ctx.vars, a flow's values, which the code may change
	// (Result).
	Vars map[string]string
	// Context has the Backend, the Chat (Given's) and the Host.
	Context *command.Context
	Now     func() stdtime.Time
	// Log takes what it prints and what goes wrong, on any goroutine.
	Log func(text string, bad bool)
	// Mine is told of a message it sent that Host.Sent isn't.
	Mine func(id string)
	// Trial lets sock do only what trials has: Backend is a stand-in.
	Trial bool
	// Ended is told that it ended, by itself (nil) or why.
	Ended func(err error)
}

// Bot is a bot running.
type Bot struct {
	o BotOptions
	r *run

	queue inbox // for the script's goroutine

	mu     sync.Mutex
	full   bool // events were dropped
	wants  map[string]bool
	emit   goja.Callable     // node/bot.js's
	phones atomic.Bool       // it made a socket, which names people by phone
	alts   map[string]string // the phone numbers' jids known, for jids
	loaded bool              // the file ran as far as it goes without waiting
	begun  bool              // the file's top level is done
	exited bool              // it called process.exit
	failed error

	value string // what a step's code returned, when given
	given bool
	vars  map[string]string
}

// Result is what a step's code returned, as text (given is false for
// nothing), and what ctx.vars has now. Only once Ended was told.
func (b *Bot) Result() (value string, given bool, vars map[string]string) {
	return b.value, b.given, b.vars
}

// result keeps what a step's code gave, on the script's goroutine.
func (b *Bot) result(v goja.Value, vars *goja.Object) {
	text := func(v goja.Value) (string, bool) {
		if none(v) {
			return "", false
		}
		if _, ok := v.(*goja.Object); ok {
			if s, err := b.r.print(goja.Undefined(), v); err == nil && !none(s) {
				return s.String(), true
			}
		}
		return v.String(), true
	}
	b.value, b.given = text(v)
	if vars == nil {
		return
	}
	b.vars = map[string]string{}
	for _, k := range vars.Keys() {
		b.vars[k], _ = text(vars.Get(k))
	}
}

// trials is what a trial's code may do with its stand-in for the account.
var trials = map[string]bool{"sock.sendMessage": true, "sock.relayMessage": true, "sock.uploadMedia": true, "sock.readMessages": true, "sock.groupMetadata": true, "sock.sendPresenceUpdate": true}

// StartBot starts a bot, from the UI goroutine.
func StartBot(o BotOptions) *Bot {
	b := &Bot{o: o, wants: map[string]bool{}, queue: newInbox()}
	r := &run{c: o.Context, bot: b, people: map[string]string{}, known: map[ref]*model.Message{},
		reqs: make(chan func(), 64), timers: make(chan func()), timeouts: map[int64]*stdtime.Timer{},
		done: make(chan error, 1), ended: make(chan struct{})}
	b.r = r
	r.ctx, r.cancel = context.WithCancel(context.Background())
	var given fields
	if o.Given != nil {
		given = b.message(o.Given)
	}
	// Read here, on the UI goroutine.
	var user any
	if a := o.Context.Backend.Account(); a != nil {
		user = fields{"id", a.ID, "lid", a.LID, "name", a.Name}
	}
	go func() {
		defer close(r.ended)
		r.done <- b.script(user, given)
	}()
	b.pump()
	return b
}

// Stop ends the bot. Ended isn't told.
func (b *Bot) Stop() {
	b.r.stopped = true
	b.r.cancel()
}

// Wants reports whether the bot listens for an event, or may once its file
// has run: until then events wait for it.
func (b *Bot) Wants(event string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.loaded || b.wants[event] || b.wants["*"]
}

// Messages gives the bot messages: Baileys' messages.upsert, of type
// "notify" when they just arrived and else "append", or messages.update.
func (b *Bot) Messages(event, typ string, ms ...*model.Message) {
	if !b.Wants(event) {
		return
	}
	list := []any{}
	for _, m := range ms {
		f := b.message(m)
		if event == "messages.update" {
			switch gone := m.Kind == model.KindDeleted || !m.Revoked.IsZero(); {
			case gone: // Baileys': a stub that says so
				f = append(f, "message", nil, "messageStubType", 1)
			case !m.Edited.IsZero():
				f = append(f, "message", fields{"editedMessage", fields{"message", fields{"extendedTextMessage", fields{"text", PlainText(m)}}}})
			}
			f = fields{"key", f[1], "update", f}
		}
		list = append(list, f)
	}
	if event == "messages.update" {
		b.event(event, list)
		return
	}
	b.event(event, fields{"messages", list, "type", typ})
}

// Connection tells the bot whether WhatsApp is connected.
func (b *Bot) Connection(open bool) {
	s := "close"
	if open {
		s = "open"
	}
	b.event("connection.update", fields{"connection", s})
}

// Typing tells the bot that someone types, or stopped.
func (b *Bot) Typing(e model.TypingEvent) {
	if !b.Wants("presence.update") {
		return
	}
	who, state := e.WhoID, "paused"
	if who == "" {
		who = e.ChatID
	}
	if e.Typing {
		state = "composing"
	}
	b.event("presence.update", fields{"id", e.ChatID, "presences", fields{who, fields{"lastKnownPresence", state}}})
}

// Event tells the bot of anything else that happened, by Baileys' name.
func (b *Bot) Event(name string, v any) { b.event(name, v) }

// jids are the phone numbers' jids of the LIDs in v, for the sockets that
// name people by them (node/bot.js). On the UI goroutine.
func (b *Bot) jids(v any) any {
	if !b.phones.Load() {
		return nil
	}
	found := map[string]any{}
	var look func(v any)
	look = func(v any) {
		switch v := v.(type) {
		case string:
			if !strings.HasSuffix(v, "@lid") {
				return
			}
			alt, known := b.alts[v]
			if !known {
				alt = b.r.c.Backend.AltID(v)
				if b.alts == nil || len(b.alts) > maxKnown {
					b.alts = map[string]string{}
				}
				if alt != "" { // learned later, perhaps
					b.alts[v] = alt
				}
			}
			if alt != "" {
				found[v] = alt
			}
		case fields:
			for i, x := range v {
				if s, ok := x.(string); !ok || i%2 == 1 || strings.HasSuffix(s, "@lid") {
					look(x)
				}
			}
		case []any:
			for _, x := range v {
				look(x)
			}
		}
	}
	look(v)
	return found
}

func (b *Bot) event(name string, v any) {
	drop := b.queue.len() >= maxPending
	b.mu.Lock()
	first := drop && !b.full
	b.full = drop
	b.mu.Unlock()
	if drop {
		if first {
			b.say("It's too busy: what arrives now passes it by.", true)
		}
		return
	}
	jids := b.jids(v)
	b.post(func() {
		if b.emit == nil {
			return
		}
		if _, err := b.emit(goja.Undefined(), b.r.vm.ToValue(name), b.r.value(v), b.r.value(jids)); err != nil {
			panic(err)
		}
	})
}

// post has the script's goroutine run f. It never blocks.
func (b *Bot) post(f func()) { b.queue.put(f) }

// guard runs f, which uses the engine, and has the log say when it goes on
// and on.
func (b *Bot) guard(f func() error) error {
	t := stdtime.AfterFunc(botBusy, func() {
		b.say("It has run for a minute without waiting for anything, and goes on. Turn it off if it isn't meant to.", true)
	})
	defer t.Stop()
	return b.r.guard(0, f)
}

func (b *Bot) say(line string, bad bool) { b.o.Log(line, bad) }

// message is a message as bots get it: as commands do, and with what
// Baileys' WAMessage has. On the UI goroutine.
func (b *Bot) message(m *model.Message) fields {
	r := b.r
	if len(r.known) > maxKnown {
		clear(r.known)
	}
	f := r.message(m)
	for i := 0; i+1 < len(f); i += 2 {
		if f[i] == "text" {
			f[i+1] = PlainText(m)
		}
	}
	var payload any
	if m.Kind != model.KindViewOnce {
		if s, err := r.c.Backend.MessagePayload(m.ChatID, m.ID); err == nil {
			if v, err := protojs.Message(s); err == nil {
				payload = v
			}
		}
	}
	name, group := "", strings.HasSuffix(m.ChatID, "@g.us")
	if h, ok := r.c.Host.(interface {
		ChatOf(id string) (string, bool)
	}); ok {
		name, group = h.ChatOf(m.ChatID)
	}
	who := strings.TrimPrefix(m.Sender, "~")
	if who == "" && !group && !m.FromMe {
		who = name
	}
	var quoted any
	if q := m.Quote; q != nil {
		quoted = fields{"key", fields{"remoteJid", m.ChatID, "id", q.ID, "participant", q.SenderID}, "text", unmarked(q.Text),
			"sender", q.Sender, "senderId", q.SenderID, "media", mediaNames[q.Media]}
	}
	return append(f, "message", payload, "pushName", who, "messageTimestamp", m.Time.Unix(),
		"chatName", name, "isGroup", group, "forMe", m.ForMe(""), "quoted", quoted)
}

var unmark = strings.NewReplacer("\u2068", "", "\u2069", "", string(model.MentionNotifies), "",
	string(model.MentionAdmins), "", string(model.MentionGroup), "")

func unmarked(s string) string { return unmark.Replace(s) }

// PlainText is a message's text as bots read it: without the marks of its
// mentions, and empty for a view once message, which stays unopened.
func PlainText(m *model.Message) string {
	if m.Kind == model.KindViewOnce {
		return ""
	}
	return unmarked(m.Text)
}

// pump runs what the script asks on the UI goroutine, until it ends.
func (b *Bot) pump() {
	r := b.r
	r.c.Do(func() func() {
		select {
		case f := <-r.reqs:
			return func() {
				r.c.Now = b.o.Now()
				for f != nil {
					if r.ctx.Err() == nil {
						f()
					}
					select {
					case f = <-r.reqs:
					default:
						f = nil
					}
				}
				b.pump()
			}
		case err := <-r.done:
			return func() {
				r.cancel()
				if !r.stopped && b.o.Ended != nil {
					b.o.Ended(err)
				}
			}
		}
	})
}

// script runs the bot, on a goroutine of its own.
func (b *Bot) script(user any, given fields) (err error) {
	r := b.r
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v", p)
		}
	}()
	r.engine = newEngine()
	name := filepath.Base(b.o.Name)
	if !strings.HasSuffix(name, ".js") {
		name = "bot.js"
	}
	file := filepath.Join(b.o.Dir, name)
	r.file, r.lines = file, regexp.MustCompile(regexp.QuoteMeta(file)+`:(\d+):\d+`)
	defer context.AfterFunc(r.ctx, func() { r.vm.Interrupt(errStopped) })()
	defer func() {
		for _, t := range r.timeouts {
			t.Stop()
		}
	}()
	r.globals()
	if err := b.guard(func() error { return b.begin(user, given, file) }); err != nil && !b.exited {
		return err
	}
	b.mu.Lock()
	b.loaded = true
	b.mu.Unlock()
	for {
		if b.exited {
			return nil
		}
		if b.failed != nil {
			return b.failed
		}
		if r.ctx.Err() != nil {
			return errStopped
		}
		if b.o.Given != nil && r.waiting == 0 && len(r.timeouts) == 0 && b.queue.len() == 0 {
			if !b.begun {
				return errors.New("It waits for something that never comes.")
			}
			return nil // the step is done
		}
		var fs []func()
		select {
		case <-b.queue.signal:
			fs = b.queue.take()
		case f := <-r.timers:
			fs = []func(){f}
		case <-r.ctx.Done():
			return errStopped
		}
		for _, f := range fs {
			if b.exited {
				return nil
			}
			if r.ctx.Err() != nil {
				return errStopped
			}
			if err := b.guard(func() error { f(); return nil }); err != nil && !b.exited && !errors.Is(err, errStopped) {
				b.say(err.Error(), true) // and it goes on
			}
			if b.exited {
				return nil
			}
			for _, p := range r.unhandled[min(1, len(r.unhandled)):] {
				b.say(r.describe(p.Result()), true)
			}
			r.unhandled = nil
			if r.ctx.Err() == nil && !b.exited {
				r.vm.ClearInterrupt()
			}
		}
	}
}

// begin runs the prelude, then the bot's file.
func (b *Bot) begin(user any, given fields, file string) error {
	r := b.r
	sock := r.vm.NewObject()
	_ = sock.Set("user", r.value(user))
	r.sock(sock)
	hooks, err := b.free(sock, file)
	if err != nil {
		return err
	}
	b.emit, _ = goja.AssertFunction(hooks.Get("emit"))
	args := "exports,require,module,__filename,__dirname"
	src := b.o.Source
	if b.o.Given != nil {
		args = "ctx,sock,require"
	}
	src = commonJS(strings.TrimPrefix(src, "\ufeff"))
	ast, err := goja.Parse(file, "(async function("+args+"){"+src+"\n})", parser.WithDisableSourceMaps)
	if err != nil {
		return err
	}
	prg, err := goja.CompileAST(ast, false)
	if err != nil {
		return err
	}
	fn, err := r.vm.RunProgram(prg)
	if err != nil {
		return err
	}
	start, _ := goja.AssertFunction(hooks.Get("start"))
	var msg goja.Value = goja.Undefined()
	if b.o.Given != nil {
		msg = r.value(given)
	}
	texts := []any{}
	for _, a := range b.o.Args {
		texts = append(texts, a)
	}
	var vars *goja.Object
	if b.o.Given != nil {
		vars = r.vm.NewObject()
		for k, v := range b.o.Vars {
			_ = vars.Set(k, v)
		}
	}
	done := r.vm.ToValue(func(c goja.FunctionCall) goja.Value {
		b.begun = true
		if b.o.Given != nil {
			b.result(c.Argument(0), vars)
		}
		return goja.Undefined()
	})
	failed := r.vm.ToValue(func(c goja.FunctionCall) goja.Value {
		b.failed = errors.New(r.describe(c.Argument(0)))
		return goja.Undefined()
	})
	_, err = start(goja.Undefined(), fn, r.vm.ToValue(file), r.vm.ToValue(b.o.Dir), msg, r.value(texts), done, failed, vars)
	return err
}

var (
	importRe  = regexp.MustCompile(`(?m)^([ \t]*)import\s+(?:([\w$]+)\s*(?:,\s*)?)?(?:\*\s*as\s+([\w$]+)|\{([^}]*)\})?\s*(?:from\s*)?(["'][^"'\n]+["'])(?:\s*with\s*\{[^}]*\})?[ \t]*;?`)
	exportRe  = regexp.MustCompile(`(?m)^([ \t]*)export\s+default\s+`)
	exportsRe = regexp.MustCompile(`(?m)^([ \t]*)export\s+((?:async\s+)?(?:const|let|var|function\*?|class)\s+([\w$]+))`)
	exportLRe = regexp.MustCompile(`(?m)^([ \t]*)export\s*\{([^}]*)\}[ \t]*;?`)
	dynamicRe = regexp.MustCompile(`(^|[^.\w$])import\(`)
	asRe      = regexp.MustCompile(`([\w$]+)\s+as\s+([\w$]+)`)
)

// commonJS turns a module's import and export lines into the require and
// module.exports the engine has, line for line: most bots for Baileys are
// written with them.
func commonJS(src string) string {
	if strings.HasPrefix(src, "#!") {
		src = "//" + src[2:]
	}
	n := 0
	src = importRe.ReplaceAllStringFunc(src, func(s string) string {
		m := importRe.FindStringSubmatch(s)
		n++
		mod := fmt.Sprintf("_import%d", n)
		out := m[1] + "const " + mod + " = require(" + m[5] + ");"
		if m[2] != "" {
			out += fmt.Sprintf(" const %s = %s && %s.default !== undefined ? %s.default : %s;", m[2], mod, mod, mod, mod)
		}
		if m[3] != "" {
			out += " const " + m[3] + " = " + mod + ";"
		}
		if strings.TrimSpace(m[4]) != "" {
			names := strings.ReplaceAll(asRe.ReplaceAllString(m[4], "$1: $2"), "\n", " ")
			out += " const {" + names + "} = " + mod + ";"
		}
		return out + strings.Repeat("\n", strings.Count(s, "\n"))
	})
	var last []string
	src = exportsRe.ReplaceAllStringFunc(src, func(s string) string {
		m := exportsRe.FindStringSubmatch(s)
		last = append(last, "exports."+m[3]+" = "+m[3]+";")
		return m[1] + m[2]
	})
	src = exportLRe.ReplaceAllStringFunc(src, func(s string) string {
		m := exportLRe.FindStringSubmatch(s)
		for name := range strings.SplitSeq(m[2], ",") {
			if f := strings.Fields(name); len(f) == 3 {
				last = append(last, "exports."+f[2]+" = "+f[0]+";")
			} else if len(f) == 1 {
				last = append(last, "exports."+f[0]+" = "+f[0]+";")
			}
		}
		return strings.Repeat("\n", strings.Count(s, "\n"))
	})
	src = exportRe.ReplaceAllString(src, "${1}exports.default = ")
	if len(last) > 0 {
		src += "\n" + strings.Join(last, " ")
	}
	src = dynamicRe.ReplaceAllString(src, "${1}(async (m) => { const x = require(m); return x.default !== undefined ? x : Object.assign({ default: x }, x); })(")
	return strings.ReplaceAll(src, "import.meta.url", `("file://" + __filename)`)
}

// CheckBot reads a bot's file without running it, and says what's wrong
// with it.
func CheckBot(src string) error {
	if len(src) > MaxBotSource {
		return fmt.Errorf("The code is over %d MB.", MaxBotSource>>20)
	}
	if strings.TrimSpace(src) == "" {
		return errors.New("There's no code yet.")
	}
	ast, err := goja.Parse(fileName, "(async function(){"+commonJS(strings.TrimPrefix(src, "\ufeff"))+"\n})", parser.WithDisableSourceMaps)
	if err == nil {
		_, err = goja.CompileAST(ast, false)
	}
	if err != nil {
		return errors.New((&engine{file: fileName, lines: lineRe}).explain(err))
	}
	return nil
}
