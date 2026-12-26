// Copied from gioui.org/x/styledtext v0.10.3 (SPDX-License-Identifier: Unlicense OR MIT)
// and extended with UAX #9 per-paragraph BiDi segmentation, L1/L2 visual line
// reordering across styled spans, RTL caret tracking and bitmap emoji hooks.

// Package styledtext provides rendering of text containing multiple fonts and styles.
package styledtext

import (
	"image"
	"image/color"
	"strings"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"github.com/go-text/typesetting/bidi"
	"golang.org/x/image/math/fixed"

	"github.com/chomosuke9/wazzapclients/internal/textdirection"
)

// SpanStyle describes the appearance of a span of styled text.
type SpanStyle struct {
	Font    font.Font
	Size    unit.Sp
	Color   color.NRGBA
	Content string
	// Hidden lays the span out without painting it, as TextStyle.Hidden
	// does all of them.
	Hidden bool

	idx     int
	runeOff int // runes of the text before Content
}

// Caret is a position between two clusters of the text, for selecting it.
type Caret struct {
	// Rune counts the runes of all spans before the caret.
	Rune int
	// X is the caret's position on its line, which spans Top to Bottom.
	X, Top, Bottom int
	// TowardOrigin reports that the text at this boundary flows right to left.
	TowardOrigin bool
	// Run identifies the visual BiDi run on this line; selection rectangles
	// never bridge across carets with different Run values.
	Run int
}

// spanShape describes the text shaping of a single span segment on a line.
type spanShape struct {
	span   SpanStyle
	level  bidi.Level
	offset image.Point
	carets []Caret // relative to the shape, with Rune relative to the whole TextStyle
	call   op.CallOp
	size   image.Point
	ascent int
}

// Layout renders the span using the provided text shaping.
func (ss SpanStyle) Layout(gtx layout.Context, shape spanShape) layout.Dimensions {
	paint.ColorOp{Color: ss.Color}.Add(gtx.Ops)
	defer op.Offset(shape.offset).Push(gtx.Ops).Pop()
	shape.call.Add(gtx.Ops)
	return layout.Dimensions{Size: shape.size}
}

// WrapPolicy defines line wrapping policies for styledtext. Due to complexities
// of the styledtext implementation, there are fewer options available than in
// [gioui.org/text.WrapPolicy].
type WrapPolicy uint8

const (
	// WrapWords implements behavior like [gioui.org/text/.WrapWords]. This is the default,
	// as it prevents words from being split across lines.
	WrapWords WrapPolicy = iota
	// WrapGraphemes implements behavior like [gioui.org/text/.WrapGraphemes]. This often gives
	// unpleasant results, as it will choose to split words across lines whenever it can. Some
	// use-cases may still want this, however.
	WrapGraphemes
)

func (s WrapPolicy) textPolicy() text.WrapPolicy {
	switch s {
	case WrapWords:
		return text.WrapWords
	default:
		return text.WrapGraphemes
	}
}

// TextStyle presents rich text.
type TextStyle struct {
	Styles     []SpanStyle
	Alignment  text.Alignment
	WrapPolicy WrapPolicy
	// LineHeight controls the distance between the baselines of lines of text.
	// If zero, a sensible default will be used.
	LineHeight unit.Sp
	// LineHeightScale applies a scaling factor to the LineHeight. If zero, a
	// sensible default will be used.
	LineHeightScale float32
	// Carets, if set, receives the position of every cluster boundary in
	// logical text order. X positions may decrease in right-to-left text.
	Carets *[]Caret
	// Hidden lays the text out without painting it. spanFn still gets
	// each span's place (privacy mode draws bars there).
	Hidden bool
	// Bitmap, if set, may draw a bitmap glyph (a color emoji) itself, in
	// place of its picture at r, and report true; else the font's picture
	// is painted.
	Bitmap func(gtx layout.Context, g text.Glyph, r image.Rectangle) bool

	*text.Shaper
}

// Text constructs a TextStyle.
func Text(shaper *text.Shaper, styles ...SpanStyle) TextStyle {
	return TextStyle{
		Styles: styles,
		Shaper: shaper,
	}
}

type spanResults struct {
	call             op.CallOp
	carets           []Caret
	width            int
	height           int
	ascent           int
	runes            int
	multiLine        bool
	endedWithNewline bool
}

func (t TextStyle) iterateSpan(gtx layout.Context, maxWidth int, span SpanStyle, truncate bool, policy text.WrapPolicy, disableSpaceTrim bool) (op.CallOp, textIterator) {
	var glyphs [32]text.Glyph
	maxLines := 0
	if truncate {
		maxLines = 1
	}
	lineHeight := fixed.I(gtx.Sp(t.LineHeight))
	// Shape the text of the current span.
	macro := op.Record(gtx.Ops)
	t.Shaper.LayoutString(text.Parameters{
		Font:             span.Font,
		PxPerEm:          fixed.I(gtx.Sp(span.Size)),
		MaxLines:         maxLines,
		MaxWidth:         maxWidth,
		Truncator:        "\u200b", // Unicode zero-width space.
		Locale:           gtx.Locale,
		WrapPolicy:       policy,
		LineHeight:       lineHeight,
		LineHeightScale:  t.LineHeightScale,
		DisableSpaceTrim: disableSpaceTrim,
	}, span.Content)
	ti := textIterator{
		viewport:        image.Rectangle{Max: gtx.Constraints.Max},
		maxLines:        1,
		color:           span.Color,
		syntheticItalic: span.Font.Style == font.Italic && hasArabicRune(span.Content),
		bitmap:          t.Bitmap,
	}
	if t.Carets != nil {
		ti.carets = []Caret{{}}
	}

	line := glyphs[:0]
	for g, ok := t.Shaper.NextGlyph(); ok; g, ok = t.Shaper.NextGlyph() {
		line, ok = ti.paintGlyph(gtx, t.Shaper, g, line)
		if !ok {
			break
		}
	}
	return macro.Stop(), ti
}

func (t TextStyle) layoutSpan(gtx layout.Context, maxWidth int, span SpanStyle, lineEmpty, keepTrailingSpace bool) spanResults {
	call, ti := t.iterateSpan(gtx, maxWidth, span, true, t.WrapPolicy.textPolicy(), keepTrailingSpace)
	runesDisplayed := ti.runes
	totalRunes := utf8.RuneCountInString(span.Content)
	multiLine := runesDisplayed < totalRunes
	endedWithNewline := ti.hasNewline
	if multiLine && keepTrailingSpace {
		// Re-shape with trailing-space trim so a wrapped line does not carry
		// a trailing break space into its width.
		call, ti = t.iterateSpan(gtx, maxWidth, span, true, t.WrapPolicy.textPolicy(), false)
		runesDisplayed = ti.runes
		multiLine = runesDisplayed < totalRunes
		endedWithNewline = ti.hasNewline
	}
	if multiLine {
		i := byteOffset(span.Content, runesDisplayed)
		firstTruncatedRune, _ := utf8.DecodeRuneInString(span.Content[i:])
		if firstTruncatedRune == '\n' {
			endedWithNewline = true
			runesDisplayed++
		} else if runesDisplayed == 0 && t.WrapPolicy == WrapWords {
			// The next word doesn't fit on the line. After other text, it
			// moves to the next line. On a line of its own, it is wider
			// than any line, so it breaks between graphemes (like CSS's
			// overflow-wrap: break-word).
			if !lineEmpty {
				return spanResults{call: call, width: maxWidth + 1, runes: 0, multiLine: true}
			}
			call, ti = t.iterateSpan(gtx, maxWidth, span, true, text.WrapGraphemes, false)
			if ti.runes == 0 {
				// Not even one grapheme fits: show it anyway, overflowing.
				call, ti = t.iterateSpan(gtx, 1<<20, span, true, text.WrapGraphemes, false)
			}
			runesDisplayed = ti.runes
			multiLine = runesDisplayed < totalRunes
			endedWithNewline = ti.hasNewline
			if multiLine {
				r, _ := utf8.DecodeRuneInString(span.Content[byteOffset(span.Content, runesDisplayed):])
				if r == '\n' {
					endedWithNewline = true
					runesDisplayed++
				}
			}
		}
	}
	return spanResults{
		call:             call,
		carets:           ti.carets,
		width:            ti.bounds.Dx(),
		height:           ti.bounds.Dy(),
		ascent:           ti.baseline,
		runes:            runesDisplayed,
		multiLine:        multiLine,
		endedWithNewline: endedWithNewline,
	}
}

type bidiSpan struct {
	span  SpanStyle
	level bidi.Level
}

type laidOutLine struct {
	segs      []spanShape // in logical order; each has its visual offset.X set
	dir       system.TextDirection
	width     int
	height    int
	ascent    int
	emptyRune int // runeOff when len(segs) == 0
}

// Layout renders the TextStyle.
//
// The spanFn function, if not nil, gets called for each span after it has been
// drawn, with the offset set to the span's top left corner. This can be used to
// set up input handling, for example.
//
// The context's maximum constraint is set to the span's dimensions, while the
// dims argument additionally provides the text's baseline. The idx argument is
// the span's index in TextStyle.Styles. The function may get called multiple
// times with the same index if a span has to be broken across multiple lines.
func (t TextStyle) Layout(gtx layout.Context, spanFn func(gtx layout.Context, idx int, dims layout.Dimensions)) layout.Dimensions {
	if len(t.Styles) == 0 {
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Point{})}
	}

	lineHeightScale := t.LineHeightScale
	lineHeightPx := gtx.Sp(t.LineHeight)
	if lineHeightScale == 0 {
		lineHeightScale = 1.2
	}

	// Split styles into logical paragraphs separated by '\n', preserving
	// each span's original index and rune offset.
	paragraphs := splitParagraphs(t.Styles)

	var (
		lines       []laidOutLine
		overallSize image.Point
		bidiPara    bidi.Paragraph
	)

	for _, para := range paragraphs {
		paraText := para.text()
		paraDir := textdirection.ParagraphDirection(paraText, gtx.Locale.Direction)
		baseLevel := bidi.Level(0)
		defBidi := bidi.LeftToRight
		if paraDir == system.RTL {
			baseLevel = 1
			defBidi = bidi.RightToLeft
		}

		if paraText == "" {
			h := lineHeightPx
			if h == 0 && len(para.spans) > 0 {
				h = gtx.Sp(para.spans[0].Size)
			}
			h = int(float32(h) * lineHeightScale)
			lines = append(lines, laidOutLine{
				dir:       paraDir,
				height:    h,
				emptyRune: para.runeOff,
			})
			overallSize.Y += h
			continue
		}

		// Segment the entire paragraph under UAX #9 so embedded runs,
		// numbers, URLs and punctuation resolve in full paragraph context.
		bSpans := splitParagraphByBidi(&bidiPara, para.spans, paraText, defBidi, baseLevel)

		var (
			lineDims   image.Point
			lineAscent int
			lineSegs   []spanShape
		)
		flushLine := func() {
			if len(lineSegs) == 0 {
				return
			}
			lineWidth := assignVisualOffsets(lineSegs, baseLevel)
			if overallSize.X < lineWidth {
				overallSize.X = lineWidth
			}
			effH := lineDims.Y
			if t.LineHeight != 0 {
				effH = lineHeightPx
			}
			effH = int(float32(effH) * lineHeightScale)
			lines = append(lines, laidOutLine{
				segs:   append([]spanShape(nil), lineSegs...),
				dir:    paraDir,
				width:  lineWidth,
				height: effH,
				ascent: lineAscent,
			})
			overallSize.Y += effH
			lineSegs = lineSegs[:0]
			lineDims = image.Point{}
			lineAscent = 0
		}

		for i := 0; i < len(bSpans); i++ {
			bs := bSpans[i]
			if bs.span.Content == "" {
				continue
			}
			maxWidth := gtx.Constraints.Max.X - lineDims.X
			segGtx := gtx
			if bs.level%2 != 0 {
				segGtx.Locale.Direction = system.RTL
			} else {
				segGtx.Locale.Direction = system.LTR
			}
			keepSpace := i < len(bSpans)-1 && strings.HasSuffix(bs.span.Content, " ")
			res := t.layoutSpan(segGtx, maxWidth, bs.span, lineDims.X == 0, keepSpace)

			forceToNextLine := lineDims.X > 0 && res.width > maxWidth
			if !forceToNextLine {
				segSpan := bs.span
				if res.multiLine {
					segSpan.Content = bs.span.Content[:byteOffset(bs.span.Content, res.runes)]
				}
				var carets []Caret
				if t.Carets != nil {
					carets = make([]Caret, len(res.carets))
					for k, c := range res.carets {
						c.Rune += segSpan.runeOff
						carets[k] = c
					}
				}
				lineSegs = append(lineSegs, spanShape{
					span:   segSpan,
					level:  bs.level,
					carets: carets,
					call:   res.call,
					size:   image.Point{X: res.width, Y: res.height},
					ascent: res.ascent,
				})
				lineDims.X += res.width
				if lineDims.Y < res.height {
					lineDims.Y = res.height
				}
				if lineAscent < res.ascent {
					lineAscent = res.ascent
				}
			}

			if res.multiLine || res.endedWithNewline || i == len(bSpans)-1 || forceToNextLine {
				flushLine()
			}

			if res.multiLine && !forceToNextLine {
				rem := bs
				byteLen := byteOffset(bs.span.Content, res.runes)
				rem.span.Content = bs.span.Content[byteLen:]
				rem.span.runeOff += res.runes
				if rem.span.Content != "" {
					bSpans = append(bSpans, bidiSpan{})
					copy(bSpans[i+2:], bSpans[i+1:])
					bSpans[i+1] = rem
				}
			} else if forceToNextLine {
				i--
			}
		}
		flushLine()
	}

	// Pass 2: align each line within max(Min.X, widestLine) (matching Gio's
	// text.Shaper), paint segments, invoke spanFn and record logical carets.
	alignWidth := overallSize.X
	if gtx.Constraints.Min.X > alignWidth {
		alignWidth = gtx.Constraints.Min.X
	}

	y := 0
	runBase := 0
	for _, ln := range lines {
		var pad int
		if ln.width < alignWidth {
			pad = t.Alignment.Align(ln.dir, fixed.I(ln.width), alignWidth).Round()
		}
		if len(ln.segs) == 0 {
			if t.Carets != nil {
				*t.Carets = append(*t.Carets, Caret{
					Rune:         ln.emptyRune,
					X:            pad,
					Top:          y,
					Bottom:       y + ln.height,
					TowardOrigin: ln.dir == system.RTL,
					Run:          runBase,
				})
				runBase++
			}
			y += ln.height
			continue
		}
		for _, seg := range ln.segs {
			seg.offset.X += pad
			seg.offset.Y = y + ln.ascent - seg.ascent
			if !t.Hidden && !seg.span.Hidden {
				seg.span.Layout(gtx, seg)
			}
			if spanFn != nil {
				offStack := op.Offset(seg.offset).Push(gtx.Ops)
				fnGtx := gtx
				fnGtx.Constraints.Min = image.Point{}
				fnGtx.Constraints.Max = seg.size
				spanFn(fnGtx, seg.span.idx, layout.Dimensions{Size: seg.size, Baseline: seg.ascent})
				offStack.Pop()
			}
			if t.Carets != nil {
				maxRun := 0
				for _, c := range seg.carets {
					if c.Run > maxRun {
						maxRun = c.Run
					}
					c.X += seg.offset.X
					c.Top, c.Bottom = y, y+ln.height
					c.Run += runBase
					*t.Carets = append(*t.Carets, c)
				}
				runBase += maxRun + 1
			}
		}
		y += ln.height
	}

	return layout.Dimensions{Size: gtx.Constraints.Constrain(overallSize)}
}

type paragraph struct {
	spans   []SpanStyle
	runeOff int
}

func (p paragraph) text() string {
	if len(p.spans) == 1 {
		return p.spans[0].Content
	}
	var b strings.Builder
	for _, s := range p.spans {
		b.WriteString(s.Content)
	}
	return b.String()
}

// splitParagraphs splits styles into logical paragraphs separated by '\n',
// setting each span's idx and runeOff.
func splitParagraphs(styles []SpanStyle) []paragraph {
	var out []paragraph
	cur := paragraph{runeOff: 0}
	runeOff := 0
	for idx, s := range styles {
		s.idx = idx
		rest := s.Content
		for {
			nl := strings.IndexByte(rest, '\n')
			if nl < 0 {
				if rest != "" || len(cur.spans) == 0 {
					part := s
					part.Content = rest
					part.runeOff = runeOff
					cur.spans = append(cur.spans, part)
					runeOff += utf8.RuneCountInString(rest)
				}
				break
			}
			before := rest[:nl]
			if before != "" || len(cur.spans) == 0 {
				part := s
				part.Content = before
				part.runeOff = runeOff
				cur.spans = append(cur.spans, part)
				runeOff += utf8.RuneCountInString(before)
			}
			out = append(out, cur)
			runeOff++ // account for '\n'
			cur = paragraph{runeOff: runeOff}
			rest = rest[nl+1:]
		}
	}
	if len(cur.spans) > 0 || len(out) == 0 {
		out = append(out, cur)
	}
	return out
}

// splitParagraphByBidi splits paragraph spans along UAX #9 BiDi run boundaries
// computed over the full concatenated paragraph text.
func splitParagraphByBidi(p *bidi.Paragraph, spans []SpanStyle, paraText string, def bidi.Direction, baseLevel bidi.Level) []bidiSpan {
	runs := p.SegmentString(paraText, def)
	nRuns := runs.NumRuns()
	if nRuns <= 1 {
		lvl := baseLevel
		if nRuns == 1 {
			lvl = runs.Run(0).Level
		}
		out := make([]bidiSpan, 0, len(spans))
		for _, s := range spans {
			if s.Content != "" {
				out = append(out, bidiSpan{span: s, level: lvl})
			}
		}
		return out
	}

	var out []bidiSpan
	runIdx := 0
	curRun := runs.Run(0)
	paraRune := 0

	for _, s := range spans {
		if s.Content == "" {
			continue
		}
		spanRunes := utf8.RuneCountInString(s.Content)
		spanEnd := paraRune + spanRunes
		consumed := 0
		bytePos := 0
		for consumed < spanRunes {
			for runIdx < nRuns && curRun.End <= paraRune+consumed {
				runIdx++
				if runIdx < nRuns {
					curRun = runs.Run(runIdx)
				}
			}
			lvl := baseLevel
			chunkEnd := spanEnd
			if runIdx < nRuns {
				lvl = curRun.Level
				if curRun.End < chunkEnd {
					chunkEnd = curRun.End
				}
			}
			take := chunkEnd - (paraRune + consumed)
			if take <= 0 {
				break
			}
			advBytes := byteOffset(s.Content[bytePos:], take)
			part := s
			part.Content = s.Content[bytePos : bytePos+advBytes]
			part.runeOff = s.runeOff + consumed
			out = append(out, bidiSpan{span: part, level: lvl})
			bytePos += advBytes
			consumed += take
		}
		paraRune = spanEnd
	}
	return out
}

// assignVisualOffsets reorders segs visually according to UAX #9 rules L1 and
// L2, assigns each segment's visual offset.X from left to right, and returns
// the total line width. segs itself remains in logical order.
func assignVisualOffsets(segs []spanShape, baseLevel bidi.Level) int {
	n := len(segs)
	if n == 0 {
		return 0
	}
	levels := make([]bidi.Level, n)
	order := make([]int, n)
	for i := range segs {
		levels[i] = segs[i].level
		order[i] = i
	}
	// UAX #9 Rule L1: trailing whitespace segments reset to paragraph level.
	for i := n - 1; i >= 0; i-- {
		if strings.TrimSpace(segs[i].span.Content) != "" {
			break
		}
		levels[i] = baseLevel
	}
	// UAX #9 Rule L2: reverse contiguous sequences of level >= L from max
	// down to the lowest odd level present.
	var maxLvl bidi.Level
	minOdd := bidi.Level(127)
	for _, l := range levels {
		if l > maxLvl {
			maxLvl = l
		}
		if l%2 == 1 && l < minOdd {
			minOdd = l
		}
	}
	for L := maxLvl; L >= minOdd && L > 0; L-- {
		for i := 0; i < n; {
			if levels[order[i]] < L {
				i++
				continue
			}
			j := i + 1
			for j < n && levels[order[j]] >= L {
				j++
			}
			for a, b := i, j-1; a < b; a, b = a+1, b-1 {
				order[a], order[b] = order[b], order[a]
			}
			i = j
		}
	}
	x := 0
	for _, idx := range order {
		segs[idx].offset.X = x
		x += segs[idx].size.X
	}
	return x
}

func hasArabicRune(s string) bool {
	for _, r := range s {
		if (r >= 0x0600 && r <= 0x06FF) ||
			(r >= 0x0750 && r <= 0x077F) ||
			(r >= 0x0870 && r <= 0x08FF) ||
			(r >= 0xFB50 && r <= 0xFDFF) ||
			(r >= 0xFE70 && r <= 0xFEFE) {
			return true
		}
	}
	return false
}

// byteOffset returns the byte offset of the n-th rune of s.
func byteOffset(s string, n int) int {
	i := 0
	for ; n > 0 && i < len(s); n-- {
		_, sz := utf8.DecodeRuneInString(s[i:])
		i += sz
	}
	return i
}
