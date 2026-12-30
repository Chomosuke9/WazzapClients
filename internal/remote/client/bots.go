package client

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/download"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

// Bots are the account's bots, which run on the other computer. They're
// shown and changed here as if they ran here (bot.Control): what's read is a
// copy, which run keeps new while the window reads it, and a change shows at
// once and goes there through the queue, so it waits while the other
// computer is away.
type Bots struct {
	b *Backend

	mu    sync.Mutex
	known bool // there's a copy, maybe an old one
	kept  keptBots
	doing map[string]bot.Doing
	logs  map[string]*botLog
	at    int64 // the changes this has
	gen   int   // counts the changes made here
	// making counts the changes that show already and aren't in the queue yet.
	making int
	bad    string // why there are none
	// locals are the files of this computer that a call takes there, by the
	// call's ID, for each bot it saves.
	locals map[string][][]string

	read   time.Time // when the window last read them
	told   time.Time // when it was last told of a change
	tried  time.Time // when a read last waited for the first copy
	asleep bool
	first  chan struct{} // closed once there's a copy
	soon   bool          // ask at once
	stop   context.CancelFunc
	due    chan struct{}
}

// keptBots is what's kept in bots.json.
type keptBots struct {
	On, Chosen bool
	Bots       []*bot.Bot // as they show here
	There      []*bot.Bot // as the other computer last had them
	Rev        int64      // its count for those
	// Origins are the files here that scripts were imported from, and Sent
	// where the files that went there with a bot are.
	Origins, Sent map[string]string
}

type botLog struct {
	lines  []bot.Line
	next   int64
	wanted time.Time
}

var _ bot.Control = (*Bots)(nil)

const (
	// unread is how long the window has to read them again once it's told of
	// a change, or else it doesn't show them any more, and pause the least
	// time between two reports.
	unread = 3 * time.Second
	pause  = 300 * time.Millisecond
	// logShown is how long a log is asked for after it was read.
	logShown = time.Minute
	botLines = 300
)

func isBots(method string) bool { return strings.HasPrefix(method, "Bot") }

// Bots are the account's.
func (b *Backend) Bots() *Bots { return &b.bots }

func (x *Bots) file() string { return filepath.Join(x.b.dir, "bots.json") }

func (x *Bots) open(b *Backend) {
	x.b, x.due, x.first = b, make(chan struct{}, 1), make(chan struct{})
	x.doing, x.logs, x.locals = map[string]bot.Doing{}, map[string]*botLog{}, map[string][][]string{}
	if data, err := os.ReadFile(x.file()); err == nil && json.Unmarshal(data, &x.kept) == nil {
		x.known = true
		close(x.first)
	} else {
		x.kept = keptBots{}
	}
	if x.kept.Origins == nil {
		x.kept.Origins = map[string]string{}
	}
	if x.kept.Sent == nil {
		x.kept.Sent = map[string]string{}
	}
}

// save keeps the copy. It's called with x.mu held.
func (x *Bots) save() {
	if data, err := json.Marshal(x.kept); err == nil {
		_ = writeFile(x.file(), data)
	}
}

func (x *Bots) wake() {
	select {
	case x.due <- struct{}{}:
	default:
	}
}

// touch notes that the window reads them.
func (x *Bots) touch() {
	x.mu.Lock()
	x.read = time.Now()
	asleep := x.asleep
	x.mu.Unlock()
	if asleep {
		x.wake()
	}
}

// kick has them read again now.
func (x *Bots) kick() {
	x.mu.Lock()
	x.soon = true
	stop := x.stop
	x.mu.Unlock()
	if stop != nil {
		stop()
	}
	x.wake()
}

// waiting reports whether a change made here isn't there yet.
func (x *Bots) waiting() bool {
	x.mu.Lock() // first: a change is counted until it's in one of the two
	making := x.making > 0
	x.mu.Unlock()
	if making {
		return true
	}
	p, q := &x.b.posts, &x.b.queue
	p.mu.Lock() // first: a call goes from there to the queue
	on := slices.ContainsFunc(p.list, func(y *post) bool { return isBots(y.Method) })
	p.mu.Unlock()
	if on {
		return true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.ContainsFunc(q.jobs, func(j *job) bool { return isBots(j.Method) })
}

// run asks for what changed, while someone looks.
func (x *Bots) run() {
	b := x.b
	for b.ctx.Err() == nil {
		x.mu.Lock()
		gen := x.gen // before waiting: a change made since is told by either
		x.mu.Unlock()
		pending := x.waiting()
		x.mu.Lock()
		looks := !x.read.IsZero() && (!x.read.Before(x.told) || time.Since(x.told) < unread)
		if !looks || !b.connected() {
			x.asleep = true
			x.mu.Unlock()
			select {
			case <-x.due:
			case <-b.ctx.Done():
			}
			continue
		}
		x.asleep = false
		have, wait := bot.Have{At: x.at, List: x.kept.Rev, Logs: map[string]int64{}}, x.at != 0 && !x.soon && !pending
		for id, l := range x.logs {
			if time.Since(l.wanted) < logShown {
				have.Logs[id] = l.next
			}
		}
		x.soon = false
		ctx, cancel := b.living(callMax)
		x.stop = cancel
		x.mu.Unlock()
		var r bot.Report
		err := b.now(ctx, "BotState", []any{have, wait}, &r)
		cancel()
		x.mu.Lock()
		x.stop = nil
		x.mu.Unlock()
		if b.ctx.Err() != nil {
			return
		}
		every := pause
		if pending {
			every = time.Second
		}
		if err != nil {
			if x.failed(err) {
				b.emit(model.BotsEvent{})
			}
			if passing(err) {
				every = retryMin
			} else {
				every = 10 * time.Second // of a version without them
			}
		} else if x.take(r, have, gen, pending) {
			x.mu.Lock()
			x.told = time.Now()
			x.mu.Unlock()
			b.emit(model.BotsEvent{})
		}
		select {
		case <-time.After(every):
		case <-x.due:
		case <-b.ctx.Done():
		}
	}
}

// failed keeps why there are none, and reports whether that's new.
func (x *Bots) failed(err error) bool {
	why := ""
	var e *callError
	if errors.As(err, &e) {
		switch e.code {
		case http.StatusNotFound:
			why = appName + " on " + x.b.Computer() + " is too old for this. Update it first"
		case http.StatusBadRequest:
			why = "This account has no bots on " + x.b.Computer()
		}
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if why == "" || why == x.bad {
		return false
	}
	x.bad = why
	x.told = time.Now()
	return true
}

const appName = "WazzapClients"

// take takes in a report, and reports whether it says something new. The
// bots in it are old if something was changed here since it was asked for,
// or before and isn't there yet.
func (x *Bots) take(r bot.Report, have bot.Have, gen int, pending bool) (news bool) {
	pending = pending || x.waiting()
	x.mu.Lock()
	defer x.mu.Unlock()
	news = r.At != x.at || !x.known || x.bad != ""
	x.bad = ""
	x.at, x.doing = r.At, r.Doing
	if x.doing == nil {
		x.doing = map[string]bot.Doing{}
	}
	if r.List != have.List && !pending && gen == x.gen {
		k := &x.kept
		k.On, k.Chosen, k.Bots, k.There, k.Rev = r.On, r.Chosen, r.Bots, r.Bots, r.List
		maps.DeleteFunc(k.Origins, func(id, _ string) bool {
			return !slices.ContainsFunc(k.Bots, func(b *bot.Bot) bool { return b.ID == id })
		})
		x.save()
		if news = true; !x.known {
			x.known = true
			close(x.first)
		}
	}
	for id, p := range r.Logs {
		l := x.logs[id]
		if l == nil {
			continue
		}
		if n := l.next - int64(len(l.lines)); p.First > n { // cleared, or too many
			l.lines = slices.Clone(l.lines[min(p.First-n, int64(len(l.lines))):])
			news = true
		}
		at := p.Next - int64(len(p.Lines))
		if len(p.Lines) == 0 || p.Next <= l.next {
			continue
		}
		if at < l.next {
			p.Lines = p.Lines[l.next-at:]
		}
		l.lines = append(slices.Clone(l.lines), p.Lines...)
		if n := len(l.lines) - botLines; n > 0 {
			l.lines = l.lines[n:]
		}
		l.next, news = p.Next, true
	}
	return news
}

// get waits a moment for the first copy.
func (x *Bots) get() {
	x.touch()
	x.mu.Lock()
	wait := !x.known && x.bad == "" && time.Since(x.tried) > 5*time.Second
	if wait {
		x.tried = time.Now()
	}
	x.mu.Unlock()
	if !wait || !x.b.connected() {
		return
	}
	t := time.NewTimer(waitNew)
	defer t.Stop()
	select {
	case <-x.first:
	case <-t.C:
	}
}

// Problem says why they can't be shown, or "".
func (x *Bots) Problem() string {
	x.get()
	x.mu.Lock()
	defer x.mu.Unlock()
	switch {
	case x.bad != "":
		return x.bad
	case !x.known && x.b.connected():
		return "Reading the bots on " + x.b.Computer() + "…"
	case !x.known:
		return "They show once " + x.b.Computer() + " is reached"
	}
	return ""
}

// Enabled implements bot.Control.
func (x *Bots) Enabled() bool {
	x.get()
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.kept.On
}

// Chosen implements bot.Control.
func (x *Bots) Chosen() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.kept.Chosen || !x.known
}

// List implements bot.Control.
func (x *Bots) List() []*bot.Bot {
	x.get()
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.kept.Bots
}

// Find implements bot.Control.
func (x *Bots) Find(id string) *bot.Bot {
	x.get()
	x.mu.Lock()
	defer x.mu.Unlock()
	return find(x.kept.Bots, id)
}

func find(bots []*bot.Bot, id string) *bot.Bot {
	if i := slices.IndexFunc(bots, func(b *bot.Bot) bool { return b.ID == id }); i >= 0 {
		return bots[i]
	}
	return nil
}

// Status implements bot.Control.
func (x *Bots) Status(id string) (bot.State, int, time.Time) {
	x.touch()
	x.mu.Lock()
	defer x.mu.Unlock()
	d := x.doing[id]
	return d.State, d.Runs, d.Last
}

// Log implements bot.Control.
func (x *Bots) Log(id string) []bot.Line {
	x.touch()
	x.mu.Lock()
	l := x.logs[id]
	fresh := l != nil && time.Since(l.wanted) < logShown/2
	if l == nil {
		l = &botLog{}
		x.logs[id] = l
	}
	l.wanted = time.Now()
	lines := l.lines
	x.mu.Unlock()
	if !fresh {
		x.kick()
	}
	return lines
}

// ClearLog implements bot.Control.
func (x *Bots) ClearLog(id string) {
	x.mu.Lock()
	if l := x.logs[id]; l != nil {
		l.lines = nil
	}
	x.mu.Unlock()
	x.tell("BotClearLog", id)
}

// tell has the other computer change something, after the changes before it.
func (x *Bots) tell(method string, args ...any) {
	if x.ahead() {
		x.b.post("change the bots", method, nil, func() []any { return args })
		return
	}
	x.b.do(method, args...)
}

// ahead reports whether a bot waits for its files: what follows must too.
func (x *Bots) ahead() bool {
	p := &x.b.posts
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.ContainsFunc(p.list, func(y *post) bool { return isBots(y.Method) })
}

// change shows a change made here, and then has tell send it there. A list
// that comes in between is older than the change, though nothing waits yet.
func (x *Bots) change(f func(k *keptBots), tell func()) {
	x.mu.Lock()
	x.gen++
	x.making++
	f(&x.kept)
	x.kept.Rev = 0 // it's no list of theirs: one is asked for in any case, if they refuse it too
	x.save()
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		x.making--
		x.mu.Unlock()
	}()
	tell()
}

// SetEnabled implements bot.Control.
func (x *Bots) SetEnabled(on bool) {
	x.change(func(k *keptBots) { k.On, k.Chosen = on, true }, func() { x.tell("BotsOn", on) })
}

// SetOn implements bot.Control.
func (x *Bots) SetOn(id string, on bool) error {
	was := x.Find(id)
	if was == nil {
		return errors.New("That bot is gone.")
	}
	c := *was
	if c.On = on; on {
		if err := c.Check(); err != nil {
			return err
		}
	}
	x.change(func(k *keptBots) { x.put(k, &c) }, func() { x.tell("BotOn", id, on) })
	return nil
}

// put shows a bot as it will be. It's called with x.mu held.
func (x *Bots) put(k *keptBots, c *bot.Bot) {
	k.Bots = slices.Clone(k.Bots)
	if i := slices.IndexFunc(k.Bots, func(o *bot.Bot) bool { return o.ID == c.ID }); i >= 0 {
		k.Bots[i] = c
	} else {
		k.Bots = append(k.Bots, c)
	}
	d := bot.Doing{Last: x.doing[c.ID].Last}
	if c.On && k.On {
		d.State, d.Runs = bot.Running, x.doing[c.ID].Runs
	}
	x.doing = maps.Clone(x.doing) // a report's
	x.doing[c.ID] = d
}

// Remove implements bot.Control.
func (x *Bots) Remove(id string) {
	x.change(func(k *keptBots) {
		k.Bots = slices.DeleteFunc(slices.Clone(k.Bots), func(b *bot.Bot) bool { return b.ID == id })
		delete(k.Origins, id)
		delete(x.logs, id)
	}, func() { x.tell("BotRemove", id) })
}

// Save implements bot.Control. The bot's files go with it.
func (x *Bots) Save(c bot.Bot) (string, error) {
	if x.Problem() != "" {
		return "", errors.New(x.Problem() + ".")
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.On {
		if err := c.Check(); err != nil {
			return "", err
		}
	}
	if !bot.ValidID(c.ID) {
		c.ID = bot.NewID()
	}
	return c.ID, x.send([]*bot.Bot{&c})
}

// Import implements bot.Control.
func (x *Bots) Import(flows []bot.Shared) (ids []string, err error) {
	if x.Problem() != "" {
		return nil, errors.New(x.Problem() + ".")
	}
	added := bot.Added(x.List(), flows)
	if len(added) == 0 {
		return nil, nil
	}
	for _, c := range added {
		ids = append(ids, c.ID)
	}
	return ids, x.send(added)
}

// send shows bots as they're saved and saves them there.
func (x *Bots) send(bots []*bot.Bot) error {
	made := make([]bot.Made, len(bots))
	locals := make([][]string, len(bots))
	var paths []*string
	x.mu.Lock()
	theirs := x.theirs()
	sent, there := maps.Clone(x.kept.Sent), x.kept.There
	x.mu.Unlock()
	// here reports whether a path is of a file of this computer's, to take
	// there.
	here := func(p string) bool { return p != "" && !theirs[p] && readable(p) }
	for i, c := range bots {
		var err error
		if made[i].Bot, err = c.Clone(); err != nil {
			return err
		}
		m := &made[i]
		for _, p := range m.Bot.Files() {
			local := *p
			if here(*p) {
				paths = append(paths, p)
			} else if to := sent[*p]; to != "" && !theirs[*p] {
				*p = to // it's gone from here since
			}
			locals[i] = append(locals[i], local)
		}
		switch {
		case c.Rule != nil || c.Flow != nil || theirs[c.Path]:
		case here(c.Path):
			m.Code = codeFiles(c.Path)
			for j := range m.Code {
				paths = append(paths, &m.Code[j].Path)
			}
			m.Bot.Path = "" // where its code comes to is said there
		default: // gone from here since, or written here
			if m.Bot.Path = ""; find(there, c.ID) != nil {
				m.Bot.Path = find(there, c.ID).Path
			}
		}
	}
	x.change(func(k *keptBots) {
		for _, c := range bots {
			if c.Path != "" && !theirs[c.Path] {
				k.Origins[c.ID] = c.Path
			}
			x.put(k, c)
		}
	}, func() {
		args := func() []any { return []any{made} }
		if len(paths) == 0 && !x.ahead() {
			x.b.do("BotSave", args()...)
			return
		}
		what := "save the bot"
		if len(bots) > 1 {
			what = "save the bots"
		}
		id := randomID()
		x.mu.Lock()
		x.locals[id] = locals // before it goes: it can be done at once
		x.mu.Unlock()
		if !x.b.postAs(id, what, "BotSave", paths, args) {
			x.mu.Lock()
			delete(x.locals, id)
			x.mu.Unlock()
			defer x.kick() // it shows as it is there again
		}
	})
	return nil
}

// theirs are the paths that are the other computer's. It's called with x.mu
// held.
func (x *Bots) theirs() map[string]bool {
	out := map[string]bool{}
	for _, c := range x.kept.There {
		if c.Path != "" {
			out[c.Path] = true
		}
		if c, err := c.Clone(); err == nil {
			for _, p := range c.Files() {
				out[*p] = true
			}
		}
	}
	for _, p := range x.kept.Sent {
		out[p] = true
	}
	return out
}

// ended takes in what a call did there.
func (x *Bots) ended(j *job) {
	x.mu.Lock()
	locals := x.locals[j.ID]
	delete(x.locals, j.ID)
	x.mu.Unlock()
	var there [][]string
	if locals != nil && j.err == nil && wire.Results(j.out, &there) == nil {
		x.mu.Lock()
		for i := range min(len(there), len(locals)) {
			for k := range min(len(there[i]), len(locals[i])) {
				if from, to := locals[i][k], there[i][k]; from != to {
					x.kept.Sent[from] = to
				}
			}
		}
		x.save()
		x.mu.Unlock()
	}
	if !x.waiting() {
		x.kick()
	}
}

// requires finds what a script loads of its own folder.
var requires = regexp.MustCompile(`(?:\brequire\s*\(\s*|\bimport\s*\(\s*|\bfrom\s*|\bimport\s*)["'](\.\.?/[^"'\n]+)["']`)

// maxCode is how many files a script may take with it.
const maxCode = 200

// codeFiles are a script and the files it requires from its own folder, and
// from those in it. Packages aren't taken, nor what the code reads by itself.
func codeFiles(path string) []bot.CodeFile {
	root := filepath.Dir(path)
	out := []bot.CodeFile{{Name: filepath.Base(path), Path: path}}
	for i := 0; i < len(out) && len(out) < maxCode; i++ {
		at := out[i].Path
		switch filepath.Ext(at) {
		case ".js", ".cjs", ".mjs":
		default:
			continue
		}
		if st, err := os.Stat(at); err != nil || st.Size() > usercmd.MaxBotSource {
			continue
		}
		src, err := os.ReadFile(at)
		if err != nil {
			continue
		}
		for _, m := range requires.FindAllSubmatch(src, -1) {
			for _, p := range required(filepath.Join(filepath.Dir(at), filepath.FromSlash(string(m[1])))) {
				rel, err := filepath.Rel(root, p)
				if err == nil && filepath.IsLocal(rel) && !slices.ContainsFunc(out, func(f bot.CodeFile) bool { return f.Path == p }) {
					out = append(out, bot.CodeFile{Name: filepath.ToSlash(rel), Path: p})
				}
			}
		}
	}
	return out
}

// required are the files a require of p loads: a file, or a folder's
// package.json and the main file it names, or else its index.js.
func required(p string) []string {
	file := func(p string) string {
		for _, end := range []string{"", ".js", ".json", ".cjs", ".mjs"} {
			if exists(p + end) {
				return p + end
			}
		}
		return ""
	}
	index := func(p string) string { return file(filepath.Join(p, "index")) }
	if f := file(p); f != "" {
		return []string{f}
	}
	var out []string
	pack := filepath.Join(p, "package.json")
	if src, err := os.ReadFile(pack); err == nil {
		out = append(out, pack)
		if m := usercmd.PackageMain(src); m != "" {
			at := filepath.Join(p, filepath.FromSlash(m))
			if f := cmp.Or(file(at), index(at)); f != "" {
				return append(out, f)
			}
		}
	}
	if f := index(p); f != "" {
		out = append(out, f)
	}
	return out
}

// Origin implements bot.Control.
func (x *Bots) Origin(id string) string {
	x.mu.Lock()
	p := x.kept.Origins[id]
	x.mu.Unlock()
	if p != "" && !exists(p) {
		return ""
	}
	return p
}

// Here implements bot.Control.
func (x *Bots) Here(path string) string {
	x.mu.Lock()
	theirs := x.theirs()[path]
	x.mu.Unlock()
	if !theirs {
		return path
	}
	dir := filepath.Join(x.b.dir, "bot-files")
	to := filepath.Join(dir, fileName(path)+filepath.Ext(bot.Base(path)))
	if exists(to) {
		return to
	}
	ctx, cancel := context.WithTimeout(x.b.ctx, time.Minute)
	defer cancel()
	if os.MkdirAll(dir, 0o700) != nil || x.b.media.get(ctx, path, to, noTransfer) != nil {
		return ""
	}
	return to
}

// Folder saves a zip of what a bot keeps there to Downloads, and returns its
// path. It takes a while: call it on a goroutine.
func (x *Bots) Folder(id, name string) (string, error) {
	ctx, cancel := context.WithTimeout(x.b.ctx, 10*time.Minute)
	defer cancel()
	var there string
	if err := x.b.now(ctx, "BotFolder", []any{id}, &there); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Join(x.b.dir, "outgoing"), "")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "bot.zip")
	if err := x.b.media.get(ctx, there, path, noTransfer); err != nil {
		return "", err
	}
	return download.SaveFile(name, path)
}

// Try implements bot.Control: the code runs there, where the bot does.
func (x *Bots) Try(t *bot.Trial, id string) bot.Trier {
	return &trial{b: x.b, t: t, bot: id, session: randomID(), shown: map[string]*model.Message{}}
}

// trial runs Try it's code on the other computer (wire.Try). It's used on
// the window's goroutine.
type trial struct {
	b       *Backend
	t       *bot.Trial
	bot     string
	session string
	shown   map[string]*model.Message // by their IDs there
	n       int                       // counts the runs, and what stops them
	began   bool                      // something ran there
	cancel  context.CancelFunc
}

func (y *trial) Run(s *bot.Block, vars map[string]string, in *model.Message, done func(port int, err error)) {
	y.Stop()
	ctx, cancel := context.WithCancel(y.b.ctx)
	y.cancel, y.began = cancel, true
	n := y.n
	c := *s // the editor's, which changes
	ask := wire.Try{Session: y.session, Run: n, Bot: y.bot, Chat: y.t.Chat, Me: y.t.Me, Block: &c, Vars: maps.Clone(vars), In: in}
	var more func(ask wire.Try)
	more = func(ask wire.Try) {
		y.t.Do(func() func() {
			var r wire.Tried
			err := y.b.now(ctx, "BotTry", []any{ask}, &r)
			for tries := 0; passing(err) && ctx.Err() == nil && tries < 5; tries++ {
				time.Sleep(retryMin)
				err = y.b.now(ctx, "BotTry", []any{ask}, &r)
			}
			return func() {
				if y.n != n {
					return
				}
				if err != nil {
					cancel()
					done(0, errors.New("it couldn't run on "+y.b.Computer()+": "+err.Error()))
					return
				}
				for _, e := range r.Events {
					y.show(e)
				}
				if !r.Done {
					ask.Block, ask.After = nil, r.Next
					more(ask)
					return
				}
				cancel()
				clear(vars)
				maps.Copy(vars, r.Vars)
				done(r.Port, wire.Error(r.Err))
			}
		})
	}
	more(ask)
}

func (y *trial) show(e wire.TryEvent) {
	switch {
	case e.Msg == nil:
		y.t.Note(e.Text, e.Bad)
	case !e.Again:
		id := e.Msg.ID
		y.t.Show(e.Msg) // gives it another
		y.shown[id] = e.Msg
	case y.shown[e.Msg.ID] != nil:
		m := y.shown[e.Msg.ID]
		m.Text, m.Edited = e.Msg.Text, e.Msg.Edited
	}
}

// Stop implements bot.Trier.
func (y *trial) Stop() {
	y.n++
	if y.cancel == nil {
		return
	}
	y.cancel()
	y.cancel = nil
	y.end(false)
}

// Close implements bot.Trier.
func (y *trial) Close() {
	y.n++
	if y.cancel != nil {
		y.cancel()
		y.cancel = nil
	}
	if y.began {
		y.began = false
		y.end(true)
	}
}

// end stops what runs there, and forgets it all if over.
func (y *trial) end(over bool) {
	n := y.n
	y.b.goWork(func() {
		ctx, cancel := context.WithTimeout(y.b.ctx, 10*time.Second)
		defer cancel()
		_ = y.b.now(ctx, "BotTryStop", []any{y.session, n, over})
	})
}
