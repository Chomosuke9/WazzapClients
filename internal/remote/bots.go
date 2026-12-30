package remote

import (
	"archive/zip"
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// The account's bots, for the Bot builder of another computer (client's
// Bots). They aren't of model.Backend, so they have calls of their own:
//
//	BotState(have, wait)        what changed since have (bot.Report), once something did
//	BotSave([]bot.Made)         saves bots, and gives where their files are
//	BotRemove(id), BotOn(id, on), BotsOn(on), BotClearLog(id)
//	BotFolder(id)               a zip of what a bot keeps
//	BotTry(wire.Try)            runs a block of a flow for Try it, and gives what it did
//	BotTryStop(session, run, over)  stops the runs before that one, or forgets them all

func init() {
	for name, f := range map[string]func(c *call) ([]any, error){
		"BotState":    (*call).botState,
		"BotSave":     (*call).botSave,
		"BotRemove":   botDo(func(b *bot.Backend, id string, _ bool) error { b.Remove(id); return nil }),
		"BotOn":       botDo((*bot.Backend).SetOn),
		"BotClearLog": botDo(func(b *bot.Backend, id string, _ bool) error { b.ClearLog(id); return nil }),
		"BotsOn":      (*call).botsOn,
		"BotFolder":   (*call).botFolder,
		"BotTry":      (*call).botTry,
		"BotTryStop":  (*call).botTryStop,
	} {
		ownCalls[name] = f
	}
}

var errNoBots = errors.New("there are no bots there")

const (
	// botWait is how long BotState waits for something to tell, and
	// botLook how often it looks.
	botWait = 20 * time.Second
	botLook = 150 * time.Millisecond
	// tryKept is how long a Try it stays that nobody asks about.
	tryKept = 2 * time.Minute
)

// bots runs f with the account's bots on the UI goroutine.
func (c *call) bots(f func(b *bot.Backend)) error {
	there := false
	if err := c.s.do(func() {
		c.b, _ = c.s.o.Control.Account(c.dir)
		var b *bot.Backend
		if b, there = c.b.(*bot.Backend); there {
			f(b)
		}
	}); err != nil {
		return err
	}
	if !there {
		return errNoBots
	}
	return nil
}

func (c *call) botState() ([]any, error) {
	var have bot.Have
	var wait bool
	if err := errors.Join(c.arg(0, &have), c.arg(1, &wait)); err != nil {
		return nil, err
	}
	b, ok := c.b.(*bot.Backend)
	if !ok {
		return nil, errNoBots
	}
	for end := time.Now().Add(botWait); wait && b.Changes() == have.At && time.Now().Before(end); {
		select {
		case <-time.After(botLook):
		case <-c.r.Context().Done():
			return nil, c.r.Context().Err()
		case <-c.s.stop:
			wait = false
		}
	}
	var data []byte
	var bad error
	// Written there: the bots are that goroutine's.
	if err := c.bots(func(b *bot.Backend) { data, bad = wire.Marshal(b.Report(have)) }); err != nil {
		return nil, err
	}
	return []any{jsontext.Value(data)}, bad
}

func (c *call) botSave() ([]any, error) {
	var made []bot.Made
	if err := c.arg(0, &made); err != nil {
		return nil, err
	}
	paths := make([][]string, len(made))
	var bad error
	err := c.bots(func(b *bot.Backend) {
		for i, m := range made {
			x, err := b.Take(m, c.s.files())
			if err != nil {
				bad = errors.Join(bad, err)
				continue
			}
			y, err := x.Clone()
			bad = errors.Join(bad, err)
			for _, p := range y.Files() {
				paths[i] = append(paths[i], *p)
			}
		}
	})
	return []any{paths, wire.ErrorText(bad)}, err
}

func botDo(f func(b *bot.Backend, id string, on bool) error) func(c *call) ([]any, error) {
	return func(c *call) ([]any, error) {
		var id string
		var on bool
		if err := c.arg(0, &id); err != nil {
			return nil, err
		}
		if len(c.args) > 1 {
			if err := c.arg(1, &on); err != nil {
				return nil, err
			}
		}
		var bad error
		err := c.bots(func(b *bot.Backend) { bad = f(b, id, on) })
		return []any{wire.ErrorText(bad)}, err
	}
}

func (c *call) botsOn() ([]any, error) {
	var on bool
	if err := c.arg(0, &on); err != nil {
		return nil, err
	}
	return []any{""}, c.bots(func(b *bot.Backend) { b.SetEnabled(on) })
}

// botFolder zips what a bot keeps, but for packages, which are many files
// and anyone's, and what's only on its way out.
func (c *call) botFolder() ([]any, error) {
	var id, dir string
	if err := c.arg(0, &id); err != nil {
		return nil, err
	}
	var bad error
	if err := c.bots(func(b *bot.Backend) {
		if b.Find(id) == nil {
			bad = errors.New("That bot is gone.")
			return
		}
		dir, bad = b.Folder(id)
	}); err != nil || bad != nil {
		return nil, errors.Join(err, bad)
	}
	if err := os.MkdirAll(c.s.files(), 0o700); err != nil {
		return nil, err
	}
	to, err := os.MkdirTemp(c.s.files(), "")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(to, "bot.zip")
	if err := zipFolder(dir, path); err != nil {
		_ = os.RemoveAll(to)
		return nil, err
	}
	return []any{path}, nil
}

func zipFolder(dir, path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || p == filepath.Join(dir, "tmp") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		src, err := os.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // the bot deleted it meanwhile
		}
		if err != nil {
			return err
		}
		defer src.Close()
		w, err := z.Create(filepath.ToSlash(rel))
		if err == nil {
			_, err = io.Copy(w, src)
		}
		return err
	})
	return errors.Join(err, z.Close(), f.Close())
}

// tries are the Try its of other computers' flow editors, by session.
type tries struct {
	mu sync.Mutex
	m  map[string]*trying
	// ending are those that are over but not closed yet: the UI goroutine
	// was busy.
	ending map[*trying]bool
}

// trying is a Try it: its bot.Trial, used on the UI goroutine only, and what
// the block running did so far.
type trying struct {
	s     *Server
	t     *bot.Trial
	idle  *time.Timer
	shown int

	mu     sync.Mutex
	run    int // which one
	events []wire.TryEvent
	done   bool
	port   int
	err    string
	vars   map[string]string
	more   chan struct{} // closed, and made anew, when there's more
	over   bool
}

func (y *trying) tell(f func()) {
	y.mu.Lock()
	defer y.mu.Unlock()
	f()
	close(y.more)
	y.more = make(chan struct{})
}

func (c *call) trying(session string) *trying {
	key := c.r.Header.Get(wire.ClientHeader) + "/" + session
	s := c.s
	s.tries.mu.Lock()
	defer s.tries.mu.Unlock()
	y := s.tries.m[key]
	if y == nil {
		y = &trying{s: s, more: make(chan struct{})}
		event := func(e wire.TryEvent) { y.tell(func() { y.events = append(y.events, e) }) }
		y.t = &bot.Trial{
			Note: func(text string, bad bool) { event(wire.TryEvent{Text: text, Bad: bad}) },
			Show: func(m *model.Message) {
				y.shown++
				m.ID = "try" + session + "-" + strconv.Itoa(y.shown)
				x := *m
				event(wire.TryEvent{Msg: &x})
			},
			Edited: func(m *model.Message) { x := *m; event(wire.TryEvent{Msg: &x, Again: true}) },
			Do: func(work func() func()) {
				go func() {
					f := work()
					for f != nil && errors.Is(s.do(f), errBusy) {
						y.mu.Lock()
						over := y.over
						y.mu.Unlock()
						if over {
							return
						}
						time.Sleep(botLook)
					}
				}()
			},
		}
		y.idle = time.AfterFunc(tryKept, func() { s.endTry(key) })
		if s.tries.m == nil {
			s.tries.m = map[string]*trying{}
		}
		s.tries.m[key] = y
	}
	y.idle.Reset(tryKept)
	return y
}

func (s *Server) endTry(key string) {
	s.tries.mu.Lock()
	y := s.tries.m[key]
	delete(s.tries.m, key)
	if y != nil {
		if s.tries.ending == nil {
			s.tries.ending = map[*trying]bool{}
		}
		s.tries.ending[y] = true
	}
	s.tries.mu.Unlock()
	if y == nil {
		return
	}
	y.idle.Stop()
	y.tell(func() { y.over = true })
	shut := func() bool {
		if errors.Is(s.do(y.t.Close), errBusy) {
			return false
		}
		s.tries.mu.Lock()
		delete(s.tries.ending, y)
		s.tries.mu.Unlock()
		return true
	}
	if shut() {
		return
	}
	go func() {
		for {
			select {
			case <-time.After(botLook):
			case <-s.stop:
				return // endTries closes it
			}
			if shut() {
				return
			}
		}
	}()
}

// endTries stops them all, as the server closes. Call it on the UI
// goroutine.
func (s *Server) endTries() {
	s.tries.mu.Lock()
	ys := s.tries.ending
	if ys == nil {
		ys = map[*trying]bool{}
	}
	for _, y := range s.tries.m {
		ys[y] = true
	}
	s.tries.m, s.tries.ending = nil, nil
	s.tries.mu.Unlock()
	for y := range ys {
		y.idle.Stop()
		y.tell(func() { y.over = true })
		y.t.Close()
	}
}

func (c *call) botTry() ([]any, error) {
	var x wire.Try
	if err := c.arg(0, &x); err != nil {
		return nil, err
	}
	y := c.trying(x.Session)
	if x.Block != nil {
		err := c.bots(func(b *bot.Backend) {
			y.mu.Lock()
			again, over := y.run == x.Run, y.over
			y.mu.Unlock()
			if again || over {
				return // its answer got lost, or it was closed meanwhile
			}
			if y.t.Chat, y.t.Me, y.t.Dir = x.Chat, x.Me, ""; b.Find(x.Bot) != nil {
				y.t.Dir, _ = b.Folder(x.Bot)
			}
			y.tell(func() {
				y.run, y.events, y.done, y.port, y.err, y.vars = x.Run, nil, false, 0, "", nil
			})
			vars := x.Vars
			if vars == nil {
				vars = map[string]string{}
			}
			y.t.Run(x.Block, vars, x.In, func(port int, err error) {
				y.tell(func() { y.done, y.port, y.err, y.vars = true, port, wire.ErrorText(err), maps.Clone(vars) })
			})
		})
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(c.r.Context(), botWait)
	defer cancel()
	for {
		y.mu.Lock()
		var r wire.Tried
		mine := y.run == x.Run && !y.over
		if at := min(max(x.After, 0), len(y.events)); mine {
			r = wire.Tried{Events: append([]wire.TryEvent(nil), y.events[at:]...), Next: len(y.events), Done: y.done, Port: y.port, Err: y.err, Vars: y.vars}
		}
		more := y.more
		y.mu.Unlock()
		if !mine {
			return nil, errors.New("it was stopped")
		}
		if len(r.Events) > 0 || r.Done || ctx.Err() != nil {
			return []any{r}, nil
		}
		select {
		case <-more:
		case <-ctx.Done():
		}
	}
}

func (c *call) botTryStop() ([]any, error) {
	var session string
	var run int // the one after those to stop
	var over bool
	if err := errors.Join(c.arg(0, &session), c.arg(1, &run), c.arg(2, &over)); err != nil {
		return nil, err
	}
	key := c.r.Header.Get(wire.ClientHeader) + "/" + session
	if over {
		c.s.endTry(key)
		return []any{}, nil
	}
	c.s.tries.mu.Lock()
	y := c.s.tries.m[key]
	c.s.tries.mu.Unlock()
	if y == nil {
		return []any{}, nil
	}
	return []any{}, c.s.do(func() {
		y.mu.Lock()
		late := y.run >= run // the next one began meanwhile
		y.mu.Unlock()
		if !late {
			y.t.Stop()
			y.tell(func() { y.run = 0 })
		}
	})
}
