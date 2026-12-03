package translate

import (
	"os"
	"strings"
	"unicode"

	"github.com/slavabobik/fasttext/langid"
)

// kin are languages fastText tells apart worse than a chat needs: casual
// Indonesian comes out as Malay or Javanese as often as not. A language's
// score counts its kin's.
var kin = [][]string{
	{"id", "ms", "jv", "su", "min"},
	{"nb", "no", "nn", "da"},
	{"sr", "hr", "bs", "sh"},
	{"zh-Hans", "zh-Hant", "zh", "wuu", "yue"},
	{"fa", "ur"}, // Urdu is often written like Persian, and only one way here
}

// ourCode turns fastText's code into a translatable language's, or "".
func ourCode(c string) string {
	switch c {
	case "zh":
		return "zh-Hans"
	case "no":
		return "nb"
	}
	if LanguageByCode(c) != nil {
		return c
	}
	return ""
}

// detector loads the language identification model, once it's on disk.
func (e *Engine) detector() *langid.Detector {
	e.lidMu.Lock()
	defer e.lidMu.Unlock()
	if e.lid == nil {
		path := e.path(langID, "")
		if fi, err := os.Stat(path); err != nil || fi.Size() != langID.size {
			return nil
		}
		d, err := langid.Open(path)
		if err != nil {
			return nil
		}
		e.lid = d
	}
	return e.lid
}

// Guess is what language a text is in: Best, the likeliest that
// translates (or ""), Scores, how likely each is with its kin, out of 1, and
// Own, how likely each is alone. They're empty for a text without letters,
// or before the detector has downloaded.
type Guess struct {
	Best   string
	Scores map[string]float32
	Own    map[string]float32
}

// Score is how likely the text is in a language, with its kin.
func (g Guess) Score(code string) float32 { return g.Scores[code] }

// Likeliest is the likeliest language of those ok takes (every one, when
// it's nil), and its score with its kin. Kin tie: the likeliest alone wins,
// and then the first by code.
func (g Guess) Likeliest(ok func(code string) bool) (string, float32) {
	best, p := "", float32(0)
	for c, s := range g.Scores {
		if ok != nil && !ok(c) {
			continue
		}
		switch {
		case best == "", s > p,
			s == p && g.Own[c] > g.Own[best],
			s == p && g.Own[c] == g.Own[best] && c < best:
			best, p = c, s
		}
	}
	return best, p
}

// Detect says what language text is in.
func (e *Engine) Detect(text string) Guess {
	text = strings.Join(strings.Fields(text), " ")
	if !strings.ContainsFunc(text, unicode.IsLetter) {
		return Guess{}
	}
	d := e.detector()
	if d == nil {
		return Guess{}
	}
	top, err := d.DetectTop(text, 12, 0.01)
	if err != nil {
		return Guess{}
	}
	g := Guess{Scores: map[string]float32{}, Own: map[string]float32{}}
	for _, l := range top {
		if c := ourCode(l.Code); c != "" {
			g.Own[c] += l.Prob
		}
		group := []string{l.Code}
		for _, k := range kin {
			for _, c := range k {
				if c == l.Code || c == ourCode(l.Code) {
					group = k
				}
			}
		}
		for _, c := range group {
			if c = ourCode(c); c != "" {
				g.Scores[c] += l.Prob
			}
		}
	}
	// Casual Indonesian's top guess is often Javanese, which doesn't
	// translate: its kin do.
	g.Best, _ = g.Likeliest(nil)
	return g
}

// HasDetector reports whether the detector is on disk.
func (e *Engine) HasDetector() bool { return e.Need("", "") == 0 }
