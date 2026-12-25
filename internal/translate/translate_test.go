package translate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
)

// fakeFile makes a file of the table, and the content it checks out with.
func fakeFile(kind, name, content string) (file, string) {
	sum := sha256.Sum256([]byte(content))
	return file{kind: kind, name: name, url: "https://example.test/" + name, size: int64(len(content)), sha256: hex.EncodeToString(sum[:])}, content
}

// fakeTable replaces the models with small made-up ones for the test, and
// returns what serves them.
func fakeTable(t *testing.T) map[string]string {
	served := map[string]string{}
	add := func(kind, name, content string) file {
		f, c := fakeFile(kind, name, content)
		served[f.url] = c
		return f
	}
	oldPairs, oldLID, oldWASM := pairs, langID, engineWASM
	t.Cleanup(func() { pairs, langID, engineWASM = oldPairs, oldLID, oldWASM })
	langID, engineWASM = add("lid", "lid.ftz", "lid"), add("wasm", "engine.wasm", "wasm")
	pairs = map[string]pair{}
	for _, p := range []string{"id-en", "en-id", "en-es", "es-en"} {
		pairs[p] = pair{version: "1.0", files: []file{
			add("model", "model."+p, "model of "+p), add("lex", "lex."+p, "lex of "+p), add("vocab", "vocab."+p, "vocab of "+p)}}
	}
	return served
}

func fakeEngine(t *testing.T, served map[string]string) (*Engine, *[]string) {
	e := New(t.TempDir())
	var mu sync.Mutex
	var got []string
	e.Get = func(ctx context.Context, url string) (io.ReadCloser, error) {
		mu.Lock()
		got = append(got, url)
		mu.Unlock()
		c, ok := served[url]
		if !ok {
			return nil, errors.New("not found")
		}
		return io.NopCloser(strings.NewReader(c)), nil
	}
	return e, &got
}

func wait(t *testing.T, e *Engine, from, to string) Status {
	t.Helper()
	for range 500 {
		if st := e.Status(from, to); !st.Downloading {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the download never ended")
	return Status{}
}

func TestRoutes(t *testing.T) {
	fakeTable(t)
	for _, tc := range []struct {
		from, to string
		want     string
	}{
		{"id", "en", "id-en"},
		{"en", "id", "en-id"},
		{"id", "es", "id-en en-es"},
		{"id", "id", ""},
		{"id", "fr", ""},
	} {
		if got := strings.Join(route(tc.from, tc.to), " "); got != tc.want {
			t.Errorf("route(%s, %s) = %q, want %q", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestDownloads(t *testing.T) {
	served := fakeTable(t)
	e, got := fakeEngine(t, served)
	if n := e.Need("id", "es"); n == 0 {
		t.Fatal("nothing to download")
	}
	if st := e.Status("id", "es"); st.Ready {
		t.Fatal("ready before downloading")
	}
	e.Download("id", "es")
	if st := wait(t, e, "id", "es"); !st.Ready || st.Err != nil {
		t.Fatalf("after the download: %+v", st)
	}
	if n := e.Need("id", "es"); n != 0 {
		t.Errorf("still needs %d bytes", n)
	}
	// id-en is the first half of the route: nothing more to get.
	n := len(*got)
	if !e.Status("id", "en").Ready || e.Need("id", "en") != 0 {
		t.Error("id-en isn't ready")
	}
	e.Download("id", "en")
	wait(t, e, "id", "en")
	if len(*got) != n {
		t.Error("downloaded again what was there")
	}
	sizes := e.Downloaded()
	if sizes["id"] == 0 || sizes["es"] == 0 || sizes["fr"] != 0 {
		t.Errorf("downloaded: %v", sizes)
	}
	if err := e.Remove("es"); err != nil {
		t.Fatal(err)
	}
	if e.Status("id", "es").Ready || !e.Status("id", "en").Ready {
		t.Error("Remove took the wrong models")
	}
	if err := e.Clear(); err != nil {
		t.Fatal(err)
	}
	if e.Size() != 0 || e.Status("id", "en").Ready {
		t.Error("Clear left files")
	}
}

func TestBadDownload(t *testing.T) {
	served := fakeTable(t)
	served[pairs["id-en"].files[0].url] = "something else"
	e, _ := fakeEngine(t, served)
	e.Download("id", "en")
	st := wait(t, e, "id", "en")
	if st.Ready || st.Err == nil {
		t.Fatalf("a file of the wrong hash was taken: %+v", st)
	}
	if _, err := os.Stat(e.path(pairs["id-en"].files[0], "id-en")); err == nil {
		t.Error("the wrong file was kept")
	}
	// The detector downloads on its own.
	e.Download("", "")
	if st := wait(t, e, "", ""); !st.Ready {
		t.Errorf("the detector: %+v", st)
	}
}

func TestUnsupported(t *testing.T) {
	fakeTable(t)
	e, _ := fakeEngine(t, nil)
	if _, err := e.Translate(context.Background(), "id", "fr", []string{"halo"}, false); err != ErrUnsupported {
		t.Errorf("got %v", err)
	}
	if st := e.Status("id", "fr"); st.Err != ErrUnsupported {
		t.Errorf("status %+v", st)
	}
}

// TestTranslate runs the real translator. It needs the files, which aren't
// in the repository: WAZZAP_BERGAMOT names a folder with the WASM, a folder
// per pair of Firefox's files (id-en, en-es...) and lid.176.ftz, which
// stand for the downloads.
func TestTranslate(t *testing.T) {
	dir := os.Getenv("WAZZAP_BERGAMOT")
	if dir == "" {
		t.Skip("WAZZAP_BERGAMOT isn't set")
	}
	e := New(t.TempDir())
	e.Get = func(ctx context.Context, url string) (io.ReadCloser, error) {
		for _, f := range []file{engineWASM, langID} {
			if f.url == url {
				return os.Open(filepath.Join(dir, f.name))
			}
		}
		for p, m := range pairs {
			for _, f := range m.files {
				if f.url == url {
					return os.Open(filepath.Join(dir, p, f.name))
				}
			}
		}
		return nil, errors.New("not here: " + url)
	}
	ctx := context.Background()
	start := time.Now()
	out, err := e.Translate(ctx, "id", "en", []string{"Rapat hari ini ditunda sampai minggu depan.", "Tolong <b>jangan</b> lupa"}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%q in %v", out, time.Since(start))
	if !strings.Contains(out[0], "meeting") || !strings.Contains(out[1], "<b>") {
		t.Errorf("translated to %q", out)
	}
	// A sentence too long for the model in one piece goes in several.
	for _, n := range []int{30, 400} {
		if _, err := e.Translate(ctx, "id", "en", []string{strings.Repeat("halo apa kabar ", n)}, true); err != nil {
			t.Fatalf("a sentence of %d words: %v", 3*n, err)
		}
	}
	out, err = e.Translate(ctx, "id", "es", []string{"Terima kasih banyak!"}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("through English: %q", out)
	if !e.Loaded() {
		t.Error("the translator isn't loaded")
	}
	for _, s := range []string{"Rapat hari ini ditunda sampai minggu depan karena bos lagi sakit.", "The meeting has been moved to next week.", "🙂👍", "Yakin lu?"} {
		g := e.Detect(s)
		t.Logf("%q: %s id=%.2f en=%.2f", s, g.Best, g.Score("id"), g.Score("en"))
	}
	if g := e.Detect("Rapat hari ini ditunda sampai minggu depan karena bos lagi sakit."); g.Best != "id" {
		t.Errorf("detected %+v", g)
	}
	if g := e.Detect("🙂👍"); g.Best != "" {
		t.Errorf("emojis are in %q", g.Best)
	}
	e.closeIdle()
	if e.Loaded() {
		t.Error("still loaded")
	}
}

// TestIdleCache checks that what the translator was compiled to leaves the
// memory with it, and is read back from disk.
func TestIdleCache(t *testing.T) {
	e := New(t.TempDir())
	for range 2 {
		cache, err := wazero.NewCompilationCacheWithDir(filepath.Join(e.dir, "cache"))
		if err != nil {
			t.Fatal(err)
		}
		e.cache = cache
		if e.closeIdle(); e.cache != nil {
			t.Fatal("the compiled translator stayed in memory")
		}
	}
	if _, err := os.Stat(filepath.Join(e.dir, "cache")); err != nil {
		t.Error("it isn't on disk any more:", err)
	}
}
