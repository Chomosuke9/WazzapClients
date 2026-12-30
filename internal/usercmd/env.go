package usercmd

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	stdtime "time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/require"
	nodeurl "github.com/dop251/goja_nodejs/url"
	_ "github.com/dop251/goja_nodejs/util" // require("util")

	"github.com/chomosuke9/wazzapclients/internal/protojs"
	"github.com/chomosuke9/wazzapclients/internal/sticker"
)

// What scripts have besides JavaScript's own is written in JavaScript, in
// node/, on the pieces Go gives here (native). A command gets Baileys and
// what needs no more than the engine; a bot Node's modules too (free.go).

//go:embed node/*.js
var nodeFiles embed.FS

// parts are the files, in the order they run.
var (
	commandParts = []string{"core", "streams", "intl", "baileys"}
	botParts     = []string{"core", "streams", "intl", "node", "modules", "baileys", "bot"}
)

var programs = sync.OnceValue(func() map[string]*goja.Program {
	out := map[string]*goja.Program{}
	for _, name := range botParts {
		src, err := nodeFiles.ReadFile("node/" + name + ".js")
		if err != nil {
			panic(err)
		}
		out[name] = goja.MustCompile("node/"+name+".js", string(src), false)
	}
	return out
})

// env runs the parts in the engine, with sock as Baileys' and what native
// gives, and returns what the last of them does: a bot's hooks.
func (r *run) env(sock *goja.Object, names []string, native *goja.Object, reg *require.Registry, dir string) (*goja.Object, error) {
	r.buffers, r.modules = true, []string{"buffer", "url", "util"}
	buffer.Enable(r.vm)
	nodeurl.Enable(r.vm)
	define := func(name string, exports goja.Value, weak bool) {
		if weak && installed(dir, name) {
			return
		}
		r.modules = append(r.modules, name)
		load := func(_ *goja.Runtime, module *goja.Object) { _ = module.Set("exports", exports) }
		reg.RegisterNativeModule(name, load)
		if !weak {
			reg.RegisterNativeModule(require.NodePrefix+name, load)
		}
	}
	shared := r.vm.NewObject()
	for k, v := range map[string]any{"native": native, "sock": sock, "global": r.vm.GlobalObject(), "require": r.vm.Get("require"), "define": define,
		"full": slices.Contains(names, "node")} {
		_ = shared.Set(k, v)
	}
	var last goja.Value
	for _, name := range names {
		v, err := r.vm.RunProgram(programs()[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		f, _ := goja.AssertFunction(v)
		if last, err = f(goja.Undefined(), shared); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	hooks, _ := last.(*goja.Object)
	return hooks, nil
}

// installed reports whether a package is in the node_modules of a folder or
// of one it's in.
func installed(dir, name string) bool {
	if dir == "" {
		return false
	}
	for {
		if fi, err := os.Stat(filepath.Join(dir, "node_modules", filepath.FromSlash(name))); err == nil && fi.IsDir() {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// commandEnv is what a command has: its require knows the modules that need
// nothing but the engine.
func (r *run) commandEnv(sock *goja.Object) error {
	reg := require.NewRegistry(require.WithLoader(func(string) ([]byte, error) { return nil, require.ModuleFileDoesNotExistError }))
	reg.Enable(r.vm)
	load, _ := goja.AssertFunction(r.vm.Get("require"))
	r.set("require", func(c goja.FunctionCall) goja.Value {
		name := strings.TrimPrefix(c.Argument(0).String(), require.NodePrefix)
		if !slices.Contains(r.modules, name) {
			r.throw("A command can't load modules but baileys and those that need no files or network, such as crypto and events. A bot can.")
		}
		v, err := load(goja.Undefined(), r.vm.ToValue(name))
		if err != nil {
			panic(err)
		}
		return v
	})
	_, err := r.env(sock, commandParts, r.native(), reg, "")
	return err
}

// loading is a run for a command's file as it's read, which only declares
// the command: its require gives modules, and their functions wait for a
// run.
func (e *engine) loading() {
	e.set("require", func(c goja.FunctionCall) goja.Value {
		r := &run{engine: e, timeouts: map[int64]*stdtime.Timer{}, timers: make(chan func()), answers: newInbox()}
		r.ctx, r.cancel = nothing()
		r.globals()
		sock := r.vm.NewObject()
		r.sock(sock)
		if err := r.commandEnv(sock); err != nil {
			e.throw(err.Error())
		}
		f, _ := goja.AssertFunction(r.vm.Get("require"))
		v, err := f(goja.Undefined(), c.Arguments...)
		if err != nil {
			panic(err)
		}
		return v
	})
}

// put has the script's goroutine run f. It never blocks.
func (r *run) put(f func()) {
	if r.bot != nil {
		r.bot.post(f)
		return
	}
	r.answers.put(f)
}

// off runs work off the script's goroutine and gives a promise of its
// answer.
func (r *run) off(name string, work func() (any, error)) goja.Value {
	p, resolve, reject := r.vm.NewPromise()
	e := r.newError("") // where it was called
	r.waiting++
	go func() {
		v, err := work()
		r.put(func() {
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

var hashes = map[string]func() hash.Hash{"md5": md5.New, "sha1": sha1.New, "sha256": sha256.New, "sha512": sha512.New, "sha384": sha512.New384}

func (r *run) hashOf(name string) func() hash.Hash {
	f := hashes[strings.ToLower(strings.ReplaceAll(name, "-", ""))]
	if f == nil {
		r.throw("there's no hash " + name + "; there are md5, sha1, sha256, sha384 and sha512")
	}
	return f
}

// setter gives functions to an object of Go's, whose answers are values.
func (r *run) setter(o *goja.Object) func(name string, f func(c goja.FunctionCall) any) {
	return func(name string, f func(c goja.FunctionCall) any) {
		_ = o.Set(name, func(c goja.FunctionCall) goja.Value {
			v := f(c)
			if v, ok := v.(goja.Value); ok {
				return v
			}
			return r.value(v)
		})
	}
}

// native is what every script's parts are built on.
func (r *run) native() *goja.Object {
	o := r.vm.NewObject()
	set := r.setter(o)
	set("random", func(c goja.FunctionCall) any {
		d := make([]byte, min(max(c.Argument(0).ToInteger(), 0), 1<<28))
		_, _ = rand.Read(d)
		return uint8s(d)
	})
	set("hash", func(c goja.FunctionCall) any {
		f := r.hashOf(c.Argument(0).String())
		h := f()
		if key := c.Argument(1); !none(key) {
			h = hmac.New(f, bytesArg(key))
		}
		h.Write(bytesArg(c.Argument(2)))
		return uint8s(h.Sum(nil))
	})
	set("pbkdf2", func(c goja.FunctionCall) any {
		d, err := pbkdf2.Key(r.hashOf(c.Argument(4).String()), string(bytesArg(c.Argument(0))), bytesArg(c.Argument(1)), int(c.Argument(2).ToInteger()), int(c.Argument(3).ToInteger()))
		if err != nil {
			r.throw(err.Error())
		}
		return uint8s(d)
	})
	set("cipher", func(c goja.FunctionCall) any {
		data, tag, err := crypt(c.Argument(0).String(), bytesArg(c.Argument(1)), bytesArg(c.Argument(2)), bytesArg(c.Argument(3)),
			c.Argument(4).ToBoolean(), bytesArg(c.Argument(5)), bytesArg(c.Argument(6)), c.Argument(7).ToBoolean())
		if err != nil {
			r.throw(err.Error())
		}
		f := fields{"data", uint8s(data)}
		if tag != nil {
			f = append(f, "tag", uint8s(tag))
		}
		return f
	})
	set("show", func(c goja.FunctionCall) any { return r.shown(c.Argument(0)) })
	set("fail", func(c goja.FunctionCall) any {
		s := r.describe(c.Argument(0))
		if r.bot != nil {
			r.bot.say(s, true)
		} else {
			r.log = append(r.log, s)
		}
		return goja.Undefined()
	})
	// zone is a time zone ("" is this computer's) at a time: how far from
	// UTC, and what it's called then. null for one there isn't.
	set("zone", func(c goja.FunctionCall) any {
		name := c.Argument(0).String()
		loc := stdtime.Local
		if name != "" {
			var err error
			if loc, err = zoneOf(name); err != nil {
				return nil
			}
		}
		short, offset := stdtime.UnixMilli(c.Argument(1).ToInteger()).In(loc).Zone()
		if strings.HasPrefix(short, "+") || strings.HasPrefix(short, "-") {
			short = "GMT" + strings.Replace(short, "+0", "+", 1)
		}
		full := loc.String()
		if full == "Local" {
			full = localZone()
		}
		return fields{"offset", offset, "name", short, "zone", full}
	})
	set("protoKind", func(c goja.FunctionCall) any { return protojs.Kind(c.Argument(0).String()) })
	set("protoEnum", func(c goja.FunctionCall) any { return protojs.Enum(c.Argument(0).String()) })
	set("protoEncode", func(c goja.FunctionCall) any {
		d, err := protojs.Encode(c.Argument(0).String(), []byte(c.Argument(1).String()))
		if err != nil {
			r.throw(err.Error())
		}
		return uint8s(d)
	})
	set("protoDecode", func(c goja.FunctionCall) any {
		v, err := protojs.Decode(c.Argument(0).String(), bytesArg(c.Argument(1)))
		if err != nil {
			r.throw(err.Error())
		}
		return v
	})
	set("isFile", func(c goja.FunctionCall) any {
		_, ok := c.Argument(0).Export().(*file)
		return ok
	})
	_ = o.Set("readPicked", r.async("sock.sendMessage", r.readFile))
	_ = o.Set("app", r.async("sock.app", r.sockApp))
	_ = o.Set("encryptFor", r.async("sock.sendMessage", r.remote("encrypt")))
	_ = o.Set("stickerPack", r.async("sock.sendMessage", r.remote("stickerPack")))
	set("sticker", func(c goja.FunctionCall) any {
		d := bytesArg(c.Argument(0))
		return r.off("sticker", func() (any, error) {
			if len(d) > 12 && string(d[:4]) == "RIFF" && string(d[8:12]) == "WEBP" {
				return uint8s(d), nil
			}
			w, err := sticker.Make("", d, sticker.Text{})
			return uint8s(w), err
		})
	})
	set("thumb", func(c goja.FunctionCall) any {
		d := bytesArg(c.Argument(0))
		return r.off("thumbnail", func() (any, error) {
			t, err := thumbnail(d)
			return uint8s(t), err
		})
	})
	return o
}

// offsetRe is a zone given by how far it is from UTC: GMT+7, +07:00.
var offsetRe = regexp.MustCompile(`^(?:GMT|UTC)?([+-])(\d{1,2}):?(\d\d)?$`)

// zoneOf is a time zone by name.
func zoneOf(name string) (*stdtime.Location, error) {
	if m := offsetRe.FindStringSubmatch(name); m != nil {
		h, _ := strconv.Atoi(m[2])
		mins, _ := strconv.Atoi(m[3])
		s := h*3600 + mins*60
		if m[1] == "-" {
			s = -s
		}
		return stdtime.FixedZone(name, s), nil
	}
	return stdtime.LoadLocation(name)
}

// localZone is this computer's zone by its IANA name, when it says.
func localZone() string {
	if s := strings.TrimPrefix(os.Getenv("TZ"), ":"); s != "" {
		return s
	}
	if p, err := os.Readlink("/etc/localtime"); err == nil {
		if _, s, ok := strings.Cut(p, "zoneinfo/"); ok {
			return s
		}
	}
	return "UTC"
}

// crypt encrypts data, or decrypts it (back), with one of AES' modes.
func crypt(alg string, key, iv, data []byte, back bool, tag, aad []byte, pad bool) (out, newTag []byte, err error) {
	alg = strings.ToLower(alg)
	mode := alg[strings.LastIndexByte(alg, '-')+1:]
	if !strings.HasPrefix(alg, "aes-") {
		return nil, nil, errors.New("there's no cipher " + alg + "; there are aes-128, 192 and 256 with cbc, ctr, gcm and ecb")
	}
	if bits, _ := strconv.Atoi(strings.Split(alg, "-")[1]); bits != len(key)*8 {
		return nil, nil, errors.New("Invalid key length")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	if mode == "gcm" {
		g, err := cipher.NewGCMWithNonceSize(b, len(iv))
		if err != nil {
			return nil, nil, err
		}
		if back {
			out, err = g.Open(nil, iv, append(data, tag...), aad)
			if err != nil {
				err = errors.New("Unsupported state or unable to authenticate data")
			}
			return out, nil, err
		}
		sealed := g.Seal(nil, iv, data, aad)
		n := len(sealed) - g.Overhead()
		return sealed[:n], sealed[n:], nil
	}
	if mode != "ecb" && len(iv) != aes.BlockSize {
		return nil, nil, errors.New("Invalid initialization vector")
	}
	if mode == "ctr" {
		cipher.NewCTR(b, iv).XORKeyStream(data, data)
		return data, nil, nil
	}
	if mode != "cbc" && mode != "ecb" {
		return nil, nil, errors.New("there's no cipher " + alg)
	}
	if !back && pad {
		n := aes.BlockSize - len(data)%aes.BlockSize
		for range n {
			data = append(data, byte(n))
		}
	}
	if len(data)%aes.BlockSize != 0 {
		return nil, nil, errors.New("wrong final block length")
	}
	switch {
	case mode == "ecb":
		for i := 0; i < len(data); i += aes.BlockSize {
			if x := data[i : i+aes.BlockSize]; back {
				b.Decrypt(x, x)
			} else {
				b.Encrypt(x, x)
			}
		}
	case back:
		cipher.NewCBCDecrypter(b, iv).CryptBlocks(data, data)
	default:
		cipher.NewCBCEncrypter(b, iv).CryptBlocks(data, data)
	}
	if back && pad {
		n := 0
		if len(data) > 0 {
			n = int(data[len(data)-1])
		}
		if n < 1 || n > aes.BlockSize || n > len(data) {
			return nil, nil, errors.New("bad decrypt")
		}
		data = data[:len(data)-n]
	}
	return data, nil, nil
}

// PackageMain is the main file a package.json names, as a script's require
// reads it, or "".
func PackageMain(src []byte) string {
	var p struct{ Main string }
	_ = json.Unmarshal(packageJSON(src), &p)
	return p.Main
}

// packageJSON gives a package's description the main file that require is to
// load: packages for newer Node say it in "exports", which the engine's
// require doesn't read.
func packageJSON(src []byte) []byte {
	var p map[string]any
	if json.Unmarshal(src, &p) != nil || p["exports"] == nil {
		return src
	}
	var pick func(v any) string
	pick = func(v any) string {
		switch v := v.(type) {
		case string:
			return v
		case []any:
			for _, x := range v {
				if s := pick(x); s != "" {
					return s
				}
			}
		case map[string]any:
			if x, ok := v["."]; ok {
				return pick(x)
			}
			for _, k := range []string{"require", "node", "default", "import"} {
				if s := pick(v[k]); s != "" {
					return s
				}
			}
		}
		return ""
	}
	s := pick(p["exports"])
	if s == "" {
		return src
	}
	p["main"] = s
	out, err := json.Marshal(p)
	if err != nil {
		return src
	}
	return out
}
