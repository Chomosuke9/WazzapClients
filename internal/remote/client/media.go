package client

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/download"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
	"github.com/chomosuke9/wazzapclients/internal/wa"
)

// mediaBytes is how much of the files that came from the other computer
// stays here. It has them all; the ones here longest go first.
const mediaBytes = 2 << 30

// media are the files that go to and come from the other computer.
type media struct {
	b  *Backend
	mu sync.Mutex
	// fetches are the files on their way here, by fileKey.
	fetches map[string]*fetch
	// renew are the messages whose file here may be another there now (a
	// video's HD copy): it's looked at when it's next asked for.
	renew map[string]bool
	// waits are for the other computer having a message's file, by chat
	// and ID: its MediaEvent answers with whether it does.
	waits map[string][]chan bool
	// checked are the profile pictures compared with the other
	// computer's since the app started.
	checked map[string]bool
	checks  chan struct{} // how many are compared at once

	// ups are the files to send, one after another, the first on its way.
	ups    []*upload
	saved  bool // their file has some
	ready  chan struct{}
	now    *upload            // the one on its way
	cancel context.CancelFunc // ends it
}

// fetch is a file on its way here.
type fetch struct {
	cancel context.CancelFunc
	done   chan struct{}
	path   string
	err    error
}

// upload is a file to send as a message, once it's on the other computer.
type upload struct {
	Msg   *model.Message
	File  model.Attachment // its Path is this computer's
	Draft model.Draft
	Own   string // the folder with a copy made for it, to delete after

	done chan struct{} // closed once it's there, or won't be
	err  error
}

func (u *upload) transfer() model.Transfer {
	return model.Transfer{ChatID: u.Msg.ChatID, MsgID: u.Msg.ID, Upload: true}
}

func (u *upload) end(err error) {
	u.err = err
	close(u.done)
}

func (x *media) open(b *Backend) {
	x.b = b
	x.renew = map[string]bool{}
	x.fetches, x.waits, x.checked = map[string]*fetch{}, map[string][]chan bool{}, map[string]bool{}
	x.checks, x.ready = make(chan struct{}, 4), make(chan struct{}, 1)
	if data, err := os.ReadFile(x.file()); err == nil {
		x.saved = true
		if wire.Unmarshal(data, &x.ups) != nil {
			x.ups = nil
		}
		for _, u := range x.ups {
			u.done = make(chan struct{})
			b.transfers[u.Msg.ChatID+"/"+u.Msg.ID] = u.transfer()
		}
	}
	// Copies left over of what was sent.
	ds, _ := os.ReadDir(filepath.Join(b.dir, "outgoing"))
	for _, d := range ds {
		own := filepath.Join(b.dir, "outgoing", d.Name())
		if !b.posts.owns(own) && !slices.ContainsFunc(x.ups, func(u *upload) bool { return u.Own == own }) {
			_ = os.RemoveAll(own)
		}
	}
	b.sweeping("media", mediaBytes)
}

func (x *media) file() string { return filepath.Join(x.b.dir, "uploads.json") }

// save keeps the uploads that wait. It's called with x.mu held.
func (x *media) save() {
	if len(x.ups) == 0 {
		if x.saved {
			_ = os.Remove(x.file())
			x.saved = false
		}
		return
	}
	if data, err := wire.Marshal(x.ups); err == nil && writeFile(x.file(), data) == nil {
		x.saved = true
	}
}

// wake goes on after the other computer was away: what it said meanwhile
// may be lost, so those waiting for it ask again.
func (x *media) wake() {
	x.mu.Lock()
	for k, ws := range x.waits {
		for _, w := range ws {
			w <- true
		}
		delete(x.waits, k)
	}
	x.mu.Unlock()
	select {
	case x.ready <- struct{}{}:
	default:
	}
}

// picture reports whether m's file is a picture, which MediaData gives.
func picture(m *model.Message) bool {
	return m.Media == model.MediaImage || m.Media == model.MediaSticker || m.Media == model.MediaNone
}

func (x *media) picturePath(chat, id string) string {
	return filepath.Join(x.b.dir, "media", fileName(chat+"/"+id)+".bin")
}

// localPath is where m's file is kept here.
func (x *media) localPath(m *model.Message) string {
	return filepath.Join(x.b.dir, "media", fileName(m.ChatID+"/"+m.ID)+download.Ext(m))
}

func (x *media) soundPath(m *model.Message) string {
	return filepath.Join(x.b.dir, "media", fileName(m.ChatID+"/"+m.ID)+".sound.ogg")
}

func exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// MediaData implements model.Backend.
func (b *Backend) MediaData(chatID, msgID string) []byte {
	path := b.media.picturePath(chatID, msgID)
	if data, err := os.ReadFile(path); err == nil {
		return data
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	var data []byte
	if b.now(ctx, "MediaData", []any{chatID, msgID}, &data) != nil || len(data) == 0 {
		return nil
	}
	_ = writeFile(path, data)
	return data
}

// arrived takes in that the other computer has a file, or couldn't get
// it. It reports whether the event is to be kept back: the file is on its
// way here.
func (x *media) arrived(e model.MediaEvent) bool {
	k := e.ChatID + "/" + e.MsgID
	x.mu.Lock()
	defer x.mu.Unlock()
	waited := len(x.waits[k]) > 0
	for _, w := range x.waits[k] {
		w <- !e.Failed
	}
	delete(x.waits, k)
	busy := x.fetches[k] != nil || x.fetches[k+soundKey] != nil
	if !e.Failed {
		_ = os.Remove(x.picturePath(e.ChatID, e.MsgID)) // it may be another now (HD)
		if !busy || !waited {
			// Another file than the one here, or on its way here: that's
			// got once this one is.
			x.renew[k] = true
		}
	}
	return busy
}

const soundKey = "#sound"

// moving are the messages whose files move between the computers.
func (x *media) moving() map[string]bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]bool{}
	for k := range x.fetches {
		out[k] = true
	}
	for _, u := range x.ups {
		out[u.Msg.ChatID+"/"+u.Msg.ID] = true
	}
	return out
}

// sentOff waits until a message's file is on the other computer, if it's to
// go there, and returns why it isn't.
func (x *media) sentOff(chat, id string) error {
	x.mu.Lock()
	i := slices.IndexFunc(x.ups, func(u *upload) bool { return u.Msg.ChatID == chat && u.Msg.ID == id })
	var u *upload
	if i >= 0 {
		u = x.ups[i]
	}
	x.mu.Unlock()
	if u == nil {
		return nil
	}
	select {
	case <-u.done:
		return u.err
	case <-x.b.ctx.Done():
		return x.b.ctx.Err()
	}
}

// await returns a channel that gets whether the other computer has a
// message's file, once it says so.
func (x *media) await(chat, id string) chan bool {
	c := make(chan bool, 1)
	x.mu.Lock()
	defer x.mu.Unlock()
	x.waits[chat+"/"+id] = append(x.waits[chat+"/"+id], c)
	return c
}

func (x *media) stopWaiting(chat, id string, c chan bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	k := chat + "/" + id
	if x.waits[k] = slices.DeleteFunc(x.waits[k], func(w chan bool) bool { return w == c }); len(x.waits[k]) == 0 {
		delete(x.waits, k)
	}
}

// errNoFile is of a file the other computer couldn't get, which it said.
var errNoFile = errors.New("This media isn't available.")

// fetch brings a message's file here, as method names it there. A
// MediaEvent says when it's here.
func (x *media) fetch(m *model.Message, method, path string) *fetch {
	k := m.ChatID + "/" + m.ID
	if method == "StickerSound" {
		k += soundKey
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if f := x.fetches[k]; f != nil {
		return f
	}
	ctx, cancel := context.WithTimeout(x.b.ctx, 6*time.Hour)
	f := &fetch{cancel: cancel, done: make(chan struct{})}
	x.fetches[k] = f
	cp := *m
	if !x.b.goWork(func() {
		defer cancel()
		f.err = x.bring(ctx, &cp, method, path)
		if f.err == nil {
			f.path = path
		} else if !errors.Is(f.err, errNoFile) && !errors.Is(f.err, context.Canceled) {
			x.b.notice("Couldn't get the file from " + x.b.Computer() + ": " + f.err.Error())
		}
		x.mu.Lock()
		delete(x.fetches, k)
		x.mu.Unlock()
		close(f.done)
		x.b.emit(model.MediaEvent{ChatID: m.ChatID, MsgID: m.ID, Failed: f.err != nil})
		x.b.transfer(model.TransferEvent{Transfer: model.Transfer{ChatID: m.ChatID, MsgID: m.ID}, End: true})
	}) {
		f.err = context.Canceled
		delete(x.fetches, k)
		cancel()
		close(f.done)
	}
	return f
}

// bring has the other computer download the file of m, if it hasn't, and
// copies it to path. When the connection drops meanwhile it goes on once
// it's back.
func (x *media) bring(ctx context.Context, m *model.Message, method, path string) error {
	b := x.b
	if !b.connected() {
		return errAway
	}
	for tries := 0; tries < 4; {
		w := x.await(m.ChatID, m.ID)
		var there string
		live, cancel := b.living(time.Minute)
		stop := context.AfterFunc(ctx, cancel)
		err := b.now(live, method, []any{m}, &there)
		stop()
		cancel()
		if passing(err) && ctx.Err() == nil {
			x.stopWaiting(m.ChatID, m.ID, w)
			select {
			case <-time.After(retryMin):
			case <-ctx.Done():
			}
			continue
		}
		tries++
		if err != nil || there != "" {
			x.stopWaiting(m.ChatID, m.ID, w)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return err
			}
			return x.get(ctx, there, path, model.Transfer{ChatID: m.ChatID, MsgID: m.ID})
		}
		select {
		case ok := <-w:
			if !ok {
				return errNoFile
			}
		case <-ctx.Done():
			x.stopWaiting(m.ChatID, m.ID, w)
			return ctx.Err()
		}
	}
	return errNoFile
}

// get copies a file of the other computer to path, telling how far it got
// as t. It goes on where it stopped when the connection drops.
func (x *media) get(ctx context.Context, there, path string, t model.Transfer) error {
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	g := &getting{there: there, path: path, f: f, t: t}
	for {
		live, cancel := x.b.living(24 * time.Hour)
		stop := context.AfterFunc(ctx, cancel)
		err = x.getSome(live, g)
		stop()
		cancel()
		if ctx.Err() != nil {
			err = ctx.Err() // not that idle closed the body
		} else if passing(err) {
			select {
			case <-time.After(retryMin):
				continue
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
		break
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && !g.same {
		err = os.Rename(part, path)
	}
	if err != nil || g.same {
		_ = os.Remove(part)
	}
	return err
}

// getting is a file that get copies.
type getting struct {
	there, path string
	f           *os.File
	t           model.Transfer
	got         int64
	version     string // the file's time, there
	same        bool   // it's the one that's here already
}

// getSome copies what a connection gives of it.
func (x *media) getSome(ctx context.Context, g *getting) error {
	if !x.b.connected() {
		return errAway
	}
	r, err := x.b.request(ctx, http.MethodGet, "/v1/files", url.Values{"path": {g.there}}, nil)
	if err != nil {
		return err
	}
	if g.got > 0 && g.version != "" {
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-", g.got))
		r.Header.Set("If-Range", g.version)
	}
	res, err := checked(x.b.hc.Do(r))
	if e := (*callError)(nil); errors.As(err, &e) && e.code == http.StatusRequestedRangeNotSatisfiable {
		g.got = 0
		return errAgain
	}
	if err != nil {
		return err
	}
	defer res.Body.Close()
	stop := x.idle(ctx, res.Body)
	defer stop()
	body := io.Reader(res.Body)
	if res.StatusCode != http.StatusPartialContent {
		if st, err := os.Stat(g.path); err == nil && st.Size() == res.ContentLength {
			head, err := io.ReadAll(io.LimitReader(body, headBytes))
			if err != nil {
				return err
			}
			if startsWith(g.path, head) {
				g.same = true
				return nil
			}
			body = io.MultiReader(bytes.NewReader(head), body)
		}
		// All of it: it's the first time, or another file by now.
		if _, err := g.f.Seek(0, io.SeekStart); err != nil {
			return badFile{err}
		}
		if err := g.f.Truncate(0); err != nil {
			return badFile{err}
		}
		g.got, g.version = 0, res.Header.Get("Last-Modified")
	}
	g.t.Done, g.t.Total = g.got, max(res.ContentLength+g.got, 0)
	n, err := io.Copy(local{g.f}, &counted{r: body, t: g.t, tell: x.b.transfer, from: g.got})
	g.got += n
	return err
}

// headBytes is how much of a file as long as the one here tells whether it's
// the same: another encoding of a video differs from its first index on.
const headBytes = 256 << 10

// startsWith reports whether a file begins with head.
func startsWith(path string, head []byte) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, len(head))
	_, err = io.ReadFull(f, b)
	return err == nil && bytes.Equal(b, head)
}

// badFile is an error of this computer's disk: trying again doesn't help.
type badFile struct{ error }

// local writes to a file here, telling its errors from the connection's.
type local struct{ f *os.File }

func (l local) Write(p []byte) (int, error) {
	n, err := l.f.Write(p)
	if err != nil {
		err = badFile{err}
	}
	return n, err
}

// idle ends a body's read when ctx does. The function it returns stops
// that.
func (x *media) idle(ctx context.Context, c io.Closer) func() {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	return func() { stop() }
}

// counted is a file on its way that says how far it got, a few times a
// second.
type counted struct {
	r     io.Reader
	t     model.Transfer
	tell  func(model.TransferEvent)
	from  int64 // what was there before, which says nothing of the speed
	began time.Time
	told  time.Time
}

// smallFile goes without saying how far it got: it's here at once.
const smallFile = 256 << 10

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	now := time.Now()
	if c.began.IsZero() {
		c.began = now
	}
	c.t.Done += int64(n)
	if c.t.Total > smallFile && now.Sub(c.told) > 200*time.Millisecond {
		c.told = now
		if d := now.Sub(c.began); d > time.Second {
			c.t.Left = time.Duration(float64(d) / float64(max(c.t.Done-c.from, 1)) * float64(c.t.Total-c.t.Done))
		}
		c.tell(model.TransferEvent{Transfer: c.t})
	}
	return n, err
}

// noTransfer is of a file no message shows on its way.
var noTransfer model.Transfer

// put copies a file of this computer to the other one, and returns its
// path there. It ends with the stream open now: a connection that died
// without a word would hold it for minutes.
func (x *media) put(ctx context.Context, path string, t model.Transfer) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	live, done := x.b.living(24 * time.Hour)
	defer done()
	defer context.AfterFunc(live, cancel)()
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	t.Total = st.Size()
	var body io.Reader = f
	if t.MsgID != "" {
		body = &counted{r: f, t: t, tell: x.b.transfer}
	}
	res, err := x.b.send(ctx, http.MethodPut, "/v1/files", url.Values{"name": {filepath.Base(path)}}, body, st.Size())
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	var there string
	err = wire.Results(data, &there)
	return there, err
}

// putWhenUp is put, waiting for the other computer when it's away.
func (x *media) putWhenUp(ctx context.Context, path string) (string, error) {
	for {
		there, err := x.put(ctx, path, noTransfer)
		if err == nil || !passing(err) || !readable(path) {
			return there, err
		}
		select {
		case <-time.After(retryMax / 3):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// readable reports whether a file can be read still.
func readable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	f.Close()
	return exists(path)
}

// bigCopy is the largest file that's copied on the window's goroutine.
const bigCopy = 64 << 20

// take keeps a copy of a file to send, which may be gone once the call
// that sends it returns. own is the folder made for it.
func (x *media) take(path string) (to, own string, err error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	if !st.Mode().IsRegular() {
		return "", "", errors.New("it isn't a file")
	}
	if own, err = os.MkdirTemp(filepath.Join(x.b.dir, "outgoing"), ""); err != nil {
		return "", "", err
	}
	to = filepath.Join(own, filepath.Base(path))
	if st.Size() > bigCopy {
		// A link holds it, even if it's deleted. A link to a symlink would
		// be one that leads nowhere from there.
		if real, err := filepath.EvalSymlinks(path); err == nil && os.Link(real, to) == nil {
			return to, own, nil
		}
		// Too big to have been made just for this: it stays where it is.
		_ = os.RemoveAll(own)
		return path, "", nil
	}
	if err = copyFile(path, to); err != nil {
		_ = os.RemoveAll(own)
		return "", "", err
	}
	return to, own, nil
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	// Not into to itself, which may be the same file, or be left half done.
	part := to + ".part"
	dst, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if e := dst.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(part, to)
	}
	if err != nil {
		_ = os.Remove(part)
	}
	return err
}

// SendFile implements model.Backend. The message shows at once; its file
// goes to the other computer, which sends it.
func (b *Backend) SendFile(chatID string, a model.Attachment, d model.Draft) *model.Message {
	x := &b.media
	m, data, err := wa.OutgoingFile(a, d.Text)
	if err != nil {
		b.notice(err.Error())
		return nil
	}
	if d.ID == "" {
		d.ID = model.NewMessageID()
	}
	m.ID, m.ChatID, m.Time, m.Quote = d.ID, chatID, time.Now(), model.QuoteOf(d.Reply)
	if d.Text != "" {
		m.Text = d.Shown(chatID, b.knownInfo(chatID))
	}
	u := &upload{Msg: m, File: a, Draft: d, done: make(chan struct{})}
	if data != nil {
		// What's read is what's sent: a photo is scaled already.
		if u.Own, err = os.MkdirTemp(filepath.Join(b.dir, "outgoing"), ""); err == nil {
			u.File.Path = filepath.Join(u.Own, filepath.Base(a.Path))
			err = os.WriteFile(u.File.Path, data, 0o600)
		}
		if a.Media == model.MediaImage {
			u.File.Quality = model.QualityRaw
			_ = writeFile(x.picturePath(chatID, m.ID), data)
		}
	} else {
		u.File.Path, u.Own, err = x.take(a.Path)
	}
	if err != nil {
		b.notice("Couldn't read " + filepath.Base(a.Path) + ".")
		return nil
	}
	if a.Media != model.MediaImage && os.Link(u.File.Path, x.localPath(m)) != nil && m.FileSize <= bigCopy {
		_ = copyFile(u.File.Path, x.localPath(m))
	}
	x.mu.Lock()
	x.ups = append(x.ups, u)
	x.save()
	x.mu.Unlock()
	b.transfer(model.TransferEvent{Transfer: u.transfer()}) // it can be canceled
	select {
	case x.ready <- struct{}{}:
	default:
	}
	cp := *m
	return &cp
}

// waiting are the messages of a chat whose files are on their way to the
// other computer.
func (x *media) waiting(chat string) []*model.Message {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out []*model.Message
	for _, u := range x.ups {
		if u.Msg.ChatID == chat {
			m := *u.Msg
			out = append(out, &m)
		}
	}
	return out
}

// run sends the files, one after another, so they arrive in their order.
func (x *media) run() {
	b := x.b
	for {
		up := b.connected()
		x.mu.Lock()
		var u *upload
		var ctx context.Context
		if len(x.ups) > 0 && up {
			u = x.ups[0]
			x.now = u
			ctx, x.cancel = context.WithCancel(b.ctx)
		}
		x.mu.Unlock()
		if u == nil {
			select {
			case <-x.ready:
				continue
			case <-b.ctx.Done():
				return
			}
		}
		t := u.transfer()
		there, err := x.put(ctx, u.File.Path, t)
		again := err != nil && ctx.Err() == nil && passing(err) && readable(u.File.Path)
		x.mu.Lock()
		x.cancel()
		x.now = nil
		gone := !slices.Contains(x.ups, u) // taken back
		if !gone && !again && b.ctx.Err() == nil {
			if err == nil {
				a := u.File
				a.Path = there
				b.doing("SendFile", u.Msg, u.Msg.ChatID, a, u.Draft)
				b.queue.save() // before it's off this list
			}
			x.ups = slices.DeleteFunc(x.ups, func(y *upload) bool { return y == u })
			x.save()
			u.end(err)
		}
		x.mu.Unlock()
		if b.ctx.Err() != nil {
			return
		}
		if again && !gone {
			select {
			case <-time.After(retryMin):
			case <-x.ready:
			case <-b.ctx.Done():
				return
			}
			continue
		}
		if u.Own != "" {
			_ = os.RemoveAll(u.Own)
		}
		if gone {
			continue // takeBack told the rest
		}
		if err != nil {
			b.notice("Couldn't send " + u.Msg.FileName + ": " + err.Error())
			m := *u.Msg
			m.Receipt = model.Failed
			b.emit(model.MessageEvent{Msg: &m})
		}
		b.transfer(model.TransferEvent{Transfer: t, End: true})
	}
}

// CancelTransfer implements model.Backend.
func (b *Backend) CancelTransfer(chatID, msgID string) {
	x := &b.media
	k := chatID + "/" + msgID
	x.mu.Lock()
	f := x.fetches[k]
	x.mu.Unlock()
	if f != nil {
		f.cancel()
	}
	if !b.takeBack(chatID, msgID) {
		b.do("CancelTransfer", chatID, msgID)
	}
}

// takeBack drops a message whose file isn't on the other computer yet: it's
// as if it hadn't been sent. It reports whether there was one.
func (b *Backend) takeBack(chatID, msgID string) bool {
	x := &b.media
	x.mu.Lock()
	i := slices.IndexFunc(x.ups, func(u *upload) bool { return u.Msg.ChatID == chatID && u.Msg.ID == msgID })
	if i < 0 {
		x.mu.Unlock()
		return false
	}
	u := x.ups[i]
	x.ups = slices.Delete(x.ups, i, i+1)
	x.save()
	if x.now == u {
		x.cancel() // run cleans up
	} else if u.Own != "" {
		_ = os.RemoveAll(u.Own)
	}
	x.mu.Unlock()
	u.end(errors.New("It was taken back."))
	b.emit(model.DeletedEvent{ChatID: chatID, IDs: []string{msgID}})
	b.transfer(model.TransferEvent{Transfer: u.transfer(), End: true})
	return true
}

// MediaFile implements model.Backend.
func (b *Backend) MediaFile(m *model.Message) string {
	path := b.media.localPath(m)
	x, k := &b.media, m.ChatID+"/"+m.ID
	x.mu.Lock()
	old := x.renew[k]
	delete(x.renew, k)
	x.mu.Unlock()
	if !exists(path) {
		x.fetch(m, "MediaFile", path)
		return ""
	}
	if old && m.Media == model.MediaVideo {
		x.fetch(m, "MediaFile", path) // the one here plays until then
	}
	return path
}

// StickerSound implements model.Backend.
func (b *Backend) StickerSound(m *model.Message) string {
	path := b.media.soundPath(m)
	if exists(path) {
		return path
	}
	b.media.fetch(m, "StickerSound", path)
	return ""
}

// HasMediaFile implements model.Backend.
func (b *Backend) HasMediaFile(m *model.Message) bool {
	if picture(m) {
		return exists(b.media.picturePath(m.ChatID, m.ID))
	}
	return exists(b.media.localPath(m))
}

// WantHD implements model.Backend.
func (b *Backend) WantHD(m *model.Message) { b.do("WantHD", m) }

// have returns the path of m's file here, getting it if need be.
func (x *media) have(m *model.Message) (string, error) {
	if !picture(m) {
		path := x.localPath(m)
		if exists(path) {
			return path, nil
		}
		f := x.fetch(m, "MediaFile", path)
		<-f.done
		return f.path, f.err
	}
	path := x.picturePath(m.ChatID, m.ID)
	for range 3 {
		w := x.await(m.ChatID, m.ID)
		if x.b.MediaData(m.ChatID, m.ID) != nil {
			x.stopWaiting(m.ChatID, m.ID, w)
			return path, nil
		}
		select {
		case ok := <-w:
			if !ok {
				return "", errNoFile
			}
		case <-time.After(time.Minute):
			x.stopWaiting(m.ChatID, m.ID, w)
			return "", errNoFile
		case <-x.b.ctx.Done():
			return "", x.b.ctx.Err()
		}
	}
	return "", errNoFile
}

// SaveMedia implements model.Backend: to this computer's Downloads folder.
func (b *Backend) SaveMedia(ms ...*model.Message) {
	b.goWork(func() {
		var saved []string
		problem := ""
		for _, m := range ms {
			path, err := b.media.have(m)
			if err == nil {
				path, err = download.SaveFile(download.Name(m), path)
			}
			switch {
			case err == nil:
				saved = append(saved, path)
			case errors.Is(err, context.Canceled):
			case problem == "":
				problem = "Couldn't save the file: " + err.Error()
			}
		}
		if text := download.Saved(saved, len(ms), problem); text != "" {
			b.notice(text)
		}
	})
}

// OpenMedia implements model.Backend: with this computer's app for it.
func (b *Backend) OpenMedia(m *model.Message) {
	b.goWork(func() {
		path, err := b.media.have(m)
		if err != nil {
			return // fetch said why
		}
		if picture(m) {
			// Apps go by the extension.
			named := filepath.Join(b.dir, "media", fileName(m.ChatID+"/"+m.ID)+pictureExt(path))
			if !exists(named) && copyFile(path, named) != nil {
				return
			}
			path = named
		}
		if download.Open(path) != nil {
			b.notice("Couldn't find an app to open this file.")
		}
	})
}

func pictureExt(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ".jpg"
	}
	defer f.Close()
	var head [512]byte
	n, _ := f.Read(head[:])
	switch http.DetectContentType(head[:n]) {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	return ".jpg"
}

// themePhoto is where a wallpaper set for everyone, there on the other
// computer, is kept here. It comes in the background: a ChatThemeEvent says
// it's here.
func (x *media) themePhoto(chat, there string) (string, bool) {
	path := filepath.Join(x.b.dir, "media", fileName("theme:"+there)+".wall")
	if exists(path) {
		return path, true
	}
	x.b.once("theme:"+there, func() {
		if exists(path) {
			return
		}
		ctx, cancel := context.WithTimeout(x.b.ctx, 5*time.Minute)
		defer cancel()
		if x.get(ctx, there, path, model.Transfer{}) == nil {
			x.b.emit(model.ChatThemeEvent{ChatID: chat})
		}
	})
	return "", false
}

func (x *media) avatarPath(id string) string {
	return filepath.Join(x.b.dir, "avatars", fileName(id))
}

// Avatar implements model.Backend. An empty file is someone without a
// picture.
func (b *Backend) Avatar(id string) []byte {
	x := &b.media
	path := x.avatarPath(id)
	x.mu.Lock()
	first := !x.checked[id]
	x.mu.Unlock()
	data, err := os.ReadFile(path)
	if err == nil {
		if first && b.connected() {
			b.goWork(func() { x.check(id, data) })
		}
		return data
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	if b.now(ctx, "Avatar", []any{id}, &data) != nil {
		return nil
	}
	x.mu.Lock()
	x.checked[id] = true
	x.mu.Unlock()
	_ = writeFile(path, data)
	return data
}

// check looks whether a picture kept here is still the one: it may have
// changed while this app didn't run.
func (x *media) check(id string, had []byte) {
	x.mu.Lock()
	first := !x.checked[id]
	x.checked[id] = true
	x.mu.Unlock()
	if !first {
		return
	}
	x.checks <- struct{}{}
	defer func() { <-x.checks }()
	ctx, cancel := context.WithTimeout(x.b.ctx, 30*time.Second)
	defer cancel()
	var data []byte
	if x.b.now(ctx, "Avatar", []any{id}, &data) != nil {
		x.mu.Lock()
		delete(x.checked, id)
		x.mu.Unlock()
		return
	}
	if string(data) != string(had) && writeFile(x.avatarPath(id), data) == nil {
		x.b.emit(model.AvatarEvent{ID: id})
	}
}

func (x *media) dropAvatar(id string) {
	x.mu.Lock()
	delete(x.checked, id)
	x.mu.Unlock()
	_ = os.Remove(x.avatarPath(id))
}

// AvatarKnown implements model.Backend.
func (b *Backend) AvatarKnown(id string) bool { return id != "" && exists(b.media.avatarPath(id)) }

// ProfilePhoto implements model.Backend.
func (b *Backend) ProfilePhoto(id string) []byte {
	ctx, cancel := context.WithTimeout(b.ctx, time.Minute)
	defer cancel()
	var data []byte
	_ = b.now(ctx, "ProfilePhoto", []any{id}, &data)
	return data
}

// withFiles does what needs files on the other computer and someone waits
// for (see post): it copies them there, sets each path in place, and calls
// then. paths point at the paths
// of this computer. It copies the files before it returns, since they may
// be gone after.
func (b *Backend) withFiles(paths []*string, then func(err error)) {
	x := &b.media
	type copied struct{ at, own string }
	cs := make([]copied, len(paths))
	clean := func() {
		for _, c := range cs {
			if c.own != "" {
				_ = os.RemoveAll(c.own)
			}
		}
	}
	for i, p := range paths {
		var err error
		if cs[i].at, cs[i].own, err = x.take(*p); err != nil {
			clean()
			then(errors.New("Couldn't read " + filepath.Base(*p) + "."))
			return
		}
	}
	if !b.goWork(func() {
		defer clean()
		for i, p := range paths {
			there, err := x.putWhenUp(b.ctx, cs[i].at)
			if err != nil {
				then(err)
				return
			}
			*p = there
		}
		then(nil)
	}) {
		clean()
		then(context.Canceled)
	}
}

// Transcripts and translations come with the messages (remote's Page).
type marks struct {
	mu    sync.Mutex
	said  map[string]*model.Transcript
	texts map[string]*model.Translation
}

// marksMax is how many of each are kept: the window has its own.
const marksMax = 5000

func (k *marks) add(chat string, said map[string]*model.Transcript, texts map[string]*model.Translation) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.said == nil || len(k.said) > marksMax {
		k.said = map[string]*model.Transcript{}
	}
	if k.texts == nil || len(k.texts) > marksMax {
		k.texts = map[string]*model.Translation{}
	}
	for id, t := range said {
		k.said[chat+"/"+id] = t
	}
	for id, t := range texts {
		k.texts[chat+"/"+id] = t
	}
}

// Transcript implements model.Backend.
func (b *Backend) Transcript(chatID, id string) *model.Transcript {
	b.marks.mu.Lock()
	defer b.marks.mu.Unlock()
	if t := b.marks.said[chatID+"/"+id]; t != nil {
		cp := *t
		return &cp
	}
	return nil
}

// SetTranscript implements model.Backend.
func (b *Backend) SetTranscript(chatID, id string, t model.Transcript) {
	b.marks.add(chatID, map[string]*model.Transcript{id: &t}, nil)
	b.do("SetTranscript", chatID, id, t)
}

// Translation implements model.Backend.
func (b *Backend) Translation(chatID, id string) *model.Translation {
	b.marks.mu.Lock()
	defer b.marks.mu.Unlock()
	if t := b.marks.texts[chatID+"/"+id]; t != nil {
		cp := *t
		return &cp
	}
	return nil
}

// SetTranslation implements model.Backend.
func (b *Backend) SetTranslation(chatID, id string, t model.Translation) {
	b.marks.add(chatID, nil, map[string]*model.Translation{id: &t})
	b.do("SetTranslation", chatID, id, t)
}

// readPage reads the answer of remote's Page.
func (b *Backend) readPage(chat string, page jsontext.Value) []*model.Message {
	var ms []*model.Message
	var said map[string]*model.Transcript
	var texts map[string]*model.Translation
	if len(page) == 0 || wire.Results(page, &ms, &said, &texts) != nil {
		return nil
	}
	b.marks.add(chat, said, texts)
	return ms
}

// isPath reports whether s names a file.
func isPath(s string) bool { return strings.TrimSpace(s) != "" }
