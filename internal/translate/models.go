package translate

import (
	"runtime"
	"slices"
	"strings"
)

//go:generate go run ./genmodels

// file is something that downloads, checked by its SHA-256.
type file struct {
	kind   string // model, lex, vocab, srcvocab, trgvocab; wasm or lid
	name   string
	url    string
	size   int64
	sha256 string
}

// pair is a model translating one language into another, one of them
// English: Firefox's, as models_gen.go lists them.
type pair struct {
	version string
	files   []file
}

// attachments is where Firefox's Remote Settings keep the files.
const attachments = "https://firefox-settings-attachments.cdn.mozilla.net/"

// engineWASM is Bergamot compiled to WebAssembly, as KSpaceer/gobergamot
// v0.1.0 builds it: standalone, its matrix products in WASM. Firefox's own
// build needs its JavaScript.
var engineWASM = file{kind: "wasm", name: "bergamot-translator-worker.wasm",
	url:  "https://raw.githubusercontent.com/KSpaceer/gobergamot/5b52e7891afc7ad79b92e4601edcc913248fcc5f/internal/wasm/bergamot-translator-worker.wasm",
	size: 5226684, sha256: "f739cb118be5d4813ffeb32497183682f00b0e50d5532d833a4e35aef3a717d7"}

// Supported reports whether translating runs here at a usable speed:
// wazero compiles WASM on amd64 and arm64, and only interprets it elsewhere.
func Supported() bool {
	return runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
}

// English is the language every pair has on one side.
const English = "en"

// Auto stands for a language detected in each text, for those who choose
// one: LanguageByCode doesn't know it, and nothing translates from it.
const Auto = "auto"

// Language is one that translates to or from English.
type Language struct {
	Code    string // Firefox's: "id", "zh-Hans"
	Name    string // in itself
	English string // in English
}

// names are the languages' names. Codes Firefox may add later fall back to
// themselves.
var names = map[string][2]string{
	"af": {"Afrikaans", "Afrikaans"}, "ar": {"العربية", "Arabic"}, "az": {"Azərbaycan", "Azerbaijani"},
	"be": {"Беларуская", "Belarusian"}, "bg": {"Български", "Bulgarian"}, "bn": {"বাংলা", "Bengali"},
	"bs": {"Bosanski", "Bosnian"}, "ca": {"Català", "Catalan"}, "cs": {"Čeština", "Czech"},
	"da": {"Dansk", "Danish"}, "de": {"Deutsch", "German"}, "el": {"Ελληνικά", "Greek"},
	"en": {"English", "English"}, "es": {"Español", "Spanish"}, "et": {"Eesti", "Estonian"},
	"eu": {"Euskara", "Basque"}, "fa": {"فارسی", "Persian"}, "fi": {"Suomi", "Finnish"},
	"fr": {"Français", "French"}, "gl": {"Galego", "Galician"}, "gu": {"ગુજરાતી", "Gujarati"},
	"he": {"עברית", "Hebrew"}, "hi": {"हिन्दी", "Hindi"}, "hr": {"Hrvatski", "Croatian"},
	"hu": {"Magyar", "Hungarian"}, "id": {"Bahasa Indonesia", "Indonesian"}, "is": {"Íslenska", "Icelandic"},
	"it": {"Italiano", "Italian"}, "ja": {"日本語", "Japanese"}, "kn": {"ಕನ್ನಡ", "Kannada"},
	"ko": {"한국어", "Korean"}, "lt": {"Lietuvių", "Lithuanian"}, "lv": {"Latviešu", "Latvian"},
	"ml": {"മലയാളം", "Malayalam"}, "mr": {"मराठी", "Marathi"}, "ms": {"Bahasa Melayu", "Malay"},
	"mt": {"Malti", "Maltese"}, "nb": {"Norsk bokmål", "Norwegian Bokmål"}, "nl": {"Nederlands", "Dutch"},
	"nn": {"Norsk nynorsk", "Norwegian Nynorsk"}, "pl": {"Polski", "Polish"}, "pt": {"Português", "Portuguese"},
	"ro": {"Română", "Romanian"}, "ru": {"Русский", "Russian"}, "sk": {"Slovenčina", "Slovak"},
	"sl": {"Slovenščina", "Slovenian"}, "sq": {"Shqip", "Albanian"}, "sr": {"Српски", "Serbian"},
	"sv": {"Svenska", "Swedish"}, "ta": {"தமிழ்", "Tamil"}, "te": {"తెలుగు", "Telugu"},
	"th": {"ไทย", "Thai"}, "tl": {"Tagalog", "Tagalog"}, "tr": {"Türkçe", "Turkish"},
	"ug": {"ئۇيغۇرچە", "Uyghur"}, "uk": {"Українська", "Ukrainian"}, "ur": {"اردو", "Urdu"},
	"vi": {"Tiếng Việt", "Vietnamese"}, "zh-Hans": {"简体中文", "Chinese (Simplified)"},
	"zh-Hant": {"繁體中文", "Chinese (Traditional)"},
}

// Languages are those to translate from (From) and into (Into), English
// included, by their English names.
var From, Into = languages(true), languages(false)

func languages(from bool) []Language {
	out := []Language{lang(English)}
	for p := range pairs {
		if f, ok := strings.CutSuffix(p, "-"+English); from && ok {
			out = append(out, lang(f))
		}
		if to, ok := strings.CutPrefix(p, English+"-"); !from && ok {
			out = append(out, lang(to))
		}
	}
	slices.SortFunc(out, func(a, b Language) int { return strings.Compare(a.English, b.English) })
	return out
}

func lang(code string) Language {
	n, ok := names[code]
	if !ok {
		n = [2]string{code, code}
	}
	return Language{Code: code, Name: n[0], English: n[1]}
}

// byCode is From and Into by code.
var byCode = func() map[string]*Language {
	m := map[string]*Language{}
	for _, l := range append(slices.Clip(From), Into...) {
		m[l.Code] = &l
	}
	return m
}()

// LanguageByCode returns a language, or nil for one that doesn't translate.
func LanguageByCode(code string) *Language { return byCode[code] }

// route is the pairs that translate from one language into another: one,
// or two through English. It's nil when they don't translate.
func route(from, to string) []string {
	if from == to {
		return nil
	}
	if from == English || to == English {
		p := from + "-" + to
		if _, ok := pairs[p]; ok {
			return []string{p}
		}
		return nil
	}
	a, b := from+"-"+English, English+"-"+to
	if _, ok := pairs[a]; !ok {
		return nil
	}
	if _, ok := pairs[b]; !ok {
		return nil
	}
	return []string{a, b}
}

// CanTranslate reports whether text in one language translates into another.
func CanTranslate(from, to string) bool { return route(from, to) != nil }
