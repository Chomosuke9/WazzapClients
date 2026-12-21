package ui

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/font"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	fontapi "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype/tables"
	"golang.org/x/image/math/fixed"

	"github.com/chomosuke9/wazzapclients/internal/emojiset"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
	"github.com/chomosuke9/wazzapclients/internal/memtrim"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/offheap"
	"github.com/chomosuke9/wazzapclients/internal/photo"
	"github.com/chomosuke9/wazzapclients/internal/webpanim"
)

// Settings > Chats > Emoji style. No emojis are bundled: Noto's 2D font
// downloads once (LoadEmojiFont), and its animated and 3D emojis (the 3D
// font alone is 148 MB) a picture at a time, the first time each shows
// (internal/emojiset). The 2D one shows until then, and for good where the
// set has none.
//
//   - 3D replaces the font's pictures wherever text is drawn: the patched
//     go-text asks emojiBitmap (Font.BitmapHook) for each bitmap glyph.
//     Gio caches glyph pictures and the drawing of whole lines, so the UI
//     gets a new shaper when pictures arrive (refreshEmoji).
//   - Custom replaces them the same way, with the pictures of a pack the
//     user chose (emojiset's custom.go). Emojis it lacks show in 2D.
//   - 2D animated plays emojis' animations in the places the Animated
//     emojis page leaves on (emojiPlaces, prefEmojiStill). Labels draw
//     their emojis through one hook (hookLabel's, labelEmoji), so the
//     chat list, quotes and reactions say which place they are while they
//     draw (u.emojiIn); every other label is "Everywhere else". Message
//     text (styledtext's Bitmap hook), where a message full of emojis is
//     the heavy case, and the picker, a screenful of them, are most of
//     what animated emojis cost. The composer stays still: widget.Editor
//     paints its own text.

// prefEmojiStyle is an app preference (appPrefs): "" is 2D.
const prefEmojiStyle = "emoji_style"

type emojiStyleKind int32

const (
	emoji2D       emojiStyleKind = iota
	emojiAnimated                // 2D, animated where emojiStill allows
	emoji3D
	emojiCustom // a pack of the user's own
)

var emojiStyles = []struct {
	pref, title, sub string
}{
	emoji2D:       {"", "2D", "Noto Color Emoji"},
	emojiAnimated: {"2d_anim", "2D animated", "Emojis play their animations, where you choose"},
	emoji3D:       {"3d", "3D", "Noto's 3D emojis"},
	emojiCustom:   {"custom", "Custom", "Your own emoji pack"},
}

// prefOutsideMessages was the style "2D, animated outside messages":
// 2D animated with message text, quotes and the picker still.
const prefOutsideMessages = "2d_anim_alone"

var outsideMessages = []emojiPlace{emojiText, emojiQuotes, emojiPanel}

// prefEmojiStill is an app preference: the places (emojiPlaces' prefs,
// comma separated) where 2D animated emojis stay still. "" animates all.
const prefEmojiStill = "emoji_still"

// emojiPlace is a part of the UI the Animated emojis page has a switch
// for. emojiAnywhere is none: a hook's own place.
type emojiPlace uint8

const (
	emojiAnywhere emojiPlace = iota
	emojiText
	emojiAlone
	emojiQuotes
	emojiReactions
	emojiList
	emojiPanel
	emojiOther
)

var emojiPlaces = []struct {
	place            emojiPlace
	pref, title, sub string
}{
	{emojiText, "text", "Message text", "Emojis in the text of messages"},
	{emojiAlone, "alone", "Big emojis", "A message of one to three emojis alone"},
	{emojiQuotes, "quotes", "Quoted messages", "Replies' quotes, and the message you're replying to"},
	{emojiReactions, "reactions", "Reactions", "Under messages, in the reaction bar and in who reacted"},
	{emojiList, "list", "Chat list", "Chat names and last messages"},
	{emojiPanel, "picker", "Emoji panel", "The emojis you pick from"},
	{emojiOther, "other", "Everywhere else", "Names, headers, info panels and the rest"},
}

// emojiStill has a bit (1<<place) for each place where emojis stay
// still. Only the UI goroutine touches it.
var emojiStill uint16

func parseEmojiStill(v string) uint16 {
	var m uint16
	for _, f := range strings.Split(v, ",") {
		for _, p := range emojiPlaces {
			if p.pref == f {
				m |= 1 << p.place
			}
		}
	}
	return m
}

func formatEmojiStill(m uint16) string {
	var fs []string
	for _, p := range emojiPlaces {
		if m&(1<<p.place) != 0 {
			fs = append(fs, p.pref)
		}
	}
	return strings.Join(fs, ",")
}

// emojiStyleNow is the chosen style. The bitmap hook reads it from any
// goroutine; only the UI goroutine sets it.
var emojiStyleNow atomic.Int32

func emojiStyle() emojiStyleKind { return emojiStyleKind(emojiStyleNow.Load()) }

// pictures is the set whose pictures stand for the font's in style k, or 0.
func (k emojiStyleKind) pictures() emojiset.Kind {
	switch k {
	case emoji3D:
		return emojiset.ThreeD
	case emojiCustom:
		return emojiset.CustomPack
	}
	return 0
}

// emojiStore keeps the downloaded pictures. Run sets it (Options.EmojiDir);
// it is nil in tests and screenshots, where nothing downloads and every
// style draws 2D.
var emojiStore *emojiset.Store

func readEmojiStyle(b model.Backend) emojiStyleKind {
	if b != nil {
		v := b.Pref(prefEmojiStyle)
		if v == prefOutsideMessages {
			return emojiAnimated
		}
		for i, s := range emojiStyles {
			if s.pref == v {
				return emojiStyleKind(i)
			}
		}
	}
	return emoji2D
}

func (u *UI) loadEmojiStyle() {
	if emojiPreview >= 0 {
		return
	}
	b := u.backend
	if b != nil && b.Pref(prefEmojiStyle) == prefOutsideMessages {
		// The old style becomes 2D animated with those places still.
		var m uint16
		for _, p := range outsideMessages {
			m |= 1 << p
		}
		b.SetPref(prefEmojiStill, formatEmojiStill(m))
		b.SetPref(prefEmojiStyle, emojiStyles[emojiAnimated].pref)
	}
	emojiStyleNow.Store(int32(readEmojiStyle(b)))
	emojiStill = 0
	if b != nil {
		emojiStill = parseEmojiStill(b.Pref(prefEmojiStill))
	}
}

// emojiPreview is the style PreviewEmojis set, or -1.
var emojiPreview emojiStyleKind = -1

// PreviewEmojis makes every UI draw emojis in style (a value of the Emoji
// style preference: "2d_anim", "3d" or "custom", or "2d_anim_alone" for 2D animated
// outside message text, quotes and the picker) from the pictures already
// in dir, which is laid out as the app keeps them (<data>/emoji),
// downloading none. For cmd/screenshot.
func PreviewEmojis(dir, style string) error {
	k, still := emojiStyleKind(-1), uint16(0)
	if style == prefOutsideMessages {
		k = emojiAnimated
		for _, p := range outsideMessages {
			still |= 1 << p
		}
	}
	for i, s := range emojiStyles {
		if s.pref == style {
			k = emojiStyleKind(i)
		}
	}
	if k < 0 {
		return fmt.Errorf("no emoji style %q", style)
	}
	st := emojiset.New(dir)
	st.Fetch = func(string) ([]byte, int, error) { return nil, 0, errors.New("previews download nothing") }
	emojiStore = st
	emojiPreview = k
	emojiStyleNow.Store(int32(k))
	emojiStill = still
	return nil
}

func (u *UI) setEmojiStyle(k emojiStyleKind) {
	u.backend.SetPref(prefEmojiStyle, emojiStyles[k].pref)
	emojiStyleNow.Store(int32(k))
}

// setEmojiStill makes emojis in place play (on) or stay still.
func (u *UI) setEmojiStill(place emojiPlace, on bool) {
	if on {
		emojiStill &^= 1 << place
	} else {
		emojiStill |= 1 << place
	}
	u.backend.SetPref(prefEmojiStill, formatEmojiStill(emojiStill))
}

var (
	emojiNamesMu sync.Mutex
	emojiNames   map[fontapi.GID]string
)

// emojiGlyphName returns the Noto file name (emojiset.Name) of the emoji
// font's glyph gid, or "" (also before the font loads). The font's cmap
// names its single code point glyphs and its ligatures (GSUB) the
// sequences, such as skin tones, ZWJ families and flags.
func emojiGlyphName(gid fontapi.GID) string {
	emojiNamesMu.Lock()
	defer emojiNamesMu.Unlock()
	if emojiNames == nil {
		f := loadEmojiFont()
		if f == nil {
			return ""
		}
		emojiNames = buildEmojiNames(f)
	}
	return emojiNames[gid]
}

// allEmojiNames lists the Noto file names of every emoji in the font, or
// nil before it loads.
func allEmojiNames() []string {
	emojiGlyphName(0)
	emojiNamesMu.Lock()
	defer emojiNamesMu.Unlock()
	seen := make(map[string]bool, len(emojiNames))
	out := make([]string, 0, len(emojiNames))
	for _, n := range emojiNames {
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// emojiBatch is how many downloads the last "Download all" started with.
var emojiBatch int

// downloadAllEmojis queues every picture of the chosen style and returns
// how many it queued.
func downloadAllEmojis() int {
	if emojiStore == nil {
		return 0
	}
	names := allEmojiNames()
	n := 0
	switch emojiStyle() {
	case emoji3D:
		n = emojiStore.Prefetch(emojiset.ThreeD, names)
	case emojiAnimated:
		n = emojiStore.Prefetch(emojiset.Animated, names)
	}
	emojiBatch = n
	return n
}

func buildEmojiNames(f *fontapi.Font) map[fontapi.GID]string {
	single := map[fontapi.GID]rune{}
	it := f.Cmap.Iter()
	for it.Next() {
		r, g := it.Char()
		if old, ok := single[g]; !ok || r < old {
			single[g] = r
		}
	}
	seqs := map[fontapi.GID][]rune{}
	known := emojiTableNames()
	for _, lk := range f.GSUB.Lookups {
		for _, st := range lk.Subtables {
			lig, ok := st.(tables.LigatureSubs)
			if !ok {
				continue
			}
			var firsts []tables.GlyphID
			switch c := lig.Coverage.(type) {
			case tables.Coverage1:
				firsts = c.Glyphs
			case tables.Coverage2:
				for _, r := range c.Ranges {
					for g := r.StartGlyphID; g <= r.EndGlyphID && g >= r.StartGlyphID; g++ {
						firsts = append(firsts, g)
					}
				}
			}
			for i, set := range lig.LigatureSets {
				if i >= len(firsts) {
					break
				}
				for _, l := range set.Ligatures {
					seq := seqOf(single, seqs, fontapi.GID(firsts[i]))
					for _, c := range l.ComponentGlyphIDs {
						seq = append(seq, seqOf(single, seqs, fontapi.GID(c))...)
					}
					g := fontapi.GID(l.LigatureGlyph)
					if old, ok := seqs[g]; !ok || betterSeq(seq, old, known) {
						seqs[g] = seq
					}
				}
			}
		}
	}
	names := make(map[fontapi.GID]string, len(single)+len(seqs))
	for g, r := range single {
		if r >= 0x80 { // digits, # and *: keycaps' parts, not pictures
			names[g] = emojiset.Name([]rune{r})
		}
	}
	for g, seq := range seqs {
		names[g] = emojiset.Name(seq)
	}
	return names
}

// emojiTableNames has the names of the picker's emojis (no skin tones).
func emojiTableNames() map[string]bool {
	m := map[string]bool{}
	for line := range strings.Lines(emojiTable) {
		ch, _, _ := strings.Cut(line, "\t")
		m[emojiset.Name([]rune(ch))] = true
	}
	return m
}

// betterSeq reports whether a is rather the emoji of a glyph than b, both
// sequences the font draws with it. Most joined emojis also have one in
// reverse ("💻 man" for 👨‍💻), and places without a flag of their own share
// their country's.
func betterSeq(a, b []rune, known map[string]bool) bool {
	ra, rb := seqRank(a, known), seqRank(b, known)
	if ra != rb {
		return ra < rb
	}
	return slices.Compare(a, b) < 0
}

// seqRank is lower the likelier seq is an emoji's own sequence.
func seqRank(seq []rune, known map[string]bool) int {
	rank := 0
	var plain []rune
	for i, r := range seq {
		switch {
		case r < 0x1f3fb || r > 0x1f3ff:
			plain = append(plain, r)
		case i > 0 && seq[i-1] == 0x200d:
			rank |= 8 // a skin tone belongs to what's before it
		}
	}
	if !known[emojiset.Name(plain)] {
		rank |= 4
	}
	if len(seq) > 1 && slices.Contains([]rune{0x2194, 0x2195, 0x27a1, 0x2640, 0x2642}, seq[0]) {
		rank |= 2 // which way, or whose: never first
	}
	if len(seq) == 2 && sharedFlags[emojiset.Name(seq)] {
		rank |= 1
	}
	return rank
}

// sharedFlags are the places that fly another country's flag: Bouvet
// Island, Svalbard, Clipperton Island, Saint Martin, Diego Garcia, Ceuta
// and Melilla, Heard Island and the US Outlying Islands.
var sharedFlags = map[string]bool{
	"1f1e7_1f1fb": true, "1f1f8_1f1ef": true, "1f1e8_1f1f5": true, "1f1f2_1f1eb": true,
	"1f1e9_1f1ec": true, "1f1ea_1f1e6": true, "1f1ed_1f1f2": true, "1f1fa_1f1f2": true,
}

func seqOf(single map[fontapi.GID]rune, seqs map[fontapi.GID][]rune, g fontapi.GID) []rune {
	if s, ok := seqs[g]; ok {
		return append([]rune(nil), s...)
	}
	if r, ok := single[g]; ok {
		return []rune{r}
	}
	return nil
}

// emojiBitmap is the emoji font's BitmapHook: in the 3D style, the
// downloaded picture of a glyph, which it downloads when it hasn't yet, and
// in the custom one the pack's.
func emojiBitmap(gid fontapi.GID) ([]byte, bool) {
	kind := emojiStyle().pictures()
	if kind == 0 || emojiStore == nil {
		return nil, false
	}
	b := emojiStore.Read(kind, emojiGlyphName(gid))
	return b, b != nil
}

// emojiView is what the UI drew emojis with last: the style, the
// store's pictures and the shaper's face of the emoji font.
type emojiView struct {
	style  emojiStyleKind
	gen    uint64
	at     time.Time // when the shaper was made
	shaper *text.Shaper
	face   int // the emoji font's index in shaper's faces, or -1
}

// refreshEmoji gives the UI a new shaper when the emojis it draws have
// changed: the 2D font loaded, the style, or (in 3D and custom) the
// pictures that came or went. Gio's shaper caches glyph pictures, and whole lines of them, for good. Pictures
// arriving one by one swap the shaper at most once a second.
func (u *UI) refreshEmoji(gtx C) {
	v := &u.emojiView
	style := emojiStyle()
	var gen uint64
	if emojiStore != nil {
		gen = emojiStore.Gen()
	}
	redraw := false
	if loadEmojiFont() == nil && emojiStore != nil {
		// The 2D font arrived (FontPath downloads it until then).
		if p := emojiStore.FontPath(); p != "" && LoadEmojiFont(p) == nil {
			redraw = true
			jumbos.m = nil // splitEmojis found no emojis without it
		}
	}
	switch {
	case v.shaper == nil:
		v.style, v.gen, v.at = style, gen, gtx.Now
	case style != v.style:
		redraw = style.pictures() != 0 || v.style.pictures() != 0
		v.style, v.gen = style, gen
	case style.pictures() != 0 && gen != v.gen:
		if wait := v.at.Add(time.Second); gtx.Now.Before(wait) {
			gtx.Execute(op.InvalidateCmd{At: wait})
			break
		}
		redraw = true
		v.gen = gen
	default:
		v.gen = gen
	}
	if redraw {
		v.at = gtx.Now
		u.th.Shaper = newShaper()
		u.emojiImgs.clearAll()
	}
	if v.shaper != u.th.Shaper {
		v.shaper = u.th.Shaper
		v.face = emojiFaceIndex(u.th.Shaper)
	}
}

// emojiFaceIndex finds the index the shaper gives the emoji font, which
// is part of its glyphs' IDs.
func emojiFaceIndex(sh *text.Shaper) int {
	sh.LayoutString(text.Parameters{Font: font.Font{Typeface: typeface}, PxPerEm: fixed.I(20), MaxWidth: 1000}, "😀")
	face := -1
	for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
		if face < 0 {
			face = int(uint64(g.ID) >> 48) // see text.newGlyphID
		}
	}
	return face
}

// glyphEmoji returns the Noto name of an emoji glyph drawn with the
// UI's shaper, or "".
func (u *UI) glyphEmoji(g text.Glyph) string {
	// Before the font loads, face is the system emoji font's.
	if loadEmojiFont() == nil || u.emojiView.face < 0 || int(uint64(g.ID)>>48) != u.emojiView.face {
		return ""
	}
	return emojiGlyphName(fontapi.GID(uint64(g.ID) & (1<<32 - 1)))
}

// animateIn reports whether emojis in place play their animations.
func animateIn(place emojiPlace) bool {
	return emojiStyle() == emojiAnimated && emojiStill&(1<<place) == 0 && emojiStore != nil && perf.autoplay != "never"
}

// emojiIn makes the emojis labels and message text draw until the
// returned func runs count as place's: defer u.emojiIn(emojiList)().
func (u *UI) emojiIn(place emojiPlace) func() {
	prev := u.emojiPlace
	u.emojiPlace = place
	return func() { u.emojiPlace = prev }
}

// placeOr is the place u.emojiIn set, or def.
func (u *UI) placeOr(def emojiPlace) emojiPlace {
	if u.emojiPlace != emojiAnywhere {
		return u.emojiPlace
	}
	return def
}

// textEmoji draws an emoji glyph of message text (styledtext's Bitmap
// hook), and labelEmoji one of a label (hookLabel's), with drawEmojiGlyph.
func (u *UI) textEmoji(gtx C, g text.Glyph, r image.Rectangle) bool {
	return u.drawEmojiGlyph(gtx, g, r, animateIn(u.placeOr(emojiText)))
}

func (u *UI) labelEmoji(gtx C, g text.Glyph, r image.Rectangle) bool {
	return u.drawEmojiGlyph(gtx, g, r, animateIn(u.placeOr(emojiOther)))
}

// drawEmojiGlyph draws an emoji glyph in place of its picture at r:
// animated when animate is set and the animation is ready, else the still
// picture from u.emojiImgs, decoded at the size it shows at. It reports
// false to leave the glyph to the font.
//
// Gio's shaper would decode each emoji, at each text size, at the font's
// full 136x128 (70 KB) and keep up to 1000 of them for good, each drawn
// from a mipmapped texture of that size: a message of a few hundred
// different emojis held tens of MB after it was deleted. u.emojiImgs is
// bounded by bytes, and an emoji 30 pixels high takes about 4 KB there.
func (u *UI) drawEmojiGlyph(gtx C, g text.Glyph, r image.Rectangle, animate bool) bool {
	name := u.glyphEmoji(g)
	if name == "" {
		return false
	}
	// The still picture is asked for every frame, even while the
	// animation shows: it stays cached, ready the moment the animation
	// stops (its sheet let go, the budget spent, the app at rest). Asked
	// for only then, it was loading, and the emoji blank, a frame or more:
	// the animated emojis of a chat's name flickered out.
	side := max(r.Dx(), r.Dy())
	gid := fontapi.GID(uint64(g.ID) & (1<<32 - 1))
	e := u.emojiImgs.get(u.textEmojiKey(name, side), side, func() []byte { return glyphPNG(gid) })
	if animate {
		// The font's pictures are 136x128 with the emoji 128 high; the
		// animations are squares.
		aside := r.Dy()
		at := image.Pt(r.Min.X+(r.Dx()-aside)/2, r.Min.Y)
		if u.drawEmojiAnim(gtx, name, aside, at) {
			return true
		}
	}
	switch e.state {
	case imgMissing:
		return false
	case imgLoading:
		return true // blank for a frame or two, as in the picker
	}
	paintCover(gtx, e.op, e.size, r)
	return true
}

// textEmojiKey returns the u.emojiImgs key of emoji name side pixels
// across, made once rather than every frame.
func (u *UI) textEmojiKey(name string, side int) string {
	k := emojiAnimKey{name, side}
	if s, ok := u.emojiKeys[k]; ok {
		return s
	}
	if u.emojiKeys == nil || len(u.emojiKeys) >= 4096 {
		u.emojiKeys = map[emojiAnimKey]string{}
	}
	s := "text:" + name + ":" + strconv.Itoa(side)
	u.emojiKeys[k] = s
	return s
}

// Animated emojis are decoded once, every frame scaled down to the size
// they show at, and played from memory while they show: a 512x512 frame
// takes about 6 ms to decode. The frames of all of them together are kept
// under perf.emojiAnims (Settings > Performance > Advanced), and at most
// perf.emojiDec decode at once; those not drawn for emojiAnimKeep go.
// They play at most perf.emojiFPS frames a second.
//
// An animation's frames are cells of one picture (its sheet), drawn a cell
// at a time. Gio uploads each image to a GPU texture of its own (with
// mipmaps) and frees it after a frame without it, so an image per frame
// made a texture, and freed one, every time a frame changed: thousands a
// second for a message full of emojis, which grew the graphics driver's
// memory by gigabytes. The sheet is uploaded once and stays while it shows.
//
// Sheets are outside the Go heap (offheap): in it, the GC's target let the
// heap grow by as much again (twice as much at a target of 200) before it
// collected, and with 64 MB of sheets the app went past 600 MB. They are
// freed by the first GC after the UI and Gio let go of them.
//
// A decoded sheet is also kept on disk (emojiset's sheets), so an emoji
// seen before at that size reads it there in a millisecond or so instead of
// decoding about 50 frames again (a quarter of a second of a core and about
// 90 MB of garbage); a read doesn't wait for a decoder.
const (
	emojiAnimKeep = 3 * time.Second
	emojiSheetMax = 4096 // pixels across or down a sheet
)

type emojiAnimKey struct {
	name string
	side int
}

type emojiAnim struct {
	// Set once by the decoding goroutine (under emojiAnims.mu), then
	// read-only.
	sheet  *image.RGBA // the frames, side pixels square, cols to a row
	cols   int
	delays []time.Duration
	total  time.Duration
	failed bool

	op   paint.ImageOp // the sheet's, made on the UI goroutine when it first shows
	used time.Time
	cost int
}

// cell is where frame i is on the sheet of an animation side pixels square.
func (a *emojiAnim) cell(i, side int) image.Point {
	return image.Pt(i%a.cols*side, i/a.cols*side)
}

type emojiAnims struct {
	mu       sync.Mutex
	m        map[emojiAnimKey]*emojiAnim
	held     int // bytes of the entries' sheets, reserved as decoding starts
	decoding int
	start    time.Time // every animation plays on this clock
	next     time.Time // the next frame any of this frame's anims needs

	dropped  int       // bytes of sheets let go since the last trim
	lastTrim time.Time // see endFrame
	scale    float32   // the text scale (PxPerSp) the sheets were drawn at
}

// setScale lets go of every decoded sheet when the window's text scale
// changed (the zoom, or Windows' display scale): emojis are drawn at other
// sizes now, and the old sheets would hold the budget for emojiAnimKeep.
// Those still decoding go as usual, which keeps held right.
func (as *emojiAnims) setScale(s float32) {
	if s == as.scale {
		return
	}
	first := as.scale == 0
	as.scale = s
	if first {
		return
	}
	as.mu.Lock()
	defer as.mu.Unlock()
	for k, a := range as.m {
		if a.sheet != nil {
			as.held -= a.cost
			as.dropped += a.cost
			delete(as.m, k)
		}
	}
}

// emojiTrimAfter is how many bytes of sheets endFrame lets go before it
// gives memory back to the system, at most once per emojiTrimEvery.
const (
	emojiTrimAfter = 8 << 20
	emojiTrimEvery = 10 * time.Second
)

// trimMemory gives memory back to the system, trimDelay after endFrame
// asks: until Gio's next frame its texture cache, and the last frame's
// ops, still hold the sheets let go. Tests replace both.
var (
	trimMemory = memtrim.Trim
	trimDelay  = time.Second
)

// drawEmojiAnim draws the animation of emoji name, side pixels square, at
// at. It reports false (the caller draws the still picture) until the
// animation is downloaded and decoded, when the set has none, or when the
// budget is spent.
func (u *UI) drawEmojiAnim(gtx C, name string, side int, at image.Point) bool {
	if side <= 0 || u.rest.on || !emojiStore.Ready(emojiset.Animated, name) {
		return false
	}
	u.liveDraws++
	as := &u.emojiAnims
	k := emojiAnimKey{name, side}
	as.mu.Lock()
	a := as.m[k]
	if a == nil {
		cost := emojiAnimCost(side)
		// A sheet on disk reads in a millisecond or so: it doesn't wait
		// for a decoder.
		cached := emojiStore.HasSheet(name, side)
		if (!cached && as.decoding >= perf.emojiDec) || as.held+cost > perf.emojiAnims {
			as.mu.Unlock()
			return false
		}
		if as.m == nil {
			as.m = map[emojiAnimKey]*emojiAnim{}
			as.start = gtx.Now
		}
		a = &emojiAnim{cost: cost}
		as.m[k] = a
		as.held += cost
		if !cached {
			as.decoding++
		}
		sheetWrites.Add(1)
		go as.decode(emojiStore, k, a, cached, u.emojiImgs.invalidate)
	}
	a.used = gtx.Now
	sheet, delays, total := a.sheet, a.delays, a.total
	as.mu.Unlock()
	if sheet == nil {
		return false
	}
	// Every animation moves on the same ticks, perf.emojiFPS a second:
	// each on its own frame times, many of them would ask for a frame of
	// the whole window almost every time the display refreshes.
	tick := time.Second / time.Duration(perf.emojiFPS)
	el := gtx.Now.Sub(as.start).Truncate(tick)
	t := el % total
	i := 0
	for ; i < len(delays)-1 && t >= delays[i]; i++ {
		t -= delays[i]
	}
	// The next frame shows from the first tick after this one ends.
	change := el + delays[i] - t
	if next := as.start.Add((change + tick - 1) / tick * tick); as.next.IsZero() || next.Before(as.next) {
		as.next = next
	}
	if a.op == (paint.ImageOp{}) {
		a.op = paint.NewImageOp(sheet)
		// Drawn pixel for pixel, a sheet needs no mipmaps, which made
		// its GPU copy (in system memory with integrated graphics) a
		// third bigger.
		a.op.Filter = paint.FilterNearest
	}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: image.Pt(side, side)}.Push(gtx.Ops).Pop()
	defer op.Offset(a.cell(i, side).Mul(-1)).Push(gtx.Ops).Pop()
	a.op.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	return true
}

// emojiAnimCost is what the sheet of an animation side pixels square is
// expected to take (Noto's have about 50 frames: 8 by 8 cells).
func emojiAnimCost(side int) int { return 64 * side * side * 4 }

// sheetGrid returns how many columns and rows of cells side pixels square
// a sheet of n frames has, or 0, 0 when it would be too big.
func sheetGrid(n, side int) (cols, rows int) {
	cols = int(math.Ceil(math.Sqrt(float64(n))))
	rows = (n + cols - 1) / cols
	if n <= 0 || cols*side > emojiSheetMax || rows*side > emojiSheetMax {
		return 0, 0
	}
	return cols, rows
}

// sheetWrites counts the decodes that may still write a sheet to disk.
// Tests wait for them before their folder goes.
var sheetWrites sync.WaitGroup

// decode reads a's sheet from st when it's cached there (emojiset's
// sheets), and otherwise decodes it and keeps it there for next time.
func (as *emojiAnims) decode(st *emojiset.Store, k emojiAnimKey, a *emojiAnim, cached bool, invalidate func()) {
	defer sheetWrites.Done()
	var sh emojiset.Sheet
	ok := cached
	if cached {
		sh, ok = st.ReadSheet(k.name, k.side)
	}
	if !ok {
		// A damaged sheet decodes without waiting for a decoder.
		sh = decodeSheet(st, k)
	}
	sheet, cols, delays := sh.Image, sh.Cols, sh.Delays
	var total time.Duration
	for _, d := range delays {
		total += d
	}
	as.mu.Lock()
	if !cached {
		as.decoding--
	}
	if sheet == nil {
		a.failed = true // stays, so it isn't decoded again
		as.held -= a.cost
		a.cost = 0
	} else {
		a.sheet, a.cols, a.delays, a.total = sheet, cols, delays, total
		cost := len(sheet.Pix)
		as.held += cost - a.cost
		a.cost = cost
	}
	as.mu.Unlock()
	if invalidate != nil {
		invalidate()
	}
	if sheet != nil && !ok {
		st.WriteSheet(k.name, sh)
	}
}

// decodeSheet decodes the animation of k.name into a sheet of its frames
// k.side pixels square, or returns one without an Image.
func decodeSheet(st *emojiset.Store, k emojiAnimKey) emojiset.Sheet {
	an, err := webpanim.Parse(st.Read(emojiset.Animated, k.name))
	if err != nil {
		return emojiset.Sheet{}
	}
	cols, rows := sheetGrid(len(an.Frames), k.side)
	if cols == 0 {
		return emojiset.Sheet{}
	}
	sh := emojiset.Sheet{Side: k.side, Cols: cols, Delays: make([]time.Duration, 0, len(an.Frames)),
		Image: offheap.NewRGBA(image.Rect(0, 0, cols*k.side, rows*k.side))}
	for i := range an.Frames {
		canvas, d, err := an.Next()
		if err != nil {
			return emojiset.Sheet{}
		}
		at := image.Pt(i%cols*k.side, i/cols*k.side)
		f := photo.Shrink(canvas, k.side, k.side)
		for y := range k.side {
			copy(sh.Image.Pix[sh.Image.PixOffset(at.X, at.Y+y):][:4*k.side], f.Pix[y*f.Stride:])
		}
		sh.Delays = append(sh.Delays, max(d, 20*time.Millisecond))
	}
	return sh
}

// endFrame drops the animations that haven't shown for a while and asks
// for a frame when the next one is due.
func (as *emojiAnims) endFrame(gtx C) {
	as.mu.Lock()
	defer as.mu.Unlock()
	for k, a := range as.m {
		if a.sheet != nil && gtx.Now.Sub(a.used) > emojiAnimKeep {
			as.held -= a.cost
			as.dropped += a.cost
			delete(as.m, k)
		}
	}
	// The window trims memory only after a while without frames, and
	// animated emojis on screen keep frames coming: after the picker or
	// a chat full of them closed, the process went on holding what their
	// sheets took (and their GPU copies) until it next had a quiet moment.
	// The trim's GC is also what frees sheets (offheap) nothing holds.
	if as.dropped >= emojiTrimAfter && perf.trimAfter != 0 && gtx.Now.Sub(as.lastTrim) >= emojiTrimEvery {
		as.dropped, as.lastTrim = 0, gtx.Now
		time.AfterFunc(trimDelay, trimMemory)
	}
	if !as.next.IsZero() {
		gtx.Execute(op.InvalidateCmd{At: as.next})
		as.next = time.Time{}
	}
}

// emojiStyleSettings is the Emoji style page.
func (u *UI) emojiStyleSettings() []settingsSection {
	cur := emojiStyle()
	sec := settingsSection{title: "Emoji style",
		note: "Emojis come from Google's Noto Emoji and are kept on this computer. The 2D ones download once, " +
			"when the app first runs. Animated and 3D emojis download the first time each one shows; the 2D one " +
			"shows until then, and where there is no animation. Custom shows a pack of your own."}
	for i, s := range emojiStyles {
		k := emojiStyleKind(i)
		sec.rows = append(sec.rows, settingRow{key: "emoji:" + s.pref, kind: setRadio, title: s.title, sub: s.sub,
			on: cur == k, run: func() { u.setEmojiStyle(k) }})
	}
	if cur == emojiAnimated {
		sec.rows = append(sec.rows, settingRow{key: "emoji:places", ic: icEmoji, title: "Animated emojis",
			sub: emojiPlacesSummary(), trailing: icChevronRight, run: func() { u.openSettingsSub("emojianim") }})
	}
	out := []settingsSection{sec}
	if emojiStore != nil && cur == emojiCustom {
		out = append(out, u.emojiPackSection())
	}
	if emojiStore != nil && (cur == emojiAnimated || cur == emoji3D) {
		row := settingRow{key: "emoji:all", title: "Download all emojis", sub: "Get every emoji of this style now, instead of as each shows"}
		if n := emojiStore.Pending(); n > 0 {
			row.sub = fmt.Sprintf("Downloading… %d left", n)
			if emojiBatch >= n {
				row.sub = fmt.Sprintf("Downloading… %d%% (%d left)", 100*(emojiBatch-n)/max(emojiBatch, 1), n)
			}
		} else {
			row.run = func() {
				if loadEmojiFont() == nil {
					u.toast("The 2D emojis haven't downloaded yet")
					return
				}
				u.toast(fmt.Sprintf("Downloading %d emojis", downloadAllEmojis()))
			}
		}
		out = append(out, settingsSection{title: "Download", rows: []settingRow{row}})
	}
	if emojiStore != nil {
		row := settingRow{key: "emoji:clear", title: "Delete downloaded emojis", sub: "Nothing downloaded"}
		if size := emojiStore.Size(); size > 0 {
			row.sub, row.danger = sizeLabel(size)+" on this computer", true
			row.run = func() {
				if err := emojiStore.Clear(); err != nil {
					u.toast("Couldn't delete the emojis")
					return
				}
				u.toast("Deleted downloaded emojis")
			}
		}
		out = append(out, settingsSection{title: "Storage", rows: []settingRow{row}})
	}
	return out
}

// emojiPackSection is the Custom style's pack, on the Emoji style page.
func (u *UI) emojiPackSection() settingsSection {
	sec := settingsSection{title: "Emoji pack",
		note: "Choose a zip of PNG pictures, or any one picture to use all in its folder. Each is named by its emoji's " +
			"code points, such as 1f600.png or 1f44d-1f3fd.png. Emojis the pack doesn't have show in 2D. " +
			"Use pictures you have the right to use."}
	n := emojiStore.PackCount()
	row := settingRow{key: "emoji:pack", title: "Choose emoji pack", sub: "No pack chosen"}
	if n > 0 {
		row.title, row.sub = "Change emoji pack", fmt.Sprintf("%d emojis", n)
	}
	if u.emojiImporting {
		row.sub = "Adding the pack…"
	} else {
		row.run = u.pickEmojiPack
	}
	sec.rows = append(sec.rows, row)
	if n > 0 && !u.emojiImporting {
		sec.rows = append(sec.rows, settingRow{key: "emoji:unpack", title: "Remove emoji pack", danger: true,
			sub: "Deletes the app's copy of it", run: func() {
				if emojiStore.RemovePack() != nil {
					u.toast("Couldn't remove the emoji pack")
				}
				u.settings.stale = true
			}})
	}
	return sec
}

// pickEmojiPack asks for an emoji pack and copies its pictures.
func (u *UI) pickEmojiPack() {
	names := allEmojiNames()
	if len(names) == 0 {
		u.toast("The 2D emojis haven't downloaded yet")
		return
	}
	u.emojiImporting = true
	u.settings.stale = true
	st := emojiStore
	u.slashDo(func() func() {
		paths, err := filepick.Open("Choose an emoji pack", false, filepick.Filter{Name: "Emoji packs", Exts: []string{"zip", "png"}})
		n := 0
		if err == nil && len(paths) > 0 {
			n, err = st.Import(paths[0], names)
		}
		return func() {
			u.emojiImporting = false
			u.settings.stale = true
			switch {
			case errors.Is(err, filepick.ErrUnsupported):
				u.toast("No file dialog found. Install xdg-desktop-portal (or zenity) to choose a pack.")
			case errors.Is(err, emojiset.ErrNoEmojis):
				u.toast("No emojis found in that pack")
			case err != nil:
				u.toast("Couldn't use that emoji pack")
			case n > 0:
				u.toast(fmt.Sprintf("Added %d emojis", n))
			}
		}
	})
}

// emojiPlacesSummary words where emojis play, for the Emoji style page.
func emojiPlacesSummary() string {
	n := 0
	for _, p := range emojiPlaces {
		if emojiStill&(1<<p.place) == 0 {
			n++
		}
	}
	switch n {
	case len(emojiPlaces):
		return "Everywhere"
	case 0:
		return "Nowhere"
	}
	return fmt.Sprintf("In %d of %d places", n, len(emojiPlaces))
}

// emojiPlaceSettings is the Animated emojis page: a switch for each place.
func (u *UI) emojiPlaceSettings() []settingsSection {
	sec := settingsSection{title: "Play animations in",
		note: "Message text and the emoji panel can show many emojis at once, so they cost the most memory and CPU. " +
			"The message you're writing never animates."}
	for _, p := range emojiPlaces {
		place, on := p.place, emojiStill&(1<<p.place) == 0
		sec.rows = append(sec.rows, settingRow{key: "emojianim:" + p.pref, kind: setToggle, title: p.title, sub: p.sub,
			on: on, run: func() { u.setEmojiStill(place, !on) }})
	}
	return []settingsSection{sec}
}

// sizeLabel words a number of bytes ("1.5 MB").
func sizeLabel(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
