package ui

import (
	"context"
	"errors"
	"hash/fnv"
	"html"
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/translate"
)

// Translations: messages in another language shown in yours, with
// "Translated" beside their time, as WhatsApp's phones do. They're made on
// this computer (internal/translate) when asked for, one message at a time
// from its menu, or every message of a chat as it shows once the chat
// translates automatically. What translates downloads per language, once
// the user agrees. Settings > Chats > Translations turns them off.

// Preferences: the first two belong to the app (appPrefs), a chat's own to
// its account.
const (
	prefTranslations = "translations" // on unless "off"
	prefTranslateTo  = "translate_to" // the language to translate into; "" is English

	prefChatTranslate     = "translate:"      // and the chat's ID: the language its messages are in; "" none chosen
	prefChatTranslateAuto = "translate_auto:" // and the chat's ID: "on" translates its messages as they show
)

// translateEngine is what translates: *translate.Engine, but for tests and
// screenshots.
type translateEngine interface {
	Status(from, to string) translate.Status
	Need(from, to string) int64
	Download(from, to string)
	Cancel()
	Translate(ctx context.Context, from, to string, texts []string, html bool) ([]string, error)
	Detect(text string) translate.Guess
	HasDetector() bool
	Downloaded() map[string]int64
	Remove(code string) error
	Size() int64
	Clear() error
	SetNotify(func())
}

// translator is nil where translating doesn't run (other than amd64 and
// arm64), and in tests and screenshots. Run sets it (Options.TranslateDir).
var translator translateEngine

// translations is the feature's state.
type translations struct {
	on    bool
	to    string
	chats map[string]chatTranslate      // chats' settings, as read from the prefs
	got   map[string]*model.Translation // by fileKey, as the backend said; nil for none
	// original are the translated messages showing their own text again.
	original map[string]bool
	jobs     map[string]*translateJob // by fileKey
	queue    []*translateJob          // to start next frame, in batches
	inbox    *translateInbox
	status   translate.Status // as the settings page showed it
	sizes    map[string]int64 // the downloaded languages, as the settings page listed them
}

// chatTranslate is a chat's setting: the language its messages are in, and
// whether they translate as they show.
type chatTranslate struct {
	from string
	auto bool
}

// translateJob is a message being translated.
type translateJob struct {
	msg      *model.Message
	src, of  string // the text, as its bubble shows it, and its hash
	from, to string
	// auto checks the text's language first: a message already in another
	// one stays as it is. One asked for translates whatever it's in.
	auto bool
}

// translateInbox takes what the goroutines that translate found.
type translateInbox struct {
	mu   sync.Mutex
	done []translateDone
}

type translateDone struct {
	key string
	job *translateJob
	t   model.Translation
	err error
	// unkept is a message in a language that isn't on this computer: it
	// shows as it is, but isn't stored as found.
	unkept bool
}

// loadTranslations reads the preferences.
func (u *UI) loadTranslations() {
	t, b := &u.translations, u.backend
	*t = translations{inbox: &translateInbox{}, chats: map[string]chatTranslate{}, got: map[string]*model.Translation{},
		original: map[string]bool{}, jobs: map[string]*translateJob{}, to: translate.English}
	if b == nil {
		return
	}
	t.on = prefOn(b, prefTranslations)
	if l := b.Pref(prefTranslateTo); translate.LanguageByCode(l) != nil {
		t.to = l
	}
}

// translationsOn reports whether messages can be translated and show so.
func (u *UI) translationsOn() bool { return u.translations.on && translator != nil }

// chatTranslation is a chat's setting.
func (u *UI) chatTranslation(chatID string) chatTranslate {
	t := &u.translations
	c, ok := t.chats[chatID]
	if !ok {
		b := u.backend
		c = chatTranslate{from: b.Pref(prefChatTranslate + chatID), auto: b.Pref(prefChatTranslateAuto+chatID) == "on"}
		t.chats[chatID] = c
	}
	return c
}

func (u *UI) setChatTranslation(chatID string, c chatTranslate) {
	u.translations.chats[chatID] = c
	auto := ""
	if c.auto {
		auto = "on"
	}
	u.backend.SetPref(prefChatTranslate+chatID, c.from)
	u.backend.SetPref(prefChatTranslateAuto+chatID, auto)
}

func (u *UI) setTranslateTo(code string) {
	u.translations.to = code
	u.backend.SetPref(prefTranslateTo, code)
}

// langName names a language in English, as WhatsApp's settings do.
func langName(code string) string {
	if l := translate.LanguageByCode(code); l != nil {
		return l.English
	}
	if code == translate.Auto {
		return "Detect language"
	}
	return "Choose a language"
}

// translatableText is what of m translates: its text, a picture's caption
// or a document's; "" for the rest.
func translatableText(m *model.Message) string {
	switch {
	case m.Kind != model.KindText && m.Kind != model.KindImage, m.LocationRequest:
		return ""
	case hasAttachment(m):
		return attachmentCaption(m)
	case m.Kind == model.KindText && m.Media != model.MediaNone:
		return ""
	}
	if !strings.ContainsFunc(plainText(m.Text), unicode.IsLetter) {
		return "" // emojis, numbers
	}
	return m.Text
}

// textHash tells a text from its edits.
func textHash(s string) string {
	h := fnv.New64a()
	h.Write([]byte(s))
	return strconv.FormatUint(h.Sum64(), 36)
}

// translationOf is m's translation of text src, or nil. One of another text
// (the message was edited since) or into another language doesn't count,
// and none shows in a chat that doesn't translate (turned off, or never
// on): those aren't looked for.
func (u *UI) translationOf(m *model.Message, src string) *model.Translation {
	t := &u.translations
	if u.chatTranslation(m.ChatID).from == "" {
		return nil
	}
	k := fileKey(m)
	tr, ok := t.got[k]
	if !ok {
		tr = u.backend.Translation(m.ChatID, m.ID)
		t.got[k] = tr
	}
	if tr == nil || tr.Of != textHash(src) || tr.To != t.to {
		return nil
	}
	return tr
}

// shownText is what m's bubble shows of src, its text: the translation,
// when there is one to show. A chat that translates automatically asks for
// the translation of each message as it shows.
func (u *UI) shownText(m *model.Message, src string) string {
	if !u.translationsOn() || src == "" || src != translatableText(m) {
		return src
	}
	tr := u.translationOf(m, src)
	switch {
	case tr == nil:
		if c := u.chatTranslation(m.ChatID); c.auto {
			u.queueTranslation(m, src, c.from, true)
		}
		return src
	case tr.Text == "" || u.translations.original[fileKey(m)]:
		return src
	}
	return tr.Text
}

// translated reports whether m's bubble shows a translation.
func (u *UI) translated(m *model.Message) bool {
	if !u.translationsOn() {
		return false
	}
	src := translatableText(m)
	if src == "" {
		return false
	}
	tr := u.translationOf(m, src)
	return tr != nil && tr.Text != "" && !u.translations.original[fileKey(m)]
}

// translating reports whether a translation of m that was asked for is on
// its way, and how far its download is ("" without one).
func (u *UI) translating(m *model.Message) (bool, string) {
	j := u.translations.jobs[fileKey(m)]
	if j == nil || j.auto || !u.translationsOn() {
		return false, ""
	}
	if st := translator.Status(j.from, j.to); st.Downloading {
		return true, percentOf(st.Done, st.Total)
	}
	return true, ""
}

func percentOf(done, total int64) string {
	if total <= 0 {
		return ""
	}
	return itoa(int(100*done/total)) + "%"
}

// queueTranslation asks for m's translation, which starts with the next
// frame's batch. A chat's automatic ones wait for what they need to be on
// this computer: nothing downloads unasked.
func (u *UI) queueTranslation(m *model.Message, src, from string, auto bool) {
	t := &u.translations
	k := fileKey(m)
	if t.jobs[k] != nil || from == "" {
		return
	}
	to := t.to
	switch {
	case from == translate.Auto:
		// Each message's language is found as it translates; the
		// detector is needed for that.
		if !translator.HasDetector() {
			return
		}
	case !translate.CanTranslate(from, to):
		return
	case auto && !translator.Status(from, to).Ready:
		return
	}
	j := &translateJob{msg: m, src: src, of: textHash(src), from: from, to: to, auto: auto}
	t.jobs[k] = j
	if len(t.queue) == 0 && u.images.invalidate != nil {
		u.images.invalidate() // a frame to start it in
	}
	t.queue = append(t.queue, j)
}

// startTranslations sends what was asked for since the last frame to the
// translator, a batch per pair of languages.
func (u *UI) startTranslations() {
	t := &u.translations
	if len(t.queue) == 0 || translator == nil {
		t.queue = nil
		return
	}
	batches := map[[2]string][]*translateJob{}
	for _, j := range t.queue {
		k := [2]string{j.from, j.to}
		batches[k] = append(batches[k], j)
	}
	t.queue = nil
	eng, b, in, notify := translator, u.backend, t.inbox, u.images.invalidate
	for lang, jobs := range batches {
		go translateBatch(eng, b, in, notify, lang[0], lang[1], jobs)
	}
}

// translateBatch translates jobs, from one language (or each from its
// own, for translate.Auto) into another, and keeps what it found.
func translateBatch(eng translateEngine, b model.Backend, in *translateInbox, notify func(), from, to string, jobs []*translateJob) {
	results := make([]translateDone, len(jobs))
	ready := func(c string) bool { return eng.Status(c, to).Ready }
	// What each translates from, "" to keep it as found.
	langs := make([]string, len(jobs))
	keep := make([]bool, len(jobs)) // what's found is stored
	for i, j := range jobs {
		results[i] = translateDone{key: fileKey(j.msg), job: j, t: model.Translation{From: from, To: to, Of: j.of}}
		lang := from
		switch {
		case from == translate.Auto:
			lang = sourceLang(eng.Detect(plainOf(j.src)), to, ready)
			if lang != "" && !ready(lang) {
				// In a language that isn't here: as it is for now, and
				// looked at again once the chat opens again.
				lang = ""
				results[i].unkept = true
			}
			results[i].t.From = lang
		case j.auto && !inLanguage(eng.Detect(plainOf(j.src)), from, to):
			lang = "" // in another language already: kept as found
		}
		langs[i], keep[i] = lang, true
	}
	// A batch per language.
	groups := map[string][]int{}
	for i, l := range langs {
		if l != "" {
			groups[l] = append(groups[l], i)
		}
	}
	for lang, which := range groups {
		var texts []string
		segs := make([][]segment, len(which))
		for n, i := range which {
			segs[n] = splitSegments(jobs[i].src)
			for _, s := range segs[n] {
				if !s.keep {
					texts = append(texts, s.html)
				}
			}
		}
		out, err := eng.Translate(context.Background(), lang, to, texts, true)
		for n, i := range which {
			if err != nil {
				results[i].err, keep[i] = err, false
				continue
			}
			if s := joinSegments(segs[n], &out); !sameText(s, jobs[i].src) {
				results[i].t.Text = s
			}
		}
	}
	for i := range results {
		if keep[i] && !results[i].unkept {
			b.SetTranslation(jobs[i].msg.ChatID, jobs[i].msg.ID, results[i].t)
		}
	}
	in.mu.Lock()
	in.done = append(in.done, results...)
	in.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// clearGuess reports whether a text's guessed language is to be trusted:
// likely, and long enough or all but certain (as a script of its own is).
func clearGuess(g translate.Guess, text string) bool {
	_, p := g.Likeliest(nil)
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return p >= 0.9 || p >= 0.5 && letters >= 20
}

// chatText is the text of a chat's latest loaded messages from others, to
// guess its language by, leaving out message skip.
func (u *UI) chatText(chatID, skip string) string {
	var b strings.Builder
	for i := len(u.msgs) - 1; i >= 0 && b.Len() < 400; i-- {
		if m := u.msgs[i]; m.ChatID == chatID && m.ID != skip && !m.FromMe {
			if s := plainOf(translatableText(m)); s != "" {
				b.WriteString(s + "\n")
			}
		}
	}
	return b.String()
}

// sourceLang is the language a text is in, for a chat that translates from
// whatever its messages are in into to: the likeliest that translates, when
// it's clear (likely by half or more), or else the likeliest of those ready
// (a chat's own, as a rule), when it's likelier than to. "" leaves the text
// as it is: in to already, or not clear.
func sourceLang(g translate.Guess, to string, ready func(string) bool) string {
	best, p := g.Likeliest(func(c string) bool { return c == to || translate.CanTranslate(c, to) })
	if p >= 0.5 {
		if best == to {
			return ""
		}
		return best
	}
	best, p = g.Likeliest(func(c string) bool { return c != to && translate.CanTranslate(c, to) && ready(c) })
	if p >= 0.1 && p > g.Score(to) {
		return best
	}
	return ""
}

// inLanguage reports whether a text a chat translates from one language
// into another looks to be in the first: likelier in it (or its kin, as
// casual Indonesian is Malay as often) than in the second, and somewhat
// likely at all. A short text often isn't clear: it stays as it is, as on
// phones.
func inLanguage(g translate.Guess, from, to string) bool {
	return g.Score(from) >= 0.1 && g.Score(from) > g.Score(to)
}

// sameText reports whether a translation says what the text did: then it
// isn't one.
func sameText(a, b string) bool {
	norm := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, plainText(s))
	}
	return norm(a) == norm(b)
}

// takeTranslations shows the translations that were made, and starts
// those asked for.
func (u *UI) takeTranslations() {
	t := &u.translations
	if t.inbox == nil {
		return
	}
	t.inbox.mu.Lock()
	done := t.inbox.done
	t.inbox.done = nil
	t.inbox.mu.Unlock()
	for _, d := range done {
		if t.jobs[d.key] != d.job {
			continue
		}
		delete(t.jobs, d.key)
		if d.err != nil {
			if !d.job.auto {
				u.translationFailed(d.err)
			}
			continue
		}
		t.got[d.key] = &d.t
		delete(t.original, d.key)
		if !d.job.auto && d.t.Text == "" {
			u.toast("This message is in " + langName(d.t.To) + " already")
		}
	}
	u.startTranslations()
}

func (u *UI) translationFailed(err error) {
	if errors.Is(err, translate.ErrCanceled) {
		return
	}
	u.toast("Couldn't translate the message: " + err.Error())
}

// translateMessage translates m, as asked from its menu. A chat that
// doesn't know its language yet asks first, and so does a download.
func (u *UI) translateMessage(m *model.Message) {
	src := translatableText(m)
	if src == "" || !u.translationsOn() {
		return
	}
	c, to := u.chatTranslation(m.ChatID), u.translations.to
	if c.from == "" || c.from != translate.Auto && !translate.CanTranslate(c.from, to) {
		u.openTranslateDialog(m.ChatID, m)
		return
	}
	from := c.from
	if from == translate.Auto {
		// Its own language, from the languages here first when it isn't
		// clear: the chat's, as a rule.
		here := func(l string) bool {
			st := translator.Status(l, to)
			return st.Ready || st.Downloading
		}
		g := translator.Detect(plainOf(src))
		from = sourceLang(g, to, here)
		if !clearGuess(g, plainOf(src)) {
			// A word or two says little ("iya" is nothing in
			// particular, "mantap" Turkish): the chat's language does.
			if l := sourceLang(translator.Detect(u.chatText(m.ChatID, m.ID)), to, here); l != "" {
				from = l
			}
		}
		if from == "" {
			if best, p := g.Likeliest(nil); best == to && p >= 0.5 {
				u.toast("This message is in " + langName(to) + " already")
			} else {
				u.toast("Couldn't tell what language this message is in. Choose it in the chat's Translate messages")
			}
			return
		}
	}
	if u.translationOf(m, src) != nil {
		// Asked again: translated in another language than found, or
		// shown in its own.
		delete(u.translations.original, fileKey(m))
		u.translations.got[fileKey(m)] = nil
	}
	start := func() { u.queueTranslation(m, src, from, false) }
	need := translator.Need(from, to)
	if need == 0 || translator.Status(from, to).Downloading {
		start()
		return
	}
	u.confirmTranslateDownload(from, to, need, start)
}

func (u *UI) confirmTranslateDownload(from, to string, need int64, run func()) {
	u.confirm("Download "+langName(from)+" to "+langName(to)+"?",
		"Messages are translated on this computer, with Firefox's translation models, and nothing you read is sent anywhere. "+
			"It downloads once, from Mozilla: "+sizeLabel(need)+".",
		dialogButton{label: "Download", primary: true, run: func() {
			translator.Download(from, to)
			run()
		}})
}

// translationItems are what a message's menu does with its translation.
func (u *UI) translationItems(m *model.Message) []menuItem {
	if !u.translationsOn() {
		return nil
	}
	src := translatableText(m)
	if src == "" {
		return nil
	}
	k := fileKey(m)
	if j := u.translations.jobs[k]; j != nil && !j.auto {
		return nil
	}
	tr := u.translationOf(m, src)
	switch {
	case tr != nil && tr.Text != "" && u.translations.original[k]:
		return []menuItem{{key: "translate", ic: icTranslate, label: "Show translation", run: func() { delete(u.translations.original, k) }}}
	case tr != nil && tr.Text != "":
		return []menuItem{{key: "translate", ic: icTranslate, label: "Show original", run: func() { u.translations.original[k] = true }}}
	}
	return []menuItem{{key: "translate", ic: icTranslate, label: "Translate", run: func() { u.translateMessage(m) }}}
}

// Formatting. Bergamot keeps HTML tags around the words they marked, so a
// message's text goes as HTML: bold, italic and struck-through text as
// tags, and what mustn't change (mentions, links, code) as numbered spans,
// which the original takes the place of after, as Firefox does with what it
// doesn't translate. A span holds an X: with the words in it, it came back
// empty beside them or with others in it, and empty, the sentence around it
// came out worse ("Run before push" for "Run X first before push"). The X
// often lands beside its span, and goes wherever it does. Each line goes on
// its own, and code blocks, a list's bullets and a quote's ">" stay as they
// were.

// segment is a line of a message's text.
type segment struct {
	lead  string // what starts it and stays: indent, bullet, number, "> "
	text  string // the rest, as written
	keep  bool   // stays as it is: empty, in a code block, no words
	html  string // text, to translate
	spans []keptSpan
}

var leadRe = regexp.MustCompile(`^\s*(?:> |[-*•] |\d{1,3}[.)] )?\s*`)

// splitSegments splits a message's text into lines to translate.
func splitSegments(s string) []segment {
	var out []segment
	inCode := false
	for _, line := range strings.Split(s, "\n") {
		odd := strings.Count(line, "```")%2 == 1
		seg := segment{text: line}
		switch {
		case inCode || odd:
			seg.keep = true
		default:
			lead := leadRe.FindString(line)
			seg.lead, seg.text = lead, line[len(lead):]
			if !strings.ContainsFunc(plainText(seg.text), unicode.IsLetter) {
				seg.keep = true
			} else {
				seg.html, seg.spans = toHTML(seg.text)
			}
		}
		if odd {
			inCode = !inCode
		}
		out = append(out, seg)
	}
	return out
}

// joinSegments puts the lines back together, the translated ones from out
// (taking them from its front).
func joinSegments(segs []segment, out *[]string) string {
	var b strings.Builder
	for i, s := range segs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(s.lead)
		if s.keep || len(*out) == 0 {
			b.WriteString(s.text)
			continue
		}
		b.WriteString(fromHTML((*out)[0], s.spans))
		*out = (*out)[1:]
	}
	return b.String()
}

// plainOf is the words of a text, to tell its language: no formatting,
// mentions, links or code.
func plainOf(s string) string {
	var b strings.Builder
	for _, seg := range splitSegments(s) {
		if seg.keep {
			continue
		}
		in := false // a span's X isn't a word of the text
		for _, tok := range htmlTokens(seg.html) {
			switch {
			case strings.HasPrefix(tok, "<span"):
				in = true
			case tok == "</span>":
				in = false
			case !in && !strings.HasPrefix(tok, "<"):
				b.WriteString(html.UnescapeString(tok))
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// fmtTags are the formatting that goes as tags, with its marker.
var fmtTags = []struct {
	style  textStyle
	tag    string
	marker string
}{{styleBold, "b", "*"}, {styleItalic, "i", "_"}, {styleStrike, "s", "~"}}

// keptSpan is what a span stands for, and whether a space was on each side
// of it: Bergamot drops the spaces around an empty span.
type keptSpan struct {
	orig          string
	before, after bool
}

// spanWord is what a span holds.
const spanWord = "X"

// spanTag is span k's placeholder.
func spanTag(k int) string { return `<span data-k="` + itoa(k) + `">` + spanWord + `</span>` }

// toHTML turns a line of message text into HTML, with spans for what stays.
func toHTML(s string) (string, []keptSpan) {
	var b strings.Builder
	var spans []keptSpan
	span := func(orig string) {
		b.WriteString(spanTag(len(spans)))
		spans = append(spans, keptSpan{orig: orig})
	}
	for _, r := range parseFormatting(s) {
		if r.style&(styleCode|styleMono) != 0 {
			fence := "`"
			if r.style&styleMono != 0 {
				fence = "```"
			}
			span(fence + r.text + fence)
			continue
		}
		for _, t := range fmtTags {
			if r.style&t.style != 0 {
				b.WriteString("<" + t.tag + ">")
			}
		}
		rest := r.text
		for rest != "" {
			i := strings.IndexRune(rest, mentionStart)
			seg := rest
			if i >= 0 {
				seg = rest[:i]
			}
			for seg != "" {
				loc := linkRe.FindStringIndex(seg)
				if loc == nil {
					b.WriteString(html.EscapeString(seg))
					break
				}
				end := loc[0] + len(trimLink(seg[loc[0]:loc[1]]))
				b.WriteString(html.EscapeString(seg[:loc[0]]))
				span(seg[loc[0]:end])
				seg = seg[end:]
			}
			if i < 0 {
				break
			}
			rest = rest[i:]
			j := strings.IndexRune(rest, mentionEnd)
			if j < 0 {
				j = len(rest)
			} else {
				j += len(string(mentionEnd))
			}
			span(rest[:j])
			rest = rest[j:]
		}
		for i := len(fmtTags) - 1; i >= 0; i-- {
			if r.style&fmtTags[i].style != 0 {
				b.WriteString("</" + fmtTags[i].tag + ">")
			}
		}
	}
	h := b.String()
	// The spaces around each span, past the tags beside it.
	for k := range spans {
		tag := spanTag(k)
		i := strings.Index(h, tag)
		before, after := h[:i], h[i+len(tag):]
		for strings.HasSuffix(before, ">") {
			before = before[:strings.LastIndexByte(before, '<')]
		}
		for strings.HasPrefix(after, "<") {
			after = after[strings.IndexByte(after, '>')+1:]
		}
		spans[k].before = strings.HasSuffix(before, " ")
		spans[k].after = strings.HasPrefix(after, " ")
	}
	return h, spans
}

// spanWordRe finds spanWord as a word of its own.
var spanWordRe = regexp.MustCompile(`(^|\s)` + spanWord + `(\s|$|[,.!?;:])`)

// dropSpanWords takes spanWord out of the spans of a translation, and from
// right beside them.
func dropSpanWords(toks []string) []string {
	isOpen := func(t string) bool { return strings.HasPrefix(t, "<span data-k=") }
	in := false
	for i, t := range toks {
		switch {
		case isOpen(t):
			in = true
			continue
		case t == "</span>":
			in = false
			continue
		case strings.HasPrefix(t, "<"):
			continue
		}
		if in {
			t = strings.TrimSpace(spanWordRe.ReplaceAllString(t, "$1$2"))
		}
		if i > 0 && (toks[i-1] == "</span>" || isOpen(toks[i-1])) {
			t = trimWordStart(t)
		}
		if i+1 < len(toks) && isOpen(toks[i+1]) {
			t = trimWordEnd(t)
		}
		toks[i] = t
	}
	return toks
}

// trimWordStart drops spanWord from the start of t, past its spaces, when
// it's a word of its own there.
func trimWordStart(t string) string {
	rest := strings.TrimLeft(t, " ")
	after, ok := strings.CutPrefix(rest, spanWord)
	if r, _ := utf8.DecodeRuneInString(after); !ok || unicode.IsLetter(r) || unicode.IsDigit(r) {
		return t
	}
	lead := t[:len(t)-len(rest)]
	if lead != "" {
		after = strings.TrimLeft(after, " ") // one space, not two
	}
	return lead + after
}

// trimWordEnd drops spanWord from the end of t, before its spaces, when it's
// a word of its own there.
func trimWordEnd(t string) string {
	rest := strings.TrimRight(t, " ")
	before, ok := strings.CutSuffix(rest, spanWord)
	if r, _ := utf8.DecodeLastRuneInString(before); !ok || unicode.IsLetter(r) || unicode.IsDigit(r) {
		return t
	}
	trail := t[len(rest):]
	if trail != "" {
		before = strings.TrimRight(before, " ") // one space, not two
	}
	return before + trail
}

// htmlTokens splits HTML into tags and the text between them.
func htmlTokens(s string) []string {
	var out []string
	for s != "" {
		i := strings.IndexByte(s, '<')
		if i != 0 {
			if i < 0 {
				i = len(s)
			}
			out = append(out, s[:i])
			s = s[i:]
			continue
		}
		j := strings.IndexByte(s, '>')
		if j < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:j+1])
		s = s[j+1:]
	}
	return out
}

// fromHTML turns a translation back into message text: tags into markers,
// and spans into what they stood for. One the translation lost goes at its
// end, and a second copy of one is dropped. Words Bergamot put in a span
// stay.
func fromHTML(s string, spans []keptSpan) string {
	type piece struct {
		text  string
		style textStyle
	}
	var pieces []piece
	var style textStyle
	used := make([]bool, len(spans))
	add := func(t string, st textStyle) {
		if n := len(pieces); n > 0 && pieces[n-1].style == st {
			pieces[n-1].text += t
			return
		}
		pieces = append(pieces, piece{t, st})
	}
	// lastRune is the output's last character, 0 at its start.
	lastRune := func() rune {
		for i := len(pieces) - 1; i >= 0; i-- {
			if r, _ := utf8.DecodeLastRuneInString(pieces[i].text); r != utf8.RuneError {
				return r
			}
		}
		return 0
	}
	// A word right after a span that had a space after it gets one again.
	spaceNext := false
	for _, tok := range dropSpanWords(htmlTokens(s)) {
		if !strings.HasPrefix(tok, "<") {
			t := html.UnescapeString(tok)
			if r, _ := utf8.DecodeRuneInString(t); spaceNext && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("(\"'@#", r)) {
				t = " " + t
			}
			spaceNext = false
			add(t, style)
			continue
		}
		name := strings.Trim(tok, "</>")
		closing := strings.HasPrefix(tok, "</")
		if n, ok := strings.CutPrefix(name, `span data-k="`); ok && !closing {
			if k, err := strconv.Atoi(strings.TrimSuffix(n, `"`)); err == nil && k >= 0 && k < len(spans) && !used[k] {
				used[k] = true
				if r := lastRune(); (spans[k].before || spaceNext) && r != 0 && !unicode.IsSpace(r) {
					add(" ", style)
				}
				add(spans[k].orig, style)
				spaceNext = spans[k].after
			}
			continue
		}
		for _, t := range fmtTags {
			if name == t.tag {
				if closing {
					style &^= t.style
				} else {
					style |= t.style
				}
			}
		}
	}
	for k, ok := range used {
		if !ok {
			add(" "+spans[k].orig, 0)
		}
	}
	// Markers hug their text, as WhatsApp wants them: the spaces around a
	// run go outside them.
	var b strings.Builder
	for _, p := range pieces {
		body := strings.TrimSpace(p.text)
		if p.style == 0 || body == "" {
			b.WriteString(p.text)
			continue
		}
		b.WriteString(p.text[:strings.Index(p.text, body)])
		for _, t := range fmtTags {
			if p.style&t.style != 0 {
				b.WriteString(t.marker)
			}
		}
		b.WriteString(body)
		for i := len(fmtTags) - 1; i >= 0; i-- {
			if p.style&fmtTags[i].style != 0 {
				b.WriteString(fmtTags[i].marker)
			}
		}
		b.WriteString(p.text[strings.Index(p.text, body)+len(body):])
	}
	return strings.TrimSpace(b.String())
}

// The dialog: what a chat's messages translate from and into, and whether
// they translate as they show. It opens from a message's Translate, before
// the chat's language is known, and from the chat's menu and info.

type translateDialog struct {
	chatID  string
	msg     *model.Message // to translate once it's done, or nil
	from    string         // a language, or translate.Auto
	guess   string         // the language the chat looks to be in, or ""
	auto    bool           // translate the chat's messages as they show
	picking string         // "from" or "to" while their list shows
	to      string
	was     chatTranslate // the chat's setting when it opened
}

// openTranslateDialog opens the dialog of a chat. A chat that doesn't
// translate yet detects each message's language; the language it looks to
// be in, guessed from m or its latest messages, downloads with it. The
// detector downloads at once (under a MB) when it isn't here: the user asked
// to translate.
func (u *UI) openTranslateDialog(chatID string, m *model.Message) {
	if !u.translationsOn() {
		return
	}
	was := u.chatTranslation(chatID)
	d := translateDialog{chatID: chatID, msg: m, from: was.from, auto: was.auto, to: u.translations.to, was: was}
	if was.from == "" {
		d.from = translate.Auto
		if m == nil {
			d.auto = true // turned on from the chat: that's what it's for
		}
	}
	u.dialog = dialogState{kind: dialogTranslate, translate: d}
	u.dialog.list.Axis = layout.Vertical
	if !translator.HasDetector() {
		translator.Download("", "")
	}
	u.guessTranslateFrom()
}

// guessTranslateFrom guesses the language of the dialog's chat.
func (u *UI) guessTranslateFrom() {
	d := &u.dialog.translate
	var b strings.Builder
	if d.msg != nil {
		b.WriteString(plainOf(translatableText(d.msg)))
	}
	if b.Len() < 40 {
		b.WriteString("\n" + u.chatText(d.chatID, ""))
	}
	if g := translator.Detect(b.String()); g.Best != "" && g.Best != d.to && translate.CanTranslate(g.Best, d.to) {
		d.guess = g.Best
	}
}

// translateFromOK reports whether the dialog's languages translate.
func (d *translateDialog) translateFromOK() bool {
	if d.from == translate.Auto {
		return translate.LanguageByCode(d.to) != nil
	}
	return d.from != "" && translate.CanTranslate(d.from, d.to)
}

func (u *UI) translatePanel(gtx C) D {
	dl, p := &u.dialog, u.pal
	d := &dl.translate
	if dl.isOpen() {
		if d.guess == "" && translator.HasDetector() {
			u.guessTranslateFrom()
		}
		u.translateDialogClicks(gtx)
	}
	w := min(gtx.Dp(460), gtx.Constraints.Max.X-gtx.Dp(32))
	maxH := gtx.Constraints.Max.Y - gtx.Dp(64)
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, maxH)}
	if d.picking != "" {
		return u.translateLangList(gtx, w)
	}
	can := d.translateFromOK()
	const private = "Messages are translated on this computer, with Firefox's translation models, and nothing you read is sent anywhere."
	var note string
	switch {
	case d.from == translate.Auto && !translator.HasDetector():
		note = "Finding out what language the chat is in…"
	case d.from == translate.Auto:
		note = "Each message's language is detected: a short one may stay as it is."
		if d.guess != "" {
			if n := translator.Need(d.guess, d.to); n > 0 {
				note += " " + langName(d.guess) + ", which the chat looks to be in, downloads once, from Mozilla: " + sizeLabel(n) + "."
			}
		}
		note += " Another language downloads when you translate a message in it. " + private
	case d.from == "":
		note = "Choose the language the chat's messages are in."
	case !can:
		note = langName(d.from) + " doesn't translate to " + langName(d.to) + ". Choose other languages."
	default:
		note = private
		if n := translator.Need(d.from, d.to); n > 0 {
			note += " It downloads once, from Mozilla: " + sizeLabel(n) + "."
		}
	}
	label := "Translate"
	if d.msg == nil {
		label = "Done"
	}
	row := func(key, title, value string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return clickable(gtx, u.btn(key), func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				r := record(gtx, func(gtx C) D {
					return layout.Inset{Left: 24, Right: 18, Top: 12, Bottom: 12}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx C) D {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(u.label(13.5, title, p.TextSecondary, labelOpts{maxLines: 1}).Layout),
									layout.Rigid(layout.Spacer{Height: 2}.Layout),
									layout.Rigid(u.label(16, value, p.Text, labelOpts{maxLines: 1}).Layout))
							}),
							layout.Rigid(iconW(icChevronRight, 22, p.TextSecondary)))
					})
				})
				if h := u.hover(gtx, u.btn(key)); h > 0 {
					fillRect(gtx, image.Rectangle{Max: r.size}, faded(p.PopupHover, h))
				}
				r.at(gtx, 0, 0)
				return D{Size: r.size}
			})
		})
	}
	return layout.Inset{Top: 24, Bottom: 24}.Layout(gtx, func(gtx C) D {
		pad := layout.Inset{Left: 24, Right: 24}
		children := []layout.FlexChild{
			layout.Rigid(func(gtx C) D {
				return pad.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconW(icTranslate, 24, p.Green)),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Flexed(1, u.label(19.5, "Translate messages", p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout))
				})
			}),
			layout.Rigid(layout.Spacer{Height: 10}.Layout),
			row("tr:from", "Translate from", langName(d.from)),
			row("tr:to", "Translate to", langName(d.to)),
			layout.Rigid(layout.Spacer{Height: 6}.Layout),
			layout.Rigid(func(gtx C) D {
				return pad.Layout(gtx, func(gtx C) D {
					return u.checkRow(gtx, "tr:auto", d.auto, "Translate this chat automatically",
						"Its messages are translated as they show, unless they're in "+langName(d.to)+" already.")
				})
			}),
			layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx C) D {
				return pad.Layout(gtx, func(gtx C) D {
					l := u.label(13.5, note, p.TextSecondary)
					l.MaxLines = 0
					return l.Layout(gtx)
				})
			}),
			layout.Rigid(layout.Spacer{Height: 24}.Layout),
		}
		btns := []layout.FlexChild{
			layout.Rigid(func(gtx C) D { return u.dialogButton(gtx, "tr:cancel", dialogButton{label: "Cancel"}) }),
		}
		if d.was.from != "" {
			btns = append([]layout.FlexChild{
				layout.Rigid(func(gtx C) D {
					return u.dialogButton(gtx, "tr:off", dialogButton{label: "Turn off", flat: true})
				}),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
			}, btns...)
		}
		btns = append(btns, layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Rigid(func(gtx C) D {
				return u.dialogButton(gtx, "tr:ok", dialogButton{label: label, primary: true, disabled: !can})
			}))
		children = append(children, layout.Rigid(func(gtx C) D {
			return pad.Layout(gtx, func(gtx C) D {
				return layout.E.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, btns...)
				})
			})
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

// translateDialogClicks runs what was clicked in the dialog.
func (u *UI) translateDialogClicks(gtx C) {
	d := &u.dialog.translate
	if d.picking != "" {
		if u.btn("tr:back").Clicked(gtx) {
			d.picking = ""
		}
		langs := fromChoices()
		if d.picking == "to" {
			langs = translate.Into
		}
		for _, l := range langs {
			if u.btn("lpick:tr:lang:" + l.Code).Clicked(gtx) {
				if d.picking == "from" {
					d.from = l.Code
				} else {
					d.to = l.Code
				}
				d.picking = ""
			}
		}
		return
	}
	if u.btn("tr:from").Clicked(gtx) {
		d.picking = "from"
		u.dialog.list.Position = layout.Position{}
	}
	if u.btn("tr:to").Clicked(gtx) {
		d.picking = "to"
		u.dialog.list.Position = layout.Position{}
	}
	if u.btn("tr:auto").Clicked(gtx) {
		d.auto = !d.auto
	}
	if u.btn("tr:cancel").Clicked(gtx) {
		u.closeDialog()
	}
	if u.btn("tr:off").Clicked(gtx) {
		u.closeDialog()
		u.setChatTranslation(d.chatID, chatTranslate{})
	}
	if u.btn("tr:ok").Clicked(gtx) && d.translateFromOK() {
		u.closeDialog()
		dd := *d
		if dd.to != u.translations.to {
			u.setTranslateTo(dd.to)
		}
		u.setChatTranslation(dd.chatID, chatTranslate{from: dd.from, auto: dd.auto})
		// What the dialog said downloads: the language, or the one the chat
		// looks to be in.
		get := dd.from
		if get == translate.Auto {
			get = dd.guess
		}
		if get != "" && translator.Need(get, dd.to) > 0 {
			translator.Download(get, dd.to)
		}
		if dd.msg != nil {
			u.translations.got[fileKey(dd.msg)] = nil
			delete(u.translations.original, fileKey(dd.msg))
			u.translateMessage(dd.msg)
		}
	}
}

// translateLangList is the dialog's list of languages to pick from.
func (u *UI) translateLangList(gtx C, w int) D {
	dl, p := &u.dialog, u.pal
	d := &dl.translate
	langs, title, cur := fromChoices(), "Translate from", d.from
	if d.picking == "to" {
		langs, title, cur = translate.Into, "Translate to", d.to
	}
	return layout.Inset{Top: 16, Bottom: 16}.Layout(gtx, func(gtx C) D {
		head := record(gtx, func(gtx C) D {
			return layout.Inset{Left: 12, Right: 24}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return u.iconButton(gtx, u.btn("tr:back"), icBack, 40, 24, p.TextSecondary)
					}),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Flexed(1, u.label(19.5, title, p.Text, labelOpts{weight: font.Medium, maxLines: 1}).Layout))
			})
		})
		lg := gtx
		lg.Constraints.Min.Y = 0
		lg.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-head.size.Y-gtx.Dp(8))
		list := record(lg, func(gtx C) D {
			return u.scrollList(gtx, &dl.list, len(langs), func(gtx C, i int) D {
				l := langs[i]
				return u.listPickRow(gtx, listPickItem{row: &model.ListRow{ID: "tr:lang:" + l.Code, Title: l.Name, Description: l.English}},
					"tr:lang:"+cur)
			})
		})
		head.at(gtx, 0, 0)
		list.at(gtx, 0, head.size.Y+gtx.Dp(8))
		return D{Size: image.Pt(w, head.size.Y+gtx.Dp(8)+list.size.Y)}
	})
}

// fromChoices are the languages to translate from: Detect language first.
func fromChoices() []translate.Language {
	return append([]translate.Language{{Code: translate.Auto, Name: "Detect language", English: "From each message"}}, translate.From...)
}

// checkRow is a check box with a title and a line under it.
func (u *UI) checkRow(gtx C, key string, on bool, title, sub string) D {
	p := u.pal
	return clickable(gtx, u.btn(key), func(gtx C) D {
		semantic.CheckBox.Add(gtx.Ops)
		semantic.SelectedOp(on).Add(gtx.Ops)
		semantic.LabelOp(title).Add(gtx.Ops)
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		box, col := icCheckBoxEmpty, p.TextSecondary
		if on {
			box, col = icCheckBox, p.Green
		}
		return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Start}.Layout(gtx,
				layout.Rigid(iconW(box, 24, col)),
				layout.Rigid(layout.Spacer{Width: 14}.Layout),
				layout.Flexed(1, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							l := u.label(15, title, p.Text)
							l.MaxLines = 0
							return l.Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Height: 2}.Layout),
						layout.Rigid(func(gtx C) D {
							l := u.label(13.5, sub, p.TextSecondary)
							l.MaxLines = 0
							return l.Layout(gtx)
						}))
				}),
			)
		})
	})
}

// translateChatSub says how a chat translates, for its info.
func (u *UI) translateChatSub(chatID string) string {
	c := u.chatTranslation(chatID)
	if c.from == "" {
		return "Off"
	}
	if c.from == translate.Auto {
		s := "Any language to " + langName(u.translations.to)
		if c.auto {
			s += ", automatically"
		}
		return s
	}
	s := langName(c.from) + " to " + langName(u.translations.to)
	if st := translator.Status(c.from, u.translations.to); st.Downloading {
		return s + " · Downloading " + percentOf(st.Done, st.Total)
	}
	if c.auto {
		s += ", automatically"
	}
	return s
}

// infoTranslateRow is the info panel's row of a chat's translations;
// nothing while they're off.
func (u *UI) infoTranslateRow(chatID string) layout.Widget {
	if !u.translationsOn() {
		return func(gtx C) D { return D{} }
	}
	return u.infoItem("translate", listItem{ic: icTranslate, title: "Translate messages", sub: u.translateChatSub(chatID)})
}

// Settings.

// translationRows is the Chats page's row of translations; none where
// translating doesn't run.
func (u *UI) translationRows() []settingRow {
	if translator == nil {
		return nil
	}
	sub := "Off"
	if u.translations.on {
		sub = "To " + langName(u.translations.to)
	}
	return []settingRow{{key: "translatesettings", ic: icTranslate, title: "Translations", sub: sub,
		trailing: icChevronRight, run: func() { u.openSettingsSub("translations") }}}
}

// translationSettings is the Translations page of the Chats settings.
func (u *UI) translationSettings() []settingsSection {
	if translator == nil {
		return nil
	}
	t, b := &u.translations, u.backend
	on := t.on
	toggle := settingsSection{rows: []settingRow{{key: prefTranslations, kind: setToggle, on: on, title: "Message translations",
		sub: "Translate a message from its menu, or every message of a chat from the chat's menu", run: func() {
			t.on = !on
			setPref(b, prefTranslations, !on)
			if on {
				translator.Cancel()
			}
			u.settings.stale = true
		}}}, note: "Messages are translated on this computer, and nothing is sent anywhere."}
	if !on {
		return []settingsSection{toggle}
	}
	out := []settingsSection{
		toggle,
		{title: "Language", rows: []settingRow{{key: "translateto", ic: icPublic, title: "Translate to", sub: langName(t.to),
			trailing: icChevronRight, run: func() { u.openSettingsSub("translateto") }}},
			note: "Each chat has the language its messages are in, in its menu and info."},
	}
	t.sizes = translator.Downloaded()
	codes := make([]string, 0, len(t.sizes))
	for c := range t.sizes {
		codes = append(codes, c)
	}
	slices.SortFunc(codes, func(a, b string) int { return strings.Compare(langName(a), langName(b)) })
	files := settingsSection{title: "Downloaded languages", note: "A translation uses a few hundred MB of memory while it runs, " +
		"and none a minute after. Deleting a language keeps the translations already made."}
	for _, c := range codes {
		files.rows = append(files.rows, settingRow{key: "translatelang:" + c, title: langName(c), sub: sizeLabel(t.sizes[c]) + " · Click to delete",
			run: func() { u.confirmRemoveLanguage(c) }})
	}
	if len(codes) == 0 {
		files.rows = append(files.rows, settingRow{key: "translatenone", title: "None yet",
			sub: "A language downloads when a chat first translates from it"})
	} else {
		files.rows = append(files.rows, settingRow{key: "translateclear", title: "Delete downloaded files",
			sub: sizeLabel(translator.Size()) + " on this computer", danger: true, run: func() {
				eng, notify := translator, u.images.invalidate
				go func() { // it waits for a translation to end
					_ = eng.Clear()
					if notify != nil {
						notify()
					}
				}()
				t.sizes = nil
				u.settings.stale = true
			}})
	}
	return append(out, files)
}

func (u *UI) confirmRemoveLanguage(code string) {
	u.confirm("Delete "+langName(code)+"?", "It downloads again when a chat translates from or to it.",
		dialogButton{label: "Delete", danger: true, run: func() {
			eng, notify := translator, u.images.invalidate
			go func() {
				_ = eng.Remove(code)
				if notify != nil {
					notify()
				}
			}()
			delete(u.translations.sizes, code)
			u.settings.stale = true
		}})
}

// translateToSettings is the Translate to page.
func (u *UI) translateToSettings() []settingsSection {
	t := &u.translations
	sec := settingsSection{note: "Messages translate into this language from the language of their chat."}
	for _, l := range translate.Into {
		sec.rows = append(sec.rows, settingRow{key: "translateto:" + l.Code, kind: setRadio, title: l.Name, sub: l.English,
			on: t.to == l.Code, run: func() {
				u.setTranslateTo(l.Code)
				u.settings.stale = true
			}})
	}
	return []settingsSection{sec}
}

// translatePageStale reports whether the open settings page shows
// downloads that have changed since.
func (u *UI) translatePageStale() bool {
	if u.settings.sub != "translations" || translator == nil || !u.translations.on {
		return false
	}
	return len(translator.Downloaded()) != len(u.translations.sizes)
}

// translateMeta is what the time of m's bubble starts with: "Translated",
// or "Translating…" while a translation asked for is on its way.
func (u *UI) translateMeta(m *model.Message) string {
	if !u.translationsOn() {
		return ""
	}
	if busy, pct := u.translating(m); busy {
		if pct != "" {
			return "Downloading " + pct
		}
		return "Translating…"
	}
	if u.translated(m) {
		return "Translated"
	}
	return ""
}

// demoTranslator is the engine of screenshots: everything downloaded, and
// translations it knows.
type demoTranslator struct{}

var demoTranslated = map[string]string{
	"Rapat hari ini ditunda sampai minggu depan karena bos lagi sakit.": "Today's meeting was postponed until next week because the boss is sick.",
	"Tolong *jangan* lupa beli telur di warung ya":                      "Please *don't* forget to buy eggs at the stall",
}

func (demoTranslator) Status(string, string) translate.Status { return translate.Status{Ready: true} }
func (demoTranslator) Need(string, string) int64              { return 0 }
func (demoTranslator) Download(string, string)                {}
func (demoTranslator) Cancel()                                {}
func (demoTranslator) Translate(_ context.Context, _, _ string, texts []string, _ bool) ([]string, error) {
	return texts, nil
}
func (demoTranslator) Detect(s string) translate.Guess {
	if strings.Contains(s, "Rapat") || strings.Contains(s, "jangan") {
		return translate.Guess{Best: "id", Scores: map[string]float32{"id": 0.9}}
	}
	return translate.Guess{Best: "en", Scores: map[string]float32{"en": 0.9}}
}
func (demoTranslator) HasDetector() bool            { return true }
func (demoTranslator) Downloaded() map[string]int64 { return map[string]int64{"id": 43_383_442} }
func (demoTranslator) Remove(string) error          { return nil }
func (demoTranslator) Size() int64                  { return 82 << 20 }
func (demoTranslator) Clear() error                 { return nil }
func (demoTranslator) SetNotify(func())             {}

// demoTranslations turns translations on for screenshots, and adds
// messages in Indonesian to the open chat: one translated, one shown as it
// came, and one translating.
func (u *UI) demoTranslations() {
	translator = demoTranslator{}
	u.translations.on = true
	c := u.selected
	if c == nil || len(u.msgs) == 0 {
		return
	}
	u.setChatTranslation(c.ID, chatTranslate{from: translate.Auto, auto: true})
	var from *model.Message
	for _, m := range u.msgs {
		if !m.FromMe && m.Kind == model.KindText && m.Media == model.MediaNone {
			from = m
		}
	}
	if from == nil {
		return
	}
	for i, s := range []string{"Rapat hari ini ditunda sampai minggu depan karena bos lagi sakit.", "Yakin lu?", "Tolong *jangan* lupa beli telur di warung ya"} {
		m := *from
		m.ID += "-tr" + itoa(i)
		m.Text = s
		m.Quote, m.Starred = nil, false
		k := fileKey(&m)
		switch i {
		case 0:
			u.translations.got[k] = &model.Translation{From: "id", To: u.translations.to, Of: textHash(s), Text: demoTranslated[s]}
		case 1:
			u.translations.got[k] = &model.Translation{From: "id", To: u.translations.to, Of: textHash(s)}
		case 2:
			u.translations.got[k] = nil
			u.translations.jobs[k] = &translateJob{msg: &m, src: s, of: textHash(s), from: "id", to: u.translations.to}
		}
		u.msgs = append(u.msgs, &m)
	}
	u.msgsVer++
	u.scrollMessages(layout.Position{})
}
