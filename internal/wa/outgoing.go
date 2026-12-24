package wa

import (
	"errors"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A script's sendMessage answers once its message went, as Baileys' does
// (WhenSent): what it does next, an edit or deleting the file it sent, needs
// the message there, and one that couldn't go has to say so.

// outgoing counts what is on its way about each message: the message
// itself, and what's done to it (an edit, a reaction, a delete).
type outgoing struct {
	mu sync.Mutex
	m  map[[2]string]*onItsWay
}

type onItsWay struct {
	n       int
	err     error // of the last that failed
	waiting []func(error)
}

// keepOutcome is how long why something failed is kept for a WhenSent that
// comes after it.
const keepOutcome = time.Minute

// going notes that something about a message is on its way, until done is
// called with how it went. Call it before the goroutine that sends begins.
func (o *outgoing) going(chat, id string) (done func(error)) {
	key := [2]string{chat, id}
	o.mu.Lock()
	defer o.mu.Unlock()
	w := o.m[key]
	if w == nil {
		w = &onItsWay{}
		if o.m == nil {
			o.m = map[[2]string]*onItsWay{}
		}
		o.m[key] = w
	}
	if w.n == 0 {
		w.err = nil
	}
	w.n++
	var once sync.Once
	return func(err error) { once.Do(func() { o.went(key, w, err) }) }
}

func (o *outgoing) went(key [2]string, w *onItsWay, err error) {
	o.mu.Lock()
	if err != nil {
		w.err = err
	}
	if w.n--; w.n > 0 {
		o.mu.Unlock()
		return
	}
	fs, err := w.waiting, w.err
	w.waiting = nil
	if len(fs) > 0 || err == nil {
		delete(o.m, key)
	} else {
		time.AfterFunc(keepOutcome, func() {
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.m[key] == w && w.n == 0 {
				delete(o.m, key)
			}
		})
	}
	o.mu.Unlock()
	for _, f := range fs {
		f(err)
	}
}

// when calls f once nothing about a message is on its way.
func (o *outgoing) when(chat, id string, f func(error)) {
	key := [2]string{chat, id}
	o.mu.Lock()
	w := o.m[key]
	if w != nil && w.n > 0 {
		w.waiting = append(w.waiting, f)
		o.mu.Unlock()
		return
	}
	var err error
	if w != nil {
		err = w.err
		delete(o.m, key)
	}
	o.mu.Unlock()
	f(err)
}

// WhenSent implements model.Backend.
func (b *Backend) WhenSent(chatID, msgID string, f func(error)) { b.out.when(chatID, msgID, f) }

// doing is going for what's done to m.
func (b *Backend) doing(m *model.Message) (done func(error)) { return b.out.going(m.ChatID, m.ID) }

// errNotConnected is of what was asked for while there was no connection.
var errNotConnected = errors.New("the app isn't connected to WhatsApp")

// errTakenBack is of a message whose upload was stopped.
var errTakenBack = errors.New("it was taken back before it went")
