// Package textdirection resolves the base direction of text paragraphs
// according to the Unicode Bidirectional Algorithm (UAX #9 rules P2-P3).
package textdirection

import (
	"strings"

	"gioui.org/io/system"
	"golang.org/x/text/unicode/bidi"
)

// ParagraphDirection returns the base direction of a paragraph inferred from
// its first strong directional character (UAX #9 rules P2-P3), skipping
// directional isolate scopes (LRI/RLI/FSI..PDI). If the paragraph has no
// strong directional character, fallback is returned.
func ParagraphDirection(text string, fallback system.TextDirection) system.TextDirection {
	var isolates int
	for _, r := range text {
		properties, _ := bidi.LookupRune(r)
		class := properties.Class()
		switch class {
		case bidi.LRI, bidi.RLI, bidi.FSI:
			isolates++
			continue
		case bidi.PDI:
			if isolates > 0 {
				isolates--
			}
			continue
		}
		if isolates > 0 {
			continue
		}
		switch class {
		case bidi.L:
			return system.LTR
		case bidi.R, bidi.AL:
			return system.RTL
		}
	}
	return fallback
}

// ForText returns locale with its Direction resolved from text's first strong
// directional character, keeping locale.Language intact and falling back to
// locale.Direction when text has no strong directional character.
func ForText(locale system.Locale, text string) system.Locale {
	locale.Direction = ParagraphDirection(text, locale.Direction)
	return locale
}

// LastParagraphDirection returns the base direction of the last non-empty
// paragraph in text (after the final '\n'), falling back to fallback.
func LastParagraphDirection(text string, fallback system.TextDirection) system.TextDirection {
	trimmed := strings.TrimRight(text, "\n")
	if i := strings.LastIndexByte(trimmed, '\n'); i >= 0 {
		trimmed = trimmed[i+1:]
	}
	return ParagraphDirection(trimmed, fallback)
}
