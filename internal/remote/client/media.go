package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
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
	cancel context.CancelFunc // the first one's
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
}

func (x *media) open(b *Backend) {
	x.b = b
	x.fetches, x.waits, x.checked = map[string]*fetch{}, map[string][]chan bool{}, map[string]bool{}
	x.checks, x.ready = make(chan struct{}, 4), make(chan struct{}, 1)
	if data, err := os.ReadFile(x.file()); err == nil {
		x.saved = true
		if wire.Unmarshal(data, &x.ups) != nil {
			x.ups = nil
		}
	}
	// Copies left over of what was sent.
	ds, _ := os.ReadDir(filepath.Join(b.dir, "outgoing"))
	for _, d := range ds {
		own := filepath.Join(b.dir, "outgoing", d.Name())
		if !slices.ContainsFunc(x.ups, func(u *upload) bool { return u.Own == own }) {
			_ = os.RemoveAll(own)
		}
	}
	go sweep(filepath.Join(b.dir, "media"), mediaBytes)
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
	for _, w := range x.waits[k] {
		w <- !e.Failed
	}
	delete(x.waits, k)
	if !e.Failed {
		_ = os.Remove(x.picturePath(e.ChatID, e.MsgID)) // it may be another now (HD)
	}
	return x.fetches[k] != nil || x.fetches[k+soundKey] != nil
}

const soundKey = "#sound"

// busy reports whether a message's file moves between the computers.
func (x *media) busy(key string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.fetches[key] != nil || slices.ContainsFunc(x.ups, func(u *upload) bool { return u.Msg.ChatID+"/"+u.Msg.ID == key })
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
// copies it to path.
func (x *media) bring(ctx context.Context, m *model.Message, method, path string) error {
	b := x.b
	for range 4 {
		w := x.await(m.ChatID, m.ID)
		var there string
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		err := b.now(cctx, method, []any{m}, &there)
		cancel()
		if err != nil || there != "" {
			x.stopWaiting(m.ChatID, m.ID, w)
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
// as t.
func (x *media) get(ctx context.Context, there, path string, t model.Transfer) error {
	res, err := x.b.send(ctx, http.MethodGet, "/v1/files", url.Values{"path": {there}}, nil, 0)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	t.Total = max(res.ContentLength, 0)
	stop := x.idle(ctx, res.Body)
	defer stop()
	_, err = io.Copy(f, &counted{r: res.Body, t: t, tell: x.b.transfer, stop: stop})
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(part, path)
	}
	if err != nil {
		_ = os.Remove(part)
	}
	return err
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
	stop  func()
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
			c.t.Left = time.Duration(float64(d) / float64(c.t.Done) * float64(c.t.Total-c.t.Done))
		}
		c.tell(model.TransferEvent{Transfer: c.t})
	}
	return n, err
}

// put copies a file of this computer to the other one, and returns its
// path there.
func (x *media) put(ctx context.Context, path string, t model.Transfer) (string, error) {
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
		there, err := x.put(ctx, path, model.Transfer{})
		if err == nil || !passing(err) || !exists(path) {
			return there, err
		}
		select {
		case <-time.After(retryMax / 3):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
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
	if os.Link(path, to) == nil {
		return to, own, nil
	}
	if st.Size() > bigCopy {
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
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if e := dst.Close(); err == nil {
		err = e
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
	u := &upload{Msg: m, File: a, Draft: d}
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
		x.mu.Lock()
		var u *upload
		var ctx context.Context
		if len(x.ups) > 0 && b.connected() {
			u = x.ups[0]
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
		t := model.Transfer{ChatID: u.Msg.ChatID, MsgID: u.Msg.ID, Upload: true}
		b.transfer(model.TransferEvent{Transfer: t})
		there, err := x.put(ctx, u.File.Path, t)
		canceled := ctx.Err() != nil
		x.cancel()
		if b.ctx.Err() != nil {
			return
		}
		if err != nil && !canceled && passing(err) && exists(u.File.Path) {
			select {
			case <-time.After(retryMin):
			case <-x.ready:
			case <-b.ctx.Done():
				return
			}
			continue
		}
		if err == nil {
			a := u.File
			a.Path = there
			b.doing("SendFile", u.Msg, u.Msg.ChatID, a, u.Draft)
		}
		x.mu.Lock()
		gone := !slices.Contains(x.ups, u) // canceled
		x.ups = slices.DeleteFunc(x.ups, func(y *upload) bool { return y == u })
		x.save()
		x.mu.Unlock()
		if u.Own != "" {
			_ = os.RemoveAll(u.Own)
		}
		if err != nil && !gone {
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
	if f := x.fetches[k]; f != nil {
		f.cancel()
	}
	i := slices.IndexFunc(x.ups, func(u *upload) bool { return u.Msg.ChatID == chatID && u.Msg.ID == msgID })
	if i >= 0 {
		own := x.ups[i].Own
		x.ups = slices.Delete(x.ups, i, i+1)
		x.save()
		if i == 0 && x.cancel != nil {
			x.cancel() // run cleans up
		} else if own != "" {
			_ = os.RemoveAll(own)
		}
	}
	x.mu.Unlock()
	if i >= 0 {
		// It never got there: it's as if it hadn't been sent.
		b.emit(model.DeletedEvent{ChatID: chatID, IDs: []string{msgID}},
			model.TransferEvent{Transfer: model.Transfer{ChatID: chatID, MsgID: msgID, Upload: true}, End: true})
		return
	}
	b.do("CancelTransfer", chatID, msgID)
}

// MediaFile implements model.Backend.
func (b *Backend) MediaFile(m *model.Message) string {
	path := b.media.localPath(m)
	if exists(path) {
		return path
	}
	b.media.fetch(m, "MediaFile", path)
	return ""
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

// withFiles does what needs files on the other computer: it copies them
// there, sets each path in place, and calls then. paths point at the paths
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
