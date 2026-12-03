package bergamot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The test needs the WASM and models, which aren't in the repository (and
// takes about 2 GB: wazero's own allocator keeps the memory in Go):
// WAZZAP_BERGAMOT names a folder with bergamot-translator-worker.wasm and a
// folder per pair (id-en, en-es...) of Firefox's files.
func testRuntime(t *testing.T) (*Runtime, string) {
	dir := os.Getenv("WAZZAP_BERGAMOT")
	if dir == "" {
		t.Skip("WAZZAP_BERGAMOT isn't set")
	}
	wasm, err := os.ReadFile(filepath.Join(dir, "bergamot-translator-worker.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(context.Background(), wasm, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, dir
}

func load(t *testing.T, r *Runtime, dir, pair string) *Model {
	var f Files
	ents, _ := os.ReadDir(filepath.Join(dir, pair))
	for _, e := range ents {
		p := filepath.Join(dir, pair, e.Name())
		switch {
		case strings.HasPrefix(e.Name(), "model."):
			f.Model = p
		case strings.HasPrefix(e.Name(), "lex."):
			f.Shortlist = p
		case strings.HasPrefix(e.Name(), "srcvocab."):
			f.Vocabs = append([]string{p}, f.Vocabs...)
		case strings.HasPrefix(e.Name(), "vocab."), strings.HasPrefix(e.Name(), "trgvocab."):
			f.Vocabs = append(f.Vocabs, p)
		}
	}
	m, err := r.Load(context.Background(), f)
	if err != nil {
		t.Fatalf("load %s: %v", pair, err)
	}
	return m
}

func TestTranslate(t *testing.T) {
	r, dir := testRuntime(t)
	ctx := context.Background()
	iden, enes := load(t, r, dir, "id-en"), load(t, r, dir, "en-es")
	for _, tc := range []struct {
		m, via *Model
		in     []string
		html   bool
	}{
		{m: iden, in: []string{"Rapat hari ini ditunda sampai minggu depan.", "Terima kasih banyak!"}},
		{m: iden, in: []string{"Tolong <b>jangan</b> lupa beli telur ya"}, html: true},
		{m: iden, via: enes, in: []string{"Besok kita ketemu di stasiun jam tujuh pagi."}},
	} {
		out, err := r.Translate(ctx, tc.m, tc.via, tc.in, tc.html)
		if err != nil {
			t.Fatal(err)
		}
		for i := range out {
			t.Logf("%q -> %q", tc.in[i], out[i])
			if out[i] == "" || out[i] == tc.in[i] {
				t.Errorf("%q wasn't translated: %q", tc.in[i], out[i])
			}
		}
	}
	t.Logf("memory: %d MB", r.MemorySize()>>20)
}
