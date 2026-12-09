// Package bergamot runs Mozilla's Bergamot translator (Marian), compiled to
// WebAssembly, in wazero: no cgo, and no program of its own. It is
// KSpaceer/gobergamot (Apache-2.0, LICENSE here) cut down to what
// internal/translate needs: the WASM comes from the caller, a runtime holds
// several models, and two of them can translate through a third language.
// gen and host.go are gobergamot's as they were.
//
// The module's memory grows into hundreds of MB once a model translates.
// The caller's context should carry an allocator (experimental.
// WithMemoryAllocator) that maps it outside the Go heap, as internal/translate
// does: wazero's own keeps it in a Go slice it copies at every growth (1.5 GB
// at the peak, for 433 MB).
package bergamot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"unsafe"

	embind "github.com/jerbob92/wazero-emscripten-embind"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	"github.com/chomosuke9/wazzapclients/internal/translate/bergamot/gen"
)

// Runtime is one instance of the translator. It is not safe for concurrent
// use.
type Runtime struct {
	eng embind.Engine
	rt  wazero.Runtime
	mod api.Module
	svc *gen.ClassBlockingService
}

// New compiles (or takes from cache, which may be nil) the module wasm and
// starts it.
func New(ctx context.Context, wasm []byte, cache wazero.CompilationCache) (r *Runtime, err error) {
	cfg := wazero.NewRuntimeConfig().
		// SentencePiece is built with threads, so the module has atomics.
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesThreads)
	if cache != nil {
		cfg = cfg.WithCompilationCache(cache)
	}
	r = &Runtime{eng: embind.CreateEngine(embind.NewConfig()), rt: wazero.NewRuntimeWithConfig(ctx, cfg)}
	defer func() {
		if err != nil {
			r.rt.Close(context.Background())
		}
	}()
	ctx = r.eng.Attach(ctx)
	compiled, err := r.rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, fmt.Errorf("compile: %w", err)
	}
	if err := BuildImports(ctx, r.rt, r.eng, compiled); err != nil {
		return nil, fmt.Errorf("imports: %w", err)
	}
	r.mod, err = r.rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().
		WithStderr(io.Discard).WithStdout(io.Discard).WithStartFunctions("_initialize"))
	if err != nil {
		return nil, fmt.Errorf("instantiate: %w", err)
	}
	if err := gen.Attach(r.eng); err != nil {
		return nil, err
	}
	r.svc, err = gen.NewClassBlockingService(r.eng, ctx, map[string]any{"cacheSize": uint32(0)})
	if err != nil {
		return nil, fmt.Errorf("service: %w", err)
	}
	return r, nil
}

// Close stops the runtime, and frees its memory.
func (r *Runtime) Close() error { return r.rt.Close(context.Background()) }

// MemorySize is how big the module's memory has grown, in bytes.
func (r *Runtime) MemorySize() uint32 { return r.mod.Memory().Size() }

// Files are a model's: the model, its lexical shortlist, and its
// vocabularies (one, or the source's and the target's).
type Files struct {
	Model, Shortlist string
	Vocabs           []string
}

// Model is a language pair loaded into a Runtime.
type Model struct {
	m *gen.ClassTranslationModel
}

// options are Marian's, as Firefox's translations engine sets them, but for
// max-length-break, which is 128 there: a sentence of about 90 tokens or more,
// as a chat message without full stops easily is, then trapped with "invalid
// table access", and one a little shorter came out cut off. Longer sentences
// are translated in pieces of this many.
var options = map[string]any{
	"beam-size":          1,
	"normalize":          1.0,
	"word-penalty":       0,
	"alignment":          "soft",
	"max-length-break":   64,
	"mini-batch-words":   1024,
	"workspace":          128,
	"max-length-factor":  2.0,
	"skip-cost":          true,
	"gemm-precision":     "int8shiftAll",
	"tied-embedding-all": true,
}

// Load reads a model's files into the runtime.
func (r *Runtime) Load(ctx context.Context, f Files) (*Model, error) {
	if len(f.Vocabs) == 0 {
		return nil, errors.New("a model needs a vocabulary")
	}
	ctx = r.eng.Attach(ctx)
	model, err := r.aligned(ctx, f.Model, 256)
	if err != nil {
		return nil, err
	}
	short, err := r.aligned(ctx, f.Shortlist, 64)
	if err != nil {
		return nil, err
	}
	vocabs, err := gen.NewClassAlignedMemoryList(r.eng, ctx)
	if err != nil {
		return nil, err
	}
	defer vocabs.Delete(ctx)
	for _, p := range f.Vocabs {
		v, err := r.aligned(ctx, p, 64)
		if err != nil {
			return nil, err
		}
		if err := vocabs.Push_back(ctx, v); err != nil {
			return nil, err
		}
	}
	// JSON is YAML too.
	cfg, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	m, err := gen.NewClassTranslationModel(r.eng, ctx, string(cfg), model, short, vocabs, nil)
	if err != nil {
		return nil, fmt.Errorf("load the model: %w", err)
	}
	return &Model{m}, nil
}

// aligned copies a file into memory of the module's, aligned to align
// bytes. The model takes it over.
func (r *Runtime) aligned(ctx context.Context, path string, align uint32) (*gen.ClassAlignedMemory, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	if size <= 0 || size > 1<<30 {
		return nil, fmt.Errorf("%s has a size of %d", fi.Name(), size)
	}
	mem, err := gen.NewClassAlignedMemory(r.eng, ctx, uint32(size), align)
	if err != nil {
		return nil, err
	}
	view, err := mem.GetByteArrayView(ctx)
	if err != nil {
		return nil, err
	}
	v, ok := view.([]int8)
	if !ok || int64(len(v)) != size {
		return nil, fmt.Errorf("unexpected view %T of %s", view, fi.Name())
	}
	if _, err := io.ReadFull(f, unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(v))), len(v))); err != nil {
		return nil, fmt.Errorf("read %s: %w", fi.Name(), err)
	}
	return mem, nil
}

// Free unloads a model.
func (m *Model) Free(ctx context.Context) error { return m.m.Delete(ctx) }

// Translate translates texts with model m, or, when via is set, with m and
// then via (from a language through English to another). html says the
// texts are HTML, whose tags stay around the words they marked.
func (r *Runtime) Translate(ctx context.Context, m, via *Model, texts []string, html bool) ([]string, error) {
	ctx = r.eng.Attach(ctx)
	in, err := gen.NewClassVectorString(r.eng, ctx)
	if err != nil {
		return nil, err
	}
	defer in.Delete(ctx)
	opts, err := gen.NewClassVectorResponseOptions(r.eng, ctx)
	if err != nil {
		return nil, err
	}
	defer opts.Delete(ctx)
	for _, t := range texts {
		if err := in.Push_back(ctx, t); err != nil {
			return nil, err
		}
		if err := opts.Push_back(ctx, map[string]any{"qualityScores": false, "alignment": false, "html": html}); err != nil {
			return nil, err
		}
	}
	var res embind.ClassBase
	if via != nil {
		res, err = r.svc.TranslateViaPivoting(ctx, m.m, via.m, in, opts)
	} else {
		res, err = r.svc.Translate(ctx, m.m, in, opts)
	}
	if err != nil {
		return nil, err
	}
	vec, ok := res.(*gen.ClassVectorResponse)
	if !ok {
		return nil, fmt.Errorf("unexpected response %T", res)
	}
	defer vec.Delete(ctx)
	n, err := vec.Size(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for i := range n {
		e, err := vec.Get(ctx, i)
		if err != nil {
			return nil, err
		}
		resp, ok := e.(*gen.ClassResponse)
		if !ok {
			return nil, fmt.Errorf("unexpected response %T", e)
		}
		s, err := resp.GetTranslatedText(ctx)
		resp.Delete(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if len(out) != len(texts) {
		return nil, fmt.Errorf("%d translations of %d texts", len(out), len(texts))
	}
	return out, nil
}
