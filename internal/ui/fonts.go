package ui

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"sync"
	"sync/atomic"

	"gioui.org/font"
	"gioui.org/font/opentype"
	fontapi "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/gomediumitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/chomosuke9/wazzapclients/internal/mapfile"
)

// Keep the patched faces distinct from any unpatched copies installed on
// the system. Gio loads system faces first and may select them on a tie.
const (
	arabicTypeface font.Typeface = "WazzapClients Tajawal"
	emojiTypeface  font.Typeface = "WazzapClients Emoji"
)

// Tajawal (github.com/googlefonts/tajawal, fonts/Tajawal-OFL.txt) is the
// default Arabic font across the app (Regular 400 for general text, Medium
// 500 for names and buttons, Bold 700 for headings). Its cmap iterator only
// advertises Arabic code points so English/Latin text keeps Segoe UI / Roboto.
var (
	//go:embed fonts/Tajawal-Regular.ttf
	tajawalRegular []byte
	//go:embed fonts/Tajawal-Medium.ttf
	tajawalMedium []byte
	//go:embed fonts/Tajawal-Bold.ttf
	tajawalBold []byte
)

// Roboto (github.com/googlefonts/roboto-3-classic, the static web fonts;
// fonts/Roboto-OFL.txt) draws the text where Segoe UI isn't installed, as
// on Linux, where WhatsApp Web's looks like it. Other scripts, and the
// symbols it lacks, still come from the system's fonts.
var (
	//go:embed fonts/Roboto-Regular.ttf
	robotoRegular []byte
	//go:embed fonts/Roboto-Medium.ttf
	robotoMedium []byte
	//go:embed fonts/Roboto-Bold.ttf
	robotoBold []byte
	//go:embed fonts/Roboto-Italic.ttf
	robotoItalic []byte
	//go:embed fonts/Roboto-BoldItalic.ttf
	robotoBoldItalic []byte
)

var (
	textFontsOnce sync.Once
	textFonts     []font.FontFace

	emojiLoad  sync.Mutex
	emojiFonts atomic.Pointer[emojiFontSet] // nil until LoadEmojiFont
)

// emojiFontSet is the loaded Noto Color Emoji: the faces the shapers use,
// and a copy of its own for shapeEmoji.
type emojiFontSet struct {
	faces []font.FontFace
	font  *fontapi.Font
}

// bundledFonts returns Tajawal (for Arabic), Roboto, the Go fonts (the last
// fallback) and, once it is loaded, the color emoji font. They are parsed
// once and shared by every shaper.
func bundledFonts() []font.FontFace {
	textFontsOnce.Do(func() {
		for _, ttf := range [][]byte{tajawalRegular, tajawalMedium, tajawalBold} {
			tajawalLineHeight(ttf)
			faces := parseInPlace(ttf)
			for i := range faces {
				faces[i].Font.Typeface = arabicTypeface
				f := faces[i].Face.(memFace).font
				f.Cmap = arabicOnlyCmap{f.Cmap}
			}
			textFonts = append(textFonts, faces...)
		}
		for _, ttf := range [][]byte{robotoRegular, robotoMedium, robotoBold, robotoItalic, robotoBoldItalic} {
			robotoLineHeight(ttf)
			textFonts = append(textFonts, parseInPlace(ttf)...)
		}
		for _, ttf := range [][]byte{goregular.TTF, gomedium.TTF, gobold.TTF, goitalic.TTF,
			gomediumitalic.TTF, gobolditalic.TTF, gomono.TTF, gomonobold.TTF} {
			textFonts = append(textFonts, parseInPlace(ttf)...)
		}
	})
	out := textFonts[:len(textFonts):len(textFonts)]
	if e := emojiFonts.Load(); e != nil {
		out = append(out, e.faces...)
	}
	return out[:len(out):len(out)]
}

// LoadEmojiFont loads Noto Color Emoji, the 2D emoji font, from the file
// at path. It isn't bundled (10.7 MB): the app downloads it into its data
// (Options.EmojiDir), and until then the system's emoji font draws, which
// on Windows is Segoe UI Emoji, in one color (Gio can't paint its COLR
// layers). The file is memory-mapped, so it stays out of the heap. Only
// the first load counts; shapers made after it use the font.
func LoadEmojiFont(path string) error {
	emojiLoad.Lock()
	defer emojiLoad.Unlock()
	if emojiFonts.Load() != nil {
		return nil
	}
	data, err := mapfile.Map(path)
	if err != nil {
		return err
	}
	narrowEmojiSpaces(data)
	set := &emojiFontSet{faces: parseInPlace(data)}
	if lds, err := ot.NewLoaders(ot.NewBytesReader(data)); err == nil && len(lds) > 0 {
		set.font, _ = fontapi.NewFont(lds[0])
	}
	if len(set.faces) == 0 || set.font == nil {
		return fmt.Errorf("%s: not a font", path)
	}
	for i := range set.faces {
		set.faces[i].Font.Typeface = emojiTypeface
		f := set.faces[i].Face.(memFace).font
		f.BitmapHook = emojiBitmap // the 3D and custom emoji styles
		f.Cmap = noKeycapCmap{f.Cmap}
	}
	set.font.BitmapHook = emojiBitmap
	emojiFonts.Store(set)
	return nil
}

// noKeycapCmap hides digits, # and * from the shapers. Noto Color
// Emoji has digits, # and * (keycaps' first parts), and comes right after
// Segoe UI in typeface, so where Segoe UI isn't installed every number was
// drawn with it, as wide picture glyphs. shapeEmoji's copy of the font
// keeps them, for the keycaps it draws.
type noKeycapCmap struct{ fontapi.Cmap }

func (c noKeycapCmap) Lookup(r rune) (fontapi.GID, bool) {
	if keycapBase(r) {
		return 0, false
	}
	return c.Cmap.Lookup(r)
}

func (c noKeycapCmap) Iter() fontapi.CmapIter { return &noKeycapIter{it: c.Cmap.Iter()} }

// noKeycapIter reads a character ahead: go-text's iterators move on in
// Char, not Next.
type noKeycapIter struct {
	it fontapi.CmapIter
	r  rune
	g  fontapi.GID
}

func (it *noKeycapIter) Next() bool {
	for it.it.Next() {
		if it.r, it.g = it.it.Char(); !keycapBase(it.r) {
			return true
		}
	}
	return false
}

func (it *noKeycapIter) Char() (rune, fontapi.GID) { return it.r, it.g }

// keycapBase reports whether r starts a keycap emoji (1️⃣, #️⃣, *️⃣). The
// font's space stays: the shaper keeps the emoji font for a space after an
// emoji (see narrowEmojiSpaces).
func keycapBase(r rune) bool { return r >= '0' && r <= '9' || r == '#' || r == '*' }

// memFace is a font parsed from bytes that stay in memory.
type memFace struct{ font *fontapi.Font }

func (f memFace) Face() *fontapi.Face { return fontapi.NewFace(f.font) }

// parseInPlace parses a font (or collection) whose tables stay in data,
// which is embedded in the binary or a mapped file. opentype.ParseCollection
// would copy every table to the heap: 10 MB for the emoji bitmaps alone.
// The patched go-text in third_party/typesetting reads a BytesReader in
// place.
func parseInPlace(data []byte) []font.FontFace {
	lds, err := ot.NewLoaders(ot.NewBytesReader(data))
	if err != nil {
		return nil
	}
	var out []font.FontFace
	for _, ld := range lds {
		ft, err := fontapi.NewFont(ld)
		if err != nil {
			continue
		}
		out = append(out, font.FontFace{Font: opentype.DescriptionToFont(ft.Describe()), Face: memFace{ft}})
	}
	return out
}

// arabicOnlyCmap advertises only Arabic code points in its coverage iterator
// so FontMap selects Tajawal for Arabic runs while leaving Latin, digits,
// punctuation and symbols to Segoe UI / Roboto. Lookup still delegates to
// the full cmap so spaces, ZWJ/ZWNJ and marks kept inside an Arabic run by
// go-text's segmenter resolve to Tajawal's own glyphs.
type arabicOnlyCmap struct{ fontapi.Cmap }

func (c arabicOnlyCmap) Iter() fontapi.CmapIter { return &arabicOnlyIter{it: c.Cmap.Iter()} }

type arabicOnlyIter struct {
	it fontapi.CmapIter
	r  rune
	g  fontapi.GID
}

func (it *arabicOnlyIter) Next() bool {
	for it.it.Next() {
		if it.r, it.g = it.it.Char(); isArabicFontRune(it.r) {
			return true
		}
	}
	return false
}

func (it *arabicOnlyIter) Char() (rune, fontapi.GID) { return it.r, it.g }

// isArabicFontRune reports whether r belongs to the Arabic Unicode blocks
// (letters, diacritics/tashkeel, tatweel, Arabic punctuation, Arabic-Indic
// digits and presentation forms).
func isArabicFontRune(r rune) bool {
	return (r >= 0x0600 && r <= 0x06FF) ||
		(r >= 0x0750 && r <= 0x077F) ||
		(r >= 0x0870 && r <= 0x08FF) ||
		(r >= 0xFB50 && r <= 0xFDFF) ||
		(r >= 0xFE70 && r <= 0xFEFE)
}

// tajawalLineHeight aligns Tajawal's hhea vertical metrics with Segoe UI's
// 1.33 em line height in place. Upstream Tajawal sets hhea ascender to 0.643 em
// with a 0.200 em line gap even though tall Arabic letters and diacritics
// reach ~1.0 em above the baseline, which clipped top diacritics on the first
// line and made Arabic lines shorter than English lines.
func tajawalLineHeight(data []byte) {
	const segoe = 1.33 // ascent and descent, in em
	head, ok1 := tableOffset(data, "head")
	hhea, ok2 := tableOffset(data, "hhea")
	if !ok1 || !ok2 || head+20 > len(data) || hhea+10 > len(data) {
		return
	}
	em := int(binary.BigEndian.Uint16(data[head+18:]))
	desc := int(int16(binary.BigEndian.Uint16(data[hhea+6:]))) // negative (-357)
	asc := int(float64(em)*segoe) + desc                       // 1330 - 357 = 973
	binary.BigEndian.PutUint16(data[hhea+4:], uint16(int16(asc)))
	binary.BigEndian.PutUint16(data[hhea+8:], 0) // clear lineGap
}

// robotoLineHeight makes a Roboto font's lines as tall as Segoe UI's
// (1.33 em instead of 1.17), in place, with the text in their middle as it
// was: the UI's sizes were measured with Segoe UI, and everything that
// stacks lines of text would be tighter with Roboto's own.
func robotoLineHeight(data []byte) {
	const segoe = 1.33 // ascent and descent, in em
	head, ok1 := tableOffset(data, "head")
	hhea, ok2 := tableOffset(data, "hhea")
	if !ok1 || !ok2 || head+20 > len(data) || hhea+8 > len(data) {
		return
	}
	em := int(binary.BigEndian.Uint16(data[head+18:]))
	asc, desc := data[hhea+4:], data[hhea+6:]
	up := int(int16(binary.BigEndian.Uint16(asc)))
	down := int(int16(binary.BigEndian.Uint16(desc))) // negative
	more := int(float64(em)*segoe) - (up - down)
	binary.BigEndian.PutUint16(asc, uint16(int16(up+more/2)))
	binary.BigEndian.PutUint16(desc, uint16(int16(down-(more-more/2))))
}

// narrowEmojiSpaces sets the advance of the emoji font's space glyphs to a
// normal word space, in place.
//
// The shaper never switches fonts for a space, so the space after an emoji
// is drawn with the emoji font, whose spaces are as wide as an emoji
// ("🎓    ASEAN"). Narrowing them fixes the gap. Patching the mapped bytes
// in place (rather than a copy) keeps the 10 MB font out of the heap: the
// mapping is copy-on-write, and only the touched page becomes private
// memory.
func narrowEmojiSpaces(data []byte) {
	head, ok1 := tableOffset(data, "head")
	hhea, ok2 := tableOffset(data, "hhea")
	hmtx, ok3 := tableOffset(data, "hmtx")
	cmap, ok4 := tableOffset(data, "cmap")
	if !ok1 || !ok2 || !ok3 || !ok4 || head+20 > len(data) || hhea+36 > len(data) {
		return
	}
	upem := binary.BigEndian.Uint16(data[head+18:])
	nMetrics := int(binary.BigEndian.Uint16(data[hhea+34:]))
	for _, r := range []rune{' ', ' '} {
		gid, ok := cmapLookup(data, cmap, r)
		if !ok || gid >= nMetrics {
			continue
		}
		if p := hmtx + 4*gid; p+2 <= len(data) {
			binary.BigEndian.PutUint16(data[p:], upem/4)
		}
	}
}

// tableOffset finds a table in an sfnt font's table directory.
func tableOffset(data []byte, tag string) (int, bool) {
	if len(data) < 12 {
		return 0, false
	}
	n := int(binary.BigEndian.Uint16(data[4:]))
	for i := 0; i < n; i++ {
		rec := 12 + 16*i
		if rec+16 > len(data) {
			break
		}
		if string(data[rec:rec+4]) == tag {
			return int(binary.BigEndian.Uint32(data[rec+8:])), true
		}
	}
	return 0, false
}

// cmapLookup maps a rune to a glyph ID using the font's Unicode cmap
// subtable (format 4 or 12).
func cmapLookup(data []byte, cmap int, r rune) (int, bool) {
	u16 := func(off int) int {
		if off < 0 || off+2 > len(data) {
			return 0
		}
		return int(binary.BigEndian.Uint16(data[off:]))
	}
	u32 := func(off int) int {
		if off < 0 || off+4 > len(data) {
			return 0
		}
		return int(binary.BigEndian.Uint32(data[off:]))
	}
	n := u16(cmap + 2)
	for i := 0; i < n; i++ {
		rec := cmap + 4 + 8*i
		if rec+8 > len(data) {
			break
		}
		platform, encoding := u16(rec), u16(rec+2)
		if platform != 0 && !(platform == 3 && (encoding == 1 || encoding == 10)) {
			continue
		}
		sub := cmap + u32(rec+4)
		if u16(sub) == 12 {
			groups := u32(sub + 12)
			for g := 0; g < groups; g++ {
				grp := sub + 16 + 12*g
				start, end := u32(grp), u32(grp+4)
				if int(r) >= start && int(r) <= end {
					return u32(grp+8) + int(r) - start, true
				}
			}
			continue
		}
		if u16(sub) != 4 {
			continue
		}
		segs := u16(sub+6) / 2
		ends, starts := sub+14, sub+16+2*segs
		deltas, ranges := starts+2*segs, starts+4*segs
		for s := 0; s < segs; s++ {
			if int(r) > u16(ends+2*s) || int(r) < u16(starts+2*s) {
				continue
			}
			delta, ro := u16(deltas+2*s), u16(ranges+2*s)
			if ro == 0 {
				return (int(r) + delta) & 0xffff, true
			}
			g := u16(ranges + 2*s + ro + 2*(int(r)-u16(starts+2*s)))
			if g == 0 {
				return 0, false
			}
			return (g + delta) & 0xffff, true
		}
	}
	return 0, false
}
