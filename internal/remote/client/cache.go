package client

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// How long a read waits for the other computer, on the window's goroutine:
// longer with nothing to show instead.
var (
	waitNew   = 1500 * time.Millisecond
	waitFresh = 400 * time.Millisecond
	// waitContacts is for the contacts, which nothing says are here once
	// they come late. They're many.
	waitContacts = 6 * time.Second
	// freshFor is how long an answer counts as new when no event says that
	// it changed.
	freshFor = 2 * time.Second
	// readMax is the longest a read goes on for.
	readMax = time.Minute
)

const (
	cacheBytes = 8 << 20  // of answers kept in memory
	bigAnswer  = 1 << 20  // one that's read from its file each time
	diskBytes  = 96 << 20 // of answers kept in files
)

// cache keeps the answers to what the window read. Most are kept in files
// too, so the window shows them right away the next time, or without the
// other computer.
type cache struct {
	b    *Backend
	mu   sync.Mutex
	m    map[string]*entry
	size int
	slow bool // the last wait was in vain: the next ones are short
	// toldChats is set once the window was told the chat list, and passed
	// counts the lists since that were old as they came (tellChats).
	toldChats bool
	passed    int
}

// entry is the answer to a call.
type entry struct {
	key    string
	method string
	chat   string         // that it's about, or ""
	about  *model.Message // that it's about, or nil: as it is now, and the cache's own
	args   []byte
	data   []byte
	known  bool // there is an answer: data, or in its file
	fresh  bool
	at     time.Time     // when it came
	gen    int           // counts what made it old
	busy   chan struct{} // closed when the read under way ends
	missed bool          // a read went without it: say once it's here
	owed   bool          // the same, over a lost connection
	used   time.Time
}

// announced are the methods an event says have changed.
func announced(ev model.Event) []string {
	switch ev.(type) {
	case model.StatusEvent:
		return []string{"Statuses", "StatusViews", "StatusPrivacy"}
	case model.ChannelsEvent:
		return []string{"Channels", "SuggestedChannels"}
	case model.CommunitiesEvent:
		return []string{"Communities"}
	case model.ListsEvent:
		return []string{"Lists"}
	case model.AccountEvent:
		return []string{"Account"}
	case model.InfoEvent:
		return []string{"Info", "MemberChanges"}
	case model.StickersEvent:
		return []string{"Stickers", "StickerPacks", "PackStickers", "FavoriteSticker"}
	case model.ScheduledEvent:
		return []string{"Scheduled"}
	case model.ChatLockEvent:
		return []string{"ChatLock"}
	case model.ChatThemeEvent:
		return []string{"SharedTheme"}
	case model.MessagesEvent:
		return []string{"Page", "PinnedMessages"}
	}
	return nil
}

// eventChat is the chat an event of announced is about, or "".
func eventChat(ev model.Event) string {
	switch e := ev.(type) {
	case model.InfoEvent:
		return e.ChatID
	case model.ScheduledEvent:
		return e.ChatID
	case model.ChatThemeEvent:
		return e.ChatID
	case model.MessagesEvent:
		return e.ChatID
	}
	return ""
}

// watched are the methods whose changes an event tells: their answers are
// good until then.
var watched = []string{"Chats", "Page", "Statuses", "StatusViews", "StatusPrivacy", "Channels", "SuggestedChannels", "Communities", "Lists",
	"Account", "Info", "Stickers", "StickerPacks", "PackStickers", "Scheduled", "ChatLock", "SharedTheme", "ChatID", "AltID"}

// kept are the methods whose answers stay in files.
var kept = []string{"Chats", "Page", "Statuses", "StatusPrivacy", "Channels", "SuggestedChannels", "Communities", "Lists", "Account", "Info",
	"Stickers", "StickerPacks", "PackStickers", "ChatLock", "SharedTheme", "Contacts", "PinnedMessages", "ChatID", "AltID", "Scheduled"}

// lateEvent is what has the window read e again, or nil.
func (e *entry) lateEvent() model.Event {
	switch e.method {
	case "Statuses", "StatusViews", "StatusPrivacy":
		return model.StatusEvent{}
	case "Channels", "SuggestedChannels":
		return model.ChannelsEvent{}
	case "Communities":
		return model.CommunitiesEvent{}
	case "Lists":
		return model.ListsEvent{}
	case "Account":
		return model.AccountEvent{}
	case "Info", "MemberChanges":
		return model.InfoEvent{ChatID: e.chat}
	case "Stickers", "StickerPacks", "PackStickers":
		return model.StickersEvent{}
	case "Scheduled":
		return model.ScheduledEvent{ChatID: e.chat}
	case "ChatLock":
		return model.ChatLockEvent{}
	case "SharedTheme":
		return model.ChatThemeEvent{ChatID: e.chat}
	case "Page", "PinnedMessages":
		return model.MessagesEvent{ChatID: e.chat}
	case "MessageInfo":
		return model.ReceiptEvent{ChatID: e.chat, IDs: []string{e.about.ID}, Receipt: e.about.Receipt}
	case "Votes", "Replies", "Reactors":
		m := *e.about
		return model.MessageEvent{Msg: &m}
	}
	return nil
}

func (c *cache) open(b *Backend) {
	c.b, c.m = b, map[string]*entry{}
	b.sweeping("cache", diskBytes)
}

// sweeping keeps a folder of the account's from growing past max bytes: it
// may be open for weeks.
func (b *Backend) sweeping(folder string, max int64) {
	b.goWork(func() {
		for {
			sweep(filepath.Join(b.dir, folder), max)
			select {
			case <-time.After(time.Hour):
			case <-b.ctx.Done():
				return
			}
		}
	})
}

// sweep deletes a folder's files that were written longest ago, down to
// max bytes.
func sweep(dir string, max int64) {
	type file struct {
		path string
		size int64
		at   time.Time
	}
	var fs []file
	var total int64
	ds, _ := os.ReadDir(dir)
	for _, d := range ds {
		if i, err := d.Info(); err == nil && i.Mode().IsRegular() {
			fs = append(fs, file{filepath.Join(dir, d.Name()), i.Size(), i.ModTime()})
			total += i.Size()
		}
	}
	slices.SortFunc(fs, func(x, y file) int { return x.at.Compare(y.at) })
	for _, f := range fs {
		if total <= max {
			return
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

// fileName is the name of the file of what key names.
func fileName(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:16])
}

func (e *entry) path(b *Backend) string {
	return filepath.Join(b.dir, "cache", fileName(e.key)+".gz")
}

// entry returns the entry of a call, making it at first.
func (c *cache) entry(method, chat string, about *model.Message, args []byte) *entry {
	key := method + string(args)
	if about != nil {
		// Not all of the message: it changes with each receipt.
		key = method + "|" + about.ChatID + "|" + about.ID
	}
	e := c.m[key]
	if e == nil {
		e = &entry{key: key, method: method, chat: chat}
		if slices.Contains(kept, method) {
			if st, err := os.Stat(e.path(c.b)); err == nil && st.Size() > 0 {
				e.known = true
			}
		}
		c.m[key] = e
	}
	if e.known && e.data == nil && !exists(e.path(c.b)) {
		e.known, e.fresh = false, false // its file was swept
	}
	e.args, e.used = args, time.Now()
	if about != nil {
		m := *about
		e.about = &m
	}
	return e
}

// answer reads e's answer, nil when there's none. It's called with c.mu
// held.
func (c *cache) answer(e *entry) []byte {
	if e.data != nil || !e.known {
		return e.data
	}
	data, err := readAnswer(e.path(c.b))
	if err != nil {
		e.known, e.fresh = false, false // it's asked for again
		return nil
	}
	c.hold(e, data)
	return data
}

func readAnswer(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(z)
}

// hold keeps e's answer in memory, unless it's big, and lets go of the
// ones used longest ago.
func (c *cache) hold(e *entry, data []byte) {
	c.size -= len(e.data)
	e.data = nil
	if len(data) > bigAnswer && slices.Contains(kept, e.method) {
		return
	}
	e.data = data
	c.size += len(data)
	if c.size <= cacheBytes {
		return
	}
	var es []*entry
	for _, x := range c.m {
		if x != e && x.busy == nil {
			es = append(es, x)
		}
	}
	slices.SortFunc(es, func(x, y *entry) int { return x.used.Compare(y.used) })
	for _, x := range es {
		if c.size <= cacheBytes*3/4 {
			return
		}
		c.size -= len(x.data)
		delete(c.m, x.key)
	}
}

func (c *cache) isFresh(e *entry) bool {
	return e.fresh && (slices.Contains(watched, e.method) || time.Since(e.at) < freshFor)
}

// read starts reading e, unless that's under way. It's called with c.mu
// held.
func (c *cache) read(e *entry) <-chan struct{} {
	if e.busy != nil {
		return e.busy
	}
	done := make(chan struct{})
	e.busy = done
	gen, args := e.gen, e.args
	if !c.b.goWork(func() {
		ctx, cancel := c.b.living(readMax)
		defer cancel()
		// What was done before shows in what's read after.
		c.b.queue.settled(ctx)
		data, err := c.b.call(ctx, e.method, "", args)
		c.mu.Lock()
		defer c.mu.Unlock()
		defer close(done)
		e.busy = nil
		if err != nil {
			e.owed = true
			return
		}
		e.owed = false
		changed := !bytes.Equal(data, e.data) || len(data) > bigAnswer
		c.hold(e, data)
		e.known, e.at, e.fresh = true, time.Now(), e.gen == gen
		if changed && slices.Contains(kept, e.method) {
			if keepAnswer(e.path(c.b), data) != nil && e.data == nil {
				// No room on the disk: a big one stays in memory.
				e.data = data
				c.size += len(data)
			}
		}
		if e.missed {
			e.missed = false
			if ev := e.lateEvent(); ev != nil && changed {
				c.b.emit(ev)
			}
		}
	}) {
		e.busy = nil // closed
		close(done)
	}
	return done
}

func keepAnswer(path string, data []byte) error {
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	_, _ = z.Write(data)
	if err := z.Close(); err != nil {
		return err
	}
	return writeFile(path, buf.Bytes())
}

// ask reads what a method gives into out: a new copy, if it's here soon,
// or else the one there is. It reports whether there was one.
func (b *Backend) ask(method, chat string, about *model.Message, args []any, out ...any) bool {
	data, err := wire.Args(args...)
	if err != nil {
		return false
	}
	up := b.connected()
	c := &b.cache
	c.mu.Lock()
	e := c.entry(method, chat, about, data)
	if up && !c.isFresh(e) {
		wait := waitNew
		switch {
		case method == "Contacts" && !e.known:
			wait = waitContacts
		case e.known:
			wait = waitFresh
		}
		switch {
		case e.lateEvent() == nil && method != "Contacts":
			wait = waitNew // one that comes late is never read
		case c.slow:
			wait /= 4
		}
		done := c.read(e)
		c.mu.Unlock()
		t := time.NewTimer(wait)
		in := false
		select {
		case <-done:
			in = true
		case <-t.C:
		}
		t.Stop()
		c.mu.Lock()
		c.slow = !in
		if !in && e.busy != nil {
			e.missed = true
		}
	} else if !up && !c.isFresh(e) {
		e.owed = true
	}
	data = c.answer(e)
	c.mu.Unlock()
	return data != nil && wire.Results(data, out...) == nil
}

// ahead starts reading what the window asks for next, one method after
// the other: all at once they take one trip to the other computer.
func (b *Backend) ahead(chat string, methods ...string) {
	if !b.connected() {
		return
	}
	var args []any
	if chat != "" {
		args = []any{chat}
	}
	data, err := wire.Args(args...)
	if err != nil {
		return
	}
	c := &b.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range methods {
		if e := c.entry(m, chat, nil, data); !c.isFresh(e) {
			c.read(e)
		}
	}
}

// stale marks the answers of methods as old, or all of them for nil.
func (c *cache) stale(methods []string) {
	c.staleIf(func(e *entry) bool { return methods == nil || slices.Contains(methods, e.method) })
}

// staleChat marks a method's answers about a chat as old.
func (c *cache) staleChat(method, chat string) {
	c.staleIf(func(e *entry) bool { return e.method == method && e.chat == chat })
}

func (c *cache) staleIf(f func(e *entry) bool) []*entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	var es []*entry
	for _, e := range c.m {
		if f(e) {
			e.fresh = false
			e.gen++
			es = append(es, e)
		}
	}
	return es
}

// chats are the chats a method was last asked about, at most two, the
// last first.
func (c *cache) chats(method string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var es []*entry
	for _, e := range c.m {
		if e.method == method && e.chat != "" {
			es = append(es, e)
		}
	}
	slices.SortFunc(es, func(x, y *entry) int { return y.used.Compare(x.used) })
	var out []string
	for _, e := range es {
		if len(out) < 2 && !slices.Contains(out, e.chat) {
			out = append(out, e.chat)
		}
	}
	return out
}

// renew reads entries again and waits for them.
func (c *cache) renew(es []*entry) {
	for _, e := range es {
		// A read under way may be from before the change: then once more.
		for range 2 {
			c.mu.Lock()
			if e.fresh {
				c.mu.Unlock()
				break
			}
			done := c.read(e)
			c.mu.Unlock()
			<-done
		}
	}
}

// changed notes how a message is now, for the late answers about it.
func (c *cache) changed(m model.Message) {
	c.staleIf(func(e *entry) bool {
		if e.about != nil && e.about.ID == m.ID && e.about.ChatID == m.ChatID {
			x := m
			e.about = &x
			return true
		}
		return false
	})
}

func (c *cache) receipts(r model.ReceiptEvent) {
	c.staleIf(func(e *entry) bool {
		if e.about == nil || e.about.ChatID != r.ChatID || !slices.Contains(r.IDs, e.about.ID) {
			return false
		}
		if e.about.Receipt < r.Receipt {
			e.about.Receipt = r.Receipt
		}
		return true
	})
}

// owedMax is how many answers that didn't come are asked for again.
const owedMax = 16

// askOwed reads again what the window asked for while the connection was
// lost, and tells it.
func (b *Backend) askOwed() {
	c := &b.cache
	c.mu.Lock()
	var es []*entry
	for _, e := range c.m {
		if e.owed {
			e.owed = false
			es = append(es, e)
		}
	}
	slices.SortFunc(es, func(x, y *entry) int { return y.used.Compare(x.used) })
	var evs []model.Event
	chats, told := false, map[string]bool{}
	for _, e := range es[:min(len(es), owedMax)] {
		if e.method == "Chats" {
			chats = true
			continue
		}
		ev := e.lateEvent()
		if ev == nil {
			continue
		}
		k := fmt.Sprintf("%T|%s", ev, e.chat)
		if e.about != nil {
			k += "|" + e.about.ID
		}
		if !told[k] {
			told[k] = true
			evs = append(evs, ev)
		}
	}
	c.mu.Unlock()
	if chats {
		b.tellChats()
	}
	for _, ev := range evs {
		b.announce(ev)
	}
}

// telling is an event being told (Backend.telling).
type telling struct{ again bool }

// once runs f on a goroutine, and again if it's asked to meanwhile, but
// not one for each time.
func (b *Backend) once(key string, f func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.telling[key]; t != nil {
		t.again = true
		return
	}
	t := &telling{}
	b.telling[key] = t
	if b.ctx.Err() != nil {
		return
	}
	b.wg.Go(func() {
		for {
			began := time.Now()
			f()
			// Reading much, much apart: a history sync says over and over
			// that the chats changed.
			rest := time.NewTimer(min(4*time.Since(began), 20*time.Second))
			b.mu.Lock()
			if !t.again {
				delete(b.telling, key)
				b.mu.Unlock()
				rest.Stop()
				return
			}
			t.again = false
			b.mu.Unlock()
			select {
			case <-rest.C:
			case <-b.ctx.Done():
				return
			}
		}
	})
}

// announce passes on an event that says some answers changed, once the new
// ones are here: the window reads them as it gets it. Those it never read
// aren't.
func (b *Backend) announce(ev model.Event) {
	methods, chat := announced(ev), eventChat(ev)
	es := b.cache.staleIf(func(e *entry) bool {
		return slices.Contains(methods, e.method) && (chat == "" || e.chat == "" || e.chat == chat)
	})
	if len(es) == 0 {
		b.emit(ev)
		return
	}
	// The last ones asked for only: the rest are read when they're next
	// shown.
	slices.SortFunc(es, func(x, y *entry) int { return y.used.Compare(x.used) })
	es = es[:min(len(es), 8)]
	name := strings.Join(methods, ",") + "|" + chat
	b.once(name, func() {
		b.cache.renew(es)
		b.emit(ev)
	})
}

// tellChats reads the chats again and tells them.
func (b *Backend) tellChats() {
	b.once("Chats", func() {
		c := &b.cache
		c.mu.Lock()
		args, _ := wire.Args()
		e := c.entry("Chats", "", nil, args)
		c.mu.Unlock()
		c.stale([]string{"Chats"})
		// One that changed meanwhile was told of already: the list is older.
		c.renew([]*entry{e})
		chats, ok := b.cachedChats()
		c.mu.Lock()
		defer c.mu.Unlock()
		if e.owed || !ok {
			return // what shows is newer than what's kept here
		}
		if e.fresh {
			c.passed = 0
		} else {
			// It tells an older state than the events did: once more, after a
			// while. While chats keep changing it's told now and then.
			b.goWork(b.tellChats)
			if c.passed++; c.passed < 3 && c.toldChats {
				return
			}
			c.passed = 0
		}
		c.toldChats = true
		// With c.mu held: a chat that changes from here on is told after.
		b.emit(model.ChatsEvent{Chats: chats})
	})
}

// cachedChats are the chats as last read. ok is false for never.
func (b *Backend) cachedChats() (chats []*model.Chat, ok bool) {
	c := &b.cache
	c.mu.Lock()
	args, _ := wire.Args()
	data := c.answer(c.entry("Chats", "", nil, args))
	c.mu.Unlock()
	return chats, data != nil && wire.Results(data, &chats) == nil
}

// Chats implements model.Backend. They are many, so it never waits: the
// ones of the last time show, and those of now follow as an event.
func (b *Backend) Chats() []*model.Chat {
	chats, ok := b.cachedChats()
	c := &b.cache
	c.mu.Lock()
	args, _ := wire.Args()
	fresh := ok && c.isFresh(c.entry("Chats", "", nil, args))
	c.mu.Unlock()
	if !fresh && b.connected() {
		b.tellChats()
	}
	return chats
}
