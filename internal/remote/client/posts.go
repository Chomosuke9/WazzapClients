package client

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// posts are the calls whose files go to the other computer first: a status,
// an interactive message's pictures, a theme's photo. They're made one after
// another, once their files are there, and those that wait are kept over a
// restart, as the queue's.
type posts struct {
	b     *Backend
	mu    sync.Mutex
	list  []*post
	saved bool // the file has some
	ready chan struct{}
}

type post struct {
	ID     string
	Method string
	// Args hold the files' marks where their paths there go.
	Args  jsontext.Value
	Files []postFile
	// What it does, for saying that it couldn't: "post the status".
	What string
}

type postFile struct {
	Mark string
	Path string // this computer's
	Own  string // the folder with a copy made for it, to delete after

	there string    // its path on the other computer, once it's there
	at    time.Time // when it came there
}

func (p *posts) file() string { return filepath.Join(p.b.dir, "posts.json") }

func (p *posts) open(b *Backend) {
	p.b, p.ready = b, make(chan struct{}, 1)
	if data, err := os.ReadFile(p.file()); err == nil {
		p.saved = true
		if wire.Unmarshal(data, &p.list) != nil {
			p.list = nil
		}
	}
}

// owns reports whether a folder of copies is one of a call that waits.
func (p *posts) owns(own string) bool {
	return slices.ContainsFunc(p.list, func(x *post) bool {
		return slices.ContainsFunc(x.Files, func(f postFile) bool { return f.Own == own })
	})
}

// save keeps the calls that wait. It's called with p.mu held.
func (p *posts) save() {
	if len(p.list) == 0 {
		if p.saved {
			_ = os.Remove(p.file())
			p.saved = false
		}
		return
	}
	if data, err := wire.Marshal(p.list); err == nil && writeFile(p.file(), data) == nil {
		p.saved = true
	}
}

func (p *posts) wake() {
	select {
	case p.ready <- struct{}{}:
	default:
	}
}

func (x *post) clean() {
	for _, f := range x.Files {
		if f.Own != "" {
			_ = os.RemoveAll(f.Own)
		}
	}
}

// post makes a call once its files are on the other computer. paths point
// at their paths in what args gives, which post calls after it set them. It
// copies the files before it returns, since they may be gone after. It returns
// the call's ID, or "" when it can't be made.
func (b *Backend) post(what, method string, paths []*string, args func() []any) string {
	id := randomID()
	if !b.postAs(id, what, method, paths, args) {
		return ""
	}
	return id
}

// postAs is post with the call's ID given, and reports whether it's made.
func (b *Backend) postAs(id, what, method string, paths []*string, args func() []any) bool {
	x := &post{ID: id, Method: method, What: what}
	for _, p := range paths {
		at, own, err := b.media.take(*p)
		if err != nil {
			x.clean()
			b.notice("Couldn't " + what + ": " + filepath.Base(*p) + " can't be read.")
			return false
		}
		f := postFile{Mark: "wazzap-file-" + randomID(), Path: at, Own: own}
		x.Files = append(x.Files, f)
		*p = f.Mark
	}
	var err error
	if x.Args, err = wire.Args(args()...); err != nil {
		x.clean()
		b.notice("Couldn't " + what + ": " + err.Error())
		return false
	}
	p := &b.posts
	p.mu.Lock()
	p.list = append(p.list, x)
	p.save()
	p.mu.Unlock()
	p.wake()
	return true
}

// run makes the calls, one after another.
func (p *posts) run() {
	b := p.b
	for {
		up := b.connected()
		p.mu.Lock()
		var x *post
		if len(p.list) > 0 && up {
			x = p.list[0]
		}
		p.mu.Unlock()
		if x == nil {
			select {
			case <-p.ready:
				continue
			case <-b.ctx.Done():
				return
			}
		}
		err := x.bring(b)
		if b.ctx.Err() != nil {
			return
		}
		if errors.Is(err, errAgain) {
			select {
			case <-time.After(retryMin):
			case <-p.ready:
			case <-b.ctx.Done():
				return
			}
			continue
		}
		if err != nil {
			b.notice("Couldn't " + x.What + ": " + err.Error())
		} else {
			data := []byte(x.Args)
			for _, f := range x.Files {
				there, _ := wire.Marshal(f.there)
				data = bytes.ReplaceAll(data, []byte(`"`+f.Mark+`"`), there)
			}
			// By its own ID: it's the same call if the app ends before
			// it's off this list.
			b.queue.put(&job{ID: x.ID, Method: x.Method, Args: data})
			b.queue.save()
			if ms := dirty[x.Method]; ms != nil {
				b.cache.stale(ms)
			}
		}
		p.mu.Lock()
		p.list = slices.DeleteFunc(p.list, func(y *post) bool { return y == x })
		p.save()
		p.mu.Unlock()
		x.clean()
	}
}

// errAgain is of files that can go later.
var errAgain = errors.New("the other computer is away")

// keptThere is how long a file on the other computer is counted on, which
// deletes it after a day (remote's filesKept).
const keptThere = 20 * time.Hour

// bring copies the files that aren't there yet, or not any more: another one
// may have waited for the connection for a day.
func (x *post) bring(b *Backend) error {
	for i := range x.Files {
		f := &x.Files[i]
		if f.there != "" && time.Since(f.at) < keptThere {
			continue
		}
		there, err := b.media.put(b.ctx, f.Path, noTransfer)
		switch {
		case err == nil:
			f.there, f.at = there, time.Now()
		case !readable(f.Path):
			return errors.New(filepath.Base(f.Path) + " can't be read any more.")
		case passing(err):
			return errAgain
		default:
			return err
		}
	}
	return nil
}
