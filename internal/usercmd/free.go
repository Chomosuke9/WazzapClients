package usercmd

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	stdtime "time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/require"
	nodeurl "github.com/dop251/goja_nodejs/url"
	_ "github.com/dop251/goja_nodejs/util" // require("util")

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/sticker"
)

// What a bot has and a command doesn't: files, the network, programs,
// require, and media of its own making. Go gives the pieces, and
// node/prelude.js makes Node's names of them.

const (
	// maxFetch is how much a fetch reads.
	maxFetch = 256 << 20
	// mediaWait is how long downloadMedia waits for a file.
	mediaWait = 2 * stdtime.Minute
)

// free sets up what a bot has besides a command's, and gives the prelude's
// hooks. file is the bot's own path.
func (b *Bot) free(sock *goja.Object, file string) (*goja.Object, error) {
	r := b.r
	reg := require.NewRegistry(require.WithLoader(func(path string) ([]byte, error) {
		src, err := require.DefaultSourceLoader(path)
		if err == nil && filepath.Ext(path) != ".json" {
			src = []byte(commonJS(strings.TrimPrefix(string(src), "\ufeff")))
		}
		return src, err
	}))
	reg.Enable(r.vm)
	buffer.Enable(r.vm)
	nodeurl.Enable(r.vm)
	_ = sock.Set("downloadMedia", r.async("sock.downloadMedia", r.sockDownload))
	_ = sock.Set("sendPresenceUpdate", r.async("sock.sendPresenceUpdate", r.sockPresence))
	_ = sock.Set("profilePictureUrl", r.async("sock.profilePictureUrl", r.sockPicture))
	fn, err := r.vm.RunScript("prelude.js", prelude)
	if err != nil {
		return nil, fmt.Errorf("prelude: %w", err)
	}
	call, _ := goja.AssertFunction(fn)
	define := func(name string, exports goja.Value) {
		load := func(_ *goja.Runtime, module *goja.Object) { _ = module.Set("exports", exports) }
		reg.RegisterNativeModule(name, load)
		reg.RegisterNativeModule(require.NodePrefix+name, load)
	}
	v, err := call(goja.Undefined(), b.native(file), sock, r.vm.GlobalObject(), r.vm.Get("require"), r.vm.ToValue(define))
	if err != nil {
		return nil, fmt.Errorf("prelude: %w", err)
	}
	return v.(*goja.Object), nil
}

// path is a path of the script's, from its folder.
func (b *Bot) path(p string) string {
	if p = filepath.FromSlash(p); filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(b.o.Dir, p)
}

// fail is a file operation's error as the prelude takes it, with Node's
// code.
func fail(p string, err error) any {
	code := "EIO"
	switch {
	case errors.Is(err, fs.ErrNotExist):
		code = "ENOENT"
	case errors.Is(err, fs.ErrExist):
		code = "EEXIST"
	case errors.Is(err, fs.ErrPermission):
		code = "EACCES"
	}
	return fields{"failed", err.Error(), "code", code, "path", p}
}

// bytesArg copies an argument's bytes, nil for null.
func bytesArg(v goja.Value) []byte {
	if none(v) {
		return nil
	}
	switch d := v.Export().(type) {
	case []byte:
		return append([]byte{}, d...)
	case goja.ArrayBuffer:
		return append([]byte{}, d.Bytes()...)
	}
	return nil
}

// native is what the prelude builds on.
func (b *Bot) native(file string) *goja.Object {
	r := b.r
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	platform, arch := runtime.GOOS, runtime.GOARCH
	if platform == "windows" {
		platform = "win32"
	}
	switch arch {
	case "amd64":
		arch = "x64"
	case "386":
		arch = "ia32"
	}
	var env fields
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			env = append(env, k, v)
		}
	}
	o := r.value(fields{"sep", string(filepath.Separator), "dir", b.o.Dir, "data", b.o.Data, "home", home, "tmp", os.TempDir(),
		"host", host, "env", env, "platform", platform, "arch", arch, "file", file, "id", b.o.ID, "name", b.o.Name}).(*goja.Object)
	set := func(name string, f func(c goja.FunctionCall) any) {
		_ = o.Set(name, func(c goja.FunctionCall) goja.Value {
			v := f(c)
			if v, ok := v.(goja.Value); ok {
				return v
			}
			return r.value(v)
		})
	}
	// files is a function of a path that may fail.
	files := func(name string, f func(p string, c goja.FunctionCall) (any, error)) {
		set(name, func(c goja.FunctionCall) any {
			p := b.path(c.Argument(0).String())
			v, err := f(p, c)
			if err != nil {
				return fail(p, err)
			}
			return v
		})
	}
	files("read", func(p string, _ goja.FunctionCall) (any, error) {
		d, err := os.ReadFile(p)
		return uint8s(d), err
	})
	files("write", func(p string, c goja.FunctionCall) (any, error) {
		how := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		if c.Argument(2).ToBoolean() {
			how = os.O_WRONLY | os.O_CREATE | os.O_APPEND
		}
		f, err := os.OpenFile(p, how, 0o644)
		if err != nil {
			return nil, err
		}
		_, err = f.Write(bytesArg(c.Argument(1)))
		return nil, errors.Join(err, f.Close())
	})
	files("mkdir", func(p string, c goja.FunctionCall) (any, error) {
		if c.Argument(1).ToBoolean() {
			return nil, os.MkdirAll(p, 0o755)
		}
		return nil, os.Mkdir(p, 0o755)
	})
	files("readdir", func(p string, _ goja.FunctionCall) (any, error) {
		es, err := os.ReadDir(p)
		list := []any{}
		for _, e := range es {
			list = append(list, fields{"name", e.Name(), "dir", e.IsDir()})
		}
		return list, err
	})
	files("stat", func(p string, _ goja.FunctionCall) (any, error) {
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		return fields{"size", fi.Size(), "mtime", fi.ModTime().UnixMilli(), "dir", fi.IsDir()}, nil
	})
	files("remove", func(p string, c goja.FunctionCall) (any, error) {
		all, force := c.Argument(1).ToBoolean(), c.Argument(2).ToBoolean()
		if _, err := os.Lstat(p); err != nil {
			if force && errors.Is(err, fs.ErrNotExist) {
				return nil, nil
			}
			return nil, err
		}
		if all {
			return nil, os.RemoveAll(p)
		}
		return nil, os.Remove(p)
	})
	files("rename", func(p string, c goja.FunctionCall) (any, error) {
		return nil, os.Rename(p, b.path(c.Argument(1).String()))
	})
	set("random", func(c goja.FunctionCall) any {
		d := make([]byte, min(max(c.Argument(0).ToInteger(), 0), 1<<24))
		_, _ = rand.Read(d)
		return uint8s(d)
	})
	set("hash", func(c goja.FunctionCall) any {
		name := strings.ToLower(strings.ReplaceAll(c.Argument(0).String(), "-", ""))
		f := map[string]func() hash.Hash{"md5": md5.New, "sha1": sha1.New, "sha256": sha256.New, "sha512": sha512.New, "sha384": sha512.New384}[name]
		if f == nil {
			r.throw("there's no hash " + name + "; there are md5, sha1, sha256, sha384 and sha512")
		}
		h := f()
		if key := c.Argument(1); !none(key) {
			h = hmac.New(f, bytesArg(key))
		}
		h.Write(bytesArg(c.Argument(2)))
		return uint8s(h.Sum(nil))
	})
	set("show", func(c goja.FunctionCall) any { return r.shown(c.Argument(0)) })
	set("fail", func(c goja.FunctionCall) any { b.say(r.describe(c.Argument(0)), true); return goja.Undefined() })
	set("exit", func(goja.FunctionCall) any {
		b.exited = true
		r.vm.Interrupt(errStopped)
		return goja.Undefined()
	})
	set("listen", func(c goja.FunctionCall) any {
		b.mu.Lock()
		b.wants[c.Argument(0).String()] = true
		b.mu.Unlock()
		return goja.Undefined()
	})
	set("fetch", func(c goja.FunctionCall) any {
		req := request{url: c.Argument(0).String(), method: c.Argument(1).String(), body: bytesArg(c.Argument(3))}
		hs, _ := items(c.Argument(2))
		for _, h := range hs {
			if kv, _ := items(h); len(kv) == 2 {
				req.headers = append(req.headers, [2]string{kv[0].String(), kv[1].String()})
			}
		}
		return b.off("fetch", func() (any, error) {
			a, err := fetch(r.ctx, req)
			if err != nil {
				return nil, err
			}
			heads := []any{}
			for k, vs := range a.headers {
				for _, v := range vs {
					heads = append(heads, []any{k, v})
				}
			}
			return fields{"status", a.status, "statusText", a.text, "url", a.url, "headers", heads, "body", uint8s(a.body)}, nil
		})
	})
	set("exec", func(c goja.FunctionCall) any {
		name := c.Argument(0).String()
		vs, _ := items(c.Argument(1))
		var args []string
		for _, v := range vs {
			args = append(args, v.String())
		}
		if name == "" { // the shell's
			if name, args = "/bin/sh", append([]string{"-c"}, args...); runtime.GOOS == "windows" {
				name, args[0] = "cmd", "/c"
			}
		}
		opts := c.Argument(2).ToObject(r.vm)
		dir, input := b.o.Dir, bytesArg(opts.Get("input"))
		if s := opts.Get("cwd"); !none(s) && s.String() != "" {
			dir = b.path(s.String())
		}
		var env []string
		if e, ok := opts.Get("env").(*goja.Object); ok {
			for _, k := range e.Keys() {
				env = append(env, k+"="+e.Get(k).String())
			}
		}
		limit := stdtime.Duration(opts.Get("timeout").ToInteger()) * stdtime.Millisecond
		return b.off(name, func() (any, error) {
			ctx, cancel := r.ctx, context.CancelFunc(func() {})
			if limit > 0 {
				ctx, cancel = context.WithTimeout(ctx, limit)
			}
			defer cancel()
			cmd := exec.CommandContext(ctx, name, args...)
			hideWindow(cmd)
			var out, bad bytes.Buffer
			cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, env, bytes.NewReader(input), &out, &bad
			cmd.WaitDelay = stdtime.Second // a child of its own may hold its output
			err := cmd.Run()
			var ex *exec.ExitError
			if err != nil && !errors.As(err, &ex) {
				return nil, err
			}
			return fields{"code", cmd.ProcessState.ExitCode(), "stdout", uint8s(out.Bytes()), "stderr", uint8s(bad.Bytes())}, nil
		})
	})
	return o
}

// off runs work off the script's goroutine and gives a promise of its
// answer.
func (b *Bot) off(name string, work func() (any, error)) goja.Value {
	r := b.r
	p, resolve, reject := r.vm.NewPromise()
	e := r.newError("") // where it was called
	r.waiting++
	go func() {
		v, err := work()
		b.post(func() {
			r.waiting--
			if err != nil {
				_ = e.Set("message", name+": "+err.Error())
				err = reject(e)
			} else {
				err = resolve(r.value(v))
			}
			if err != nil {
				panic(err)
			}
		})
	}()
	return r.vm.ToValue(p)
}

type request struct {
	url, method string
	headers     [][2]string
	body        []byte
}

type answer struct {
	status    int
	text, url string
	headers   http.Header
	body      []byte
}

// fetch gets a URL: http, https, data or file.
func fetch(ctx context.Context, q request) (*answer, error) {
	if rest, ok := strings.CutPrefix(q.url, "data:"); ok {
		head, data, ok := strings.Cut(rest, ",")
		if !ok {
			return nil, errors.New("that data: URL has no data")
		}
		d, err := []byte(nil), error(nil)
		mime, b64 := strings.CutSuffix(head, ";base64")
		if b64 {
			d, err = base64.StdEncoding.DecodeString(data)
		} else {
			data, err = url.PathUnescape(data)
			d = []byte(data)
		}
		return &answer{status: 200, text: "OK", url: q.url, headers: http.Header{"Content-Type": {mime}}, body: d}, err
	}
	if rest, ok := strings.CutPrefix(q.url, "file://"); ok {
		if p, err := url.PathUnescape(rest); err == nil {
			rest = p
		}
		if runtime.GOOS == "windows" {
			rest = strings.TrimPrefix(rest, "/")
		}
		d, err := os.ReadFile(filepath.FromSlash(rest))
		return &answer{status: 200, text: "OK", url: q.url, body: d}, err
	}
	req, err := http.NewRequestWithContext(ctx, q.method, q.url, bytes.NewReader(q.body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	for _, h := range q.headers {
		if strings.EqualFold(h[0], "host") {
			req.Host = h[1]
		}
		req.Header.Set(h[0], h[1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	d, err := io.ReadAll(io.LimitReader(res.Body, maxFetch+1))
	if err != nil {
		return nil, err
	}
	if len(d) > maxFetch {
		return nil, fmt.Errorf("the answer is over %d MB", maxFetch>>20)
	}
	text := strings.TrimSpace(strings.TrimPrefix(res.Status, fmt.Sprint(res.StatusCode)))
	return &answer{status: res.StatusCode, text: text, url: res.Request.URL.String(), headers: res.Header, body: d}, nil
}

// UserAgent is what bots call themselves unless they say otherwise: some
// sites, Wikipedia among them, refuse Go's own.
const UserAgent = "Mozilla/5.0 (compatible; WazzapClients)"

// mediaSource is a file sendMessage makes: bytes, or where to get them.
type mediaSource struct {
	data      []byte
	from      string // a path or URL
	name      string // the file's name, "" for none given
	voice     bool
	video     bool // a GIF
	mediaKind string
}

// media reads the media of a sendMessage, as Baileys takes it: bytes, or
// {url} with a path or an address. It gives nil for what read reads: a
// picked file, a sticker's message and what's no media.
func (b *Bot) media(s *sending, v goja.Value, c *goja.Object) (*mediaSource, error) {
	switch s.kind {
	case "image", "video", "audio", "document", "sticker":
	default:
		return nil, nil
	}
	src := &mediaSource{mediaKind: s.kind, voice: flag(c, "ptt"), video: flag(c, "gifPlayback")}
	if n := c.Get("fileName"); !none(n) {
		src.name = filepath.Base(filepath.FromSlash(n.String()))
	}
	if d := bytesArg(v); d != nil {
		src.data = d
		return src, nil
	}
	switch x := v.Export().(type) {
	case *file:
		return nil, nil
	case string:
		src.from = x
		return src, nil
	}
	o, ok := v.(*goja.Object)
	if !ok {
		return nil, errors.New("give a Buffer, or { url: a path or an address }")
	}
	if !none(o.Get("key")) || !none(o.Get("remoteJid")) {
		return nil, nil // a message
	}
	u := o.Get("url")
	if none(u) {
		return nil, errors.New("give a Buffer, or { url: a path or an address }" + forgot(v))
	}
	src.from = u.String()
	return src, nil
}

// get gets the file, off the UI goroutine: its path, or a sticker's bytes.
func (b *Bot) get(src *mediaSource) (path string, webp []byte, err error) {
	data, mime := src.data, ""
	if src.from != "" {
		scheme, _, _ := strings.Cut(src.from, ":")
		switch strings.ToLower(scheme) {
		case "http", "https", "data", "file":
			a, err := fetch(b.r.ctx, request{url: src.from, method: "GET"})
			if err != nil {
				return "", nil, err
			}
			if a.status/100 != 2 {
				return "", nil, fmt.Errorf("%s answered %d %s", src.from, a.status, a.text)
			}
			data, mime = a.body, a.headers.Get("Content-Type")
			if u, err := url.Parse(src.from); err == nil && src.name == "" && filepath.Ext(u.Path) != "" && scheme != "data" {
				src.name = filepath.Base(u.Path)
			}
		default:
			p := b.path(src.from)
			if _, err := os.Stat(p); err != nil {
				return "", nil, err
			}
			if src.mediaKind != "sticker" && (src.name == "" || src.name == filepath.Base(p)) {
				return p, nil, nil
			}
			if data, err = os.ReadFile(p); err != nil {
				return "", nil, err
			}
		}
	}
	if len(data) == 0 {
		return "", nil, errors.New("the file is empty")
	}
	if src.mediaKind == "sticker" {
		if len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			return "", data, nil
		}
		webp, err = sticker.Make("", data, sticker.Text{})
		return "", webp, err
	}
	if src.name == "" {
		src.name = src.mediaKind + extOf(src.mediaKind, data, mime)
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	dir := filepath.Join(b.o.Data, "tmp", hex.EncodeToString(id[:]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	path = filepath.Join(dir, src.name)
	return path, nil, os.WriteFile(path, data, 0o600)
}

// extOf is the extension of a file without a name.
func extOf(kind string, data []byte, mime string) string {
	found := http.DetectContentType(data)
	if strings.HasPrefix(found, "application/octet-stream") || strings.HasPrefix(found, "text/plain") && mime != "" {
		found = mime
	}
	found, _, _ = strings.Cut(found, ";")
	if e := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "video/mp4": ".mp4",
		"video/webm": ".webm", "audio/mpeg": ".mp3", "application/ogg": ".ogg", "audio/ogg": ".ogg", "audio/wave": ".wav", "audio/mp4": ".m4a",
		"application/pdf": ".pdf", "application/zip": ".zip", "text/plain": ".txt", "text/html": ".html", "application/json": ".json"}[found]; e != "" {
		return e
	}
	return map[string]string{"image": ".jpg", "video": ".mp4", "audio": ".mp3"}[kind]
}

// sendMedia sends a file the bot made or named.
func (b *Bot) sendMedia(jid string, s *sending, src *mediaSource) task {
	r := b.r
	return func(answer func(any, error)) {
		r.c.Do(func() func() {
			path, webp, err := b.get(src)
			voice, secs := false, 0
			if err == nil && src.mediaKind == "audio" && src.voice {
				voice, secs = opus(path)
			}
			return func() {
				if err != nil {
					answer(nil, err)
					return
				}
				chat, err := r.chat(jid)
				if err != nil {
					answer(nil, err)
					return
				}
				if webp != nil {
					reply, err := r.reply(s.quoted)
					if err != nil {
						answer(nil, err)
						return
					}
					m := r.c.Backend.SendNewSticker(chat, webp, nil, reply)
					if m == nil {
						answer(nil, errors.New("the sticker wasn't sent"))
						return
					}
					r.c.Sent(m)
					answer(r.message(m), nil)
					return
				}
				s.file = model.Attachment{Path: path, ViewOnce: s.viewOnce, Seconds: secs}
				switch {
				case voice:
					s.file.Media = model.MediaVoice
				case src.mediaKind == "video" && src.video:
					s.file.Media = model.MediaGIF
				default:
					s.file.Media = map[string]model.Media{"image": model.MediaImage, "video": model.MediaVideo,
						"audio": model.MediaAudio, "document": model.MediaDocument}[src.mediaKind]
				}
				answer(r.sendKind(chat, s))
			}
		})
	}
}

// opus reports whether a file is OGG, which voice messages must be, and
// its length: the last page says how many samples (48 kHz) there were.
func opus(path string) (ok bool, secs int) {
	d, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(d, []byte("OggS")) {
		return false, 0
	}
	if i := bytes.LastIndex(d, []byte("OggS")); i+14 <= len(d) {
		secs = int(min(binary.LittleEndian.Uint64(d[i+6:])/48000, 24*60*60))
	}
	return true, max(secs, 1)
}

// sockDownload is downloadMedia(message): what its file holds.
func (r *run) sockDownload(args []goja.Value) (task, error) {
	k, err := refOf(arg(args, 0))
	if err != nil {
		return nil, err
	}
	return func(answer func(any, error)) {
		m, err := r.find(k)
		switch {
		case err != nil:
		case m.Kind == model.KindViewOnce:
			err = errors.New("a view once message only opens in the app")
		case m.Media == model.MediaNone:
			err = errors.New("that message has no file")
		}
		if err != nil {
			answer(nil, err)
			return
		}
		began := stdtime.Now()
		var try func()
		try = func() {
			var data []byte
			path := ""
			switch m.Media {
			case model.MediaImage, model.MediaSticker:
				data = r.c.Backend.MediaData(m.ChatID, m.ID)
			default:
				path = r.c.Backend.MediaFile(m)
			}
			switch {
			case data != nil:
				answer(uint8s(append([]byte{}, data...)), nil)
			case path != "":
				r.c.Do(func() func() {
					d, err := os.ReadFile(path)
					return func() { answer(uint8s(d), err) }
				})
			case stdtime.Since(began) > mediaWait:
				answer(nil, errors.New("the file didn't download"))
			default:
				stdtime.AfterFunc(300*stdtime.Millisecond, func() { r.ask(try) })
			}
		}
		try()
	}, nil
}

// sockPresence is sendPresenceUpdate(type, jid). Whether you're online is
// the app's to say, so only typing does something.
func (r *run) sockPresence(args []goja.Value) (task, error) {
	typ, jid := arg(args, 0).String(), ""
	if typ == "composing" || typ == "recording" {
		var err error
		if jid, err = jidArg(args, 1); err != nil {
			return nil, err
		}
	} else if typ != "paused" {
		return now(func() (any, error) { return nil, nil }), nil
	}
	return now(func() (any, error) {
		if jid != "" {
			chat, err := r.chat(jid)
			if err != nil {
				return nil, err
			}
			jid = chat
		}
		r.c.Backend.ReportTyping(jid)
		return nil, nil
	}), nil
}

// sockPicture is profilePictureUrl(jid): the picture as a data: URL, which
// fetch and sendMessage take, as WhatsApp's own expire.
func (r *run) sockPicture(args []goja.Value) (task, error) {
	jid, err := jidArg(args, 0)
	if err != nil {
		return nil, err
	}
	return func(answer func(any, error)) {
		id, b := r.c.Backend.ChatID(jid), r.c.Backend
		if id == "" {
			id = jid
		}
		r.c.Do(func() func() {
			d := b.ProfilePhoto(id)
			return func() {
				if d == nil {
					answer(nil, errors.New("there's no picture to see"))
					return
				}
				answer("data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(d), nil)
			}
		})
	}, nil
}
