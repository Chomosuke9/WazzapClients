// Package translate translates chat messages on this computer, as WhatsApp's
// phones do on theirs, with Firefox's translation models run by Bergamot
// (internal/translate/bergamot) in wazero: no cgo, no program of its own.
// Neither the engine nor the models are bundled: they download when first
// needed, pinned by their SHA-256, into a folder of the app's data. fastText's
// language identification model, Firefox's too, says what language a message
// is in. No Gio here.
//
// A loaded translator holds a few hundred MB, outside the Go heap (mem_*.go),
// and closes once it has had nothing to do for a minute.
package translate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/slavabobik/fasttext/langid"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/experimental"

	"github.com/chomosuke9/wazzapclients/internal/translate/bergamot"
)

var (
	// ErrCanceled says Cancel stopped a download.
	ErrCanceled = errors.New("canceled")
	// ErrUnsupported says two languages don't translate.
	ErrUnsupported = errors.New("these languages don't translate")
)

// idleAfter is how long a loaded translator waits for more before it closes.
const idleAfter = time.Minute

// Status is how far what two languages need is.
type Status struct {
	Ready       bool  // on disk
	Downloading bool  // and how far:
	Done, Total int64 // bytes
	Err         error // the last download's, if it failed
}

// download is what a pair of languages needs, on its way.
type download struct {
	done, total int64
	err         error
	finished    chan struct{}
	cancel      context.CancelFunc
}

// Engine keeps the downloaded files in a folder and translates with them.
// Its methods are safe from any goroutine.
type Engine struct {
	// Get opens a URL; tests replace it.
	Get func(ctx context.Context, url string) (io.ReadCloser, error)

	dir string

	mu     sync.Mutex
	loads  map[string]*download // by key (from, to)
	ready  map[string]bool      // known to be on disk, by key
	notify func()
	told   time.Time // when a download's progress was last announced

	work   sync.Mutex // the translator runs one batch at a time
	rt     *bergamot.Runtime
	models map[string]*bergamot.Model // loaded, by pair
	cache  wazero.CompilationCache
	idle   *time.Timer

	lidMu sync.Mutex
	lid   *langid.Detector
}

// New returns an engine that keeps its files in dir, which it creates when
// the first one arrives. Models of versions no longer listed go.
func New(dir string) *Engine {
	old, _ := filepath.Glob(filepath.Join(dir, "*.part"))
	more, _ := filepath.Glob(filepath.Join(dir, "*", "*.part"))
	for _, p := range append(old, more...) {
		os.Remove(p)
	}
	if ents, err := os.ReadDir(filepath.Join(dir, "models")); err == nil {
		for _, e := range ents {
			if !slices.ContainsFunc(listed(), func(s string) bool { return s == e.Name() }) {
				os.RemoveAll(filepath.Join(dir, "models", e.Name()))
			}
		}
	}
	return &Engine{Get: get, dir: dir, loads: map[string]*download{}, ready: map[string]bool{}, models: map[string]*bergamot.Model{}}
}

// listed are the folders of the models models_gen.go lists.
func listed() []string {
	out := make([]string, 0, len(pairs))
	for p, m := range pairs {
		out = append(out, p+"-"+m.version)
	}
	return out
}

// SetNotify sets what is called, from any goroutine, as downloads go on
// and end.
func (e *Engine) SetNotify(fn func()) {
	e.mu.Lock()
	e.notify = fn
	e.mu.Unlock()
}

func (e *Engine) pairDir(p string) string {
	return filepath.Join(e.dir, "models", p+"-"+pairs[p].version)
}

// path is where a file goes.
func (e *Engine) path(f file, p string) string {
	switch f.kind {
	case "wasm", "lid":
		return filepath.Join(e.dir, f.name)
	}
	return filepath.Join(e.pairDir(p), f.name)
}

// key names what translating from one language into another needs. Without
// a language it's the detector alone.
func key(from, to string) string { return from + ">" + to }

// need lists the files translating from one language into another needs,
// with the pair of each; with from "" the detector alone.
func need(from, to string) (files []file, of []string) {
	files, of = []file{langID}, []string{""}
	if from == "" {
		return
	}
	files, of = append(files, engineWASM), append(of, "")
	for _, p := range route(from, to) {
		for _, f := range pairs[p].files {
			files, of = append(files, f), append(of, p)
		}
	}
	return
}

// missing lists what still has to download. Files take their name whole and
// checked, so their size will do.
func (e *Engine) missing(from, to string) (files []file, of []string) {
	all, ofs := need(from, to)
	for i, f := range all {
		if fi, err := os.Stat(e.path(f, ofs[i])); err != nil || fi.Size() != f.size {
			files, of = append(files, f), append(of, ofs[i])
		}
	}
	return
}

// Need is how many bytes translating from one language into another would
// download; with from "" what detecting languages needs.
func (e *Engine) Need(from, to string) int64 {
	var n int64
	files, _ := e.missing(from, to)
	for _, f := range files {
		n += f.size
	}
	return n
}

// Status reports how far translating from one language into another is;
// with from "", detecting languages.
func (e *Engine) Status(from, to string) Status {
	if from != "" && route(from, to) == nil {
		return Status{Err: ErrUnsupported}
	}
	k := key(from, to)
	e.mu.Lock()
	defer e.mu.Unlock()
	if d := e.loads[k]; d != nil {
		select {
		case <-d.finished:
			if d.err != nil {
				return Status{Err: d.err}
			}
		default:
			return Status{Downloading: true, Done: d.done, Total: d.total}
		}
	}
	if !e.ready[k] {
		files, _ := e.missing(from, to)
		e.ready[k] = len(files) == 0
	}
	return Status{Ready: e.ready[k]}
}

// Download starts downloading what translating from one language into
// another needs (with from "", detecting languages), unless it's here or on
// its way.
func (e *Engine) Download(from, to string) { e.start(from, to) }

// start is Download, returning the download there is, or nil when there's
// nothing to wait for.
func (e *Engine) start(from, to string) *download {
	k := key(from, to)
	e.mu.Lock()
	defer e.mu.Unlock()
	if d := e.loads[k]; d != nil {
		select {
		case <-d.finished:
		default:
			return d
		}
	}
	files, of := e.missing(from, to)
	if len(files) == 0 {
		delete(e.loads, k)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &download{finished: make(chan struct{}), cancel: cancel}
	for _, f := range files {
		d.total += f.size
	}
	e.loads[k] = d
	go func() {
		var err error
		for i, f := range files {
			if err = e.fetch(ctx, d, f, e.path(f, of[i])); err != nil {
				break
			}
		}
		if err != nil && ctx.Err() != nil {
			err = ErrCanceled
		}
		cancel()
		e.mu.Lock()
		d.err = err
		if err == ErrCanceled && e.loads[k] == d {
			delete(e.loads, k) // not a failure to show
		}
		close(d.finished)
		notify := e.notify
		e.mu.Unlock()
		if notify != nil {
			notify()
		}
	}()
	return d
}

// Cancel stops every download.
func (e *Engine) Cancel() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, d := range e.loads {
		d.cancel()
	}
}

// fetch downloads f to path, which it takes only once it's whole and its
// SHA-256 is right.
func (e *Engine) fetch(ctx context.Context, d *download, f file, path string) (err error) {
	if fi, err := os.Stat(path); err == nil && fi.Size() == f.size {
		// Another download was faster.
		e.count(d, f.size)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	body, err := e.Get(ctx, f.url)
	if err != nil {
		return err
	}
	defer body.Close()
	// A name of its own: two downloads at once may both need f.
	tmp, err := os.CreateTemp(filepath.Dir(path), f.name+".*.part")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, sum, progress{e, d}), io.LimitReader(body, f.size+1))
	if err != nil {
		return err
	}
	if n != f.size || hex.EncodeToString(sum.Sum(nil)) != f.sha256 {
		return fmt.Errorf("%s isn't what it should be", f.name)
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// count adds n bytes to a download's progress.
func (e *Engine) count(d *download, n int64) {
	e.mu.Lock()
	d.done += n
	var notify func()
	if now := time.Now(); now.Sub(e.told) > 200*time.Millisecond {
		e.told = now
		notify = e.notify
	}
	e.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// progress counts a download's bytes.
type progress struct {
	e *Engine
	d *download
}

func (p progress) Write(b []byte) (int, error) {
	p.e.count(p.d, int64(len(b)))
	return len(b), nil
}

// Translate translates texts from one language into another, downloading
// what it needs first. With html set the texts are HTML, whose tags stay
// around the words they marked.
func (e *Engine) Translate(ctx context.Context, from, to string, texts []string, html bool) ([]string, error) {
	r := route(from, to)
	if r == nil {
		return nil, ErrUnsupported
	}
	if len(texts) == 0 {
		return nil, nil
	}
	if d := e.start(from, to); d != nil {
		select {
		case <-d.finished:
			if d.err != nil {
				return nil, d.err
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	e.work.Lock()
	defer e.work.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := e.run(r, texts, html)
	if err != nil {
		e.closeRuntime() // it may be broken
		return nil, err
	}
	if e.idle == nil {
		e.idle = time.AfterFunc(idleAfter, e.closeIdle)
	} else {
		e.idle.Reset(idleAfter)
	}
	return out, nil
}

// run translates with the pairs of route r, starting the runtime and
// loading them as needed. The caller holds e.work.
func (e *Engine) run(r, texts []string, html bool) (out []string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("the translator failed: %v", p)
		}
	}()
	ctx := context.Background()
	if e.rt == nil {
		wasm, err := os.ReadFile(e.path(engineWASM, ""))
		if err != nil {
			return nil, err
		}
		if e.cache == nil {
			// Compiling the module takes over a second; the cache, 100 ms.
			if e.cache, err = wazero.NewCompilationCacheWithDir(filepath.Join(e.dir, "cache")); err != nil {
				e.cache = nil
			}
		}
		rctx := ctx
		if offHeap != nil {
			rctx = experimental.WithMemoryAllocator(ctx, offHeap)
		}
		if e.rt, err = bergamot.New(rctx, wasm, e.cache); err != nil {
			return nil, err
		}
	}
	// Only the pairs of this route stay loaded.
	for p, m := range e.models {
		if !slices.Contains(r, p) {
			m.Free(ctx)
			delete(e.models, p)
		}
	}
	for _, p := range r {
		if e.models[p] != nil {
			continue
		}
		var f bergamot.Files
		for _, file := range pairs[p].files {
			path := e.path(file, p)
			switch file.kind {
			case "model":
				f.Model = path
			case "lex":
				f.Shortlist = path
			case "srcvocab":
				f.Vocabs = append([]string{path}, f.Vocabs...)
			case "vocab", "trgvocab":
				f.Vocabs = append(f.Vocabs, path)
			}
		}
		m, err := e.rt.Load(ctx, f)
		if err != nil {
			return nil, err
		}
		e.models[p] = m
	}
	var via *bergamot.Model
	if len(r) == 2 {
		via = e.models[r[1]]
	}
	return e.rt.Translate(ctx, e.models[r[0]], via, texts, html)
}

// closeRuntime frees the translator. The caller holds e.work.
func (e *Engine) closeRuntime() {
	if e.rt != nil {
		e.rt.Close()
	}
	e.rt = nil
	clear(e.models)
}

// closeIdle frees the translator once it has had nothing to do for a while.
func (e *Engine) closeIdle() {
	e.work.Lock()
	defer e.work.Unlock()
	e.closeRuntime()
	// The compiled translator stays in the cache's memory, about 34 MB of it.
	// It's on disk too, and read back from there in under 50 ms.
	if e.cache != nil {
		e.cache.Close(context.Background())
		e.cache = nil
	}
}

// Loaded reports whether a translator is in memory.
func (e *Engine) Loaded() bool {
	if !e.work.TryLock() {
		return true
	}
	defer e.work.Unlock()
	return e.rt != nil
}

// Downloaded is how many bytes each language's models take on disk, by
// language; English's are its pairs'.
func (e *Engine) Downloaded() map[string]int64 {
	out := map[string]int64{}
	for p := range pairs {
		var n int64
		for _, f := range pairs[p].files {
			if fi, err := os.Stat(e.path(f, p)); err == nil {
				n += fi.Size()
			}
		}
		if n == 0 {
			continue
		}
		code, ok := strings.CutPrefix(p, English+"-")
		if !ok {
			code, _ = strings.CutSuffix(p, "-"+English)
		}
		out[code] += n
	}
	return out
}

// Remove deletes the models of a language, waiting for a translation to end.
func (e *Engine) Remove(code string) error {
	e.work.Lock()
	defer e.work.Unlock()
	e.closeRuntime()
	e.mu.Lock()
	clear(e.ready)
	e.mu.Unlock()
	for _, p := range []string{code + "-" + English, English + "-" + code} {
		if _, ok := pairs[p]; ok {
			if err := os.RemoveAll(e.pairDir(p)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Size is how many bytes the downloaded files take.
func (e *Engine) Size() int64 {
	var n int64
	filepath.WalkDir(e.dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// Clear deletes the downloaded files, waiting for a translation to end.
func (e *Engine) Clear() error {
	e.Cancel()
	e.work.Lock()
	defer e.work.Unlock()
	e.closeRuntime()
	if e.cache != nil {
		e.cache.Close(context.Background())
		e.cache = nil
	}
	e.lidMu.Lock()
	e.lid = nil
	e.lidMu.Unlock()
	e.mu.Lock()
	clear(e.ready)
	for k, d := range e.loads {
		select {
		case <-d.finished:
			delete(e.loads, k)
		default:
		}
	}
	e.mu.Unlock()
	return os.RemoveAll(e.dir)
}

var client = &http.Client{Timeout: time.Hour}

func get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, errors.New("the server answered " + resp.Status)
	}
	return resp.Body, nil
}

// NewLocal is an engine whose downloads come from folder src instead, laid
// out as tests have Firefox's files: the WASM and the detector at its top, a
// folder per pair. For tests of other packages.
func NewLocal(dir, src string) *Engine {
	e := New(dir)
	e.Get = func(ctx context.Context, url string) (io.ReadCloser, error) {
		for _, f := range []file{engineWASM, langID} {
			if f.url == url {
				return os.Open(filepath.Join(src, f.name))
			}
		}
		for p, m := range pairs {
			for _, f := range m.files {
				if f.url == url {
					return os.Open(filepath.Join(src, p, f.name))
				}
			}
		}
		return nil, errors.New("not in " + src + ": " + url)
	}
	return e
}
