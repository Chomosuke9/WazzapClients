package bot

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

// Pref keys: the bots, and whether they run. Both are the account's.
const (
	PrefBots = "bots"
	PrefOn   = "bots_on"
)

const (
	// fresh is how old a message may be and still run something: those
	// that came while the app was closed are history.
	fresh = 5 * time.Minute
	// echo is how old one of yours may be, sent from another device.
	echo    = time.Minute
	maxLog  = 300
	maxSeen = 2000
	// keepTemp is how long the files a script made to send stay.
	keepTemp = time.Hour
)

// Line is a line of a bot's log.
type Line struct {
	At   time.Time
	Text string
	Bad  bool
}

// State is what a bot is doing.
type State int

const (
	Off State = iota
	Running
	Ended  // a script that ended by itself
	Failed // one that broke
)

// live is what's going on with a bot.
type live struct {
	script *usercmd.Bot
	state  State
	runs   int // since the app started
	last   time.Time
	rest   map[string]time.Time // when a rule last ran in a chat
}

// Backend is a model.Backend with the bots of its account.
type Backend struct {
	*auto.Backend
	now  func() time.Time
	dir  string // each bot has a folder of its own in it
	bots []*Bot
	on   bool

	live    map[string]*live
	started time.Time
	online  bool
	meID    string
	chats   map[string]*model.Chat
	seen    map[string]bool       // messages dispatched, or sent by a bot
	steps   map[*usercmd.Bot]step // the code of rules and flows, running
	flows   flows                 // flowrun.go
	groups  map[string]func(model.GroupEvent)
	phones  map[string][]func(model.PhoneEvent)
	seq     int
	out     []model.Event // for the next Poll
	notify  func()
	closed  bool

	// What another computer is told (control.go): changes counts all that a
	// Report has, listed is the count when the bots last changed, and began
	// where both, and the logs' lines, are counted from.
	changes atomic.Int64
	listed  int64
	began   int64

	mu    sync.Mutex
	todo  []func() // for the UI goroutine
	logs  map[string][]Line
	first map[string]int64 // the number of a log's first line, or began
}

// step is a rule's or a flow's code that runs: whose it is, and what to
// forget when it's stopped, nil for nothing.
type step struct {
	bot  string
	drop func()
}

// Media is how a file goes out, by its name.
var Media = func(path string) model.Media { return model.MediaDocument }

// Wrap returns a with the account's bots. dir is where bots keep files.
func Wrap(a *auto.Backend, dir string, now func() time.Time) *Backend {
	b := &Backend{Backend: a, now: now, dir: dir, live: map[string]*live{}, chats: map[string]*model.Chat{}, seen: map[string]bool{},
		steps: map[*usercmd.Bot]step{}, groups: map[string]func(model.GroupEvent){}, phones: map[string][]func(model.PhoneEvent){}, logs: map[string][]Line{}, first: map[string]int64{}}
	b.began = time.Now().UnixNano()
	b.changes.Store(b.began)
	b.listed = b.began
	_ = json.Unmarshal([]byte(a.Pref(PrefBots)), &b.bots)
	b.bots = slices.DeleteFunc(b.bots, func(x *Bot) bool { return x == nil || x.ID == "" })
	b.on = a.Pref(PrefOn) == "on"
	b.loadFlows()
	return b
}

// Start starts the backend, and the scripts.
func (b *Backend) Start(notify func()) {
	b.notify, b.started = notify, b.now()
	b.Backend.Start(notify)
	for _, c := range b.Backend.Chats() {
		b.chats[c.ID] = c
	}
	for _, x := range b.bots {
		b.run(x)
	}
}

// Close stops the scripts and the backend.
func (b *Backend) Close() {
	b.keepFlows()
	b.closed = true
	if b.flows.timer != nil {
		b.flows.timer.Stop()
	}
	for _, l := range b.live {
		if l.script != nil {
			l.script.Stop()
		}
	}
	for s := range b.steps {
		s.Stop()
	}
	b.Backend.Close()
}

// Enabled reports whether the bots run.
func (b *Backend) Enabled() bool { return b.on }

// SetEnabled turns them all on or off.
func (b *Backend) SetEnabled(on bool) {
	b.on = on
	v := "off"
	if on {
		v = "on"
	}
	b.SetPref(PrefOn, v)
	for _, x := range b.bots {
		b.run(x)
	}
	b.listChanged()
}

// List is the bots, in the user's order. They're only to read.
func (b *Backend) List() []*Bot { return b.bots }

// Find is the bot with an ID, or nil.
func (b *Backend) Find(id string) *Bot {
	for _, x := range b.bots {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// Save adds a bot, or replaces the one with its ID, and runs it afresh. A
// bot that's on must pass Check. It returns the bot's ID.
func (b *Backend) Save(x Bot) (string, error) {
	x.Name = strings.TrimSpace(x.Name)
	if x.On {
		if err := x.Check(); err != nil {
			return "", err
		}
	}
	i := slices.IndexFunc(b.bots, func(o *Bot) bool { return o.ID == x.ID })
	bots := slices.Clone(b.bots)
	if i < 0 {
		if !validID(x.ID) {
			x.ID = newID()
		}
		bots = append(bots, &x)
	} else {
		bots[i] = &x
	}
	if err := b.keep(bots); err != nil {
		return "", err
	}
	b.dropRuns(x.ID)
	b.dropClocks(x.ID)
	b.run(&x)
	return x.ID, nil
}

// SetOn turns a bot on or off.
func (b *Backend) SetOn(id string, on bool) error {
	x := b.Find(id)
	if x == nil {
		return errors.New("That bot is gone.")
	}
	c := *x
	c.On = on
	_, err := b.Save(c)
	return err
}

// Remove removes a bot, and the folder with what it kept.
func (b *Backend) Remove(id string) {
	x := b.Find(id)
	if x == nil {
		return
	}
	b.stop(id)
	b.dropRuns(id)
	b.dropClocks(id)
	delete(b.flows.mem, id)
	delete(b.live, id)
	_ = b.keep(slices.DeleteFunc(slices.Clone(b.bots), func(o *Bot) bool { return o == x }))
	b.mu.Lock()
	// Counted on, as ClearLog does: one saved again under this ID goes on
	// after what others read of it.
	b.first[id] = b.firstLine(id) + int64(len(b.logs[id]))
	delete(b.logs, id)
	b.mu.Unlock()
	if b.dir != "" && validID(id) {
		_ = os.RemoveAll(b.folder(id))
	}
}

func newID() string {
	var id [6]byte
	_, _ = rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func validID(id string) bool { _, err := hex.DecodeString(id); return err == nil && id != "" }

func (b *Backend) keep(bots []*Bot) error {
	s, err := json.Marshal(bots)
	if err != nil {
		return err
	}
	b.bots = bots
	b.SetPref(PrefBots, string(s))
	b.listChanged()
	return nil
}

func (b *Backend) folder(id string) string { return filepath.Join(b.dir, id) }

// Folder is where a bot keeps its files (db.json), made if it's missing.
func (b *Backend) Folder(id string) (string, error) {
	d := b.folder(id)
	return d, os.MkdirAll(d, 0o700)
}

// Status is what a bot is doing, how often it ran since the app started
// (a rule or a flow) and when it last did.
func (b *Backend) Status(id string) (State, int, time.Time) {
	if l := b.live[id]; l != nil {
		return l.state, l.runs, l.last
	}
	return Off, 0, time.Time{}
}

// Log is what a bot printed and what went wrong, the latest last.
func (b *Backend) Log(id string) []Line {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.logs[id])
}

// ClearLog empties a bot's log.
func (b *Backend) ClearLog(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.first[id] = b.firstLine(id) + int64(len(b.logs[id]))
	delete(b.logs, id)
	b.changes.Add(1)
}

// say adds to a bot's log, on any goroutine.
func (b *Backend) say(id, text string, bad bool) {
	b.mu.Lock()
	l := append(b.logs[id], Line{At: b.now(), Text: text, Bad: bad})
	if n := len(l) - maxLog; n > 0 {
		b.first[id] = b.firstLine(id) + int64(n)
		l = slices.Clone(l[n:])
	}
	b.logs[id] = l
	b.changes.Add(1)
	b.mu.Unlock()
	b.wake()
}

func (b *Backend) wake() {
	if b.notify != nil {
		b.notify()
	}
}

// post has the UI goroutine run f, in the next Poll.
func (b *Backend) post(f func()) {
	b.mu.Lock()
	b.todo = append(b.todo, f)
	b.mu.Unlock()
	b.wake()
}

// stop ends a bot's script, if it has one, and the code its rule or flow
// is running.
func (b *Backend) stop(id string) {
	for run, s := range b.steps {
		if s.bot == id {
			run.Stop()
			delete(b.steps, run)
			if s.drop != nil {
				s.drop()
			}
		}
	}
	if l := b.live[id]; l != nil {
		if l.script != nil {
			l.script.Stop()
			l.script = nil
		}
	}
}

// run starts a bot afresh, or stops one that's off.
func (b *Backend) run(x *Bot) {
	b.stop(x.ID)
	defer b.changes.Add(1)
	l := b.live[x.ID]
	if l == nil {
		l = &live{rest: map[string]time.Time{}}
		b.live[x.ID] = l
	}
	l.state = Off
	if !b.on || !x.On || b.notify == nil || b.closed {
		return
	}
	l.state = Running
	if x.Rule != nil || x.Flow != nil {
		return
	}
	o, err := b.options(x)
	if err != nil {
		l.state = Failed
		b.say(x.ID, err.Error(), true)
		return
	}
	o.Name, o.Source = fileName(x), x.Source
	if x.Path != "" {
		o.Dir = filepath.Dir(x.Path)
	}
	var s *usercmd.Bot
	o.Ended = func(err error) {
		if l.script != s { // started afresh since
			return
		}
		l.script, l.state = nil, Ended
		if err != nil {
			l.state = Failed
			b.say(x.ID, err.Error(), true)
		}
		b.changes.Add(1)
	}
	s = usercmd.StartBot(o)
	l.script = s
	if b.online {
		s.Connection(true)
	}
}

// options are what a bot's code runs with.
func (b *Backend) options(x *Bot) (usercmd.BotOptions, error) {
	dir, err := b.Folder(x.ID)
	if err != nil {
		return usercmd.BotOptions{}, err
	}
	old, _ := os.ReadDir(filepath.Join(dir, "tmp"))
	for _, e := range old {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > keepTemp {
			_ = os.RemoveAll(filepath.Join(dir, "tmp", e.Name()))
		}
	}
	return usercmd.BotOptions{ID: x.ID, Name: x.Name, Dir: dir, Data: dir, Now: b.now,
		Context: &command.Context{Input: x.Name, Backend: b.Backend, Host: host{b: b, id: x.ID}},
		Log:     func(text string, bad bool) { b.say(x.ID, text, bad) },
		Mine:    b.mine}, nil
}

// mine marks a message a bot sent, which runs no bot.
func (b *Backend) mine(id string) {
	b.Backend.Ours(id)
	b.see(id)
}

// see reports whether a message is new to the bots.
func (b *Backend) see(id string) bool {
	if b.seen[id] {
		return false
	}
	if len(b.seen) >= maxSeen {
		clear(b.seen)
	}
	b.seen[id] = true
	return true
}

// Send and SendFile send what you write here, which rules for your own
// messages read.
func (b *Backend) Send(chat string, d model.Draft) *model.Message {
	m := b.Backend.Send(chat, d)
	b.own(m)
	return m
}

func (b *Backend) SendFile(chat string, a model.Attachment, d model.Draft) *model.Message {
	m := b.Backend.SendFile(chat, a, d)
	b.own(m)
	return m
}

func (b *Backend) own(m *model.Message) {
	if m != nil && b.on && len(b.bots) > 0 {
		b.post(func() { b.arrived(m) }) // once it's shown
	}
}

// Poll gives the bots what came, runs what they asked for, and returns the
// events with the messages they sent.
func (b *Backend) Poll() []model.Event {
	evs := b.Backend.Poll()
	kept := evs[:0:0]
	for _, ev := range evs {
		if b.hear(ev) {
			kept = append(kept, ev)
		}
	}
	b.mu.Lock()
	todo := b.todo
	b.todo = nil
	b.mu.Unlock()
	if !b.closed && len(todo) > 0 {
		b.Backend.Quietly(func() {
			for _, f := range todo {
				f()
			}
		})
	}
	kept = append(kept, b.out...)
	b.out = nil
	if !b.closed {
		b.keepFlows()
		b.arm()
	}
	return kept
}

// hear reads an event, and reports whether it's for the others too.
func (b *Backend) hear(ev model.Event) bool {
	switch e := ev.(type) {
	case model.ConnEvent:
		if e.MeID != "" {
			b.meID = e.MeID
		}
		if on := e.State == model.StateOnline; on != b.online {
			b.online = on
			b.scripts(func(s *usercmd.Bot) { s.Connection(on) })
		}
	case model.ChatsEvent:
		for _, c := range e.Chats {
			b.chats[c.ID] = c
		}
	case model.ChatEvent:
		b.chats[e.Chat.ID] = e.Chat
	case model.GroupEvent:
		if f := b.groups[e.Ref]; f != nil {
			delete(b.groups, e.Ref)
			b.Backend.Quietly(func() { f(e) })
			return false
		}
	case model.PhoneEvent:
		fs := b.phones[e.Phone]
		delete(b.phones, e.Phone)
		for _, f := range fs {
			f(e)
		}
	case model.TypingEvent:
		b.scripts(func(s *usercmd.Bot) { s.Typing(e) })
	case model.ReactionNoticeEvent:
		b.reacted(e)
	case model.ScriptEvent:
		var v any // made for the first that wants it
		b.scripts(func(s *usercmd.Bot) {
			if !s.Wants(e.Name) {
				return
			}
			if v == nil {
				v = e.Value()
			}
			s.Event(e.Name, v)
		})
		return false
	case model.MessageEvent:
		m := e.Msg
		switch {
		case !b.on || m == nil || len(b.bots) == 0:
		case m.Moved != nil:
			b.moved(m)
		case e.New, m.FromMe && m.Edited.IsZero() && b.now().Sub(m.Time) < echo && m.Time.After(b.started):
			b.arrived(m)
		case b.seen[m.ID] && (!m.Edited.IsZero() || m.Kind == model.KindDeleted || !m.Revoked.IsZero()):
			b.scripts(func(s *usercmd.Bot) { s.Messages("messages.update", "", m) })
		}
	}
	return true
}

func (b *Backend) scripts(f func(*usercmd.Bot)) {
	for _, x := range b.bots {
		if l := b.live[x.ID]; l != nil && l.script != nil {
			f(l.script)
		}
	}
}

// arrived gives the bots a message that just came, or that you sent.
func (b *Backend) arrived(m *model.Message) {
	switch m.Kind {
	case model.KindSystem, model.KindWaiting, model.KindDeleted:
		return
	}
	if !b.see(m.ID) {
		return
	}
	late := b.now().Sub(m.Time) > fresh
	typ := "notify"
	if late {
		typ = "append" // as Baileys' for what came while offline
	}
	b.scripts(func(s *usercmd.Bot) { s.Messages("messages.upsert", typ, m) })
	if late || m.Kind == model.KindUnsupported || strings.HasSuffix(m.ChatID, "@newsletter") || strings.HasSuffix(m.ChatID, "@broadcast") || b.Backend.Ghost() {
		return
	}
	if b.answered(m) {
		return
	}
	for _, x := range b.bots {
		switch {
		case !x.On:
		case x.Rule != nil:
			b.try(x, m)
		case x.Flow != nil:
			b.flowsHear(x, m)
		}
	}
}

// skips reports whether a rule isn't for a message, whatever it says.
func (r *Rule) skips(m *model.Message, group bool) bool {
	return r.From == Others && m.FromMe || r.From == Me && !m.FromMe ||
		r.Where == Private && group || r.Where == Groups && !group ||
		r.Where == Chosen && !slices.Contains(r.Chats, m.ChatID)
}

// try runs a rule if it's for a message.
func (b *Backend) try(x *Bot, m *model.Message) {
	name, group := b.chatOf(m.ChatID)
	if x.Rule.skips(m, group) {
		return
	}
	hit := x.Rule.Matches(usercmd.PlainText(m))
	if hit == nil || !b.mayRun(x.ID, m.ChatID, x.Rule.Cooldown) {
		return
	}
	b.say(x.ID, "Ran for “"+cut(usercmd.PlainText(m))+"” in "+name, false)
	f := &flow{b: b, id: x.ID, rule: x.Rule, m: m, hit: hit, vars: hit.Values(b.sample(m, b.now()))}
	b.post(f.next)
}

// mayRun reports whether a rule or a flow may run in a chat now, and counts
// it: it rests there for cooldown seconds, which its user chose. Nothing else
// holds it back.
func (b *Backend) mayRun(id, chat string, cooldown int) bool {
	l := b.live[id]
	if l == nil || l.state != Running {
		return false
	}
	now := b.now()
	if at, ok := l.rest[chat]; ok && now.Sub(at) < time.Duration(cooldown)*time.Second {
		return false
	}
	l.rest[chat] = now
	l.runs++
	l.last = now
	b.changes.Add(1)
	return true
}

func cut(s string) string {
	rs := []rune(strings.Join(strings.Fields(s), " "))
	if len(rs) > 40 {
		rs = append(rs[:39], '…')
	}
	return string(rs)
}

func (b *Backend) chatOf(id string) (name string, group bool) {
	group = strings.HasSuffix(id, "@g.us")
	if c := b.chats[id]; c != nil {
		return c.Name, group || c.IsGroup
	}
	return id, group
}

func (b *Backend) sample(m *model.Message, now time.Time) Sample {
	chat, group := b.chatOf(m.ChatID)
	s := Sample{Text: usercmd.PlainText(m), Sender: strings.TrimPrefix(m.Sender, "~"), Chat: chat, Now: now}
	if a := b.Account(); a != nil {
		s.Me = a.Name
	}
	if m.FromMe {
		s.Sender = s.Me
	} else if s.Sender == "" && !group {
		s.Sender = chat
	}
	s.SenderUser, _, _ = strings.Cut(b.sender(m), "@")
	return s
}

// sender is the ID of who wrote a message.
func (b *Backend) sender(m *model.Message) string {
	switch {
	case m.SenderID != "":
		return m.SenderID
	case m.FromMe:
		return b.meID
	}
	return m.ChatID
}

// flow is a rule running for a message.
type flow struct {
	b    *Backend
	id   string
	rule *Rule // as it was: an edit goes for the next message
	m    *model.Message
	hit  *Hit
	vars map[string]string
	i    int
}

// next does the steps from the i-th on, up to one that takes time, on the
// UI goroutine.
func (f *flow) next() {
	b := f.b
	for f.i < len(f.rule.Steps) {
		x := b.Find(f.id)
		if x == nil || !x.On || !b.on || b.closed || b.Backend.Ghost() {
			return
		}
		s := f.rule.Steps[f.i]
		f.i++
		switch s.Kind {
		case Wait:
			b.Backend.ReportTyping(f.m.ChatID)
			time.AfterFunc(time.Duration(min(s.Seconds, MaxWait))*time.Second, func() {
				b.post(func() {
					b.Backend.ReportTyping("")
					f.next()
				})
			})
			return
		case Code:
			if f.code(s) {
				return
			}
		default:
			if err := f.do(s); err != nil {
				b.say(f.id, "Step "+strconv.Itoa(f.i)+": "+err.Error(), true)
			}
		}
	}
}

// code runs a step's JavaScript, and the steps after it once it's done.
func (f *flow) code(s Step) bool {
	b := f.b
	o, err := b.options(b.Find(f.id))
	if err != nil {
		b.say(f.id, err.Error(), true)
		return false
	}
	o.Source, o.Given, o.Args = s.Text, f.m, f.hit.Args
	var run *usercmd.Bot
	at := f.i
	o.Ended = func(err error) {
		delete(b.steps, run)
		if err != nil {
			b.say(f.id, "Step "+strconv.Itoa(at)+": "+err.Error(), true)
			return // what follows may need what it did
		}
		f.next()
	}
	run = usercmd.StartBot(o)
	b.steps[run] = step{bot: f.id}
	return true
}

// do does a step that takes no time.
func (f *flow) do(s Step) error {
	b := f.b.Backend
	d := model.Draft{Text: strings.TrimSpace(model.ExpandSnippet(s.Text, f.vars))}
	if model.SnippetUses(s.Text, "mention") {
		d.Mentions = []string{f.b.sender(f.m)}
	}
	var m *model.Message
	switch s.Kind {
	case Reply, Send:
		if d.Text == "" {
			return errors.New("there was nothing to send.")
		}
		if s.Kind == Reply {
			d.Reply = f.m
		}
		m = b.Send(f.m.ChatID, d)
	case React:
		b.React(f.m, strings.TrimSpace(s.Text))
		return nil
	case MarkRead:
		b.MarkRead([]string{f.m.ChatID})
		return nil
	case File:
		if _, err := os.Stat(s.Path); err != nil {
			return errors.New("the file isn't at " + s.Path + " any more.")
		}
		m = b.SendFile(f.m.ChatID, model.Attachment{Path: s.Path, Media: Media(s.Path)}, d)
	case Snippet:
		var err error
		if m, err = b.SendSnippet(f.m.ChatID, s.ID, nil, f.vars); err != nil {
			return err
		}
	}
	if m == nil {
		return errors.New("the message wasn't sent.")
	}
	f.b.sent(m)
	return nil
}

// sent shows a message a bot sent.
func (b *Backend) sent(m *model.Message) {
	b.mine(m.ID)
	b.out = append(b.out, model.MessageEvent{Msg: m})
}

// host is what a bot's script has of the app: no window, so what would
// show something goes to its log.
type host struct {
	b  *Backend
	id string
}

func (h host) Note(n *command.Note)  { h.b.say(h.id, n.Text, n.Failed) }
func (h host) Dismiss(*command.Note) {}
func (h host) Copy(string)           {}
func (h host) Confirm(string, string, string, bool, func()) {
}
func (h host) PickImage(done func(string))                 { done("") }
func (h host) PickFile(_ string, f func(model.Attachment)) { f(model.Attachment{}) }
func (h host) Online() bool                                { return h.b.online }
func (h host) Sent(m *model.Message)                       { h.b.sent(m) }
func (h host) Draft(text string) model.Draft               { return model.Draft{Text: text} }
func (h host) SetGhost(bool)                               {}
func (h host) SnippetsChanged()                            {}
func (h host) EditSnippet(int64)                           {}
func (h host) ShowPayload(string, string)                  {}
func (h host) ChatOf(id string) (name string, group bool)  { return h.b.chatOf(id) }

func (h host) Do(work func() func()) {
	go func() { h.b.post(work()) }()
}

func (h host) Group(r model.GroupRequest, done func(model.GroupEvent)) {
	h.b.seq++
	r.Ref = "bot-" + strconv.Itoa(h.b.seq)
	h.b.groups[r.Ref] = done
	h.b.Backend.ManageGroup(r)
}

func (h host) LookupPhone(phone string, done func(model.PhoneEvent)) {
	h.b.phones[phone] = append(h.b.phones[phone], done)
	if len(h.b.phones[phone]) == 1 {
		h.b.Backend.LookupPhone(phone)
	}
}

func (h host) SnippetVars(chat string, reply *model.Message) map[string]string {
	name, _ := h.b.chatOf(chat)
	me, quote := "", ""
	if a := h.b.Account(); a != nil {
		me = a.Name
	}
	if reply != nil {
		quote = usercmd.PlainText(reply)
	}
	return model.SnippetValues(name, name, me, quote, h.b.now())
}
