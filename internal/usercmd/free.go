package usercmd

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	stdtime "time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/sticker"
)

// What a bot has and a command doesn't: files, the network, programs and
// any module. node/node.js makes Node's names of these pieces.

const (
	// maxFetch is how much a fetch reads.
	maxFetch = 256 << 20
	// mediaWait is how long downloadMedia waits for a file.
	mediaWait = 2 * stdtime.Minute
)

// free sets up what a bot has besides a command's, and gives the hooks that
// run it (node/bot.js). file is the bot's own path.
func (b *Bot) free(sock *goja.Object, file string) (*goja.Object, error) {
	r := b.r
	again := map[string]int{} // files to read again, by how often
	reg := require.NewRegistry(require.WithLoader(func(path string) ([]byte, error) {
		src, err := require.DefaultSourceLoader(path)
		switch {
		case err != nil:
		case filepath.Base(path) == "package.json":
			src = packageJSON(src)
		case filepath.Ext(path) != ".json":
			src = []byte(commonJS(strings.TrimPrefix(string(src), "\ufeff")))
		}
		return src, err
	}), require.WithPathResolver(func(base, path string) string {
		p := require.DefaultPathResolver(base, path)
		for _, x := range []string{"", ".js", ".cjs", ".mjs", ".json", string(filepath.Separator) + "index.js"} {
			// The engine loads .js, and .json, without being told.
			if x == ".cjs" || x == ".mjs" {
				if _, err := os.Stat(p); err == nil {
					break
				}
				if _, err := os.Stat(p + x); err == nil && filepath.Ext(p) != x {
					p, x = p+x, ""
				}
			}
			if n := again[p+x]; n > 0 {
				// Another name for the same file, which isn't loaded yet.
				return filepath.Dir(p) + strings.Repeat(string(filepath.Separator)+".", n) + string(filepath.Separator) + filepath.Base(p)
			}
		}
		return p
	}))
	reg.Enable(r.vm)
	native := b.native(file)
	r.setter(native)("forget", func(c goja.FunctionCall) any { again[filepath.Clean(c.Argument(0).String())]++; return nil })
	hooks, err := r.env(sock, botParts, native, reg, b.o.Dir)
	if err != nil {
		return nil, fmt.Errorf("prelude: %w", err)
	}
	return hooks, nil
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

// native is what the parts are built on, for a bot.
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
	o := r.native()
	cpu, total := machine()
	for kv := (fields{"sep", string(filepath.Separator), "dir", b.o.Dir, "data", b.o.Data, "home", home, "tmp", os.TempDir(), "pid", os.Getpid(),
		"host", host, "env", env, "platform", platform, "arch", arch, "file", file, "id", b.o.ID, "name", b.o.Name,
		"system", fields{"cpus", runtime.NumCPU(), "cpu", cpu, "total", total}}); len(kv) > 0; kv = kv[2:] {
		_ = o.Set(kv[0].(string), r.value(kv[1]))
	}
	set := r.setter(o)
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
	set("exit", func(goja.FunctionCall) any {
		b.exited = true
		r.vm.Interrupt(errStopped)
		return goja.Undefined()
	})
	set("listen", func(c goja.FunctionCall) any {
		b.mu.Lock()
		name := c.Argument(0).String()
		b.wants[name] = true
		b.mu.Unlock()
		if !b.o.Trial { // the backend tells of these only while someone listens
			_, _ = r.c.Backend.ScriptCall(r.ctx, "listen", []any{name})
		}
		return goja.Undefined()
	})
	set("phones", func(goja.FunctionCall) any { b.phones.Store(true); return nil })
	set("memory", func(goja.FunctionCall) any {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		free, up := idle()
		return fields{"rss", m.Sys, "heapTotal", m.HeapSys, "heapUsed", m.HeapAlloc, "external", 0, "arrayBuffers", 0, "free", free, "uptime", up}
	})
	set("zip", func(c goja.FunctionCall) any {
		d, err := zip(c.Argument(0).String(), bytesArg(c.Argument(1)))
		if err != nil {
			return fail("", err)
		}
		return uint8s(d)
	})
	set("fetch", func(c goja.FunctionCall) any {
		req := request{url: c.Argument(0).String(), method: c.Argument(1).String(), body: bytesArg(c.Argument(3)), redirect: c.Argument(4).String(), insecure: c.Argument(6).ToBoolean()}
		req.headers = pairs(c.Argument(2))
		limit := stdtime.Duration(c.Argument(5).ToInteger()) * stdtime.Millisecond
		return r.off("fetch", func() (any, error) {
			ctx := r.ctx
			if limit > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, limit)
				defer cancel()
			}
			a, err := fetch(ctx, req)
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
		cmd, cancel := b.command(c)
		return r.off(c.Argument(0).String(), func() (any, error) { defer cancel(); return output(cmd) })
	})
	set("execSync", func(c goja.FunctionCall) any {
		cmd, cancel := b.command(c)
		defer cancel()
		v, err := output(cmd)
		if err != nil {
			return fail("", err)
		}
		return v
	})
	set("spawn", b.spawn)
	set("serve", b.serve)
	return o
}

// pairs reads a list of names and values.
func pairs(v goja.Value) (out [][2]string) {
	hs, _ := items(v)
	for _, h := range hs {
		if kv, _ := items(h); len(kv) == 2 {
			out = append(out, [2]string{kv[0].String(), kv[1].String()})
		}
	}
	return out
}

type request struct {
	url, method string
	headers     [][2]string
	body        []byte
	redirect    string // "manual" and "error" don't follow
	insecure    bool   // takes any certificate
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
	client := *http.DefaultClient
	switch q.redirect {
	case "manual":
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	case "error":
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("it redirects") }
	}
	if q.insecure {
		client.Transport = insecure
	}
	res, err := client.Do(req)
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

// insecure takes any certificate, for scripts that ask for it.
var insecure = &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}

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
	sound     *mediaSource // a sticker's
}

// media reads the media of a sendMessage, as Baileys takes it: bytes, or
// {url} with a path or an address. It gives nil for what read reads: a
// picked file, a sticker's message and what's no media.
func (r *run) media(s *sending, v goja.Value, c *goja.Object) (*mediaSource, error) {
	switch s.kind {
	case "image", "video", "audio", "document", "sticker":
	default:
		return nil, nil
	}
	src := &mediaSource{mediaKind: s.kind, voice: flag(c, "ptt"), video: flag(c, "gifPlayback")}
	if n := c.Get("fileName"); !none(n) {
		src.name = filepath.Base(filepath.FromSlash(n.String()))
	}
	if snd := c.Get("sound"); s.kind == "sticker" && !none(snd) {
		src.sound = &mediaSource{mediaKind: "sound"}
		if ok, err := r.source(src.sound, snd); err != nil || !ok {
			return nil, fmt.Errorf("sound: %w", cmp.Or(err, errors.New("give a Buffer, or { url: a path or an address }")))
		}
	}
	ok, err := r.source(src, v)
	if err != nil || !ok {
		if err == nil && src.sound != nil {
			err = errors.New("a sound goes with a sticker's file, not its message, which has its own")
		}
		return nil, err
	}
	return src, nil
}

// source reads where a file comes from into src. ok is false for what is no
// file here: a picked one, and a message.
func (r *run) source(src *mediaSource, v goja.Value) (ok bool, err error) {
	if d := bytesArg(v); d != nil {
		src.data = d
		return true, nil
	}
	switch x := v.Export().(type) {
	case *file:
		return false, nil
	case string:
		if r.bot == nil {
			return false, errors.New("give a file from sock.pickFile(), or bytes" + forgot(v))
		}
		src.from = x
		return true, nil
	}
	o, isObject := v.(*goja.Object)
	if !isObject {
		return false, errors.New("give a Buffer, or { url: a path or an address }")
	}
	if !none(o.Get("key")) || !none(o.Get("remoteJid")) {
		return false, nil // a message
	}
	u := o.Get("url")
	if none(u) {
		if r.bot == nil {
			return false, nil // read says what a command gives
		}
		return false, errors.New("give a Buffer, or { url: a path or an address }" + forgot(v))
	}
	src.from = u.String()
	if r.bot == nil && !strings.HasPrefix(src.from, "data:") {
		return false, errors.New("a command opens no files or addresses: give bytes, or a file from sock.pickFile()")
	}
	return true, nil
}

// get gets the file, off the UI goroutine: its path, or a sticker's bytes.
func (r *run) get(src *mediaSource) (path string, webp []byte, err error) {
	data, mime := src.data, ""
	if src.from != "" {
		scheme, _, _ := strings.Cut(src.from, ":")
		switch strings.ToLower(scheme) {
		case "http", "https", "data", "file":
			a, err := fetch(r.ctx, request{url: src.from, method: "GET"})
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
			p := r.bot.path(src.from)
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
	dir, err := r.tempDir()
	if err != nil {
		return "", nil, err
	}
	path = filepath.Join(dir, src.name)
	return path, nil, os.WriteFile(path, data, 0o600)
}

// tempDir is a new folder for a file being sent. A bot's are in its own
// folder, and package bot clears them; a command's go after an hour, once
// they're uploaded.
func (r *run) tempDir() (string, error) {
	if r.bot == nil {
		dir, err := os.MkdirTemp("", "wazzap-command-")
		if err == nil {
			stdtime.AfterFunc(stdtime.Hour, func() { _ = os.RemoveAll(dir) })
		}
		return dir, err
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	dir := filepath.Join(r.bot.o.Data, "tmp", hex.EncodeToString(id[:]))
	return dir, os.MkdirAll(dir, 0o700)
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

// sendMedia sends a file the script made or named.
func (r *run) sendMedia(jid string, s *sending, src *mediaSource) task {
	return func(answer func(any, error)) {
		r.c.Do(func() func() {
			path, webp, err := r.get(src)
			var sound *model.StickerSound
			if err == nil && src.sound != nil {
				sound, err = r.sound(src.sound)
			}
			secs := 0
			if err == nil && src.mediaKind == "audio" && src.voice {
				// Baileys sends any audio as a voice message: phones play most
				// of it when its type is right.
				_, secs = opus(path)
				s.fields = withType(s.fields, path)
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
					if sound != nil && (strings.HasSuffix(chat, "@newsletter") || strings.HasSuffix(chat, "@broadcast")) {
						answer(nil, errors.New("a channel takes no sticker with a sound"))
						return
					}
					m := r.c.Backend.SendNewSticker(chat, webp, sound, reply)
					if m == nil {
						answer(nil, errors.New("the sticker wasn't sent"))
						return
					}
					r.c.Sent(m)
					answer(r.gone(m, true), nil)
					return
				}
				s.file = model.Attachment{Path: path, ViewOnce: s.viewOnce, Seconds: secs}
				switch {
				case src.mediaKind == "audio" && src.voice:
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

// sound gets a sticker's sound, off the UI goroutine: Opus in OGG as it is,
// and the sound of an MP4 made into it by ffmpeg.
func (r *run) sound(src *mediaSource) (*model.StickerSound, error) {
	path, _, err := r.get(src)
	if err != nil {
		return nil, fmt.Errorf("sound: %w", err)
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > soundSize {
		return nil, errors.New("sound: it's over 1 MB")
	}
	if ok, secs := opus(path); ok {
		if secs > soundSeconds {
			return nil, errors.New("sound: it's over 30 seconds")
		}
		data, err := os.ReadFile(path)
		return &model.StickerSound{Ogg: data, Seconds: secs}, err
	}
	x, err := sticker.MakeSound(path)
	if errors.Is(err, sticker.ErrNoSound) {
		return nil, errors.New("sound: give Opus in OGG, or an MP4 with sound")
	}
	if err != nil {
		return nil, fmt.Errorf("sound: %w", err)
	}
	return &model.StickerSound{Ogg: x.Ogg, Seconds: x.Seconds, Waveform: x.Waveform}, nil
}

// What a sticker's sound may be, as Baileys has it.
const (
	soundSize    = 1 << 20
	soundSeconds = 30
)

// withType is the fields of a voice message (fieldsOf) with the type of the
// file at path. Bots give an OGG as audio/mp4, which iPhones don't play.
func withType(body, path string) string {
	m := map[string]any{}
	if body != "" {
		_ = json.Unmarshal([]byte(body), &m)
	}
	head := make([]byte, 512)
	f, err := os.Open(path)
	if err != nil {
		return body
	}
	defer f.Close()
	n, _ := io.ReadFull(f, head)
	switch t, _, _ := strings.Cut(http.DetectContentType(head[:n]), ";"); {
	case t == "application/ogg":
		m["mimetype"] = "audio/ogg; codecs=opus"
	case m["mimetype"] != nil:
		return body
	case strings.HasPrefix(t, "audio/"):
		m["mimetype"] = t
	default:
		m["mimetype"] = "audio/mp4"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return string(b)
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
