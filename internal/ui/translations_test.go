package ui

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/translate"
)

// fakeTranslator puts "EN " before each text's words, keeping its tags, and
// says a text with "halo" in it is Indonesian.
type fakeTranslator struct {
	mu        sync.Mutex
	need      int64
	downloads []string
	asked     []string // the texts, as HTML
	err       error
}

func (f *fakeTranslator) Status(from, to string) translate.Status {
	return translate.Status{Ready: f.need == 0}
}
func (f *fakeTranslator) Need(string, string) int64 { return f.need }
func (f *fakeTranslator) Download(from, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloads = append(f.downloads, from+">"+to)
}
func (f *fakeTranslator) Cancel() {}
func (f *fakeTranslator) Translate(_ context.Context, from, to string, texts []string, html bool) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.asked = append(f.asked, texts...)
	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = strings.NewReplacer("halo", "hello", "Halo", "Hello", "iya", "yes").Replace(s)
	}
	return out, nil
}
func (f *fakeTranslator) Detect(s string) translate.Guess {
	if strings.TrimSpace(s) == "iya" { // too short to say
		return translate.Guess{}
	}
	if strings.Contains(strings.ToLower(s), "halo") {
		return translate.Guess{Best: "id", Scores: map[string]float32{"id": 0.9, "ms": 0.9}}
	}
	return translate.Guess{Best: "en", Scores: map[string]float32{"en": 0.9}}
}
func (f *fakeTranslator) HasDetector() bool            { return true }
func (f *fakeTranslator) Downloaded() map[string]int64 { return map[string]int64{"id": 1} }
func (f *fakeTranslator) Remove(string) error          { return nil }
func (f *fakeTranslator) Size() int64                  { return 1 }
func (f *fakeTranslator) Clear() error                 { return nil }
func (f *fakeTranslator) SetNotify(func())             {}

func TestHTMLRoundTrip(t *testing.T) {
	for _, s := range []string{
		"plain text",
		"a *bold* and _italic_ and ~gone~ word",
		"hi ⁨@Agus Kebab⁩, see https://example.com/a?b=1 now",
		"run `go test` and ```code *here*``` please",
		"*⁨@Nova⁩* is _here_",
		"less < more & \"quotes\"",
	} {
		h, spans := toHTML(s)
		if got := fromHTML(h, spans); got != s {
			t.Errorf("%q came back as %q (via %q)", s, got, h)
		}
	}
}

func TestFromHTML(t *testing.T) {
	mention, link := keptSpan{orig: "⁨@Agus⁩"}, keptSpan{orig: "https://example.com", before: true}
	spaced := keptSpan{orig: "⁨@Agus⁩", before: true, after: true}
	for _, tc := range []struct {
		in    string
		spans []keptSpan
		want  string
	}{
		// Bergamot drops the spaces around a span; they come back where the
		// text had them, beside words.
		{`Hello<span data-k="0"></span>, see<span data-k="1"></span>`, []keptSpan{mention, link}, "Hello⁨@Agus⁩, see https://example.com"},
		{`Ask<span data-k="0"></span>now`, []keptSpan{spaced}, "Ask ⁨@Agus⁩ now"},
		// The X a span holds goes, in it or beside it, and not from other words.
		{`Hello <span data-k="0"></span>X, see <span data-k="1">X</span>`, []keptSpan{mention, link}, "Hello ⁨@Agus⁩, see https://example.com"},
		{`Check X <span data-k="0"></span>is cool, Xavier`, []keptSpan{spaced}, "Check ⁨@Agus⁩ is cool, Xavier"},
		{`Run <span data-k="0">X</span> first`, []keptSpan{spaced}, "Run ⁨@Agus⁩ first"},
		// A translation's tags, in other places.
		{`Please <b>don't</b> forget, <span data-k="0"></span>`, []keptSpan{mention}, "Please *don't* forget, ⁨@Agus⁩"},
		// Spaces inside a tag go outside its markers.
		{`a<b> bold </b>b`, nil, "a *bold* b"},
		// Words put in a span stay; a span lost goes at the end, and a second
		// copy is dropped.
		{`<span data-k="0">run</span><span data-k="0"></span> hi`, []keptSpan{mention, link}, "⁨@Agus⁩run hi https://example.com"},
		{`see &lt;this&gt; &amp; that`, nil, "see <this> & that"},
		{`<b><i>both</i></b>`, nil, "*_both_*"},
	} {
		if got := fromHTML(tc.in, tc.spans); got != tc.want {
			t.Errorf("fromHTML(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSegments(t *testing.T) {
	src := "Halo semua\n\n- satu\n> kutipan\n```\nkode halo\n```\n2. dua\n🙂"
	segs := splitSegments(src)
	var translated []string
	for _, s := range segs {
		if !s.keep {
			translated = append(translated, s.text)
		}
	}
	if want := []string{"Halo semua", "satu", "kutipan", "dua"}; !slices.Equal(translated, want) {
		t.Errorf("translated %q, want %q", translated, want)
	}
	out := []string{"Hello all", "one", "quote", "two"}
	want := "Hello all\n\n- one\n> quote\n```\nkode halo\n```\n2. two\n🙂"
	if got := joinSegments(segs, &out); got != want {
		t.Errorf("joined %q, want %q", got, want)
	}
	if got := plainOf("*Halo* ⁨@Agus⁩ https://x.com `kode`"); strings.Contains(got, "Agus") || strings.Contains(got, "x.com") ||
		strings.Contains(got, "kode") || !strings.Contains(got, "Halo") {
		t.Errorf("plainOf: %q", got)
	}
}

// newTranslateTest opens a demo chat with translations on, and returns a
// message received in it, made Indonesian.
func newTranslateTest(t *testing.T, f *fakeTranslator) (*slashTest, *model.Message) {
	t.Helper()
	translator = f
	t.Cleanup(func() { translator = nil })
	st := newSlashTest(t, "work")
	st.u.translations.on = true
	// The latest, which shows.
	for i := len(st.u.msgs) - 1; i >= 0; i-- {
		if m := st.u.msgs[i]; !m.FromMe && translatableText(m) != "" && m.Kind == model.KindText {
			m.Text = "Halo *semua*, rapat ditunda."
			return st, m
		}
	}
	t.Fatal("no message to translate")
	return nil, nil
}

func (st *slashTest) settleTranslations() {
	st.t.Helper()
	for range 200 {
		st.frame()
		if len(st.u.translations.jobs) == 0 && len(st.u.translations.queue) == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	st.t.Fatal("translating never ended")
}

func TestTranslateMessage(t *testing.T) {
	f := &fakeTranslator{}
	st, m := newTranslateTest(t, f)
	u := st.u
	if got := labelsOf(u.translationItems(m)); !slices.Equal(got, []string{"Translate"}) {
		t.Fatalf("menu before: %v", got)
	}
	// The chat's language isn't known: the dialog asks, guessing it.
	u.translateMessage(m)
	if u.dialog.kind != dialogTranslate {
		t.Fatal("no dialog")
	}
	st.frame()
	// It detects each message's language, and the chat looks Indonesian.
	if d := u.dialog.translate; d.from != translate.Auto || d.guess != "id" || d.to != translate.English || d.auto {
		t.Errorf("dialog %+v", d)
	}
	u.btn("tr:ok").Click()
	st.frame()
	st.settleTranslations()
	if got := u.chatTranslation(m.ChatID); got.from != translate.Auto || got.auto {
		t.Errorf("the chat's setting: %+v", got)
	}
	if got := u.translationOf(m, m.Text); got == nil || got.From != "id" {
		t.Errorf("translated from %+v", got)
	}
	if got := u.shownText(m, m.Text); got != "Hello *semua*, rapat ditunda." {
		t.Errorf("shows %q", got)
	}
	if got := u.translateMeta(m); got != "Translated" {
		t.Errorf("meta %q", got)
	}
	if got := labelsOf(u.translationItems(m)); !slices.Equal(got, []string{"Show original"}) {
		t.Errorf("menu after: %v", got)
	}
	u.translationItems(m)[0].run()
	if got := u.shownText(m, m.Text); got != m.Text || u.translateMeta(m) != "" {
		t.Errorf("the original shows %q", got)
	}
	if got := labelsOf(u.translationItems(m)); !slices.Equal(got, []string{"Show translation"}) {
		t.Errorf("menu with the original: %v", got)
	}

	// It's kept: the next window reads it from the backend.
	u2 := New(st.b)
	u2.translations.on = true
	if got := u2.shownText(m, m.Text); got != "Hello *semua*, rapat ditunda." {
		t.Errorf("after a restart: %q", got)
	}

	// An edit makes it stale.
	m.Text = "Halo lagi"
	if u.translated(m) || u.shownText(m, m.Text) != m.Text {
		t.Error("the old text's translation shows")
	}
}

func TestTranslateAutomatically(t *testing.T) {
	f := &fakeTranslator{}
	st, m := newTranslateTest(t, f)
	u := st.u
	u.openTranslateDialog(m.ChatID, nil)
	st.frame()
	if !u.dialog.translate.auto {
		t.Error("from the chat, it doesn't translate automatically")
	}
	u.btn("tr:ok").Click()
	st.frame()
	st.settleTranslations()
	if !u.translated(m) {
		t.Fatal("not translated as it showed")
	}
	// The messages in English already are kept as they came, without
	// asking the translator.
	for _, o := range u.msgs {
		if o != m && o.ChatID == m.ChatID && translatableText(o) != "" && u.translated(o) {
			t.Errorf("%q was translated", o.Text)
		}
	}
	for _, s := range f.asked {
		if !strings.Contains(strings.ToLower(s), "halo") {
			t.Errorf("asked to translate %q", s)
		}
	}
	// Nothing downloads unasked: without the language, nothing translates.
	f.need = 1
	m.Text = "Halo dunia"
	n := len(f.asked)
	st.frame()
	st.settleTranslations()
	if len(f.asked) != n {
		t.Error("translated with nothing downloaded")
	}
	// Turned off, it stops.
	f.need = 0
	u.openTranslateDialog(m.ChatID, nil)
	st.frame()
	u.btn("tr:off").Click()
	st.frame()
	if got := u.chatTranslation(m.ChatID); got.from != "" || got.auto {
		t.Errorf("after turning it off: %+v", got)
	}
}

func TestTranslateDownload(t *testing.T) {
	f := &fakeTranslator{need: 1 << 20}
	st, m := newTranslateTest(t, f)
	u := st.u
	u.setChatTranslation(m.ChatID, chatTranslate{from: "id"})
	u.translateMessage(m)
	if u.dialog.kind != dialogConfirm || !strings.Contains(u.dialog.title, "Download") {
		t.Fatalf("no download asked: %+v", u.dialog.title)
	}
	u.dialog.buttons[0].run()
	if !slices.Equal(f.downloads, []string{"id>en"}) {
		t.Errorf("downloads %v", f.downloads)
	}
	if busy, _ := u.translating(m); !busy || u.translateMeta(m) != "Translating…" {
		t.Errorf("meta while it translates: %q", u.translateMeta(m))
	}
}

// TestRealTranslation sends formatted text through the real translator, to
// see what of the formatting comes back. It needs the files the engine
// downloads: WAZZAP_BERGAMOT names a folder with them (see
// internal/translate's TestTranslate).
func TestRealTranslation(t *testing.T) {
	dir := os.Getenv("WAZZAP_BERGAMOT")
	if dir == "" {
		t.Skip("WAZZAP_BERGAMOT isn't set")
	}
	eng := translate.NewLocal(t.TempDir(), dir)
	for _, src := range []string{
		"Tolong *jangan* lupa beli telur di warung ya",
		"Halo ⁨@Agus Kebab⁩, besok rapat jam 9 di https://meet.example.com/abc ya",
		"Jalankan `go test` dulu sebelum _push_ ke server",
		"Daftar belanja:\n- telur\n- beras\n> kata ibu",
	} {
		segs := splitSegments(src)
		var texts []string
		for _, s := range segs {
			if !s.keep {
				texts = append(texts, s.html)
			}
		}
		out, err := eng.Translate(context.Background(), "id", "en", texts, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("HTML out: %q", out)
		got := joinSegments(segs, &out)
		t.Logf("%q\n -> %q", src, got)
		for _, keep := range []string{"⁨@Agus Kebab⁩", "https://meet.example.com/abc", "`go test`", "- ", "> "} {
			if strings.Contains(src, keep) && !strings.Contains(got, keep) {
				t.Errorf("%q lost %q", got, keep)
			}
		}
	}
}

func TestSourceLang(t *testing.T) {
	guess := func(scores map[string]float32) translate.Guess {
		return translate.Guess{Scores: scores, Own: scores}
	}
	ready := func(l string) bool { return l == "id" }
	none := func(string) bool { return false }
	for _, tc := range []struct {
		g     translate.Guess
		ready func(string) bool
		want  string
	}{
		// Clear: whatever's here.
		{guess(map[string]float32{"id": 0.9}), none, "id"},
		{guess(map[string]float32{"es": 0.8, "en": 0.1}), ready, "es"},
		// In the language translated into already.
		{guess(map[string]float32{"en": 0.9}), ready, ""},
		// Unclear ("Ehh gimana tuh": Spanish 0.18, Malay 0.15): a language
		// here, when it's likelier than English.
		{guess(map[string]float32{"es": 0.18, "id": 0.15}), ready, "id"},
		{guess(map[string]float32{"es": 0.18, "id": 0.15}), none, ""},
		{guess(map[string]float32{"en": 0.2, "id": 0.12}), ready, ""},
		{translate.Guess{}, ready, ""},
	} {
		if got := sourceLang(tc.g, translate.English, tc.ready); got != tc.want {
			t.Errorf("sourceLang(%v) = %q, want %q", tc.g.Scores, got, tc.want)
		}
	}
}

// A chat that detects languages translates those downloaded, and leaves
// the others as they are without storing them.
func TestTranslateDetected(t *testing.T) {
	f := &fakeTranslator{need: 1}
	st, m := newTranslateTest(t, f)
	u := st.u
	u.setChatTranslation(m.ChatID, chatTranslate{from: translate.Auto, auto: true})
	st.frame()
	st.settleTranslations()
	if u.translated(m) || len(f.asked) != 0 {
		t.Fatal("translated from a language that isn't here")
	}
	if got := st.b.Translation(m.ChatID, m.ID); got != nil {
		t.Errorf("stored %+v", got)
	}
	// Downloaded, it translates once the chat opens again.
	f.need = 0
	u.translations.got = map[string]*model.Translation{}
	st.frame()
	st.settleTranslations()
	if !u.translated(m) {
		t.Error("not translated once downloaded")
	}
}

// A message too short to say what it's in goes by the chat's language.
func TestTranslateShortMessage(t *testing.T) {
	f := &fakeTranslator{}
	st, other := newTranslateTest(t, f) // an Indonesian message in the chat
	u := st.u
	u.setChatTranslation(other.ChatID, chatTranslate{from: translate.Auto})
	var m *model.Message
	for _, c := range u.msgs {
		if c.ID != other.ID && c.Text != "" && translatableText(c) == c.Text {
			m = c
		}
	}
	m.Text = "iya"
	u.translateMessage(m)
	st.settleTranslations()
	if got := u.translationOf(m, m.Text); got == nil || got.From != "id" || got.Text != "yes" {
		t.Errorf("translated %+v", got)
	}
}
